package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/transcript"
)

func TestAllFourWireProtocolsStreamAndPreserveCachePrefix(t *testing.T) {
	// 1. Codex Responses API (must omit max_output_tokens and send chatgpt-account-id)
	codexSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/codex/responses" {
			t.Errorf("unexpected codex path: %s", r.URL.Path)
		}
		if r.Header.Get("chatgpt-account-id") != "acc_test_123" {
			t.Errorf("missing chatgpt-account-id header")
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		_ = json.Unmarshal(raw, &body)
		if _, hasMax := body["max_output_tokens"]; hasMax {
			t.Errorf("Codex subscription endpoint MUST NOT send max_output_tokens")
		}
		if strings.Contains(body["instructions"].(string), "[meter |") {
			t.Errorf("dynamic meter leaked into static system instructions!")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"type":"response.reasoning_summary_text.delta","delta":"Thinking..."}`+"\n\n")
		_, _ = fmt.Fprint(w, `data: {"type":"response.output_text.delta","delta":"Hello from Astra"}`+"\n\n")
		_, _ = fmt.Fprint(w, `data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":500,"output_tokens":40,"total_tokens":540,"input_tokens_details":{"cached_tokens":400}}}}`+"\n\n")
	}))
	defer codexSrv.Close()

	res1, err := Stream(context.Background(), Request{
		SessionID:    "ub_1",
		Model:        auth.ModelEntry{Provider: "openai-codex", ModelID: "gpt-6.3-astra", Protocol: auth.ProtoCodexResponses, BaseURL: codexSrv.URL, MaxTokens: 128000},
		Credential:   auth.ResolvedCredential{Provider: "openai-codex", Token: "tok_test", AccountID: "acc_test_123"},
		SystemPrompt: "Static prompt",
		Items:        []transcript.Item{{Role: "user", Text: "hi"}},
		DynamicMeter: "[meter | ctx 1k/272k (0%)]",
		Effort:       "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res1.AssistantItem.Text != "Hello from Astra" || res1.Usage.CachedInputTokens != 400 {
		t.Fatalf("unexpected codex response: %+v", res1)
	}

	// 2. Anthropic Messages API (including unsigned history self-edit safeguard)
	anthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		_ = json.Unmarshal(raw, &body)
		// Because historical assistant item has empty ThinkingSignature, thinking MUST be auto-disabled to avoid Anthropic HTTP 400!
		if _, hasThinking := body["thinking"]; hasThinking {
			t.Errorf("expected thinking disabled when historical assistant turn lacks signature after self-edit")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":100,"cache_read_input_tokens":900,"output_tokens":1}}}`+"\n\n")
		_, _ = fmt.Fprint(w, `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`+"\n\n")
		_, _ = fmt.Fprint(w, `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Opus 5.5 ready"}}`+"\n\n")
		_, _ = fmt.Fprint(w, `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":22}}`+"\n\n")
	}))
	defer anthSrv.Close()

	res2, err := Stream(context.Background(), Request{
		SessionID:    "ub_2",
		Model:        auth.ModelEntry{Provider: "anthropic", ModelID: "claude-opus-5-5", Protocol: auth.ProtoAnthropicMessages, BaseURL: anthSrv.URL, MaxTokens: 32768},
		Credential:   auth.ResolvedCredential{Provider: "anthropic", Token: "sk-ant-api03-test"},
		SystemPrompt: "Static prompt",
		Items: []transcript.Item{
			{Role: "user", Text: "step 1"},
			{Role: "assistant", Text: "compacted turn without signature"},
			{Role: "user", Text: "step 2"},
		},
		DynamicMeter: "[meter | ctx 2k/1M (0%)]",
		Effort:       "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.AssistantItem.Text != "Opus 5.5 ready" || res2.Usage.CachedInputTokens != 900 {
		t.Fatalf("unexpected anthropic response: %+v", res2)
	}

	// 3. Google Gemini streamGenerateContent SSE
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"candidates":[{"content":{"parts":[{"text":"Carbon reasoning","thought":true,"thoughtSignature":"gsig_1"},{"functionCall":{"name":"bash","args":{"command":"ls"}},"thoughtSignature":"gsig_fc"}]}}],"usageMetadata":{"promptTokenCount":300,"cachedContentTokenCount":200,"candidatesTokenCount":20,"thoughtsTokenCount":15,"totalTokenCount":335}}`+"\n\n")
	}))
	defer gemSrv.Close()

	res3, err := Stream(context.Background(), Request{
		SessionID:    "ub_3",
		Model:        auth.ModelEntry{Provider: "google", ModelID: "gemini-4-carbon", Protocol: auth.ProtoGoogleGemini, BaseURL: gemSrv.URL, MaxTokens: 65536},
		Credential:   auth.ResolvedCredential{Provider: "google", Token: "AIza_test"},
		SystemPrompt: "Static prompt",
		Items:        []transcript.Item{{Role: "user", Text: "list files"}},
		Effort:       "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res3.StopReason != "tool_use" || len(res3.AssistantItem.ToolCalls) != 1 || res3.AssistantItem.ToolCalls[0].ThoughtSignature != "gsig_fc" {
		t.Fatalf("unexpected gemini response: %+v", res3)
	}
}
