package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/acp"
	"github.com/Parumezatizu/t3code-unbound/internal/agentsmd"
	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/harness"
	"github.com/Parumezatizu/t3code-unbound/internal/injector"
	"github.com/Parumezatizu/t3code-unbound/internal/policy"
	"github.com/Parumezatizu/t3code-unbound/internal/tier"
	"github.com/Parumezatizu/t3code-unbound/web"
)

type Server struct {
	engine     *harness.Engine
	t3HomeDir  string
	binaryPath string
	mux        *http.ServeMux
}

type ModelView struct {
	auth.ModelEntry
	Selected bool `json:"selected"`
}

func New(engine *harness.Engine, t3HomeDir, binaryPath string) *Server {
	if t3HomeDir == "" {
		t3HomeDir = config.DefaultT3HomeDir()
	}
	if binaryPath == "" {
		if exe, err := os.Executable(); err == nil {
			binaryPath = exe
		}
	}
	s := &Server{
		engine:     engine,
		t3HomeDir:  t3HomeDir,
		binaryPath: binaryPath,
		mux:        http.NewServeMux(),
	}
	s.routes()
	s.syncACPCache()
	_ = s.buildOverviewPayload()
	return s
}

func (s *Server) Handler() http.Handler {
	return s.withLocalCORS(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("/healthz", s.handleHealthz)
	s.mux.HandleFunc("/api/overview", s.handleOverview)
	s.mux.HandleFunc("/api/config", s.handleConfig)
	s.mux.HandleFunc("/api/plugin/toggle", s.handlePluginToggle)
	s.mux.HandleFunc("/api/models/selection", s.handleModelSelection)
	s.mux.HandleFunc("/api/auth", s.handleAuth)
	s.mux.HandleFunc("/api/agents/lint", s.handleAgentsLint)
	s.mux.HandleFunc("/api/agents/distill", s.handleAgentsDistill)
	s.mux.HandleFunc("/api/policy/evaluate", s.handlePolicyEvaluate)
	s.mux.HandleFunc("/api/sessions/", s.handleSessionDetail)
	s.mux.HandleFunc("/api/t3/register", s.handleT3Register)

	staticFS := http.FileServer(http.FS(fs.FS(web.Assets)))
	s.mux.Handle("/", staticFS)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":      true,
		"name":    "t3code-unbound",
		"version": config.Version,
	})
}

func (s *Server) reconcileFromT3HiddenModels(rawModels []auth.ModelEntry) config.Config {
	cfg := s.engine.ConfigManager().Get()
	t3Hidden, hasPrefs := injector.GetT3HiddenModels(s.t3HomeDir)
	if !hasPrefs {
		return cfg
	}
	hiddenSet := make(map[string]bool, len(t3Hidden))
	for _, slug := range t3Hidden {
		hiddenSet[slug] = true
	}
	changed := false
	for _, m := range rawModels {
		isLow := m.Classification.BaseTier == tier.TierLower
		eligible := !isLow || cfg.ShowNonFrontier || cfg.IsModelSelected(m.RouteID, true) || m.RouteID == cfg.DefaultModel
		if !eligible {
			continue
		}
		wantSelected := !hiddenSet[m.RouteID]
		if cfg.IsModelSelected(m.RouteID, isLow) != wantSelected {
			_, _ = s.engine.ConfigManager().SetModelSelection(m.RouteID, wantSelected)
			changed = true
		}
	}
	if changed {
		cfg = s.engine.ConfigManager().Get()
	}
	return cfg
}

func (s *Server) buildOverviewPayload() map[string]interface{} {
	rawModels, providers := s.engine.AuthResolver().DiscoverCatalog(true)
	cfg := s.reconcileFromT3HiddenModels(rawModels)
	s.engine.QuotaReader().Configure(cfg.QuotaEnabled, cfg.QuotaBridgeURL, cfg.QuotaSnapshotPath)

	models := make([]ModelView, 0, len(rawModels))
	for _, m := range rawModels {
		isLow := m.Classification.BaseTier == tier.TierLower
		models = append(models, ModelView{
			ModelEntry: m,
			Selected:   cfg.IsModelSelected(m.RouteID, isLow),
		})
	}

	quotaSt := s.engine.QuotaReader().Fetch()
	sessions, _ := s.engine.ListSessions("")
	if len(sessions) > 30 {
		sessions = sessions[:30]
	}
	bwOK, bwPath := policy.ProbeBwrap()
	t3Exists, t3Enabled := injector.GetT3ProviderState(s.t3HomeDir)
	nowMS := time.Now().UnixMilli()

	payload := map[string]interface{}{
		"version":        config.Version,
		"apiPort":        config.DefaultBindPort,
		"fetchedAt":      nowMS,
		"bwrapAvailable": bwOK,
		"bwrapPath":      bwPath,
		"t3Registered":   t3Exists && t3Enabled,
		"t3Exists":       t3Exists,
		"t3Enabled":      t3Enabled,
		"config":         cfg,
		"providers":      providers,
		"models":         models,
		"quota":          quotaSt,
		"sessions":       sessions,
		"audit":          s.engine.RecentAuditEvents(40),
	}

	// Build privacy-redacted static snapshot for <clientDir>/t3-unbound-state.json (:3773 fallback)
	cfgSnap := cfg
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(cfgSnap.QuotaSnapshotPath, home) {
		cfgSnap.QuotaSnapshotPath = "~" + strings.TrimPrefix(cfgSnap.QuotaSnapshotPath, home)
	}
	clientSnap := map[string]interface{}{
		"version":        config.Version,
		"apiPort":        config.DefaultBindPort,
		"fetchedAt":      nowMS,
		"bwrapAvailable": bwOK,
		"t3Registered":   t3Exists && t3Enabled,
		"t3Exists":       t3Exists,
		"t3Enabled":      t3Enabled,
		"config":         cfgSnap,
		"providers":      providers,
		"models":         models,
		"quota":          quotaSt,
	}
	if rawSnap, err := json.Marshal(clientSnap); err == nil {
		injector.WriteClientStateSnapshot(s.t3HomeDir, rawSnap)
	}
	return payload
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSONReq(w, r, http.StatusOK, s.buildOverviewPayload())
}

func (s *Server) handlePluginToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg := s.engine.ConfigManager().Get()
	cfg.PluginEnabled = body.Enabled
	if err := s.engine.ConfigManager().Save(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := injector.SetT3ProviderEnabled(s.t3HomeDir, s.binaryPath, body.Enabled)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.syncACPCache()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":       true,
		"enabled":  res.Enabled,
		"overview": s.buildOverviewPayload(),
	})
}

func (s *Server) handleModelSelection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		RouteID    string `json:"routeId"`
		Selected   *bool  `json:"selected"`
		SetDefault bool   `json:"setDefault"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RouteID) == "" {
		writeErr(w, http.StatusBadRequest, "routeId is required")
		return
	}
	routeID := strings.TrimSpace(body.RouteID)
	if _, ok := s.engine.AuthResolver().FindModel(routeID); !ok {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("unknown model %q", routeID))
		return
	}

	if body.Selected != nil {
		if _, err := s.engine.ConfigManager().SetModelSelection(routeID, *body.Selected); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if body.SetDefault {
		cfg := s.engine.ConfigManager().Get()
		cfg.DefaultModel = routeID
		// Setting a model as default implicitly ensures it is selected
		_, _ = s.engine.ConfigManager().SetModelSelection(routeID, true)
		cfg = s.engine.ConfigManager().Get()
		cfg.DefaultModel = routeID
		_ = s.engine.ConfigManager().Save(cfg)
	}

	s.syncACPCache()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":       true,
		"overview": s.buildOverviewPayload(),
	})
}

func (s *Server) syncACPCache() {
	cfg := s.engine.ConfigManager().Get()
	rawModels, _ := s.engine.AuthResolver().DiscoverCatalog(true)
	var hiddenSlugs []string
	for _, m := range rawModels {
		isLow := m.Classification.BaseTier == tier.TierLower
		eligible := !isLow || cfg.ShowNonFrontier || cfg.IsModelSelected(m.RouteID, true) || m.RouteID == cfg.DefaultModel
		if !eligible {
			continue
		}
		if !cfg.IsModelSelected(m.RouteID, isLow) {
			hiddenSlugs = append(hiddenSlugs, m.RouteID)
		}
	}
	_ = injector.SetT3HiddenModels(s.t3HomeDir, hiddenSlugs)

	opts, active := acp.BuildModelOptionDescriptors(cfg, s.engine.AuthResolver(), cfg.DefaultModel)
	cur := cfg.DefaultModel
	if active != nil && (cur == "" || active.RouteID != cur) {
		cur = active.RouteID
	}
	injector.SyncT3ACPCacheModels(s.t3HomeDir, opts, cur)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var patch struct {
		DefaultModel       *string `json:"defaultModel"`
		DefaultEffort      *string `json:"defaultEffort"`
		ShowNonFrontier    *bool   `json:"showNonFrontier"`
		TrustACPWorkspaces *bool   `json:"trustAcpWorkspaces"`
		UseBwrapSandbox    *bool   `json:"useBwrapSandbox"`
		GateGitPush        *bool   `json:"gateGitPush"`
		StrictCredDeny     *bool   `json:"strictCredentialDeny"`
		QuotaEnabled       *bool   `json:"quotaEnabled"`
		QuotaBridgeURL     *string `json:"quotaBridgeUrl"`
	}
	if err := readJSONBody(r, &patch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg := s.engine.ConfigManager().Get()
	if patch.DefaultModel != nil {
		cfg.DefaultModel = strings.TrimSpace(*patch.DefaultModel)
	}
	if patch.DefaultEffort != nil {
		cfg.DefaultEffort = strings.TrimSpace(*patch.DefaultEffort)
	}
	if patch.ShowNonFrontier != nil {
		cfg.ShowNonFrontier = *patch.ShowNonFrontier
	}
	if patch.TrustACPWorkspaces != nil {
		cfg.TrustACPWorkspaces = *patch.TrustACPWorkspaces
	}
	if patch.UseBwrapSandbox != nil {
		cfg.UseBwrapSandbox = *patch.UseBwrapSandbox
	}
	if patch.GateGitPush != nil {
		cfg.GateGitPush = *patch.GateGitPush
	}
	if patch.StrictCredDeny != nil {
		cfg.StrictCredDeny = *patch.StrictCredDeny
	}
	if patch.QuotaEnabled != nil {
		cfg.QuotaEnabled = *patch.QuotaEnabled
	}
	if patch.QuotaBridgeURL != nil && strings.TrimSpace(*patch.QuotaBridgeURL) != "" {
		cfg.QuotaBridgeURL = strings.TrimSpace(*patch.QuotaBridgeURL)
	}

	if err := s.engine.ConfigManager().Save(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.engine.QuotaReader().Configure(cfg.QuotaEnabled, cfg.QuotaBridgeURL, cfg.QuotaSnapshotPath)
	s.syncACPCache()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":     true,
		"config": s.engine.ConfigManager().Get(),
	})
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Provider string `json:"provider"`
		APIKey   string `json:"apiKey"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	prov := strings.TrimSpace(body.Provider)
	switch prov {
	case "anthropic", "google", "openai", "opencode-go":
	default:
		writeErr(w, http.StatusBadRequest, "unsupported provider id")
		return
	}
	if err := s.engine.AuthResolver().SaveAPIKey(prov, body.APIKey); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.syncACPCache()
	_, providers := s.engine.AuthResolver().DiscoverCatalog(true)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":        true,
		"providers": providers,
	})
}

func (s *Server) handleAgentsLint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Content  string `json:"content"`
		RepoRoot string `json:"repoRoot"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	content := body.Content
	repoRoot := strings.TrimSpace(body.RepoRoot)
	if content == "" && repoRoot != "" {
		if raw, err := os.ReadFile(filepath.Join(repoRoot, "AGENTS.md")); err == nil {
			content = string(raw)
		}
	}
	report := agentsmd.Lint(content, repoRoot)
	var quarantined []agentsmd.QuarantinedFile
	if repoRoot != "" {
		quarantined = agentsmd.DiscoverLegacyFiles(repoRoot)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"report":      report,
		"content":     content,
		"quarantined": quarantined,
	})
}

func (s *Server) handleAgentsDistill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		RepoRoot string `json:"repoRoot"`
		Write    bool   `json:"write"`
	}
	if err := readJSONBody(r, &body); err != nil || strings.TrimSpace(body.RepoRoot) == "" {
		writeErr(w, http.StatusBadRequest, "repoRoot is required")
		return
	}
	repoRoot := filepath.Clean(strings.TrimSpace(body.RepoRoot))
	info, err := os.Stat(repoRoot)
	if err != nil || !info.IsDir() {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("directory not found: %s", repoRoot))
		return
	}
	out, err := agentsmd.DistillRepository(repoRoot)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	wrotePath := ""
	if body.Write {
		dst := filepath.Join(repoRoot, "AGENTS.md")
		if err := os.WriteFile(dst, []byte(out.Markdown), 0o644); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		wrotePath = dst
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"distilled": out,
		"wrotePath": wrotePath,
	})
}

func (s *Server) handlePolicyEvaluate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Command      string `json:"command"`
		WorktreeRoot string `json:"worktreeRoot"`
		PlanMode     bool   `json:"planMode"`
	}
	if err := readJSONBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wt := strings.TrimSpace(body.WorktreeRoot)
	if wt == "" {
		wt, _ = os.Getwd()
	}
	cfg := s.engine.ConfigManager().Get()
	sessDir := filepath.Join(s.engine.ConfigManager().HomeDir(), "sessions", "sim_preview")
	verdict := policy.Evaluate(body.Command, policy.EvalConfig{
		WorktreeRoot:     wt,
		SessionDir:       sessDir,
		SessionTmpDir:    filepath.Join(sessDir, "tmp"),
		GateGitPush:      cfg.GateGitPush,
		StrictCredDeny:   cfg.StrictCredDeny,
		PlanMode:         body.PlanMode,
		ProtectedDaemons: cfg.ProtectedDaemons,
		SelfHostDaemons:  cfg.SelfHostDaemons,
	})
	writeJSON(w, http.StatusOK, verdict)
}

func (s *Server) handleSessionDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	id = strings.Trim(id, "/")
	sess, err := s.engine.LoadSession(id, "", false)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	items := sess.Transcript().Items()
	type itemSummary struct {
		Index     int    `json:"index"`
		Role      string `json:"role"`
		CharCount int    `json:"charCount"`
		ToolName  string `json:"toolName,omitempty"`
		HasThink  bool   `json:"hasThinking"`
		Preview   string `json:"preview"`
	}
	summaries := make([]itemSummary, 0, len(items))
	for i, it := range items {
		prev := strings.TrimSpace(it.Text)
		if prev == "" && len(it.ToolCalls) > 0 {
			cmd, _ := it.ToolCalls[0].Arguments["command"].(string)
			prev = "$ " + cmd
		}
		prev = strings.Join(strings.Fields(prev), " ")
		if len(prev) > 140 {
			prev = prev[:137] + "..."
		}
		tn := it.ToolName
		if tn == "" && len(it.ToolCalls) > 0 {
			tn = it.ToolCalls[0].Name
		}
		summaries = append(summaries, itemSummary{
			Index:     i,
			Role:      it.Role,
			CharCount: len(it.Text) + len(it.Thinking),
			ToolName:  tn,
			HasThink:  it.Thinking != "",
			Preview:   prev,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"meta":            sess.Meta(),
		"transcriptBytes": sess.Transcript().ApproximateBytes(),
		"itemCount":       len(items),
		"items":           summaries,
	})
}

func (s *Server) handleT3Register(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	res, err := injector.RegisterT3Provider(s.t3HomeDir, s.binaryPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.syncACPCache()
	writeJSON(w, http.StatusOK, res)
}

const (
	CSRFHeaderName  = "X-Unbound-Request"
	CSRFHeaderValue = "1"
)

var (
	rfc1918Prefix10  = netip.MustParsePrefix("10.0.0.0/8")
	rfc1918Prefix172 = netip.MustParsePrefix("172.16.0.0/12")
	rfc1918Prefix192 = netip.MustParsePrefix("192.168.0.0/16")
	tailscaleCGNAT   = netip.MustParsePrefix("100.64.0.0/10")
	ipv6ULAPrefix    = netip.MustParsePrefix("fc00::/7")
)

func (s *Server) withLocalCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isPrivateOrLoopbackRemote(r.RemoteAddr) {
			http.Error(w, "forbidden: private/local network only", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if isAllowedLocalOrigin(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Content-Type, "+CSRFHeaderName)
			} else if r.Method == http.MethodOptions || strings.HasPrefix(r.URL.Path, "/api/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
				writeErr(w, http.StatusForbidden, "forbidden: untrusted origin")
				return
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
			if strings.TrimSpace(r.Header.Get(CSRFHeaderName)) != CSRFHeaderValue {
				writeErr(w, http.StatusForbidden, "forbidden: missing required "+CSRFHeaderName+" header")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// isAllowedLocalOrigin permits T3 Code running on localhost, loopback, RFC1918 private LAN,
// Tailscale CGNAT (100.64.0.0/10), or IPv6 ULA / Tailscale (fc00::/7).
func isAllowedLocalOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u == nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Opaque != "" || u.User != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if portStr := u.Port(); portStr != "" {
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 1 || p > 65535 {
			return false
		}
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return false
	}
	return isAllowedLocalAddr(addr)
}

func readJSONBody(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1024*1024))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, code int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeJSONReq is writeJSON with optional gzip encoding for larger JSON responses.
func writeJSONReq(w http.ResponseWriter, r *http.Request, code int, payload interface{}) {
	raw, err := json.Marshal(payload)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw = append(raw, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if len(raw) >= 1024 && r != nil && strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write(raw)
		_ = zw.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		w.WriteHeader(code)
		_, _ = w.Write(buf.Bytes())
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(code)
	_, _ = w.Write(raw)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]interface{}{
		"error": msg,
	})
}

func isAllowedLocalAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	if addr.Is4() {
		return rfc1918Prefix10.Contains(addr) ||
			rfc1918Prefix172.Contains(addr) ||
			rfc1918Prefix192.Contains(addr) ||
			tailscaleCGNAT.Contains(addr)
	}
	if addr.Is6() {
		return ipv6ULAPrefix.Contains(addr)
	}
	return false
}

func isPrivateOrLoopbackRemote(remoteAddr string) bool {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = strings.Trim(remoteAddr, "[]")
	}
	if idx := strings.IndexByte(host, '%'); idx >= 0 {
		host = host[:idx]
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return isAllowedLocalAddr(addr)
}
