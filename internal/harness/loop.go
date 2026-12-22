package harness

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/agentsmd"
	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/llm"
	"github.com/Parumezatizu/t3code-unbound/internal/policy"
	"github.com/Parumezatizu/t3code-unbound/internal/quota"
	"github.com/Parumezatizu/t3code-unbound/internal/tier"
	"github.com/Parumezatizu/t3code-unbound/internal/transcript"
)

const MaxStepsPerTurn = 96

type SessionMeta struct {
	ID                     string                     `json:"id"`
	Title                  string                     `json:"title"`
	WorktreeRoot           string                     `json:"worktreeRoot"`
	CurrentCwd             string                     `json:"currentCwd"`
	ModelRoute             string                     `json:"modelRoute"`
	Effort                 string                     `json:"effort"`
	Mode                   string                     `json:"mode"` // "code" | "plan"
	CreatedAt              string                     `json:"createdAt"`
	UpdatedAt              string                     `json:"updatedAt"`
	TurnCount              int                        `json:"turnCount"`
	StepCount              int                        `json:"stepCount"`
	LastContextTokens      int                        `json:"lastContextTokens"`
	ContextWindow          int                        `json:"contextWindow"`
	CumulativeInputTokens  int                        `json:"cumulativeInputTokens"`
	CumulativeCachedTokens int                        `json:"cumulativeCachedTokens"`
	CumulativeOutputTokens int                        `json:"cumulativeOutputTokens"`
	CumulativeCostUSD      float64                    `json:"cumulativeCostUsd"`
	SelfEditCount          int                        `json:"selfEditCount"`
	BoundaryAskCount       int                        `json:"boundaryAskCount"`
	BoundaryDenyCount      int                        `json:"boundaryDenyCount"`
	AgentsWordCount        int                        `json:"agentsWordCount"`
	AgentsLoadedPaths      []string                   `json:"agentsLoadedPaths,omitempty"`
	QuarantinedFiles       []agentsmd.QuarantinedFile `json:"quarantinedFiles,omitempty"`
	ApprovedScopes         []string                   `json:"approvedScopes,omitempty"`
	AdvisoriesShown        map[string]bool            `json:"advisoriesShown,omitempty"`
}

type AuditEvent struct {
	Timestamp string `json:"timestamp"`
	SessionID string `json:"sessionId"`
	Command   string `json:"command"`
	Decision  string `json:"decision"` // "ALLOW", "ASK_APPROVED", "ASK_REJECTED", "DENY"
	Reason    string `json:"reason"`
	Sandboxed bool   `json:"sandboxed"`
	ExitCode  int    `json:"exitCode"`
}

type TurnCallbacks struct {
	OnThoughtChunk    func(text string)
	OnMessageChunk    func(text string)
	OnNotice          func(level, message string)
	OnToolCallStart   func(callID, title, command, cwd string, pendingApproval bool)
	OnToolCallUpdate  func(callID, status, title, output string, exitCode int)
	OnUsageUpdate     func(usedTokens, contextSize int, costUSD float64)
	RequestPermission func(ctx context.Context, callID, title, command, cwd string, verdict policy.Verdict) (optionID string, err error)
}

type UserInput struct {
	Text   string
	Images []ImageAttachment
}

type ImageAttachment struct {
	MediaType  string
	DataBase64 string
}

type Engine struct {
	cfgMgr   *config.Manager
	authRes  *auth.Resolver
	quotaRdr *quota.Reader

	auditMu     sync.Mutex
	recentAudit []AuditEvent
}

func NewEngine(cfgMgr *config.Manager, authRes *auth.Resolver, quotaRdr *quota.Reader) *Engine {
	return &Engine{
		cfgMgr:   cfgMgr,
		authRes:  authRes,
		quotaRdr: quotaRdr,
	}
}

func (e *Engine) ConfigManager() *config.Manager { return e.cfgMgr }
func (e *Engine) AuthResolver() *auth.Resolver   { return e.authRes }
func (e *Engine) QuotaReader() *quota.Reader     { return e.quotaRdr }

func (e *Engine) RecentAuditEvents(limit int) []AuditEvent {
	e.auditMu.Lock()
	defer e.auditMu.Unlock()
	if limit <= 0 || limit > len(e.recentAudit) {
		limit = len(e.recentAudit)
	}
	out := make([]AuditEvent, limit)
	copy(out, e.recentAudit[len(e.recentAudit)-limit:])
	return out
}

func (e *Engine) recordAudit(ev AuditEvent) {
	e.auditMu.Lock()
	e.recentAudit = append(e.recentAudit, ev)
	if len(e.recentAudit) > 200 {
		e.recentAudit = e.recentAudit[len(e.recentAudit)-200:]
	}
	e.auditMu.Unlock()

	logFile := filepath.Join(e.cfgMgr.HomeDir(), "audit.jsonl")
	if line, err := json.Marshal(ev); err == nil {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = f.Write(append(line, '\n'))
			_ = f.Close()
		}
	}
}

type Session struct {
	turnMu        sync.Mutex
	mu            sync.Mutex
	engine        *Engine
	meta          SessionMeta
	sessionDir    string
	sessionTmpDir string
	transcript    *transcript.Manager
	cmdSeq        int
}

func (e *Engine) CreateSession(cwd string, isACP bool) (*Session, error) {
	id := newSessionID()
	return e.initOrLoadSession(id, cwd, isACP, true)
}

func (e *Engine) LoadSession(sessionID, fallbackCwd string, isACP bool) (*Session, error) {
	if !isSafeSessionID(sessionID) {
		return nil, fmt.Errorf("invalid sessionId %q", sessionID)
	}
	sessDir := filepath.Join(e.cfgMgr.HomeDir(), "sessions", sessionID)
	if _, err := os.Stat(filepath.Join(sessDir, "session.json")); err != nil {
		return nil, fmt.Errorf("session %q not found", sessionID)
	}
	return e.initOrLoadSession(sessionID, fallbackCwd, isACP, false)
}

func (e *Engine) DeleteSession(sessionID string) error {
	if !isSafeSessionID(sessionID) {
		return fmt.Errorf("invalid sessionId %q", sessionID)
	}
	sessDir := filepath.Join(e.cfgMgr.HomeDir(), "sessions", sessionID)
	return os.RemoveAll(sessDir)
}

func (e *Engine) ListSessions(cwdFilter string) ([]SessionMeta, error) {
	root := filepath.Join(e.cfgMgr.HomeDir(), "sessions")
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []SessionMeta{}, nil
		}
		return nil, err
	}
	filterClean := ""
	if strings.TrimSpace(cwdFilter) != "" {
		if abs, err := filepath.Abs(cwdFilter); err == nil {
			filterClean = filepath.Clean(abs)
		}
	}

	var list []SessionMeta
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		metaPath := filepath.Join(root, ent.Name(), "session.json")
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var m SessionMeta
		if json.Unmarshal(raw, &m) != nil || m.ID == "" {
			continue
		}
		if filterClean != "" && filepath.Clean(m.WorktreeRoot) != filterClean {
			continue
		}
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].UpdatedAt > list[j].UpdatedAt
	})
	return list, nil
}

func (e *Engine) initOrLoadSession(id, cwd string, isACP, createNew bool) (*Session, error) {
	cfg := e.cfgMgr.Get()
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		absCwd = cwd
	}
	sessDir := filepath.Join(e.cfgMgr.HomeDir(), "sessions", id)
	tmpDir := filepath.Join(sessDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, err
	}
	tr, err := transcript.NewManager(sessDir)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	meta := SessionMeta{
		ID:              id,
		Title:           "New Unbound Session",
		WorktreeRoot:    absCwd,
		CurrentCwd:      absCwd,
		Effort:          cfg.DefaultEffort,
		Mode:            "code",
		CreatedAt:       now,
		UpdatedAt:       now,
		AdvisoriesShown: map[string]bool{},
	}

	metaPath := filepath.Join(sessDir, "session.json")
	if !createNew {
		if raw, err := os.ReadFile(metaPath); err == nil {
			_ = json.Unmarshal(raw, &meta)
		}
		if meta.AdvisoriesShown == nil {
			meta.AdvisoriesShown = map[string]bool{}
		}
		if meta.CurrentCwd == "" {
			meta.CurrentCwd = meta.WorktreeRoot
		}
	}

	// Pick default frontier model if unset or unavailable
	models, _ := e.authRes.DiscoverCatalog(true)
	if meta.ModelRoute == "" && cfg.DefaultModel != "" {
		if _, ok := e.authRes.FindModel(cfg.DefaultModel); ok {
			meta.ModelRoute = cfg.DefaultModel
		}
	}
	if meta.ModelRoute == "" && len(models) > 0 {
		meta.ModelRoute = models[0].RouteID
	}
	if mEntry, ok := e.authRes.FindModel(meta.ModelRoute); ok {
		meta.ContextWindow = mEntry.ContextWindow
		if meta.Effort == "" {
			meta.Effort = mEntry.DefaultEffort
		}
	}

	// Refresh AGENTS.md telemetry
	trusted := e.cfgMgr.IsProjectTrusted(meta.WorktreeRoot, isACP)
	agRes := agentsmd.LoadContext(e.cfgMgr.HomeDir(), meta.CurrentCwd, trusted)
	meta.AgentsWordCount = agRes.WordCount
	meta.AgentsLoadedPaths = agRes.LoadedPaths
	meta.QuarantinedFiles = agRes.QuarantinedLegacy

	s := &Session{
		engine:        e,
		meta:          meta,
		sessionDir:    sessDir,
		sessionTmpDir: tmpDir,
		transcript:    tr,
	}
	_ = s.saveMetaLocked()
	return s, nil
}

func (s *Session) Meta() SessionMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.meta
	return cp
}

func (s *Session) SessionDir() string              { return s.sessionDir }
func (s *Session) Transcript() *transcript.Manager { return s.transcript }

func (s *Session) SetModel(routeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.engine.authRes.FindModel(routeID)
	if !ok {
		return fmt.Errorf("unknown or unauthenticated model %q", routeID)
	}
	s.meta.ModelRoute = m.RouteID
	s.meta.ContextWindow = m.ContextWindow
	if !containsStr(m.Efforts, s.meta.Effort) && len(m.Efforts) > 0 {
		s.meta.Effort = m.DefaultEffort
	}
	s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveMetaLocked()
}

func (s *Session) SetEffort(effort string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	eff := strings.ToLower(strings.TrimSpace(effort))
	switch eff {
	case "off", "none", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("unsupported reasoning_effort %q", effort)
	}
	if m, ok := s.engine.authRes.FindModel(s.meta.ModelRoute); ok && len(m.Efforts) > 0 {
		if !containsStr(m.Efforts, eff) {
			return fmt.Errorf("model %q does not support reasoning_effort %q", m.RouteID, eff)
		}
	}
	s.meta.Effort = eff
	s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveMetaLocked()
}

func (s *Session) SetMode(mode string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "code" && m != "plan" {
		return fmt.Errorf("unsupported mode %q (expected 'code' or 'plan')", mode)
	}
	s.meta.Mode = m
	s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return s.saveMetaLocked()
}

// RunTurn executes a complete agentic turn (streaming LLM + multi-step bash execution + transcript self-edit reconciliation)
// and returns the ACP v1 stopReason ("end_turn", "max_tokens", "max_turn_requests", "cancelled").
func (s *Session) RunTurn(ctx context.Context, input UserInput, isACP bool, cb TurnCallbacks) (string, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()

	trimmed := strings.TrimSpace(input.Text)
	if strings.HasPrefix(trimmed, "/") && len(input.Images) == 0 {
		if handled, reply := s.handleSlashCommand(trimmed, isACP); handled {
			if cb.OnMessageChunk != nil {
				cb.OnMessageChunk(reply)
			}
			return "end_turn", nil
		}
	}

	// Materialize attached images to $UNBOUND_SESSION/attachments/ so transcript.json stays compact
	var imgRefs []transcript.ImageRef
	for _, att := range input.Images {
		if att.DataBase64 == "" {
			continue
		}
		ref, err := s.transcript.SaveImageAttachment(att.MediaType, att.DataBase64)
		if err == nil {
			imgRefs = append(imgRefs, ref)
		}
	}

	userItem := transcript.Item{
		Role:   "user",
		Text:   input.Text,
		Images: imgRefs,
	}
	if err := s.transcript.Append(userItem); err != nil {
		return "", err
	}

	s.mu.Lock()
	s.meta.TurnCount++
	if (s.meta.Title == "" || s.meta.Title == "New Unbound Session") && trimmed != "" {
		s.meta.Title = summarizeTitle(trimmed)
	}
	modelRoute := s.meta.ModelRoute
	effort := s.meta.Effort
	mode := s.meta.Mode
	worktree := s.meta.WorktreeRoot
	curCwd := s.meta.CurrentCwd
	s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	_ = s.saveMetaLocked()
	s.mu.Unlock()

	cfg := s.engine.cfgMgr.Get()
	s.engine.quotaRdr.Configure(cfg.QuotaEnabled, cfg.QuotaBridgeURL, cfg.QuotaSnapshotPath)

	mEntry, ok := s.engine.authRes.FindModel(modelRoute)
	if !ok {
		models, _ := s.engine.authRes.DiscoverCatalog(true)
		if len(models) == 0 {
			msg := "No authenticated frontier model provider was found on this host. Authenticate Codex (`codex login`), OpenCode Go, or add an API key in the Unbound Workbench (`http://127.0.0.1:18795`)."
			if cb.OnMessageChunk != nil {
				cb.OnMessageChunk(msg)
			}
			return "end_turn", nil
		}
		mEntry = models[0]
		_ = s.SetModel(mEntry.RouteID)
	}

	cred, ok := s.engine.authRes.ResolveCredential(mEntry.Provider)
	if !ok {
		return "", fmt.Errorf("missing credentials for provider %q", mEntry.Provider)
	}

	// Emit one-time non-intrusive client notice (never polluting LLM context!) for non-frontier tier or quarantined legacy cages
	cls := tier.Classify(mEntry.ModelID, effort, cfg.TierOverrides)
	if cls.AdvisoryCode != "" {
		s.emitOnceAdvisory(cls.AdvisoryCode+":"+mEntry.RouteID, cls.AdvisoryMessage, cb)
	}
	trusted := s.engine.cfgMgr.IsProjectTrusted(worktree, isACP)
	agRes := agentsmd.LoadContext(s.engine.cfgMgr.HomeDir(), curCwd, trusted)
	if agRes.ClientAdvisoryNote != "" {
		s.emitOnceAdvisory("legacy_quarantine:"+worktree, agRes.ClientAdvisoryNote, cb)
	}

	s.mu.Lock()
	s.meta.AgentsWordCount = agRes.WordCount
	s.meta.AgentsLoadedPaths = agRes.LoadedPaths
	s.meta.QuarantinedFiles = agRes.QuarantinedLegacy
	_ = s.saveMetaLocked()
	s.mu.Unlock()

	turnStart := time.Now()
	didSelfEditLastStep := false
	var lastStepTail []transcript.Item

	for step := 1; step <= MaxStepsPerTurn; step++ {
		if ctx.Err() != nil {
			return "cancelled", nil
		}

		// Reload AGENTS.md on each step in case the model created or updated AGENTS.md mid-turn
		s.mu.Lock()
		curCwd = s.meta.CurrentCwd
		mode = s.meta.Mode
		effort = s.meta.Effort
		lastCtxTok := s.meta.LastContextTokens
		cumIn := s.meta.CumulativeInputTokens
		cumCache := s.meta.CumulativeCachedTokens
		cumCost := s.meta.CumulativeCostUSD
		s.mu.Unlock()

		agRes = agentsmd.LoadContext(s.engine.cfgMgr.HomeDir(), curCwd, trusted)
		sysPrompt := BuildSystemPrompt(worktree, s.sessionDir, mode, agRes.CombinedContent, cfg.ToolOutputMaxChars)

		quotaMeter := s.engine.quotaRdr.MatchForModel(mEntry.Provider, mEntry.ModelID)
		meterLine := FormatMeterLine(MeterStats{
			ContextUsedTokens: lastCtxTok,
			ContextWindow:     mEntry.ContextWindow,
			CachedInputTokens: cumCache,
			TotalInputTokens:  cumIn,
			SessionCostUSD:    cumCost,
			StepIndex:         step,
			TurnElapsed:       time.Since(turnStart),
			TranscriptBytes:   s.transcript.ApproximateBytes(),
			Quota:             quotaMeter,
		})

		req := llm.Request{
			SessionID:      s.meta.ID,
			Model:          mEntry,
			Credential:     cred,
			SystemPrompt:   sysPrompt,
			Items:          s.transcript.Items(),
			DynamicMeter:   meterLine,
			Effort:         effort,
			ImageLoader:    s.transcript.LoadImageBase64,
			OnThoughtDelta: cb.OnThoughtChunk,
			OnTextDelta:    cb.OnTextChunkAdapter(),
		}

		resp, err := llm.Stream(ctx, req)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return "cancelled", nil
			}
			// Automatic WAL rollback if a model self-edit caused an upstream HTTP 400 (#232/#334/#470 fix)
			if didSelfEditLastStep && llm.IsBadRequestError(err) {
				if rolled, rbErr := s.transcript.RollbackToLastGoodPreservingTail(lastStepTail); rolled && rbErr == nil {
					didSelfEditLastStep = false
					req.Items = s.transcript.Items()
					resp, err = llm.Stream(ctx, req)
				}
			}
			if err != nil {
				if ctx.Err() != nil || errors.Is(err, context.Canceled) {
					return "cancelled", nil
				}
				return "", err
			}
		}

		// Request was accepted by upstream provider: checkpoint last_good before appending new assistant turn
		_ = s.transcript.MarkLastGood()

		// Update token & cost accounting
		stepCost := 0.0
		if cls.HasKnownPricing && mEntry.Provider != "openai-codex" && mEntry.Provider != "opencode-go" {
			stepCost = tier.EstimateCostUSD(cls.Pricing, resp.Usage.UncachedInputTokens, resp.Usage.CachedInputTokens, resp.Usage.OutputTokens)
		} else if cls.HasKnownPricing {
			// For BYOS subscription models, track API-equivalent cost estimate cleanly
			stepCost = tier.EstimateCostUSD(cls.Pricing, resp.Usage.UncachedInputTokens, resp.Usage.CachedInputTokens, resp.Usage.OutputTokens)
		}

		usedCtx := resp.Usage.InputTokens + resp.Usage.OutputTokens
		if usedCtx <= 0 {
			usedCtx = s.transcript.ApproximateBytes() / 4
		}

		s.mu.Lock()
		s.meta.StepCount++
		s.meta.LastContextTokens = usedCtx
		s.meta.ContextWindow = mEntry.ContextWindow
		s.meta.CumulativeInputTokens += resp.Usage.InputTokens
		s.meta.CumulativeCachedTokens += resp.Usage.CachedInputTokens
		s.meta.CumulativeOutputTokens += resp.Usage.OutputTokens
		s.meta.CumulativeCostUSD += stepCost
		totalCost := s.meta.CumulativeCostUSD
		s.meta.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		_ = s.saveMetaLocked()
		s.mu.Unlock()

		if cb.OnUsageUpdate != nil {
			cb.OnUsageUpdate(usedCtx, mEntry.ContextWindow, totalCost)
		}

		if err := s.transcript.Append(resp.AssistantItem); err != nil {
			return "", err
		}

		if len(resp.AssistantItem.ToolCalls) == 0 {
			if resp.StopReason == "max_tokens" {
				return "max_tokens", nil
			}
			return "end_turn", nil
		}

		// Snapshot on-disk SHA-256 right before running bash tool call(s) so we detect self-edits to transcript.json
		preExecHash := s.transcript.DiskSHA256()
		var toolResults []transcript.Item
		cancelledDuringTools := false

		for _, tc := range resp.AssistantItem.ToolCalls {
			if ctx.Err() != nil {
				cancelledDuringTools = true
				break
			}
			resItem, wasCancelled := s.executeBashToolCall(ctx, tc, cfg, cb)
			toolResults = append(toolResults, resItem)
			if wasCancelled {
				cancelledDuringTools = true
				break
			}
		}

		reconcile, _ := s.transcript.ReconcileAfterToolBatch(preExecHash, resp.AssistantItem, toolResults)
		didSelfEditLastStep = reconcile.EditedByModel
		lastStepTail = append([]transcript.Item{resp.AssistantItem}, toolResults...)

		if reconcile.EditedByModel {
			s.mu.Lock()
			s.meta.SelfEditCount++
			_ = s.saveMetaLocked()
			s.mu.Unlock()
			if reconcile.NoticeForToolText != "" && len(lastStepTail) > 0 {
				lastStepTail[len(lastStepTail)-1].Text += "\n" + reconcile.NoticeForToolText
			}
		}

		if cancelledDuringTools || ctx.Err() != nil {
			return "cancelled", nil
		}
	}

	return "max_turn_requests", nil
}

func (cb TurnCallbacks) OnTextChunkAdapter() func(string) {
	return cb.OnMessageChunk
}

func (s *Session) executeBashToolCall(ctx context.Context, tc transcript.ToolCall, cfg config.Config, cb TurnCallbacks) (transcript.Item, bool) {
	cmdStr, _ := tc.Arguments["command"].(string)
	desc, _ := tc.Arguments["description"].(string)
	timeoutSec := cfg.DefaultTimeoutSec
	if rawT, ok := tc.Arguments["timeout_s"]; ok {
		switch v := rawT.(type) {
		case float64:
			if int(v) > 0 {
				timeoutSec = int(v)
			}
		case int:
			if v > 0 {
				timeoutSec = v
			}
		}
	}
	if timeoutSec <= 0 {
		timeoutSec = config.DefaultTimeoutSec
	}
	if timeoutSec > config.MaxTimeoutSec {
		timeoutSec = config.MaxTimeoutSec
	}

	title := strings.TrimSpace(desc)
	if title == "" {
		title = summarizeCommandTitle(cmdStr)
	}

	s.mu.Lock()
	curCwd := s.meta.CurrentCwd
	worktree := s.meta.WorktreeRoot
	planMode := strings.EqualFold(s.meta.Mode, "plan")
	approvedMap := map[string]bool{}
	for _, k := range s.meta.ApprovedScopes {
		approvedMap[k] = true
	}
	s.cmdSeq++
	seq := s.cmdSeq
	s.mu.Unlock()

	if strings.TrimSpace(cmdStr) == "" {
		return transcript.Item{
			Role:       "tool",
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			Text:       "error: empty bash command",
			IsError:    true,
		}, false
	}

	evalCfg := policy.EvalConfig{
		WorktreeRoot:      worktree,
		SessionDir:        s.sessionDir,
		SessionTmpDir:     s.sessionTmpDir,
		GateGitPush:       cfg.GateGitPush,
		StrictCredDeny:    cfg.StrictCredDeny,
		PlanMode:          planMode,
		ProtectedDaemons:  cfg.ProtectedDaemons,
		SelfHostDaemons:   cfg.SelfHostDaemons,
		ApprovedScopeKeys: approvedMap,
	}
	// Evaluate relative to current working directory inside the session
	evalCmd := cmdStr
	if curCwd != "" && curCwd != worktree {
		evalCmd = fmt.Sprintf("cd %q && %s", curCwd, cmdStr)
	}
	verdict := policy.Evaluate(evalCmd, evalCfg)

	// 1. Hard DENY (exfiltration, killing t3code host, fork bomb, raw block write)
	if verdict.Decision == policy.DecisionDeny {
		reasonSummary := "Blocked by Boundary Guard"
		if len(verdict.Findings) > 0 {
			reasonSummary = verdict.Findings[0].Summary
		}
		s.mu.Lock()
		s.meta.BoundaryDenyCount++
		_ = s.saveMetaLocked()
		s.mu.Unlock()

		if cb.OnToolCallStart != nil {
			cb.OnToolCallStart(tc.ID, title, cmdStr, curCwd, false)
		}
		outMsg := fmt.Sprintf("[BOUNDARY DENY · %s] %s", verdict.PrimaryReason, reasonSummary)
		if cb.OnToolCallUpdate != nil {
			cb.OnToolCallUpdate(tc.ID, "failed", title, outMsg, 126)
		}
		s.engine.recordAudit(AuditEvent{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			SessionID: s.meta.ID,
			Command:   truncateForAudit(cmdStr),
			Decision:  "DENY",
			Reason:    string(verdict.PrimaryReason),
			ExitCode:  126,
		})
		return transcript.Item{
			Role:       "tool",
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			Text:       outMsg,
			IsError:    true,
		}, false
	}

	// 2. Boundary ASK -> request user approval in T3 Code via ACP session/request_permission
	approvedOutsideBoundary := false
	if verdict.Decision == policy.DecisionAsk {
		s.mu.Lock()
		s.meta.BoundaryAskCount++
		_ = s.saveMetaLocked()
		s.mu.Unlock()

		if cb.OnToolCallStart != nil {
			cb.OnToolCallStart(tc.ID, title, cmdStr, curCwd, true)
		}

		if cb.RequestPermission == nil {
			msg := fmt.Sprintf("[BOUNDARY APPROVAL REQUIRED · %s] %s (interactive client approval unavailable)", verdict.PrimaryReason, firstFindingSummary(verdict))
			if cb.OnToolCallUpdate != nil {
				cb.OnToolCallUpdate(tc.ID, "failed", title, msg, 126)
			}
			return transcript.Item{
				Role:       "tool",
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Text:       msg,
				IsError:    true,
			}, false
		}

		optID, permErr := cb.RequestPermission(ctx, tc.ID, title, cmdStr, curCwd, verdict)
		if permErr != nil || ctx.Err() != nil || optID == "cancelled" {
			msg := "[cancelled by user]"
			if cb.OnToolCallUpdate != nil {
				cb.OnToolCallUpdate(tc.ID, "failed", title, msg, 130)
			}
			return transcript.Item{
				Role:       "tool",
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Text:       msg,
				IsError:    true,
			}, true
		}

		if optID != "allow-once" && optID != "allow-always" {
			msg := fmt.Sprintf("[user rejected outside-boundary command (%s): %s]", verdict.PrimaryReason, firstFindingSummary(verdict))
			if cb.OnToolCallUpdate != nil {
				cb.OnToolCallUpdate(tc.ID, "failed", title, msg, 126)
			}
			s.engine.recordAudit(AuditEvent{
				Timestamp: time.Now().UTC().Format(time.RFC3339),
				SessionID: s.meta.ID,
				Command:   truncateForAudit(cmdStr),
				Decision:  "ASK_REJECTED",
				Reason:    string(verdict.PrimaryReason),
				ExitCode:  126,
			})
			return transcript.Item{
				Role:       "tool",
				ToolCallID: tc.ID,
				ToolName:   tc.Name,
				Text:       msg,
				IsError:    true,
			}, false
		}

		approvedOutsideBoundary = true
		if optID == "allow-always" {
			s.mu.Lock()
			for _, f := range verdict.Findings {
				if f.ScopeKey != "" && !containsStr(s.meta.ApprovedScopes, f.ScopeKey) {
					s.meta.ApprovedScopes = append(s.meta.ApprovedScopes, f.ScopeKey)
				}
			}
			_ = s.saveMetaLocked()
			s.mu.Unlock()
		}
	} else {
		if cb.OnToolCallStart != nil {
			cb.OnToolCallStart(tc.ID, title, cmdStr, curCwd, false)
		}
	}

	if cb.OnToolCallUpdate != nil {
		cb.OnToolCallUpdate(tc.ID, "in_progress", title, "", 0)
	}

	// Wrap command so persistent `cd` updates `.state/last_cwd` while preserving exact exit status
	cwdFile := filepath.Join(s.sessionDir, ".state", "last_cwd")
	wrappedCmd := fmt.Sprintf("eval %s\n__ub_ec=$?\npwd -P > %q 2>/dev/null || true\nexit $__ub_ec", shellSingleQuote(cmdStr), cwdFile)

	// Use bwrap sandbox on zero-prompt ALLOW commands when enabled; run directly on host when user explicitly approved an outside-boundary ASK action
	useBwrap := cfg.UseBwrapSandbox && !approvedOutsideBoundary
	bin, args, sandboxed := policy.BuildBashInvocation(wrappedCmd, curCwd, worktree, s.sessionDir, s.sessionTmpDir, useBwrap)

	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	cmd := exec.Command(bin, args...)
	cmd.Dir = curCwd
	if _, err := os.Stat(curCwd); err != nil {
		cmd.Dir = worktree
	}
	cmd.Env = policy.ScrubbedEnv(s.sessionDir, s.sessionTmpDir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var combined bytes.Buffer
	cmd.Stdout = &combined
	cmd.Stderr = &combined

	if err := cmd.Start(); err != nil {
		errTxt := fmt.Sprintf("failed to start bash: %v", err)
		if cb.OnToolCallUpdate != nil {
			cb.OnToolCallUpdate(tc.ID, "failed", title, errTxt, 127)
		}
		return transcript.Item{
			Role:       "tool",
			ToolCallID: tc.ID,
			ToolName:   tc.Name,
			Text:       errTxt,
			IsError:    true,
		}, false
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	var waitErr error
	timedOut := false
	wasCancelled := false

	select {
	case waitErr = <-waitDone:
	case <-runCtx.Done():
		if ctx.Err() != nil {
			wasCancelled = true
		} else {
			timedOut = true
		}
		killProcessGroup(cmd.Process.Pid)
		waitErr = <-waitDone
	}

	// Update persistent working directory if `.state/last_cwd` was written
	if rawPwd, err := os.ReadFile(cwdFile); err == nil {
		nextPwd := strings.TrimSpace(string(rawPwd))
		if nextPwd != "" {
			if info, stErr := os.Stat(nextPwd); stErr == nil && info.IsDir() {
				s.mu.Lock()
				s.meta.CurrentCwd = nextPwd
				s.mu.Unlock()
			}
		}
	}

	exitCode := 0
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	if timedOut {
		exitCode = 124
	} else if wasCancelled {
		exitCode = 130
	}

	rawOut := combined.String()
	formattedOut := s.truncateAndSpillOutput(rawOut, seq, cfg.ToolOutputMaxChars)
	if timedOut {
		formattedOut = fmt.Sprintf("%s\n[command timed out after %ds]", strings.TrimRight(formattedOut, "\n"), timeoutSec)
	} else if wasCancelled {
		formattedOut = fmt.Sprintf("%s\n[command cancelled]", strings.TrimRight(formattedOut, "\n"))
	}
	if strings.TrimSpace(formattedOut) == "" {
		formattedOut = fmt.Sprintf("(exit %d)", exitCode)
	} else if exitCode != 0 {
		formattedOut = fmt.Sprintf("%s\n(exit %d)", strings.TrimRight(formattedOut, "\n"), exitCode)
	}

	uiStatus := "completed"
	if wasCancelled || timedOut {
		uiStatus = "failed"
	}
	if cb.OnToolCallUpdate != nil {
		cb.OnToolCallUpdate(tc.ID, uiStatus, title, formattedOut, exitCode)
	}

	decLabel := "ALLOW"
	if approvedOutsideBoundary {
		decLabel = "ASK_APPROVED"
	}
	s.engine.recordAudit(AuditEvent{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		SessionID: s.meta.ID,
		Command:   truncateForAudit(cmdStr),
		Decision:  decLabel,
		Reason:    string(verdict.PrimaryReason),
		Sandboxed: sandboxed,
		ExitCode:  exitCode,
	})

	return transcript.Item{
		Role:       "tool",
		ToolCallID: tc.ID,
		ToolName:   tc.Name,
		Text:       formattedOut,
		IsError:    exitCode != 0,
	}, wasCancelled
}

func (s *Session) truncateAndSpillOutput(raw string, seq int, maxChars int) string {
	if maxChars <= 0 {
		maxChars = config.MaxToolOutputChar
	}
	if len(raw) <= maxChars {
		return raw
	}
	relLog := filepath.Join("outputs", fmt.Sprintf("cmd_%04d.log", seq))
	fullLog := filepath.Join(s.sessionDir, relLog)
	_ = os.WriteFile(fullLog, []byte(raw), 0o600)

	headLen := (maxChars * 9) / 20
	tailLen := (maxChars * 9) / 20
	omitted := len(raw) - headLen - tailLen
	return fmt.Sprintf(
		"%s\n\n... [middle truncated %d chars; full output saved to $UNBOUND_SESSION/%s] ...\n\n%s",
		raw[:headLen],
		omitted,
		relLog,
		raw[len(raw)-tailLen:],
	)
}

func (s *Session) handleSlashCommand(cmdLine string, isACP bool) (bool, string) {
	fields := strings.Fields(cmdLine)
	if len(fields) == 0 {
		return false, ""
	}
	switch strings.ToLower(fields[0]) {
	case "/status":
		meta := s.Meta()
		cfg := s.engine.cfgMgr.Get()
		cls := tier.Classify(meta.ModelRoute, meta.Effort, cfg.TierOverrides)
		bwOK, _ := policy.ProbeBwrap()
		qSt := s.engine.quotaRdr.Fetch()
		var qLine string
		if qSt.Available {
			mEntry, _ := s.engine.authRes.FindModel(meta.ModelRoute)
			mr := quota.MatchStatusForModel(qSt, mEntry.Provider, mEntry.ModelID, time.Now())
			if mr.Available {
				qLine = fmt.Sprintf("Connected (%s · %s)", qSt.Mode, mr.FormattedMeter)
			} else {
				qLine = fmt.Sprintf("Connected (%s · no subscription pool mapped for %s)", qSt.Mode, meta.ModelRoute)
			}
		} else {
			qLine = "Standalone mode (t3code-quota-plugin not detected; zero impact)"
		}
		return true, fmt.Sprintf(
			"**Unbound Harness Status**\n- Model: `%s` · Tier: `%s` · Effort: `%s` · Mode: `%s`\n- AGENTS.md: `%d` words loaded (%d legacy file(s) quarantined)\n- Working Memory: `%d` items in `$UNBOUND_SESSION/transcript.json` (%d self-edits)\n- Sandbox: `bwrap=%v` · Boundary prompts: `%d` · Blocked: `%d`\n- Quota Integration: %s",
			meta.ModelRoute, cls.EffectiveTier, meta.Effort, meta.Mode,
			meta.AgentsWordCount, len(meta.QuarantinedFiles),
			len(s.transcript.Items()), meta.SelfEditCount,
			bwOK && cfg.UseBwrapSandbox, meta.BoundaryAskCount, meta.BoundaryDenyCount,
			qLine,
		)

	case "/distill":
		meta := s.Meta()
		out, err := agentsmd.DistillRepository(meta.WorktreeRoot)
		if err != nil {
			return true, fmt.Sprintf("Failed to distill legacy files: %v", err)
		}
		writeNow := len(fields) > 1 && fields[1] == "--write"
		if writeNow {
			dst := filepath.Join(meta.WorktreeRoot, "AGENTS.md")
			if err := os.WriteFile(dst, []byte(out.Markdown), 0o644); err != nil {
				return true, fmt.Sprintf("Failed to write AGENTS.md: %v", err)
			}
			return true, fmt.Sprintf("Wrote distilled `AGENTS.md` (`%d` words, Utility Score `%d/100`, dropped `%d` procedural cage lines).\n\n```markdown\n%s```",
				out.DistilledWords, out.LintReport.UtilityScore, out.DroppedCageItems, out.Markdown)
		}
		return true, fmt.Sprintf("Distilled preview (`%d` → `%d` words, Utility Score `%d/100`, dropped `%d` procedural cage lines). Run `/distill --write` to save to `AGENTS.md`:\n\n```markdown\n%s```",
			out.OriginalWords, out.DistilledWords, out.LintReport.UtilityScore, out.DroppedCageItems, out.Markdown)

	case "/trust":
		meta := s.Meta()
		cfg := s.engine.cfgMgr.Get()
		if cfg.TrustedProjects == nil {
			cfg.TrustedProjects = map[string]string{}
		}
		cfg.TrustedProjects[meta.WorktreeRoot] = "trusted"
		_ = s.engine.cfgMgr.Save(cfg)
		ag := agentsmd.LoadContext(s.engine.cfgMgr.HomeDir(), meta.CurrentCwd, true)
		s.mu.Lock()
		s.meta.AgentsWordCount = ag.WordCount
		s.meta.AgentsLoadedPaths = ag.LoadedPaths
		_ = s.saveMetaLocked()
		s.mu.Unlock()
		return true, fmt.Sprintf("Trusted workspace `%s` (`AGENTS.md`: `%d` words loaded).", meta.WorktreeRoot, ag.WordCount)
	}
	return false, ""
}

func (s *Session) emitOnceAdvisory(key, message string, cb TurnCallbacks) {
	if message == "" {
		return
	}
	s.mu.Lock()
	if s.meta.AdvisoriesShown == nil {
		s.meta.AdvisoriesShown = map[string]bool{}
	}
	if s.meta.AdvisoriesShown[key] {
		s.mu.Unlock()
		return
	}
	s.meta.AdvisoriesShown[key] = true
	_ = s.saveMetaLocked()
	s.mu.Unlock()

	if cb.OnNotice != nil {
		cb.OnNotice("info", message)
	}
}

func (s *Session) saveMetaLocked() error {
	data, err := json.MarshalIndent(s.meta, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(s.sessionDir, "session.json")
	tmp, err := os.CreateTemp(s.sessionDir, ".meta-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, dst)
}

func killProcessGroup(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.Now().Add(350 * time.Millisecond)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pid, 0); err != nil {
			return
		}
		time.Sleep(35 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func summarizeCommandTitle(cmd string) string {
	firstLine := strings.TrimSpace(strings.Split(strings.TrimSpace(cmd), "\n")[0])
	if len(firstLine) > 64 {
		return firstLine[:61] + "..."
	}
	if firstLine == "" {
		return "bash"
	}
	return firstLine
}

func summarizeTitle(prompt string) string {
	line := strings.TrimSpace(strings.Split(prompt, "\n")[0])
	runes := []rune(line)
	if len(runes) > 60 {
		return string(runes[:57]) + "..."
	}
	return line
}

func firstFindingSummary(v policy.Verdict) string {
	if len(v.Findings) > 0 && v.Findings[0].Summary != "" {
		return v.Findings[0].Summary
	}
	return string(v.PrimaryReason)
}

func truncateForAudit(cmd string) string {
	s := strings.Join(strings.Fields(cmd), " ")
	if len(s) > 160 {
		return s[:157] + "..."
	}
	return s
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("ub_%d_%s", time.Now().Unix(), hex.EncodeToString(b[:]))
}

func isSafeSessionID(id string) bool {
	if id == "" || len(id) > 96 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func containsStr(list []string, target string) bool {
	for _, x := range list {
		if x == target {
			return true
		}
	}
	return false
}
