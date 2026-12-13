package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/harness"
	"github.com/Parumezatizu/t3code-unbound/internal/policy"
	"github.com/Parumezatizu/t3code-unbound/internal/tier"
)

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

type activeTurn struct {
	reqIDKey string
	ctx      context.Context
	cancel   context.CancelFunc
}

type Server struct {
	engine *harness.Engine
	in     io.Reader
	out    io.Writer
	errOut io.Writer

	writeMu sync.Mutex

	sessMu   sync.Mutex
	sessions map[string]*harness.Session
	turns    map[string]*activeTurn

	reqSeq    int64
	pendingMu sync.Mutex
	pending   map[string]chan rpcEnvelope
}

func NewServer(engine *harness.Engine, in io.Reader, out, errOut io.Writer) *Server {
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	return &Server{
		engine:   engine,
		in:       in,
		out:      out,
		errOut:   errOut,
		sessions: map[string]*harness.Session{},
		turns:    map[string]*activeTurn{},
		pending:  map[string]chan rpcEnvelope{},
	}
}

// Serve runs the concurrent NDJSON-RPC 2.0 ACP v1 stdio loop until stdin reaches EOF.
func (s *Server) Serve(ctx context.Context) error {
	sc := bufio.NewScanner(s.in)
	buf := make([]byte, 64*1024)
	sc.Buffer(buf, 32*1024*1024)

	var wg sync.WaitGroup
	defer func() {
		s.cancelAllTurns()
		wg.Wait()
	}()

	for sc.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var env rpcEnvelope
		if err := json.Unmarshal([]byte(line), &env); err != nil {
			s.logf("ignoring malformed JSON-RPC frame: %v", err)
			continue
		}

		// 1. Response to an Agent -> Client request (e.g. session/request_permission)
		if env.Method == "" && len(env.ID) > 0 {
			key := normalizeIDKey(env.ID)
			s.pendingMu.Lock()
			ch, ok := s.pending[key]
			if ok {
				delete(s.pending, key)
			}
			s.pendingMu.Unlock()
			if ok {
				ch <- env
			}
			continue
		}

		// 2. Notification (no ID, e.g. session/cancel)
		if isNullOrEmptyID(env.ID) {
			s.handleNotification(env.Method, env.Params)
			continue
		}

		// 3. Request from Client -> Agent
		// Pre-register session/prompt turn synchronously BEFORE spawning goroutine so rapid session/cancel never races!
		if env.Method == "session/prompt" {
			var p struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(env.Params, &p)
			turnCtx, cancel := context.WithCancel(ctx)
			turn := &activeTurn{
				reqIDKey: normalizeIDKey(env.ID),
				ctx:      turnCtx,
				cancel:   cancel,
			}
			if p.SessionID != "" {
				s.sessMu.Lock()
				if prev, ok := s.turns[p.SessionID]; ok && prev.cancel != nil {
					prev.cancel()
				}
				s.turns[p.SessionID] = turn
				s.sessMu.Unlock()
			}
			wg.Add(1)
			go func(req rpcEnvelope, sid string, t *activeTurn) {
				defer wg.Done()
				defer func() {
					t.cancel()
					if sid != "" {
						s.sessMu.Lock()
						if s.turns[sid] == t {
							delete(s.turns, sid)
						}
						s.sessMu.Unlock()
					}
				}()
				s.handleSessionPrompt(t.ctx, req)
			}(env, p.SessionID, turn)
		} else {
			s.handleRequest(ctx, env)
		}
	}
	return sc.Err()
}

func (s *Server) handleNotification(method string, rawParams json.RawMessage) {
	switch method {
	case "session/cancel":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(rawParams, &p)
		if p.SessionID != "" {
			s.sessMu.Lock()
			if t, ok := s.turns[p.SessionID]; ok && t.cancel != nil {
				t.cancel()
			}
			s.sessMu.Unlock()
		}
	case "$/cancelRequest":
		var p struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(rawParams, &p)
		targetKey := normalizeIDKey(p.ID)
		if targetKey != "" {
			s.sessMu.Lock()
			for _, t := range s.turns {
				if t.reqIDKey == targetKey && t.cancel != nil {
					t.cancel()
				}
			}
			s.sessMu.Unlock()
		}
	}
}

func (s *Server) handleRequest(ctx context.Context, req rpcEnvelope) {
	// Reload config from disk on control calls so UI model/policy edits in Workbench or T3 Settings take effect immediately!
	_ = s.engine.ConfigManager().Reload()

	switch req.Method {
	case "initialize":
		authMethods := []map[string]interface{}{}
		if models, _ := s.engine.AuthResolver().DiscoverCatalog(false); len(models) == 0 {
			authMethods = append(authMethods, map[string]interface{}{
				"id":          "host-byos",
				"name":        "Host Credentials & Workbench",
				"description": "Automatically reuses Codex, OpenCode Go, and API credentials on this host (manage at http://127.0.0.1:18795).",
			})
		}
		res := map[string]interface{}{
			"protocolVersion": 1,
			"agentInfo": map[string]interface{}{
				"name":    "unbound",
				"title":   "Unbound",
				"version": config.Version,
			},
			"agentCapabilities": map[string]interface{}{
				"loadSession": true,
				"promptCapabilities": map[string]interface{}{
					"image":           true,
					"embeddedContext": true,
				},
				"mcpCapabilities": map[string]interface{}{
					"http": false,
					"sse":  false,
				},
				"sessionCapabilities": map[string]interface{}{
					"list":   map[string]interface{}{},
					"resume": map[string]interface{}{},
					"close":  map[string]interface{}{},
					"delete": map[string]interface{}{},
				},
			},
			"authMethods": authMethods,
		}
		s.replyResult(req.ID, res)

	case "authenticate":
		s.replyResult(req.ID, map[string]interface{}{})

	case "session/new":
		var p struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(req.Params, &p)
		sess, err := s.engine.CreateSession(p.Cwd, true)
		if err != nil {
			s.replyError(req.ID, -32603, err.Error())
			return
		}
		meta := sess.Meta()
		s.sessMu.Lock()
		s.sessions[meta.ID] = sess
		s.sessMu.Unlock()

		s.replyResult(req.ID, map[string]interface{}{
			"sessionId":     meta.ID,
			"configOptions": s.buildConfigOptions(sess),
		})
		s.emitAvailableCommands(meta.ID)

	case "session/load", "session/resume":
		var p struct {
			SessionID string `json:"sessionId"`
			Cwd       string `json:"cwd"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" {
			s.replyError(req.ID, -32602, "missing sessionId")
			return
		}
		sess, err := s.getOrLoadSession(p.SessionID, p.Cwd)
		if err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		if req.Method == "session/load" {
			s.replayTranscript(p.SessionID, sess)
		}
		s.replyResult(req.ID, map[string]interface{}{
			"sessionId":     p.SessionID,
			"configOptions": s.buildConfigOptions(sess),
		})
		s.emitAvailableCommands(p.SessionID)

	case "session/list":
		var p struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(req.Params, &p)
		list, err := s.engine.ListSessions(p.Cwd)
		if err != nil {
			s.replyError(req.ID, -32603, err.Error())
			return
		}
		sessionsPayload := make([]map[string]interface{}, 0, len(list))
		for _, m := range list {
			sessionsPayload = append(sessionsPayload, map[string]interface{}{
				"sessionId": m.ID,
				"cwd":       m.WorktreeRoot,
				"title":     m.Title,
				"updatedAt": m.UpdatedAt,
			})
		}
		s.replyResult(req.ID, map[string]interface{}{
			"sessions": sessionsPayload,
		})

	case "session/close":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.SessionID != "" {
			s.sessMu.Lock()
			if t, ok := s.turns[p.SessionID]; ok && t.cancel != nil {
				t.cancel()
			}
			delete(s.sessions, p.SessionID)
			s.sessMu.Unlock()
		}
		s.replyResult(req.ID, map[string]interface{}{})

	case "session/delete":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" {
			s.replyError(req.ID, -32602, "missing sessionId")
			return
		}
		s.sessMu.Lock()
		if t, ok := s.turns[p.SessionID]; ok && t.cancel != nil {
			t.cancel()
		}
		delete(s.sessions, p.SessionID)
		s.sessMu.Unlock()
		if err := s.engine.DeleteSession(p.SessionID); err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		s.replyResult(req.ID, map[string]interface{}{})

	case "session/set_config_option":
		var p struct {
			SessionID string      `json:"sessionId"`
			ConfigID  string      `json:"configId"`
			Value     interface{} `json:"value"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" || p.ConfigID == "" {
			s.replyError(req.ID, -32602, "invalid set_config_option params")
			return
		}
		sess, err := s.getOrLoadSession(p.SessionID, "")
		if err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		strVal := fmt.Sprintf("%v", p.Value)
		var setErr error
		switch p.ConfigID {
		case "model":
			setErr = sess.SetModel(strVal)
		case "reasoning_effort", "effort", "thought_level":
			setErr = sess.SetEffort(strVal)
		case "mode":
			setErr = sess.SetMode(strVal)
		default:
			setErr = fmt.Errorf("unknown configId %q", p.ConfigID)
		}
		if setErr != nil {
			s.replyError(req.ID, -32602, setErr.Error())
			return
		}
		opts := s.buildConfigOptions(sess)
		s.replyResult(req.ID, map[string]interface{}{
			"configOptions": opts,
		})

	case "session/set_model":
		var p struct {
			SessionID string `json:"sessionId"`
			ModelID   string `json:"modelId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" || p.ModelID == "" {
			s.replyError(req.ID, -32602, "invalid set_model params")
			return
		}
		sess, err := s.getOrLoadSession(p.SessionID, "")
		if err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		if err := sess.SetModel(p.ModelID); err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		opts := s.buildConfigOptions(sess)
		s.replyResult(req.ID, map[string]interface{}{
			"configOptions": opts,
		})
		s.sendSessionUpdate(p.SessionID, map[string]interface{}{
			"sessionUpdate": "config_option_update",
			"configOptions": opts,
		})

	case "session/set_mode":
		var p struct {
			SessionID string `json:"sessionId"`
			ModeID    string `json:"modeId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" || p.ModeID == "" {
			s.replyError(req.ID, -32602, "invalid set_mode params")
			return
		}
		sess, err := s.getOrLoadSession(p.SessionID, "")
		if err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		if err := sess.SetMode(p.ModeID); err != nil {
			s.replyError(req.ID, -32602, err.Error())
			return
		}
		s.replyResult(req.ID, map[string]interface{}{})
		s.sendSessionUpdate(p.SessionID, map[string]interface{}{
			"sessionUpdate": "config_option_update",
			"configOptions": s.buildConfigOptions(sess),
		})

	case "session/prompt":
		s.handleSessionPrompt(ctx, req)

	default:
		s.replyError(req.ID, -32601, fmt.Sprintf("method not found: %s", req.Method))
	}
}

func (s *Server) handleSessionPrompt(turnCtx context.Context, req rpcEnvelope) {
	_ = s.engine.ConfigManager().Reload()

	var p struct {
		SessionID string                   `json:"sessionId"`
		Prompt    []map[string]interface{} `json:"prompt"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil || p.SessionID == "" {
		s.replyError(req.ID, -32602, "invalid session/prompt params")
		return
	}
	sess, err := s.getOrLoadSession(p.SessionID, "")
	if err != nil {
		s.replyError(req.ID, -32602, err.Error())
		return
	}

	userIn := extractPromptInput(p.Prompt)

	cb := harness.TurnCallbacks{
		OnThoughtChunk: func(text string) {
			s.sendSessionUpdate(p.SessionID, map[string]interface{}{
				"sessionUpdate": "agent_thought_chunk",
				"content": map[string]interface{}{
					"type": "text",
					"text": text,
				},
			})
		},
		OnMessageChunk: func(text string) {
			s.sendSessionUpdate(p.SessionID, map[string]interface{}{
				"sessionUpdate": "agent_message_chunk",
				"content": map[string]interface{}{
					"type": "text",
					"text": text,
				},
			})
		},
		OnNotice: func(level, message string) {
			s.sendSessionUpdate(p.SessionID, map[string]interface{}{
				"sessionUpdate": "agent_thought_chunk",
				"content": map[string]interface{}{
					"type": "text",
					"text": "[Unbound] " + message + "\n\n",
				},
			})
		},
		OnToolCallStart: func(callID, title, command, cwd string, pendingApproval bool) {
			status := "in_progress"
			if pendingApproval {
				status = "pending"
			}
			s.sendSessionUpdate(p.SessionID, map[string]interface{}{
				"sessionUpdate": "tool_call",
				"toolCallId":    callID,
				"title":         title,
				"kind":          "execute",
				"status":        status,
				"locations": []map[string]interface{}{
					{"path": cwd},
				},
				"rawInput": map[string]interface{}{
					"command": command,
					"cwd":     cwd,
				},
			})
		},
		OnToolCallUpdate: func(callID, status, title, output string, exitCode int) {
			upd := map[string]interface{}{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    callID,
				"status":        status,
				"title":         title,
			}
			if output != "" {
				upd["content"] = []map[string]interface{}{
					{
						"type": "content",
						"content": map[string]interface{}{
							"type": "text",
							"text": output,
						},
					},
				}
				upd["rawOutput"] = map[string]interface{}{
					"output":   output,
					"exitCode": exitCode,
				}
			}
			s.sendSessionUpdate(p.SessionID, upd)
		},
		OnUsageUpdate: func(usedTokens, contextSize int, costUSD float64) {
			upd := map[string]interface{}{
				"sessionUpdate": "usage_update",
				"used":          usedTokens,
				"size":          contextSize,
			}
			if costUSD > 0 {
				upd["cost"] = map[string]interface{}{
					"amount":   costUSD,
					"currency": "USD",
				}
			}
			s.sendSessionUpdate(p.SessionID, upd)
		},
		RequestPermission: func(ctx context.Context, callID, title, command, cwd string, verdict policy.Verdict) (string, error) {
			reasonNote := string(verdict.PrimaryReason)
			if len(verdict.Findings) > 0 && verdict.Findings[0].Summary != "" {
				reasonNote = verdict.Findings[0].Summary
			}
			permParams := map[string]interface{}{
				"sessionId": p.SessionID,
				"toolCall": map[string]interface{}{
					"toolCallId": callID,
					"title":      fmt.Sprintf("%s — %s", title, reasonNote),
					"kind":       "execute",
					"status":     "pending",
					"rawInput": map[string]interface{}{
						"command": command,
						"cwd":     cwd,
						"reason":  string(verdict.PrimaryReason),
					},
				},
				"options": []map[string]interface{}{
					{"optionId": "allow-once", "name": "Allow once", "kind": "allow_once"},
					{"optionId": "allow-always", "name": "Allow for session (scoped)", "kind": "allow_always"},
					{"optionId": "reject-once", "name": "Reject", "kind": "reject_once"},
				},
			}
			respEnv, err := s.callClient(ctx, "session/request_permission", permParams)
			if err != nil {
				return "cancelled", err
			}
			var permRes struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			if err := json.Unmarshal(respEnv.Result, &permRes); err != nil {
				return "reject-once", nil
			}
			if permRes.Outcome.Outcome == "cancelled" {
				return "cancelled", nil
			}
			if permRes.Outcome.OptionID == "" {
				return "reject-once", nil
			}
			return permRes.Outcome.OptionID, nil
		},
	}

	stopReason, turnErr := sess.RunTurn(turnCtx, userIn, true, cb)
	if turnErr != nil {
		if turnCtx.Err() != nil {
			s.replyResult(req.ID, map[string]interface{}{"stopReason": "cancelled"})
			return
		}
		s.sendSessionUpdate(p.SessionID, map[string]interface{}{
			"sessionUpdate": "agent_message_chunk",
			"content": map[string]interface{}{
				"type": "text",
				"text": fmt.Sprintf("\n\n`[Unbound provider error]` %v", turnErr),
			},
		})
		s.replyResult(req.ID, map[string]interface{}{"stopReason": "end_turn"})
		return
	}

	s.replyResult(req.ID, map[string]interface{}{
		"stopReason": stopReason,
	})
}

// BuildModelOptionDescriptors formats all tier-eligible models for ACP configOptions and T3 cache sync.
// Selected models appear first (and power the default activeModel), while deselected models remain
// listed so T3 Code's Settings -> Agents -> Unbound -> Models switches can toggle them back On at any time.
func BuildModelOptionDescriptors(cfg config.Config, authRes *auth.Resolver, ensureRoute string) ([]map[string]interface{}, *auth.ModelEntry) {
	allModels, _ := authRes.DiscoverCatalog(true)
	var selectedList []auth.ModelEntry
	var unselectedList []auth.ModelEntry
	for _, m := range allModels {
		isLower := m.Classification.BaseTier == tier.TierLower
		eligible := !isLower || cfg.ShowNonFrontier || cfg.IsModelSelected(m.RouteID, true) || m.RouteID == ensureRoute
		if !eligible {
			continue
		}
		if cfg.IsModelSelected(m.RouteID, isLower) {
			selectedList = append(selectedList, m)
		} else {
			unselectedList = append(unselectedList, m)
		}
	}
	filtered := append(selectedList, unselectedList...)
	if len(filtered) == 0 && len(allModels) > 0 {
		filtered = append(filtered, allModels[0])
	}

	modelOpts := make([]map[string]interface{}, 0, len(filtered))
	var activeModel *auth.ModelEntry
	var firstSelected *auth.ModelEntry
	for i := range filtered {
		m := filtered[i]
		isLower := m.Classification.BaseTier == tier.TierLower
		if firstSelected == nil && cfg.IsModelSelected(m.RouteID, isLower) {
			cp := m
			firstSelected = &cp
		}
		if m.RouteID != "" && m.RouteID == ensureRoute {
			cp := m
			activeModel = &cp
		}
		tierTag := "Frontier"
		switch m.Classification.BaseTier {
		case tier.TierBorderline:
			tierTag = "Flagship"
		case tier.TierLower:
			tierTag = "Lower-Tier (Advisory)"
		}
		modelOpts = append(modelOpts, map[string]interface{}{
			"value":       m.RouteID,
			"name":        m.DisplayName,
			"description": fmt.Sprintf("%s · %dk ctx", tierTag, m.ContextWindow/1000),
		})
	}
	if activeModel == nil {
		if firstSelected != nil {
			activeModel = firstSelected
		} else if len(filtered) > 0 {
			cp := filtered[0]
			activeModel = &cp
		}
	}
	return modelOpts, activeModel
}

func (s *Server) buildConfigOptions(sess *harness.Session) []map[string]interface{} {
	cfg := s.engine.ConfigManager().Get()
	meta := sess.Meta()

	modelOpts, activeModel := BuildModelOptionDescriptors(cfg, s.engine.AuthResolver(), meta.ModelRoute)
	if len(modelOpts) == 0 {
		modelOpts = append(modelOpts, map[string]interface{}{
			"value":       "unconfigured",
			"name":        "Configure credentials at 127.0.0.1:18795",
			"description": "No host credentials detected yet",
		})
	}
	curModelVal := meta.ModelRoute
	if (curModelVal == "" || (activeModel != nil && activeModel.RouteID != curModelVal)) && activeModel != nil {
		curModelVal = activeModel.RouteID
	} else if curModelVal == "" && len(modelOpts) > 0 {
		curModelVal, _ = modelOpts[0]["value"].(string)
	}

	effList := []string{"low", "medium", "high", "xhigh", "max"}
	if activeModel != nil && len(activeModel.Efforts) > 0 {
		effList = activeModel.Efforts
	}
	effortLabels := map[string]string{
		"off":     "Off",
		"low":     "Low",
		"medium":  "Medium",
		"high":    "High (Recommended)",
		"xhigh":   "Extra High",
		"max":     "Max",
		"minimal": "Minimal",
	}
	effortOpts := make([]map[string]interface{}, 0, len(effList))
	hasEffort := false
	for _, ef := range effList {
		if ef == meta.Effort {
			hasEffort = true
		}
		lbl := effortLabels[ef]
		if lbl == "" {
			lbl = strings.ToUpper(ef)
		}
		effortOpts = append(effortOpts, map[string]interface{}{
			"value": ef,
			"name":  lbl,
		})
	}
	curEffort := meta.Effort
	if !hasEffort && len(effList) > 0 {
		curEffort = effList[0]
	}

	modeVal := meta.Mode
	if modeVal != "plan" {
		modeVal = "code"
	}

	return []map[string]interface{}{
		{
			"id":           "model",
			"name":         "Model",
			"description":  "Frontier model routed directly through minimal bash + AGENTS.md harness",
			"category":     "model",
			"type":         "select",
			"currentValue": curModelVal,
			"options":      modelOpts,
		},
		{
			"id":           "reasoning_effort",
			"name":         "Reasoning",
			"description":  "Reasoning effort (>= High recommended for minimal harness)",
			"category":     "thought_level",
			"type":         "select",
			"currentValue": curEffort,
			"options":      effortOpts,
		},
		{
			"id":           "mode",
			"name":         "Mode",
			"description":  "Execution boundary mode",
			"category":     "mode",
			"type":         "select",
			"currentValue": modeVal,
			"options": []map[string]interface{}{
				{"value": "code", "name": "Code", "description": "Direct execution inside workspace boundary"},
				{"value": "plan", "name": "Plan", "description": "Read-only exploration; file writes prompt for approval"},
			},
		},
	}
}

func (s *Server) emitAvailableCommands(sessionID string) {
	s.sendSessionUpdate(sessionID, map[string]interface{}{
		"sessionUpdate": "available_commands_update",
		"availableCommands": []map[string]interface{}{
			{
				"name":        "status",
				"description": "Show Unbound frontier tier, AGENTS.md budget, working memory, and quota plugin status",
			},
			{
				"name":        "distill",
				"description": "Distill legacy CLAUDE.md / SKILL.md into a <=250-word AGENTS.md (--write to save)",
				"input":       map[string]interface{}{"hint": "[--write]"},
			},
			{
				"name":        "trust",
				"description": "Mark the current workspace trusted to load AGENTS.md",
			},
		},
	})
}

func (s *Server) replayTranscript(sessionID string, sess *harness.Session) {
	items := sess.Transcript().Items()
	// Pre-index tool error statuses so replayed tool_call has accurate final status
	toolFailed := map[string]bool{}
	for _, it := range items {
		if it.Role == "tool" && it.ToolCallID != "" {
			toolFailed[it.ToolCallID] = it.IsError
		}
	}

	for _, it := range items {
		switch it.Role {
		case "user":
			txt := it.Text
			if txt == "" && len(it.Images) > 0 {
				txt = fmt.Sprintf("[%d image attachment(s)]", len(it.Images))
			}
			if txt != "" {
				s.sendSessionUpdate(sessionID, map[string]interface{}{
					"sessionUpdate": "user_message_chunk",
					"content":       map[string]interface{}{"type": "text", "text": txt},
				})
			}
		case "assistant":
			if it.Thinking != "" {
				s.sendSessionUpdate(sessionID, map[string]interface{}{
					"sessionUpdate": "agent_thought_chunk",
					"content":       map[string]interface{}{"type": "text", "text": it.Thinking},
				})
			}
			if it.Text != "" {
				s.sendSessionUpdate(sessionID, map[string]interface{}{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]interface{}{"type": "text", "text": it.Text},
				})
			}
			for _, tc := range it.ToolCalls {
				title, _ := tc.Arguments["description"].(string)
				if strings.TrimSpace(title) == "" {
					cmdStr, _ := tc.Arguments["command"].(string)
					first := strings.TrimSpace(strings.Split(strings.TrimSpace(cmdStr), "\n")[0])
					if len(first) > 64 {
						first = first[:61] + "..."
					}
					title = first
				}
				if title == "" {
					title = "bash"
				}
				st := "completed"
				if toolFailed[tc.ID] {
					st = "failed"
				}
				s.sendSessionUpdate(sessionID, map[string]interface{}{
					"sessionUpdate": "tool_call",
					"toolCallId":    tc.ID,
					"title":         title,
					"kind":          "execute",
					"status":        st,
					"rawInput":      tc.Arguments,
				})
			}
		case "tool":
			st := "completed"
			code := 0
			if it.IsError {
				st = "failed"
				code = 1
			}
			s.sendSessionUpdate(sessionID, map[string]interface{}{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    it.ToolCallID,
				"status":        st,
				"content": []map[string]interface{}{
					{
						"type": "content",
						"content": map[string]interface{}{
							"type": "text",
							"text": it.Text,
						},
					},
				},
				"rawOutput": map[string]interface{}{
					"output":   it.Text,
					"exitCode": code,
				},
			})
		}
	}
}

func (s *Server) getOrLoadSession(sessionID, fallbackCwd string) (*harness.Session, error) {
	s.sessMu.Lock()
	if sess, ok := s.sessions[sessionID]; ok {
		s.sessMu.Unlock()
		return sess, nil
	}
	s.sessMu.Unlock()

	sess, err := s.engine.LoadSession(sessionID, fallbackCwd, true)
	if err != nil {
		return nil, err
	}
	s.sessMu.Lock()
	if existing, ok := s.sessions[sessionID]; ok {
		s.sessMu.Unlock()
		return existing, nil
	}
	s.sessions[sessionID] = sess
	s.sessMu.Unlock()
	return sess, nil
}

func (s *Server) callClient(ctx context.Context, method string, params interface{}) (rpcEnvelope, error) {
	seq := atomic.AddInt64(&s.reqSeq, 1)
	reqIDStr := fmt.Sprintf("\"ub_perm_%d\"", seq)
	rawID := json.RawMessage(reqIDStr)
	key := normalizeIDKey(rawID)

	ch := make(chan rpcEnvelope, 1)
	s.pendingMu.Lock()
	s.pending[key] = ch
	s.pendingMu.Unlock()

	defer func() {
		s.pendingMu.Lock()
		delete(s.pending, key)
		s.pendingMu.Unlock()
	}()

	pBytes, err := json.Marshal(params)
	if err != nil {
		return rpcEnvelope{}, err
	}
	s.writeFrame(rpcEnvelope{
		JSONRPC: "2.0",
		ID:      rawID,
		Method:  method,
		Params:  pBytes,
	})

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return rpcEnvelope{}, fmt.Errorf("client RPC error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		return resp, nil
	case <-ctx.Done():
		return rpcEnvelope{}, ctx.Err()
	}
}

func (s *Server) sendSessionUpdate(sessionID string, update map[string]interface{}) {
	params, err := json.Marshal(map[string]interface{}{
		"sessionId": sessionID,
		"update":    update,
	})
	if err != nil {
		return
	}
	s.writeFrame(rpcEnvelope{
		JSONRPC: "2.0",
		Method:  "session/update",
		Params:  params,
	})
}

func (s *Server) replyResult(id json.RawMessage, result interface{}) {
	raw, err := json.Marshal(result)
	if err != nil {
		s.replyError(id, -32603, err.Error())
		return
	}
	s.writeFrame(rpcEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Result:  raw,
	})
}

func (s *Server) replyError(id json.RawMessage, code int, msg string) {
	s.writeFrame(rpcEnvelope{
		JSONRPC: "2.0",
		ID:      id,
		Error: &rpcError{
			Code:    code,
			Message: msg,
		},
	})
}

func (s *Server) writeFrame(env rpcEnvelope) {
	line, err := json.Marshal(env)
	if err != nil {
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, _ = s.out.Write(append(line, '\n'))
}

func (s *Server) cancelAllTurns() {
	s.sessMu.Lock()
	defer s.sessMu.Unlock()
	for _, t := range s.turns {
		if t.cancel != nil {
			t.cancel()
		}
	}
}

func (s *Server) logf(format string, args ...interface{}) {
	_, _ = fmt.Fprintf(s.errOut, "[unbound-acp] "+format+"\n", args...)
}

func extractPromptInput(blocks []map[string]interface{}) harness.UserInput {
	var textParts []string
	var imgs []harness.ImageAttachment

	for _, b := range blocks {
		typ, _ := b["type"].(string)
		switch typ {
		case "text":
			if t, _ := b["text"].(string); t != "" {
				textParts = append(textParts, t)
			}
		case "image":
			mt, _ := b["mimeType"].(string)
			data, _ := b["data"].(string)
			if data != "" {
				imgs = append(imgs, harness.ImageAttachment{
					MediaType:  mt,
					DataBase64: data,
				})
			}
		case "resource":
			if rObj, ok := b["resource"].(map[string]interface{}); ok {
				uri, _ := rObj["uri"].(string)
				if txt, _ := rObj["text"].(string); txt != "" {
					textParts = append(textParts, fmt.Sprintf("<resource uri=%q>\n%s\n</resource>", uri, txt))
				} else if blob, _ := rObj["blob"].(string); blob != "" {
					mt, _ := rObj["mimeType"].(string)
					if strings.HasPrefix(mt, "image/") {
						imgs = append(imgs, harness.ImageAttachment{MediaType: mt, DataBase64: blob})
					}
				}
			}
		case "resource_link":
			uri, _ := b["uri"].(string)
			name, _ := b["name"].(string)
			if uri != "" {
				textParts = append(textParts, fmt.Sprintf("[Attached resource: %s (%s)]", name, uri))
			}
		}
	}

	return harness.UserInput{
		Text:   strings.Join(textParts, "\n"),
		Images: imgs,
	}
}

func isNullOrEmptyID(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s == "" || s == "null"
}

func normalizeIDKey(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return "s:" + str
	}
	return "n:" + s
}
