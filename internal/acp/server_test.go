package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/harness"
	"github.com/Parumezatizu/t3code-unbound/internal/quota"
)

func TestACPEndToEndHandshakePromptPermissionAndCancel(t *testing.T) {
	var llmStep int32
	outsideFile := filepath.Join(t.TempDir(), "approved_outside.txt")

	// Mock OpenAI Chat Completions SSE upstream
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step := atomic.AddInt32(&llmStep, 1)
		w.Header().Set("Content-Type", "text/event-stream")

		switch step {
		case 1:
			// Step 1: In-boundary bash command
			writeSSEChunk(w, `{"choices":[{"delta":{"reasoning_content":"Checking workspace..."}}]}`)
			writeSSEChunk(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_in","type":"function","function":{"name":"bash","arguments":"{\"command\":\"echo hello_unbound > local.txt && cat local.txt\"}"}}]}}]}`)
			writeSSEChunk(w, `{"usage":{"prompt_tokens":200,"completion_tokens":30,"total_tokens":230,"prompt_tokens_details":{"cached_tokens":150}}}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")

		case 2:
			// Step 2: Outside-boundary write triggering ACP session/request_permission
			cmdJSON, _ := json.Marshal(map[string]interface{}{
				"command": fmt.Sprintf("echo approved_ok > %s", outsideFile),
			})
			argEsc, _ := json.Marshal(string(cmdJSON))
			writeSSEChunk(w, fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_ask","type":"function","function":{"name":"bash","arguments":%s}}]}}]}`, string(argEsc)))
			writeSSEChunk(w, `{"usage":{"prompt_tokens":260,"completion_tokens":25,"total_tokens":285}}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")

		case 3:
			// Step 3: Final message
			writeSSEChunk(w, `{"choices":[{"delta":{"content":"All tasks completed cleanly."}}]}`)
			writeSSEChunk(w, `{"usage":{"prompt_tokens":300,"completion_tokens":12,"total_tokens":312}}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")

		default:
			// Step 4: Long-running sleep command to test concurrent session/cancel!
			writeSSEChunk(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_sleep","type":"function","function":{"name":"bash","arguments":"{\"command\":\"sleep 30\"}"}}]}}]}`)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	defer mockLLM.Close()

	ubHome := t.TempDir()
	worktree := t.TempDir()
	_ = os.WriteFile(filepath.Join(worktree, "AGENTS.md"), []byte("# AGENTS.md\n- Build with `go test ./...`.\n"), 0o644)

	cfgMgr, err := config.NewManager(ubHome)
	if err != nil {
		t.Fatal(err)
	}
	cfg := cfgMgr.Get()
	cfg.UseBwrapSandbox = false // keep unit test portable across container userns policies
	cfg.CustomGateways = []config.CustomGateway{
		{
			ID:          "mock-gw",
			DisplayName: "Mock Frontier",
			Protocol:    string(auth.ProtoOpenAICompletions),
			BaseURL:     mockLLM.URL,
			Models: []config.GatewayModel{
				{ID: "gpt-6.3-astra", Name: "GPT-6.3-Astra", ContextWindow: 272000, MaxTokens: 32768},
			},
		},
	}
	cfg.DefaultModel = "mock-gw/gpt-6.3-astra"
	if err := cfgMgr.Save(cfg); err != nil {
		t.Fatal(err)
	}

	authRes := auth.NewResolver(ubHome, cfgMgr)
	quotaRdr := quota.NewReader(false, "", "")
	eng := harness.NewEngine(cfgMgr, authRes, quotaRdr)

	clientToAgentR, clientToAgentW := io.Pipe()
	agentToClientR, agentToClientW := io.Pipe()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := NewServer(eng, clientToAgentR, agentToClientW, io.Discard)
	go func() {
		_ = srv.Serve(ctx)
	}()

	var writeMu sync.Mutex
	sendFrame := func(obj interface{}) {
		raw, _ := json.Marshal(obj)
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = clientToAgentW.Write(append(raw, '\n'))
	}

	responses := make(chan map[string]interface{}, 32)
	var sawPermissionReq int32
	var sawMessageChunk int32
	var sawSleepToolStart = make(chan struct{}, 1)

	go func() {
		sc := bufio.NewScanner(agentToClientR)
		buf := make([]byte, 1024*1024)
		sc.Buffer(buf, 8*1024*1024)
		for sc.Scan() {
			var msg map[string]interface{}
			if json.Unmarshal(sc.Bytes(), &msg) != nil {
				continue
			}
			method, _ := msg["method"].(string)
			if method == "session/request_permission" {
				atomic.AddInt32(&sawPermissionReq, 1)
				// Automatically approve with allow-once!
				sendFrame(map[string]interface{}{
					"jsonrpc": "2.0",
					"id":      msg["id"],
					"result": map[string]interface{}{
						"outcome": map[string]interface{}{
							"outcome":  "selected",
							"optionId": "allow-once",
						},
					},
				})
				continue
			}
			if method == "session/update" {
				params, _ := msg["params"].(map[string]interface{})
				upd, _ := params["update"].(map[string]interface{})
				su, _ := upd["sessionUpdate"].(string)
				if su == "agent_message_chunk" {
					atomic.AddInt32(&sawMessageChunk, 1)
				}
				if su == "tool_call" && upd["toolCallId"] == "call_sleep" {
					select {
					case sawSleepToolStart <- struct{}{}:
					default:
					}
				}
				continue
			}
			if _, hasID := msg["id"]; hasID {
				responses <- msg
			}
		}
	}()

	// 1. Initialize (hybrid protocolVersion: 2 -> expect ACP v1 protocolVersion: 1 without top-level "info")
	sendFrame(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1073741824,
		"method":  "initialize",
		"params":  map[string]interface{}{"protocolVersion": 2},
	})
	initResp := <-responses
	resMap, _ := initResp["result"].(map[string]interface{})
	if int(resMap["protocolVersion"].(float64)) != 1 {
		t.Fatalf("expected protocolVersion 1, got %+v", resMap)
	}
	if _, hasInfo := resMap["info"]; hasInfo {
		t.Fatalf("must NOT include top-level v2 'info' field in ACP v1 negotiation")
	}

	// 2. session/new
	sendFrame(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1073741825,
		"method":  "session/new",
		"params":  map[string]interface{}{"cwd": worktree},
	})
	newResp := <-responses
	newRes, _ := newResp["result"].(map[string]interface{})
	sessionID, _ := newRes["sessionId"].(string)
	if sessionID == "" {
		t.Fatalf("missing sessionId in session/new: %+v", newResp)
	}
	cfgOpts, _ := newRes["configOptions"].([]interface{})
	if len(cfgOpts) != 3 {
		t.Fatalf("expected 3 configOptions (model, reasoning_effort, mode), got %d", len(cfgOpts))
	}

	// 3. session/prompt (in-boundary allow + outside-boundary permission approval + completion)
	sendFrame(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1073741826,
		"method":  "session/prompt",
		"params": map[string]interface{}{
			"sessionId": sessionID,
			"prompt": []map[string]interface{}{
				{"type": "text", "text": "create local and approved outside file"},
			},
		},
	})
	promptResp := <-responses
	pRes, _ := promptResp["result"].(map[string]interface{})
	if pRes["stopReason"] != "end_turn" {
		t.Fatalf("expected stopReason=end_turn, got %+v", promptResp)
	}
	if atomic.LoadInt32(&sawPermissionReq) != 1 {
		t.Fatalf("expected exactly 1 session/request_permission call, got %d", sawPermissionReq)
	}
	if atomic.LoadInt32(&sawMessageChunk) == 0 {
		t.Fatalf("expected agent_message_chunk updates")
	}
	if rawOut, err := os.ReadFile(outsideFile); err != nil || !strings.Contains(string(rawOut), "approved_ok") {
		t.Fatalf("expected outsideFile written after permission approval, err=%v", err)
	}

	// 4. Concurrent session/cancel during active sleep 30 bash command
	cancelStart := time.Now()
	sendFrame(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1073741827,
		"method":  "session/prompt",
		"params": map[string]interface{}{
			"sessionId": sessionID,
			"prompt":    []map[string]interface{}{{"type": "text", "text": "run long job"}},
		},
	})
	<-sawSleepToolStart
	// Send session/cancel notification (no id!)
	sendFrame(map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "session/cancel",
		"params":  map[string]interface{}{"sessionId": sessionID},
	})
	cancelResp := <-responses
	cRes, _ := cancelResp["result"].(map[string]interface{})
	if cRes["stopReason"] != "cancelled" {
		t.Fatalf("expected stopReason=cancelled, got %+v", cancelResp)
	}
	if time.Since(cancelStart) > 3*time.Second {
		t.Fatalf("session/cancel took too long (%v); process group kill failed", time.Since(cancelStart))
	}

	_ = clientToAgentW.Close()
}

func writeSSEChunk(w http.ResponseWriter, jsonLine string) {
	_, _ = fmt.Fprintf(w, "data: %s\n\n", jsonLine)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}
