package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/Parumezatizu/t3code-unbound/internal/transcript"
)

func streamOpenAIChat(ctx context.Context, req Request) (Response, error) {
	base := strings.TrimRight(req.Model.BaseURL, "/")
	endpoint := base + "/chat/completions"
	if strings.HasSuffix(base, "/chat/completions") {
		endpoint = base
	}

	items := itemsWithDynamicMeter(req.Items, req.DynamicMeter)
	messages := []map[string]interface{}{
		{
			"role":    "system",
			"content": req.SystemPrompt,
		},
	}

	for _, it := range items {
		switch it.Role {
		case "user":
			if len(it.Images) > 0 && req.ImageLoader != nil && req.Model.SupportsImages {
				var parts []map[string]interface{}
				if it.Text != "" {
					parts = append(parts, map[string]interface{}{"type": "text", "text": it.Text})
				}
				for _, img := range it.Images {
					if mt, b64, err := req.ImageLoader(img); err == nil && b64 != "" {
						parts = append(parts, map[string]interface{}{
							"type": "image_url",
							"image_url": map[string]interface{}{
								"url": fmt.Sprintf("data:%s;base64,%s", mt, b64),
							},
						})
					}
				}
				messages = append(messages, map[string]interface{}{"role": "user", "content": parts})
			} else {
				txt := it.Text
				if txt == "" {
					txt = " "
				}
				messages = append(messages, map[string]interface{}{"role": "user", "content": txt})
			}

		case "assistant":
			msg := map[string]interface{}{
				"role": "assistant",
			}
			if it.Text != "" || len(it.ToolCalls) == 0 {
				msg["content"] = it.Text
			} else {
				msg["content"] = nil
			}
			if it.Thinking != "" {
				// DeepSeek V4 / Kimi K3 / GLM-5 / Qwen reasoning multi-turn field
				msg["reasoning_content"] = it.Thinking
			}
			if len(it.ToolCalls) > 0 {
				var tcs []map[string]interface{}
				for _, tc := range it.ToolCalls {
					argBytes, _ := json.Marshal(tc.Arguments)
					tcs = append(tcs, map[string]interface{}{
						"id":   tc.ID,
						"type": "function",
						"function": map[string]interface{}{
							"name":      tc.Name,
							"arguments": string(argBytes),
						},
					})
				}
				msg["tool_calls"] = tcs
			}
			messages = append(messages, msg)

		case "tool":
			outTxt := it.Text
			if outTxt == "" {
				outTxt = "(no output)"
			}
			messages = append(messages, map[string]interface{}{
				"role":         "tool",
				"tool_call_id": it.ToolCallID,
				"content":      outTxt,
			})
		}
	}

	body := map[string]interface{}{
		"model":          req.Model.ModelID,
		"messages":       messages,
		"stream":         true,
		"stream_options": map[string]interface{}{"include_usage": true},
		"tools": []map[string]interface{}{
			{
				"type": "function",
				"function": map[string]interface{}{
					"name":        BashToolName,
					"description": BashToolDescription,
					"parameters":  BashToolParametersSchema(),
				},
			},
		},
	}

	eff := strings.ToLower(strings.TrimSpace(req.Effort))
	if strings.Contains(strings.ToLower(req.Model.ModelID), "qwen4") {
		if eff == "off" || eff == "none" {
			body["chat_template_kwargs"] = map[string]interface{}{"enable_thinking": false}
		}
	} else if eff == "low" || eff == "medium" || eff == "high" {
		body["reasoning_effort"] = eff
	} else if eff == "xhigh" || eff == "max" {
		body["reasoning_effort"] = "high"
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
		textBuf    strings.Builder
		usage      Usage
		stopReason = "end_turn"
	)

	type tcAcc struct {
		idx     int
		id      string
		name    string
		argsBuf strings.Builder
	}
	tcMap := map[int]*tcAcc{}

	err = readSSEStream(resp.Body, func(_, data string) error {
		if data == "[DONE]" {
			return nil
		}
		var chunk map[string]interface{}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			return nil
		}

		if errObj, ok := chunk["error"].(map[string]interface{}); ok {
			msg, _ := errObj["message"].(string)
			return fmt.Errorf("%s error: %s", req.Model.Provider, msg)
		}

		if uObj, ok := chunk["usage"].(map[string]interface{}); ok && len(uObj) > 0 {
			inTok := jsonInt(uObj["prompt_tokens"])
			outTok := jsonInt(uObj["completion_tokens"])
			totTok := jsonInt(uObj["total_tokens"])
			cached := jsonInt(uObj["prompt_cache_hit_tokens"])
			if det, ok := uObj["prompt_tokens_details"].(map[string]interface{}); ok {
				if c := jsonInt(det["cached_tokens"]); c > cached {
					cached = c
				}
			}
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

		choices, _ := chunk["choices"].([]interface{})
		if len(choices) == 0 {
			return nil
		}
		c0, _ := choices[0].(map[string]interface{})
		if fr, _ := c0["finish_reason"].(string); fr == "length" {
			stopReason = "max_tokens"
		}
		delta, _ := c0["delta"].(map[string]interface{})
		if delta == nil {
			return nil
		}

		for _, rk := range []string{"reasoning_content", "reasoning"} {
			if rTxt, _ := delta[rk].(string); rTxt != "" {
				thoughtBuf.WriteString(rTxt)
				if req.OnThoughtDelta != nil {
					req.OnThoughtDelta(rTxt)
				}
				break
			}
		}

		if cTxt, _ := delta["content"].(string); cTxt != "" {
			textBuf.WriteString(cTxt)
			if req.OnTextDelta != nil {
				req.OnTextDelta(cTxt)
			}
		}

		if tcs, ok := delta["tool_calls"].([]interface{}); ok {
			for _, rawTC := range tcs {
				tm, ok := rawTC.(map[string]interface{})
				if !ok {
					continue
				}
				idx := jsonInt(tm["index"])
				acc, exists := tcMap[idx]
				if !exists {
					acc = &tcAcc{idx: idx}
					tcMap[idx] = acc
				}
				if id, _ := tm["id"].(string); id != "" {
					acc.id = id
				}
				if fn, ok := tm["function"].(map[string]interface{}); ok {
					if nm, _ := fn["name"].(string); nm != "" {
						acc.name = nm
					}
					if a, _ := fn["arguments"].(string); a != "" {
						acc.argsBuf.WriteString(a)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}

	var indices []int
	for idx := range tcMap {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	var toolCalls []transcript.ToolCall
	for _, idx := range indices {
		acc := tcMap[idx]
		id := acc.id
		if id == "" {
			id = fmt.Sprintf("call_%d", idx+1)
		}
		nm := acc.name
		if nm == "" {
			nm = BashToolName
		}
		toolCalls = append(toolCalls, transcript.ToolCall{
			ID:        id,
			Name:      nm,
			Arguments: parseJSONArgs(acc.argsBuf.String()),
		})
	}
	if len(toolCalls) > 0 {
		stopReason = "tool_use"
	}

	return Response{
		AssistantItem: transcript.Item{
			Role:      "assistant",
			Text:      textBuf.String(),
			Thinking:  thoughtBuf.String(),
			ToolCalls: toolCalls,
		},
		Usage:      usage,
		StopReason: stopReason,
	}, nil
}
