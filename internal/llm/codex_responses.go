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

func streamOpenAIResponses(ctx context.Context, req Request, isCodexBackend bool) (Response, error) {
	base := strings.TrimRight(req.Model.BaseURL, "/")
	var endpoint string
	if isCodexBackend {
		if strings.HasSuffix(base, "/codex/responses") {
			endpoint = base
		} else {
			endpoint = base + "/codex/responses"
		}
	} else {
		if strings.HasSuffix(base, "/responses") {
			endpoint = base
		} else {
			endpoint = base + "/responses"
		}
	}

	items := itemsWithDynamicMeter(req.Items, req.DynamicMeter)
	var inputItems []interface{}

	for _, it := range items {
		switch it.Role {
		case "user":
			var content []map[string]interface{}
			if it.Text != "" {
				content = append(content, map[string]interface{}{
					"type": "input_text",
					"text": it.Text,
				})
			}
			if req.ImageLoader != nil {
				for _, img := range it.Images {
					if mt, b64, err := req.ImageLoader(img); err == nil && b64 != "" {
						content = append(content, map[string]interface{}{
							"type":      "input_image",
							"image_url": fmt.Sprintf("data:%s;base64,%s", mt, b64),
						})
					}
				}
			}
			if len(content) == 0 {
				content = append(content, map[string]interface{}{"type": "input_text", "text": " "})
			}
			inputItems = append(inputItems, map[string]interface{}{
				"role":    "user",
				"content": content,
			})

		case "assistant":
			if it.ThinkingSignature != "" && it.ReasoningItemID != "" {
				var summary []map[string]interface{}
				if it.Thinking != "" {
					summary = append(summary, map[string]interface{}{
						"type": "summary_text",
						"text": it.Thinking,
					})
				} else {
					summary = []map[string]interface{}{}
				}
				inputItems = append(inputItems, map[string]interface{}{
					"type":              "reasoning",
					"id":                it.ReasoningItemID,
					"encrypted_content": it.ThinkingSignature,
					"summary":           summary,
				})
			}
			if it.Text != "" {
				inputItems = append(inputItems, map[string]interface{}{
					"type":   "message",
					"role":   "assistant",
					"status": "completed",
					"content": []map[string]interface{}{
						{
							"type":        "output_text",
							"text":        it.Text,
							"annotations": []interface{}{},
						},
					},
				})
			}
			for _, tc := range it.ToolCalls {
				argBytes, _ := json.Marshal(tc.Arguments)
				inputItems = append(inputItems, map[string]interface{}{
					"type":      "function_call",
					"call_id":   tc.ID,
					"name":      tc.Name,
					"arguments": string(argBytes),
				})
			}

		case "tool":
			outTxt := it.Text
			if outTxt == "" {
				outTxt = "(no output)"
			}
			inputItems = append(inputItems, map[string]interface{}{
				"type":    "function_call_output",
				"call_id": it.ToolCallID,
				"output":  outTxt,
			})
		}
	}

	body := map[string]interface{}{
		"model":               req.Model.ModelID,
		"store":               false,
		"stream":              true,
		"instructions":        req.SystemPrompt,
		"input":               inputItems,
		"include":             []string{"reasoning.encrypted_content"},
		"tool_choice":         "auto",
		"parallel_tool_calls": true,
		"tools": []map[string]interface{}{
			{
				"type":        "function",
				"name":        BashToolName,
				"description": BashToolDescription,
				"parameters":  BashToolParametersSchema(),
			},
		},
	}
	if req.SessionID != "" {
		body["prompt_cache_key"] = req.SessionID
	}
	if isCodexBackend {
		body["text"] = map[string]interface{}{"verbosity": "low"}
	} else if req.Model.MaxTokens > 0 {
		body["max_output_tokens"] = req.Model.MaxTokens
	}
	if eff := mapResponsesEffort(req.Effort); eff != "" {
		body["reasoning"] = map[string]interface{}{
			"effort":  eff,
			"summary": "auto",
		}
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
		httpReq.Header.Set("Authorization", "Bearer "+req.Credential.Token)
	}
	if isCodexBackend {
		if req.Credential.AccountID != "" {
			httpReq.Header.Set("chatgpt-account-id", req.Credential.AccountID)
		}
		httpReq.Header.Set("OpenAI-Beta", "responses=experimental")
		httpReq.Header.Set("originator", "pi")
		if req.SessionID != "" {
			httpReq.Header.Set("session_id", req.SessionID)
			httpReq.Header.Set("x-client-request-id", req.SessionID)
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
		thoughtBuf        strings.Builder
		textBuf           strings.Builder
		reasoningID       string
		encryptedThinking string
		gotTextDeltas     bool
		gotThoughtDeltas  bool
		usage             Usage
		stopReason        = "end_turn"
	)

	type pendingCall struct {
		callID  string
		name    string
		argsBuf strings.Builder
		done    bool
	}
	callsByItemID := map[string]*pendingCall{}
	var callOrder []string

	ensureCall := func(itemID string) *pendingCall {
		if c, ok := callsByItemID[itemID]; ok {
			return c
		}
		c := &pendingCall{}
		callsByItemID[itemID] = c
		callOrder = append(callOrder, itemID)
		return c
	}

	err = readSSEStream(resp.Body, func(eventType, data string) error {
		if data == "[DONE]" {
			return nil
		}
		var ev map[string]interface{}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return nil
		}
		typ, _ := ev["type"].(string)
		if typ == "" {
			typ = eventType
		}

		switch typ {
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			if d, _ := ev["delta"].(string); d != "" {
				gotThoughtDeltas = true
				thoughtBuf.WriteString(d)
				if req.OnThoughtDelta != nil {
					req.OnThoughtDelta(d)
				}
			}

		case "response.output_text.delta":
			if d, _ := ev["delta"].(string); d != "" {
				gotTextDeltas = true
				textBuf.WriteString(d)
				if req.OnTextDelta != nil {
					req.OnTextDelta(d)
				}
			}

		case "response.output_item.added":
			if itemObj, ok := ev["item"].(map[string]interface{}); ok {
				iType, _ := itemObj["type"].(string)
				itemID, _ := itemObj["id"].(string)
				if iType == "function_call" && itemID != "" {
					pc := ensureCall(itemID)
					if cid, _ := itemObj["call_id"].(string); cid != "" {
						pc.callID = cid
					}
					if nm, _ := itemObj["name"].(string); nm != "" {
						pc.name = nm
					}
				}
			}

		case "response.function_call_arguments.delta":
			itemID, _ := ev["item_id"].(string)
			if itemID != "" {
				pc := ensureCall(itemID)
				if d, _ := ev["delta"].(string); d != "" {
					pc.argsBuf.WriteString(d)
				}
			}

		case "response.function_call_arguments.done":
			itemID, _ := ev["item_id"].(string)
			if itemID != "" {
				pc := ensureCall(itemID)
				if fullArgs, _ := ev["arguments"].(string); fullArgs != "" {
					pc.argsBuf.Reset()
					pc.argsBuf.WriteString(fullArgs)
				}
			}

		case "response.output_item.done":
			if itemObj, ok := ev["item"].(map[string]interface{}); ok {
				iType, _ := itemObj["type"].(string)
				switch iType {
				case "reasoning":
					if id, _ := itemObj["id"].(string); id != "" {
						reasoningID = id
					}
					if enc, _ := itemObj["encrypted_content"].(string); enc != "" {
						encryptedThinking = enc
					}
					if !gotThoughtDeltas {
						if sumArr, ok := itemObj["summary"].([]interface{}); ok {
							for _, s := range sumArr {
								if sm, ok := s.(map[string]interface{}); ok {
									if t, _ := sm["text"].(string); t != "" {
										thoughtBuf.WriteString(t)
										if req.OnThoughtDelta != nil {
											req.OnThoughtDelta(t)
										}
									}
								}
							}
						}
					}

				case "message":
					if !gotTextDeltas {
						if cArr, ok := itemObj["content"].([]interface{}); ok {
							for _, c := range cArr {
								if cm, ok := c.(map[string]interface{}); ok {
									if t, _ := cm["text"].(string); t != "" {
										textBuf.WriteString(t)
										if req.OnTextDelta != nil {
											req.OnTextDelta(t)
										}
									}
								}
							}
						}
					}

				case "function_call":
					itemID, _ := itemObj["id"].(string)
					if itemID == "" {
						itemID, _ = itemObj["call_id"].(string)
					}
					pc := ensureCall(itemID)
					if cid, _ := itemObj["call_id"].(string); cid != "" {
						pc.callID = cid
					}
					if nm, _ := itemObj["name"].(string); nm != "" {
						pc.name = nm
					}
					if fullArgs, _ := itemObj["arguments"].(string); fullArgs != "" {
						pc.argsBuf.Reset()
						pc.argsBuf.WriteString(fullArgs)
					}
					pc.done = true
				}
			}

		case "response.completed", "response.done", "response.incomplete":
			if rObj, ok := ev["response"].(map[string]interface{}); ok {
				if st, _ := rObj["status"].(string); st == "incomplete" {
					stopReason = "max_tokens"
				}
				if uObj, ok := rObj["usage"].(map[string]interface{}); ok {
					inTok := jsonInt(uObj["input_tokens"])
					outTok := jsonInt(uObj["output_tokens"])
					totTok := jsonInt(uObj["total_tokens"])
					cachedTok := 0
					if det, ok := uObj["input_tokens_details"].(map[string]interface{}); ok {
						cachedTok = jsonInt(det["cached_tokens"])
					}
					uncached := inTok - cachedTok
					if uncached < 0 {
						uncached = 0
					}
					if totTok == 0 {
						totTok = inTok + outTok
					}
					usage = Usage{
						InputTokens:         inTok,
						UncachedInputTokens: uncached,
						CachedInputTokens:   cachedTok,
						OutputTokens:        outTok,
						TotalTokens:         totTok,
					}
				}
			}

		case "error", "response.failed":
			msg := data
			if eObj, ok := ev["error"].(map[string]interface{}); ok {
				if m, _ := eObj["message"].(string); m != "" {
					msg = m
				}
			}
			return fmt.Errorf("%s stream error: %s", req.Model.Provider, msg)
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}

	var toolCalls []transcript.ToolCall
	for idx, itemID := range callOrder {
		pc := callsByItemID[itemID]
		cid := pc.callID
		if cid == "" {
			cid = fmt.Sprintf("call_%d", idx+1)
		}
		nm := pc.name
		if nm == "" {
			nm = BashToolName
		}
		toolCalls = append(toolCalls, transcript.ToolCall{
			ID:        cid,
			Name:      nm,
			Arguments: parseJSONArgs(pc.argsBuf.String()),
		})
	}
	if len(toolCalls) > 0 {
		stopReason = "tool_use"
	}

	return Response{
		AssistantItem: transcript.Item{
			Role:              "assistant",
			Text:              textBuf.String(),
			Thinking:          thoughtBuf.String(),
			ThinkingSignature: encryptedThinking,
			ReasoningItemID:   reasoningID,
			ToolCalls:         toolCalls,
		},
		Usage:      usage,
		StopReason: stopReason,
	}, nil
}

func mapResponsesEffort(e string) string {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "off", "none":
		return ""
	case "minimal", "low":
		return "low"
	case "medium":
		return "medium"
	case "xhigh", "max":
		return "xhigh"
	default:
		return "high"
	}
}

func jsonInt(v interface{}) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}
