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

func streamAnthropic(ctx context.Context, req Request) (Response, error) {
	base := strings.TrimRight(req.Model.BaseURL, "/")
	var endpoint string
	if strings.HasSuffix(base, "/v1/messages") {
		endpoint = base
	} else if strings.HasSuffix(base, "/v1") {
		endpoint = base + "/messages"
	} else {
		endpoint = base + "/v1/messages"
	}

	items := itemsWithDynamicMeter(req.Items, req.DynamicMeter)

	// Anthropic rule (#232/#334 safeguard): if thinking is enabled, every historical assistant turn
	// with tool_use MUST begin with a signed thinking block. If transcript.json was self-edited and
	// historical signatures were invalidated, disable extended thinking on this turn to avoid HTTP 400.
	wantThinking := req.Effort != "off" && req.Effort != "none"
	if wantThinking {
		for _, it := range items {
			if it.Role == "assistant" && (len(it.ToolCalls) > 0 || it.Text != "") && it.ThinkingSignature == "" {
				wantThinking = false
				break
			}
		}
	}

	var messages []map[string]interface{}
	appendMsg := func(role string, blocks []map[string]interface{}) {
		if len(blocks) == 0 {
			return
		}
		// Merge consecutive same-role messages (e.g. multiple tool_results into one user message)
		if n := len(messages); n > 0 && messages[n-1]["role"] == role {
			prevBlocks, _ := messages[n-1]["content"].([]map[string]interface{})
			messages[n-1]["content"] = append(prevBlocks, blocks...)
			return
		}
		messages = append(messages, map[string]interface{}{
			"role":    role,
			"content": blocks,
		})
	}

	for _, it := range items {
		switch it.Role {
		case "user":
			var blocks []map[string]interface{}
			if req.ImageLoader != nil {
				for _, img := range it.Images {
					if mt, b64, err := req.ImageLoader(img); err == nil && b64 != "" {
						blocks = append(blocks, map[string]interface{}{
							"type": "image",
							"source": map[string]interface{}{
								"type":       "base64",
								"media_type": mt,
								"data":       b64,
							},
						})
					}
				}
			}
			txt := it.Text
			if txt == "" && len(blocks) == 0 {
				txt = " "
			}
			if txt != "" {
				blocks = append(blocks, map[string]interface{}{
					"type": "text",
					"text": txt,
				})
			}
			appendMsg("user", blocks)

		case "assistant":
			var blocks []map[string]interface{}
			if wantThinking && it.ThinkingSignature != "" {
				blocks = append(blocks, map[string]interface{}{
					"type":      "thinking",
					"thinking":  it.Thinking,
					"signature": it.ThinkingSignature,
				})
			}
			if it.Text != "" {
				blocks = append(blocks, map[string]interface{}{
					"type": "text",
					"text": it.Text,
				})
			}
			for _, tc := range it.ToolCalls {
				args := tc.Arguments
				if args == nil {
					args = map[string]interface{}{}
				}
				blocks = append(blocks, map[string]interface{}{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": args,
				})
			}
			appendMsg("assistant", blocks)

		case "tool":
			outTxt := it.Text
			if outTxt == "" {
				outTxt = "(no output)"
			}
			appendMsg("user", []map[string]interface{}{
				{
					"type":        "tool_result",
					"tool_use_id": it.ToolCallID,
					"content":     outTxt,
					"is_error":    it.IsError,
				},
			})
		}
	}

	// Add ephemeral cache_control on the last 2 message turns (plus system = max 3 breakpoints, <= 4 Anthropic limit)
	cacheCount := 0
	for i := len(messages) - 1; i >= 0 && cacheCount < 2; i-- {
		blocks, _ := messages[i]["content"].([]map[string]interface{})
		if len(blocks) > 0 {
			lastB := blocks[len(blocks)-1]
			bType, _ := lastB["type"].(string)
			if bType == "text" || bType == "tool_result" {
				lastB["cache_control"] = map[string]interface{}{"type": "ephemeral"}
				cacheCount++
			}
		}
	}

	maxTok := req.Model.MaxTokens
	if maxTok <= 0 || maxTok > 64000 {
		maxTok = 32768
	}

	body := map[string]interface{}{
		"model":      req.Model.ModelID,
		"max_tokens": maxTok,
		"stream":     true,
		"system": []map[string]interface{}{
			{
				"type":          "text",
				"text":          req.SystemPrompt,
				"cache_control": map[string]interface{}{"type": "ephemeral"},
			},
		},
		"messages": messages,
		"tools": []map[string]interface{}{
			{
				"name":         BashToolName,
				"description":  BashToolDescription,
				"input_schema": BashToolParametersSchema(),
			},
		},
	}

	if wantThinking {
		budget := anthropicThinkingBudget(req.Effort, maxTok)
		if budget >= 1024 {
			body["thinking"] = map[string]interface{}{
				"type":          "enabled",
				"budget_tokens": budget,
			}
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
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	tok := req.Credential.Token
	if req.Model.Provider == "opencode-go" {
		if tok != "" {
			httpReq.Header.Set("Authorization", "Bearer "+tok)
			httpReq.Header.Set("x-api-key", tok)
		}
		if req.SessionID != "" {
			httpReq.Header.Set("x-opencode-session", req.SessionID)
		}
	} else if strings.HasPrefix(tok, "sk-ant-oat") {
		httpReq.Header.Set("Authorization", "Bearer "+tok)
		httpReq.Header.Set("anthropic-beta", "oauth-2025-04-20,interleaved-thinking-2025-05-14")
	} else if tok != "" {
		httpReq.Header.Set("x-api-key", tok)
		httpReq.Header.Set("anthropic-beta", "interleaved-thinking-2025-05-14")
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
		sigBuf     strings.Builder
		textBuf    strings.Builder
		uncachedIn int
		cachedIn   int
		cacheWrite int
		outTok     int
		stopReason = "end_turn"
	)

	type blockAcc struct {
		bType   string
		id      string
		name    string
		jsonBuf strings.Builder
	}
	blocksByIdx := map[int]*blockAcc{}

	err = readSSEStream(resp.Body, func(eventType, data string) error {
		var ev map[string]interface{}
		if json.Unmarshal([]byte(data), &ev) != nil {
			return nil
		}
		typ, _ := ev["type"].(string)
		if typ == "" {
			typ = eventType
		}

		switch typ {
		case "message_start":
			if mObj, ok := ev["message"].(map[string]interface{}); ok {
				if uObj, ok := mObj["usage"].(map[string]interface{}); ok {
					uncachedIn = jsonInt(uObj["input_tokens"])
					cachedIn = jsonInt(uObj["cache_read_input_tokens"])
					cacheWrite = jsonInt(uObj["cache_creation_input_tokens"])
					outTok = jsonInt(uObj["output_tokens"])
				}
			}

		case "content_block_start":
			idx := jsonInt(ev["index"])
			if cb, ok := ev["content_block"].(map[string]interface{}); ok {
				bt, _ := cb["type"].(string)
				id, _ := cb["id"].(string)
				nm, _ := cb["name"].(string)
				blocksByIdx[idx] = &blockAcc{bType: bt, id: id, name: nm}
			}

		case "content_block_delta":
			idx := jsonInt(ev["index"])
			delta, _ := ev["delta"].(map[string]interface{})
			if delta == nil {
				return nil
			}
			dt, _ := delta["type"].(string)
			switch dt {
			case "thinking_delta":
				if t, _ := delta["thinking"].(string); t != "" {
					thoughtBuf.WriteString(t)
					if req.OnThoughtDelta != nil {
						req.OnThoughtDelta(t)
					}
				}
			case "signature_delta":
				if s, _ := delta["signature"].(string); s != "" {
					sigBuf.WriteString(s)
				}
			case "text_delta":
				if t, _ := delta["text"].(string); t != "" {
					textBuf.WriteString(t)
					if req.OnTextDelta != nil {
						req.OnTextDelta(t)
					}
				}
			case "input_json_delta":
				if pj, _ := delta["partial_json"].(string); pj != "" {
					if b, ok := blocksByIdx[idx]; ok {
						b.jsonBuf.WriteString(pj)
					}
				}
			}

		case "message_delta":
			if dObj, ok := ev["delta"].(map[string]interface{}); ok {
				if sr, _ := dObj["stop_reason"].(string); sr == "max_tokens" {
					stopReason = "max_tokens"
				}
			}
			if uObj, ok := ev["usage"].(map[string]interface{}); ok {
				if o := jsonInt(uObj["output_tokens"]); o > outTok {
					outTok = o
				}
			}

		case "error":
			msg := data
			if eObj, ok := ev["error"].(map[string]interface{}); ok {
				if m, _ := eObj["message"].(string); m != "" {
					msg = m
				}
			}
			return fmt.Errorf("anthropic stream error: %s", msg)
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}

	var idxs []int
	for idx := range blocksByIdx {
		idxs = append(idxs, idx)
	}
	sort.Ints(idxs)

	var toolCalls []transcript.ToolCall
	for _, idx := range idxs {
		b := blocksByIdx[idx]
		if b.bType == "tool_use" {
			id := b.id
			if id == "" {
				id = fmt.Sprintf("toolu_%d", idx+1)
			}
			nm := b.name
			if nm == "" {
				nm = BashToolName
			}
			toolCalls = append(toolCalls, transcript.ToolCall{
				ID:        id,
				Name:      nm,
				Arguments: parseJSONArgs(b.jsonBuf.String()),
			})
		}
	}
	if len(toolCalls) > 0 {
		stopReason = "tool_use"
	}

	totalIn := uncachedIn + cacheWrite + cachedIn
	return Response{
		AssistantItem: transcript.Item{
			Role:              "assistant",
			Text:              textBuf.String(),
			Thinking:          thoughtBuf.String(),
			ThinkingSignature: sigBuf.String(),
			ToolCalls:         toolCalls,
		},
		Usage: Usage{
			InputTokens:         totalIn,
			UncachedInputTokens: uncachedIn + cacheWrite,
			CachedInputTokens:   cachedIn,
			OutputTokens:        outTok,
			TotalTokens:         totalIn + outTok,
		},
		StopReason: stopReason,
	}, nil
}

func anthropicThinkingBudget(effort string, maxTok int) int {
	var b int
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "low", "minimal":
		b = 4096
	case "medium":
		b = 12288
	default:
		b = 24576
	}
	if b >= maxTok-2048 {
		b = maxTok / 2
	}
	return b
}
