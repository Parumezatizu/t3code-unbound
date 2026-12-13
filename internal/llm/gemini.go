package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Parumezatizu/t3code-unbound/internal/transcript"
)

func streamGemini(ctx context.Context, req Request) (Response, error) {
	base := strings.TrimRight(req.Model.BaseURL, "/")
	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", base, req.Model.ModelID)

	items := itemsWithDynamicMeter(req.Items, req.DynamicMeter)
	var contents []map[string]interface{}

	appendParts := func(role string, parts []map[string]interface{}) {
		if len(parts) == 0 {
			return
		}
		if n := len(contents); n > 0 && contents[n-1]["role"] == role {
			prev, _ := contents[n-1]["parts"].([]map[string]interface{})
			contents[n-1]["parts"] = append(prev, parts...)
			return
		}
		contents = append(contents, map[string]interface{}{
			"role":  role,
			"parts": parts,
		})
	}

	for _, it := range items {
		switch it.Role {
		case "user":
			var parts []map[string]interface{}
			if it.Text != "" {
				parts = append(parts, map[string]interface{}{"text": it.Text})
			}
			if req.ImageLoader != nil {
				for _, img := range it.Images {
					if mt, b64, err := req.ImageLoader(img); err == nil && b64 != "" {
						parts = append(parts, map[string]interface{}{
							"inlineData": map[string]interface{}{
								"mimeType": mt,
								"data":     b64,
							},
						})
					}
				}
			}
			if len(parts) == 0 {
				parts = append(parts, map[string]interface{}{"text": " "})
			}
			appendParts("user", parts)

		case "assistant":
			var parts []map[string]interface{}
			if it.ThinkingSignature != "" {
				parts = append(parts, map[string]interface{}{
					"text":             it.Thinking,
					"thought":          true,
					"thoughtSignature": it.ThinkingSignature,
				})
			}
			if it.Text != "" {
				parts = append(parts, map[string]interface{}{"text": it.Text})
			}
			for _, tc := range it.ToolCalls {
				args := tc.Arguments
				if args == nil {
					args = map[string]interface{}{}
				}
				fcPart := map[string]interface{}{
					"functionCall": map[string]interface{}{
						"name": tc.Name,
						"args": args,
					},
				}
				if tc.ThoughtSignature != "" {
					fcPart["thoughtSignature"] = tc.ThoughtSignature
				}
				parts = append(parts, fcPart)
			}
			appendParts("model", parts)

		case "tool":
			nm := it.ToolName
			if nm == "" {
				nm = BashToolName
			}
			outTxt := it.Text
			if outTxt == "" {
				outTxt = "(no output)"
			}
			appendParts("user", []map[string]interface{}{
				{
					"functionResponse": map[string]interface{}{
						"name": nm,
						"response": map[string]interface{}{
							"output": outTxt,
						},
					},
				},
			})
		}
	}

	genCfg := map[string]interface{}{}
	if req.Model.MaxTokens > 0 {
		genCfg["maxOutputTokens"] = req.Model.MaxTokens
	}
	eff := strings.ToLower(strings.TrimSpace(req.Effort))
	if eff != "off" && eff != "none" {
		lvl := "HIGH"
		switch eff {
		case "minimal", "low":
			lvl = "LOW"
		case "medium":
			lvl = "MEDIUM"
		}
		genCfg["thinkingConfig"] = map[string]interface{}{
			"includeThoughts": true,
			"thinkingLevel":   lvl,
		}
	}

	body := map[string]interface{}{
		"systemInstruction": map[string]interface{}{
			"parts": []map[string]interface{}{
				{"text": req.SystemPrompt},
			},
		},
		"contents": contents,
		"tools": []map[string]interface{}{
			{
				"functionDeclarations": []map[string]interface{}{
					{
						"name":        BashToolName,
						"description": BashToolDescription,
						"parameters":  BashToolParametersSchema(),
					},
				},
			},
		},
		"generationConfig": genCfg,
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	if req.Credential.Token != "" {
		httpReq.Header.Set("x-goog-api-key", req.Credential.Token)
		if req.Model.Provider == "opencode-go" {
			httpReq.Header.Set("Authorization", "Bearer "+req.Credential.Token)
		}
	}
	if req.Model.Provider == "opencode-go" && req.SessionID != "" {
		httpReq.Header.Set("x-opencode-session", req.SessionID)
	}
	for k, v := range req.Credential.Headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return Response{}, &ProviderHTTPError{
			Provider:   req.Model.Provider,
			StatusCode: resp.StatusCode,
			Message:    sanitizeErrBody(errRaw),
		}
	}

	var (
		thoughtBuf strings.Builder
		thoughtSig string
		textBuf    strings.Builder
		toolCalls  []transcript.ToolCall
		usage      Usage
		stopReason = "end_turn"
		callSeq    int
	)

	err = readSSEStream(resp.Body, func(_, data string) error {
		if data == "[DONE]" {
			return nil
		}
		var chunk map[string]interface{}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return nil
		}
		if eObj, ok := chunk["error"].(map[string]interface{}); ok {
			msg, _ := eObj["message"].(string)
			return fmt.Errorf("gemini stream error: %s", msg)
		}

		if cands, ok := chunk["candidates"].([]interface{}); ok && len(cands) > 0 {
			c0, _ := cands[0].(map[string]interface{})
			if fr, _ := c0["finishReason"].(string); fr == "MAX_TOKENS" {
				stopReason = "max_tokens"
			}
			if contentObj, ok := c0["content"].(map[string]interface{}); ok {
				if parts, ok := contentObj["parts"].([]interface{}); ok {
					for _, pRaw := range parts {
						pm, ok := pRaw.(map[string]interface{})
						if !ok {
							continue
						}
						isThought, _ := pm["thought"].(bool)
						tSig, _ := pm["thoughtSignature"].(string)
						if isThought {
							if t, _ := pm["text"].(string); t != "" {
								thoughtBuf.WriteString(t)
								if req.OnThoughtDelta != nil {
									req.OnThoughtDelta(t)
								}
							}
							if tSig != "" {
								thoughtSig = tSig
							}
							continue
						}
						if fc, ok := pm["functionCall"].(map[string]interface{}); ok {
							callSeq++
							nm, _ := fc["name"].(string)
							if nm == "" {
								nm = BashToolName
							}
							args, _ := fc["args"].(map[string]interface{})
							if args == nil {
								args = map[string]interface{}{}
							}
							toolCalls = append(toolCalls, transcript.ToolCall{
								ID:               fmt.Sprintf("call_gemini_%d", callSeq),
								Name:             nm,
								Arguments:        args,
								ThoughtSignature: tSig,
							})
							continue
						}
						if t, _ := pm["text"].(string); t != "" {
							textBuf.WriteString(t)
							if req.OnTextDelta != nil {
								req.OnTextDelta(t)
							}
						}
					}
				}
			}
		}

		if uMeta, ok := chunk["usageMetadata"].(map[string]interface{}); ok {
			inTok := jsonInt(uMeta["promptTokenCount"])
			cached := jsonInt(uMeta["cachedContentTokenCount"])
			outCand := jsonInt(uMeta["candidatesTokenCount"])
			thoughtTok := jsonInt(uMeta["thoughtsTokenCount"])
			totTok := jsonInt(uMeta["totalTokenCount"])
			outTok := outCand + thoughtTok
			uncached := inTok - cached
			if uncached < 0 {
				uncached = 0
			}
			if totTok == 0 {
				totTok = inTok + outTok
			}
			usage = Usage{
				InputTokens:         inTok,
				UncachedInputTokens: uncached,
				CachedInputTokens:   cached,
				OutputTokens:        outTok,
				TotalTokens:         totTok,
			}
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}

	if len(toolCalls) > 0 {
		stopReason = "tool_use"
	}

	return Response{
		AssistantItem: transcript.Item{
			Role:              "assistant",
			Text:              textBuf.String(),
			Thinking:          thoughtBuf.String(),
			ThinkingSignature: thoughtSig,
			ToolCalls:         toolCalls,
		},
		Usage:      usage,
		StopReason: stopReason,
	}, nil
}
