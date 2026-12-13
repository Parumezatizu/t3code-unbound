package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/tier"
)

type Protocol string

const (
	ProtoCodexResponses    Protocol = "openai-codex-responses"
	ProtoOpenAIResponses   Protocol = "openai-responses"
	ProtoOpenAICompletions Protocol = "openai-completions"
	ProtoAnthropicMessages Protocol = "anthropic-messages"
	ProtoGoogleGemini      Protocol = "google-generative-ai"
)

type ResolvedCredential struct {
	Provider  string            // "openai-codex", "opencode-go", "anthropic", "google", "openai", or custom
	Token     string            // never serialized to JSON
	AccountID string            // for Codex ChatGPT-Account-Id
	Source    string            // human-readable sanitized source label, e.g. "~/.codex/auth.json"
	Headers   map[string]string // extra static headers
}

type ProviderStatus struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Configured  bool   `json:"configured"`
	Source      string `json:"source"` // sanitized source description (zero secrets)
	ModelCount  int    `json:"modelCount"`
}

type ModelEntry struct {
	RouteID        string              `json:"routeId"`        // "<provider>/<model>"
	Provider       string              `json:"provider"`       // e.g. "openai-codex"
	ProviderLabel  string              `json:"providerLabel"`  // e.g. "Codex"
	ModelID        string              `json:"modelId"`        // e.g. "gpt-6.3-astra"
	DisplayName    string              `json:"displayName"`    // e.g. "GPT-6.3-Astra · Codex"
	Protocol       Protocol            `json:"protocol"`       // wire protocol
	BaseURL        string              `json:"baseUrl"`        // endpoint base URL
	ContextWindow  int                 `json:"contextWindow"`  // max input context tokens
	MaxTokens      int                 `json:"maxTokens"`      // max output tokens
	SupportsImages bool                `json:"supportsImages"` // vision support
	Efforts        []string            `json:"efforts"`        // supported reasoning efforts
	DefaultEffort  string              `json:"defaultEffort"`  // default effort (high/xhigh)
	Classification tier.Classification `json:"classification"`
}

type Resolver struct {
	homeDir string
	cfgMgr  *config.Manager
}

func NewResolver(homeDir string, cfgMgr *config.Manager) *Resolver {
	return &Resolver{
		homeDir: homeDir,
		cfgMgr:  cfgMgr,
	}
}

// SaveAPIKey stores a user-supplied API key in ~/.unbound/auth.json (0600).
func (r *Resolver) SaveAPIKey(provider, key string) error {
	authPath := filepath.Join(r.homeDir, "auth.json")
	store := map[string]string{}
	if raw, err := os.ReadFile(authPath); err == nil {
		_ = json.Unmarshal(raw, &store)
	}
	if strings.TrimSpace(key) == "" {
		delete(store, provider)
	} else {
		store[provider] = strings.TrimSpace(key)
	}
	if err := os.MkdirAll(r.homeDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(authPath, append(data, '\n'), 0o600)
}

func (r *Resolver) loadLocalAuthJSON() map[string]string {
	authPath := filepath.Join(r.homeDir, "auth.json")
	store := map[string]string{}
	if raw, err := os.ReadFile(authPath); err == nil {
		_ = json.Unmarshal(raw, &store)
	}
	return store
}

// ResolveCredential resolves the active credential for a provider route without exposing secrets.
func (r *Resolver) ResolveCredential(provider string) (ResolvedCredential, bool) {
	localStore := r.loadLocalAuthJSON()
	dshRefs, dshCodexTok, dshCodexAcc := parseDSHCredentialsYAML()

	switch provider {
	case "openai-codex":
		if tok, acc, src := probeCodexOAuth(dshCodexTok, dshCodexAcc); tok != "" {
			if acc == "" {
				acc = extractChatGPTAccountID(tok)
			}
			return ResolvedCredential{
				Provider:  "openai-codex",
				Token:     tok,
				AccountID: acc,
				Source:    src,
			}, true
		}
		return ResolvedCredential{}, false

	case "opencode-go":
		for _, envName := range []string{"OPENCODE_GO_API_KEY", "OPENCODE_API_KEY"} {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return ResolvedCredential{Provider: "opencode-go", Token: v, Source: "env:" + envName}, true
			}
		}
		if v := strings.TrimSpace(localStore["opencode-go"]); v != "" {
			return ResolvedCredential{Provider: "opencode-go", Token: v, Source: "~/.unbound/auth.json"}, true
		}
		if v := strings.TrimSpace(dshRefs["OPENCODE_GO_API_KEY"]); v != "" && !strings.HasPrefix(v, "secret://") {
			return ResolvedCredential{Provider: "opencode-go", Token: v, Source: "~/.dsh/.credentials.yaml"}, true
		}
		if v := probeOpenCodeSQLite(); v != "" {
			return ResolvedCredential{Provider: "opencode-go", Token: v, Source: "opencode.db"}, true
		}
		return ResolvedCredential{}, false

	case "anthropic":
		for _, envName := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_OAUTH_TOKEN"} {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return ResolvedCredential{Provider: "anthropic", Token: v, Source: "env:" + envName}, true
			}
		}
		if v := strings.TrimSpace(localStore["anthropic"]); v != "" {
			return ResolvedCredential{Provider: "anthropic", Token: v, Source: "~/.unbound/auth.json"}, true
		}
		if v := strings.TrimSpace(dshRefs["ANTHROPIC_API_KEY"]); v != "" && !strings.HasPrefix(v, "secret://") {
			return ResolvedCredential{Provider: "anthropic", Token: v, Source: "~/.dsh/.credentials.yaml"}, true
		}
		return ResolvedCredential{}, false

	case "google":
		for _, envName := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"} {
			if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
				return ResolvedCredential{Provider: "google", Token: v, Source: "env:" + envName}, true
			}
		}
		if v := strings.TrimSpace(localStore["google"]); v != "" {
			return ResolvedCredential{Provider: "google", Token: v, Source: "~/.unbound/auth.json"}, true
		}
		for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"} {
			if v := strings.TrimSpace(dshRefs[k]); v != "" && !strings.HasPrefix(v, "secret://") {
				return ResolvedCredential{Provider: "google", Token: v, Source: "~/.dsh/.credentials.yaml"}, true
			}
		}
		return ResolvedCredential{}, false

	case "openai":
		if v := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); v != "" {
			return ResolvedCredential{Provider: "openai", Token: v, Source: "env:OPENAI_API_KEY"}, true
		}
		if v := strings.TrimSpace(localStore["openai"]); v != "" {
			return ResolvedCredential{Provider: "openai", Token: v, Source: "~/.unbound/auth.json"}, true
		}
		if v := strings.TrimSpace(dshRefs["OPENAI_API_KEY"]); v != "" && !strings.HasPrefix(v, "secret://") {
			return ResolvedCredential{Provider: "openai", Token: v, Source: "~/.dsh/.credentials.yaml"}, true
		}
		return ResolvedCredential{}, false
	}

	// Custom gateways (configured or imported from DSH)
	for _, gw := range r.effectiveGateways() {
		if gw.ID != provider {
			continue
		}
		tok := ""
		src := "local-gateway"
		if gw.APIKeyEnv != "" {
			if v := strings.TrimSpace(os.Getenv(gw.APIKeyEnv)); v != "" {
				tok = v
				src = "env:" + gw.APIKeyEnv
			} else if v := strings.TrimSpace(dshRefs[gw.APIKeyEnv]); v != "" && !strings.HasPrefix(v, "secret://") {
				tok = v
				src = "~/.dsh/.credentials.yaml"
			}
		}
		if v := strings.TrimSpace(localStore[gw.ID]); v != "" {
			tok = v
			src = "~/.unbound/auth.json"
		}
		return ResolvedCredential{
			Provider: gw.ID,
			Token:    tok,
			Source:   src,
			Headers:  gw.Headers,
		}, true
	}

	return ResolvedCredential{}, false
}

// DiscoverCatalog returns all serviceable models (filtered to frontier/borderline unless includeLower is true)
// and sanitized provider statuses.
func (r *Resolver) DiscoverCatalog(includeLower bool) ([]ModelEntry, []ProviderStatus) {
	cfg := r.cfgMgr.Get()
	var allModels []ModelEntry
	var statuses []ProviderStatus

	addProvider := func(id, label string, candidates []ModelEntry) {
		cred, ok := r.ResolveCredential(id)
		st := ProviderStatus{
			ID:          id,
			DisplayName: label,
			Configured:  ok,
			Source:      "—",
		}
		if ok {
			st.Source = cred.Source
			for _, m := range candidates {
				cls := tier.Classify(m.ModelID, m.DefaultEffort, cfg.TierOverrides)
				m.Classification = cls
				if !includeLower && cls.BaseTier == tier.TierLower {
					continue
				}
				allModels = append(allModels, m)
				st.ModelCount++
			}
		}
		statuses = append(statuses, st)
	}

	// 1. Codex Subscription (ChatGPT Plus / Pro BYOS)
	addProvider("openai-codex", "Codex (ChatGPT Subscription)", []ModelEntry{
		makeEntry("openai-codex", "Codex", "gpt-6.3-astra", "GPT-6.3-Astra", ProtoCodexResponses, "https://chatgpt.com/backend-api", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
		makeEntry("openai-codex", "Codex", "gpt-6.2-astra", "GPT-6.2-Astra", ProtoCodexResponses, "https://chatgpt.com/backend-api", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
		makeEntry("openai-codex", "Codex", "gpt-6-astra", "GPT-6-Astra", ProtoCodexResponses, "https://chatgpt.com/backend-api", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
		makeEntry("openai-codex", "Codex", "gpt-6.1-terra", "GPT-6.1-Terra", ProtoCodexResponses, "https://chatgpt.com/backend-api", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
		makeEntry("openai-codex", "Codex", "gpt-6.2-sol", "GPT-6.2-Sol", ProtoCodexResponses, "https://chatgpt.com/backend-api", 500000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "medium"),
		makeEntry("openai-codex", "Codex", "gpt-6-luna", "GPT-6-Luna", ProtoCodexResponses, "https://chatgpt.com/backend-api", 272000, 128000, true, []string{"low", "medium", "high"}, "medium"),
	})

	// 2. Anthropic API
	addProvider("anthropic", "Anthropic", []ModelEntry{
		makeEntry("anthropic", "Anthropic", "claude-opus-5-5", "Claude Opus 5.5", ProtoAnthropicMessages, "https://api.anthropic.com", 1000000, 128000, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("anthropic", "Anthropic", "claude-fable-5", "Claude Fable 5", ProtoAnthropicMessages, "https://api.anthropic.com", 1000000, 128000, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("anthropic", "Anthropic", "claude-sonnet-5-5", "Claude Sonnet 5.5", ProtoAnthropicMessages, "https://api.anthropic.com", 1000000, 128000, true, []string{"low", "medium", "high"}, "medium"),
	})

	// 3. Google Gemini API
	addProvider("google", "Google Gemini", []ModelEntry{
		makeEntry("google", "Google", "gemini-4-carbon", "Gemini 4 Carbon", ProtoGoogleGemini, "https://generativelanguage.googleapis.com/v1beta", 1048576, 65536, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("google", "Google", "gemini-4-neon", "Gemini 4 Neon", ProtoGoogleGemini, "https://generativelanguage.googleapis.com/v1beta", 1048576, 65536, true, []string{"low", "medium", "high", "xhigh"}, "high"),
		makeEntry("google", "Google", "gemini-3.1-pro-preview", "Gemini 3.1 Pro", ProtoGoogleGemini, "https://generativelanguage.googleapis.com/v1beta", 1048576, 65536, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("google", "Google", "gemini-3.8-flash", "Gemini 3.8 Flash", ProtoGoogleGemini, "https://generativelanguage.googleapis.com/v1beta", 1048576, 65536, true, []string{"low", "medium", "high"}, "medium"),
	})

	// 4. OpenCode Go Subscription (BYOS)
	addProvider("opencode-go", "OpenCode Go", []ModelEntry{
		makeEntry("opencode-go", "OpenCode Go", "qwen3.8-max", "Qwen3.8 Max", ProtoAnthropicMessages, "https://opencode.ai/inference/go", 1000000, 131072, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("opencode-go", "OpenCode Go", "mimo-v2.6-pro", "MiMo-V2.6-Pro", ProtoOpenAICompletions, "https://opencode.ai/inference/go/v1", 1048576, 131072, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("opencode-go", "OpenCode Go", "grok-4.7", "Grok 4.7", ProtoOpenAIResponses, "https://opencode.ai/inference/go/v1", 500000, 131072, true, []string{"low", "medium", "high", "xhigh"}, "xhigh"),
		makeEntry("opencode-go", "OpenCode Go", "kimi-k3", "Kimi K3", ProtoOpenAICompletions, "https://opencode.ai/inference/go/v1", 1048576, 131072, true, []string{"max"}, "max"),
		makeEntry("opencode-go", "OpenCode Go", "deepseek-v4-pro", "DeepSeek V4 Pro", ProtoOpenAICompletions, "https://opencode.ai/inference/go/v1", 1000000, 131072, false, []string{"high", "max"}, "high"),
		makeEntry("opencode-go", "OpenCode Go", "gemini-4-argon-contributor", "Gemini 4 Argon", ProtoGoogleGemini, "https://opencode.ai/inference/go/v1", 1048576, 65536, true, []string{"low", "medium", "high"}, "high"),
		makeEntry("opencode-go", "OpenCode Go", "glm-5.3", "GLM-5.3", ProtoOpenAICompletions, "https://opencode.ai/inference/go/v1", 1000000, 131072, false, []string{"low", "high", "max"}, "high"),
		makeEntry("opencode-go", "OpenCode Go", "deepseek-v4.1-flash", "DeepSeek V4.1 Flash", ProtoOpenAICompletions, "https://opencode.ai/inference/go/v1", 1000000, 131072, true, []string{"low", "medium", "high", "max"}, "medium"),
	})

	// 5. OpenAI API Direct
	addProvider("openai", "OpenAI API", []ModelEntry{
		makeEntry("openai", "OpenAI", "gpt-6.3-astra", "GPT-6.3-Astra", ProtoOpenAIResponses, "https://api.openai.com/v1", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
		makeEntry("openai", "OpenAI", "gpt-6-astra", "GPT-6-Astra", ProtoOpenAIResponses, "https://api.openai.com/v1", 272000, 128000, true, []string{"low", "medium", "high", "xhigh", "max"}, "high"),
	})

	// 6. Custom & DSH Imported Gateways
	for _, gw := range r.effectiveGateways() {
		proto := Protocol(gw.Protocol)
		if proto == "" {
			proto = ProtoOpenAICompletions
		}
		var gwModels []ModelEntry
		for _, gm := range gw.Models {
			ctxWin := gm.ContextWindow
			if ctxWin <= 0 {
				ctxWin = gw.ContextWindow
			}
			if ctxWin <= 0 {
				ctxWin = 262144
			}
			maxTok := gm.MaxTokens
			if maxTok <= 0 {
				maxTok = 65536
			}
			hasImg := false
			for _, in := range gm.Input {
				if in == "image" {
					hasImg = true
				}
			}
			efforts := gm.Efforts
			if len(efforts) == 0 {
				efforts = []string{"low", "medium", "high"}
			}
			name := gm.Name
			if name == "" {
				name = gm.ID
			}
			gwModels = append(gwModels, makeEntry(gw.ID, gw.DisplayName, gm.ID, name, proto, gw.BaseURL, ctxWin, maxTok, hasImg, efforts, "high"))
		}
		addProvider(gw.ID, gw.DisplayName, gwModels)
	}

	// Sort: Frontier first, then Borderline, then Lower
	tierRank := map[tier.Tier]int{
		tier.TierFrontier:   0,
		tier.TierBorderline: 1,
		tier.TierLower:      2,
	}
	sort.SliceStable(allModels, func(i, j int) bool {
		ri := tierRank[allModels[i].Classification.BaseTier]
		rj := tierRank[allModels[j].Classification.BaseTier]
		if ri != rj {
			return ri < rj
		}
		return false
	})

	return allModels, statuses
}

func (r *Resolver) FindModel(routeID string) (ModelEntry, bool) {
	models, _ := r.DiscoverCatalog(true)
	for _, m := range models {
		if m.RouteID == routeID || m.ModelID == routeID {
			return m, true
		}
	}
	return ModelEntry{}, false
}

func makeEntry(prov, provLabel, modelID, name string, proto Protocol, baseURL string, ctxWin, maxTok int, img bool, efforts []string, defEffort string) ModelEntry {
	return ModelEntry{
		RouteID:        prov + "/" + modelID,
		Provider:       prov,
		ProviderLabel:  provLabel,
		ModelID:        modelID,
		DisplayName:    name + " · " + provLabel,
		Protocol:       proto,
		BaseURL:        baseURL,
		ContextWindow:  ctxWin,
		MaxTokens:      maxTok,
		SupportsImages: img,
		Efforts:        efforts,
		DefaultEffort:  defEffort,
	}
}

func (r *Resolver) effectiveGateways() []config.CustomGateway {
	cfg := r.cfgMgr.Get()
	out := append([]config.CustomGateway{}, cfg.CustomGateways...)
	seen := map[string]bool{}
	for _, g := range out {
		seen[g.ID] = true
	}
	if cfg.ImportDSHGateways {
		for _, g := range parseDSHCustomGateways() {
			if !seen[g.ID] {
				out = append(out, g)
				seen[g.ID] = true
			}
		}
	}
	return out
}

func probeCodexOAuth(dshTok, dshAcc string) (token, accountID, source string) {
	codexHome := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexHome == "" {
		if h, err := os.UserHomeDir(); err == nil {
			codexHome = filepath.Join(h, ".codex")
		}
	}
	if codexHome != "" {
		authFile := filepath.Join(codexHome, "auth.json")
		if raw, err := os.ReadFile(authFile); err == nil {
			var parsed struct {
				Tokens struct {
					AccessToken string `json:"access_token"`
					AccountID   string `json:"account_id"`
				} `json:"tokens"`
			}
			if json.Unmarshal(raw, &parsed) == nil && strings.TrimSpace(parsed.Tokens.AccessToken) != "" {
				return strings.TrimSpace(parsed.Tokens.AccessToken), strings.TrimSpace(parsed.Tokens.AccountID), "~/.codex/auth.json"
			}
		}
	}
	if dshTok != "" {
		return dshTok, dshAcc, "~/.dsh/.credentials.yaml"
	}
	return "", "", ""
}

func extractChatGPTAccountID(jwtTok string) string {
	parts := strings.Split(jwtTok, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]interface{}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	if authObj, ok := claims["https://api.openai.com/auth"].(map[string]interface{}); ok {
		if acc, ok := authObj["chatgpt_account_id"].(string); ok {
			return acc
		}
	}
	return ""
}

var yamlKVRE = regexp.MustCompile(`^\s*([A-Za-z0-9_]+):\s*['"]?([^'"\s#]+)['"]?\s*$`)

func parseDSHCredentialsYAML() (refs map[string]string, codexToken, codexAccountID string) {
	refs = map[string]string{}
	h, err := os.UserHomeDir()
	if err != nil {
		return refs, "", ""
	}
	p := filepath.Join(h, ".dsh", ".credentials.yaml")
	rawBytes, err := os.ReadFile(p)
	if err != nil {
		return refs, "", ""
	}
	lines := strings.Split(string(rawBytes), "\n")
	for _, line := range lines {
		if m := yamlKVRE.FindStringSubmatch(line); len(m) == 3 {
			k, v := m[1], m[2]
			switch k {
			case "OPENCODE_GO_API_KEY", "GOOGLE_API_KEY", "GEMINI_API_KEY", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "QWEN4_API_KEY", "QWEN4_LOCAL_API_KEY":
				if refs[k] == "" {
					refs[k] = v
				}
			case "accessToken", "access_token":
				if codexToken == "" && len(v) > 30 {
					codexToken = v
				}
			case "accountId", "account_id":
				if codexAccountID == "" && len(v) > 8 {
					codexAccountID = v
				}
			}
		}
	}
	return refs, codexToken, codexAccountID
}

func probeOpenCodeSQLite() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dbPath := filepath.Join(h, ".local", "share", "opencode", "opencode.db")
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()

	if sqBin, err := exec.LookPath("sqlite3"); err == nil {
		cmd := exec.CommandContext(ctx, sqBin, "-readonly", dbPath,
			"SELECT value FROM credential WHERE integration_id IN ('opencode','opencode-go') AND active=1 LIMIT 1;")
		if out, err := cmd.Output(); err == nil {
			if tok := extractKeyFromSQLiteRow(strings.TrimSpace(string(out))); tok != "" {
				return tok
			}
		}
	}
	if pyBin, err := exec.LookPath("python3"); err == nil {
		script := `import json, sqlite3, sys
con = sqlite3.connect("file:" + sys.argv[1] + "?mode=ro", uri=True)
rows = con.execute("SELECT value FROM credential WHERE integration_id IN ('opencode','opencode-go') AND active=1").fetchall()
for (v,) in rows:
    if not v: continue
    try:
        d = json.loads(v)
        if isinstance(d, dict):
            for k in ("key","apiKey","access","token"):
                if isinstance(d.get(k), str) and d[k]:
                    print(d[k]); sys.exit(0)
        elif isinstance(d, str) and d:
            print(d); sys.exit(0)
    except Exception:
        print(v); sys.exit(0)
`
		cmd := exec.CommandContext(ctx, pyBin, "-c", script, dbPath)
		if out, err := cmd.Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func extractKeyFromSQLiteRow(val string) string {
	if val == "" {
		return ""
	}
	var obj map[string]interface{}
	if json.Unmarshal([]byte(val), &obj) == nil {
		for _, k := range []string{"key", "apiKey", "access", "token"} {
			if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return strings.Trim(val, `"'`)
}

// parseDSHCustomGateways dynamically imports OpenAI/Anthropic-compatible custom gateways
// defined under ~/.dsh/profiles/acp/*.patch.yml without hardcoding any host addresses or reading secrets.
func parseDSHCustomGateways() []config.CustomGateway {
	h, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	matches, err := filepath.Glob(filepath.Join(h, ".dsh", "profiles", "acp", "*.patch.yml"))
	if err != nil || len(matches) == 0 {
		return nil
	}
	var out []config.CustomGateway
	for _, path := range matches {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		out = append(out, ParseDSHPatchYAML(string(raw))...)
	}
	return out
}

// ParseDSHPatchYAML extracts custom provider blocks (`providers: <id>: baseUrl: ... models: ...`) from a DSH patch YAML file.
func ParseDSHPatchYAML(text string) []config.CustomGateway {
	lines := strings.Split(text, "\n")
	var out []config.CustomGateway

	inProviders := false
	providersIndent := -1
	var cur *config.CustomGateway
	var curModel *config.GatewayModel
	providerIndent := -1

	flushModel := func() {
		if cur != nil && curModel != nil && curModel.ID != "" {
			if curModel.Name == "" {
				curModel.Name = curModel.ID
			}
			cur.Models = append(cur.Models, *curModel)
		}
		curModel = nil
	}
	flushGateway := func() {
		flushModel()
		if cur != nil && cur.ID != "" && cur.BaseURL != "" && len(cur.Models) > 0 {
			if cur.DisplayName == "" {
				cur.DisplayName = cur.ID
			}
			if cur.Protocol == "" {
				cur.Protocol = string(ProtoOpenAICompletions)
			}
			out = append(out, *cur)
		}
		cur = nil
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " "))

		if strings.HasPrefix(trimmed, "providers:") {
			flushGateway()
			inProviders = true
			providersIndent = indent
			providerIndent = -1
			continue
		}
		if !inProviders {
			continue
		}
		if indent <= providersIndent {
			flushGateway()
			inProviders = false
			continue
		}

		// Detect provider key directly inside `providers:`
		if strings.HasSuffix(trimmed, ":") && !strings.HasPrefix(trimmed, "-") &&
			(providerIndent == -1 || indent == providerIndent) &&
			trimmed != "models:" && trimmed != "headers:" && trimmed != "compat:" && trimmed != "cost:" {
			flushGateway()
			providerIndent = indent
			id := strings.TrimSuffix(trimmed, ":")
			cur = &config.CustomGateway{
				ID:          id,
				DisplayName: id,
			}
			continue
		}
		if cur == nil {
			continue
		}

		if strings.HasPrefix(trimmed, "- id:") {
			flushModel()
			val := cleanYAMLScalar(strings.TrimPrefix(trimmed, "- id:"))
			curModel = &config.GatewayModel{ID: val}
			continue
		}

		colonIdx := strings.IndexByte(trimmed, ':')
		if colonIdx <= 0 {
			continue
		}
		k := strings.TrimSpace(trimmed[:colonIdx])
		v := cleanYAMLScalar(trimmed[colonIdx+1:])

		if curModel != nil {
			switch k {
			case "name":
				curModel.Name = v
			case "contextWindow":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					curModel.ContextWindow = n
				}
			case "maxTokens":
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					curModel.MaxTokens = n
				}
			}
			continue
		}

		switch k {
		case "baseUrl":
			cur.BaseURL = v
		case "api":
			switch v {
			case "openai-completions", "openai-responses", "anthropic-messages", "google-generative-ai":
				cur.Protocol = v
			}
		case "apiKey":
			if strings.HasPrefix(v, "${") && strings.HasSuffix(v, "}") {
				cur.APIKeyEnv = strings.TrimSuffix(strings.TrimPrefix(v, "${"), "}")
			} else if !strings.Contains(v, "secret://") && regexp.MustCompile(`^[A-Z][A-Z0-9_]+$`).MatchString(v) {
				cur.APIKeyEnv = v
			}
		}
	}
	flushGateway()
	return out
}

func cleanYAMLScalar(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, " #"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return strings.Trim(s, `"'`)
}
