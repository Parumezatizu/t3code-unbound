package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	Version           = "0.1.0"
	DefaultBindHost   = "127.0.0.1"
	DefaultBindPort   = 18795
	DefaultQuotaURL   = "http://127.0.0.1:18793"
	DefaultTimeoutSec = 120
	MaxTimeoutSec     = 86400
	MaxToolOutputChar = 40000
)

type CustomGateway struct {
	ID            string            `json:"id"`
	DisplayName   string            `json:"displayName"`
	Protocol      string            `json:"protocol"` // "openai-completions", "openai-responses", "anthropic-messages", "google-generative-ai"
	BaseURL       string            `json:"baseUrl"`
	APIKeyEnv     string            `json:"apiKeyEnv,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Models        []GatewayModel    `json:"models,omitempty"`
	ContextWindow int               `json:"contextWindow,omitempty"`
}

type GatewayModel struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ContextWindow int      `json:"contextWindow,omitempty"`
	MaxTokens     int      `json:"maxTokens,omitempty"`
	Input         []string `json:"input,omitempty"` // ["text", "image"]
	Efforts       []string `json:"efforts,omitempty"`
}

type Config struct {
	SchemaVersion       int               `json:"schemaVersion"`
	PluginEnabled       bool              `json:"pluginEnabled"`                 // master switch synced with T3 Code Plugins tab
	DefaultModel        string            `json:"defaultModel,omitempty"`        // e.g. "openai-codex/gpt-6.3-astra"
	DefaultEffort       string            `json:"defaultEffort,omitempty"`       // default "high"
	ShowNonFrontier     bool              `json:"showNonFrontier"`               // false = hide lower-tier models unless explicitly enabled
	EnabledModels       []string          `json:"enabledModels,omitempty"`       // explicit allow-overrides (e.g. specific lower-tier models)
	DisabledModels      []string          `json:"disabledModels,omitempty"`      // routeIds hidden from Unbound's T3 Code model picker
	TrustACPWorkspaces  bool              `json:"trustAcpWorkspaces"`            // true = trust T3 Code ACP workspaces for AGENTS.md
	TrustedProjects     map[string]string `json:"trustedProjects,omitempty"`     // path -> "trusted" | "untrusted"
	UseBwrapSandbox     bool              `json:"useBwrapSandbox"`               // true = use bubblewrap on ALLOW runs when available
	GateGitPush         bool              `json:"gateGitPush"`                   // true = escalate git push via ACP permission
	StrictCredDeny      bool              `json:"strictCredentialDeny"`          // true = hard DENY credential file reads
	DefaultTimeoutSec   int               `json:"defaultTimeoutSec"`             // default 120
	ToolOutputMaxChars  int               `json:"toolOutputMaxChars"`            // default 40000
	QuotaEnabled        bool              `json:"quotaEnabled"`                  // true = auto-probe t3code-quota-plugin if present
	QuotaBridgeURL      string            `json:"quotaBridgeUrl,omitempty"`      // default http://127.0.0.1:18793
	QuotaSnapshotPath   string            `json:"quotaSnapshotPath,omitempty"`   // default ~/.t3/quota-plugin/snapshot.json
	ImportDSHGateways   bool              `json:"importDshGateways"`             // true = auto-import local gateways from ~/.dsh
	ProtectedDaemons    []string          `json:"protectedDaemons,omitempty"`    // systemd / daemon names protected from unapproved mutation
	SelfHostDaemons     []string          `json:"selfHostDaemons,omitempty"`     // hard-DENY stop/kill (e.g. t3code)
	TierOverrides       map[string]string `json:"tierOverrides,omitempty"`       // modelId -> "frontier" | "borderline" | "lower"
	CustomGateways      []CustomGateway   `json:"customGateways,omitempty"`      // user-defined OpenAI/Anthropic/Gemini gateways
	InjectT3SettingsTab bool              `json:"injectT3SettingsTab"`           // T3 Code Plugins + Agents/Models UI companion
}

func (c Config) IsModelSelected(routeID string, isLowerTier bool) bool {
	for _, d := range c.DisabledModels {
		if d == routeID {
			return false
		}
	}
	for _, e := range c.EnabledModels {
		if e == routeID {
			return true
		}
	}
	if isLowerTier && !c.ShowNonFrontier {
		return false
	}
	return true
}

func DefaultHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("UNBOUND_HOME")); env != "" {
		return expandHome(env)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".unbound"
	}
	return filepath.Join(h, ".unbound")
}

func DefaultT3HomeDir() string {
	if env := strings.TrimSpace(os.Getenv("T3CODE_HOME")); env != "" {
		return expandHome(env)
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return ".t3"
	}
	return filepath.Join(h, ".t3")
}

func Default() Config {
	t3Home := DefaultT3HomeDir()
	return Config{
		SchemaVersion:      1,
		PluginEnabled:      true,
		DefaultEffort:      "high",
		ShowNonFrontier:    false,
		EnabledModels:      []string{},
		DisabledModels:     []string{},
		TrustACPWorkspaces: true,
		TrustedProjects:    map[string]string{},
		UseBwrapSandbox:    true,
		GateGitPush:        true,
		StrictCredDeny:     false,
		DefaultTimeoutSec:  DefaultTimeoutSec,
		ToolOutputMaxChars: MaxToolOutputChar,
		QuotaEnabled:       true,
		QuotaBridgeURL:     envOr("UNBOUND_QUOTA_URL", DefaultQuotaURL),
		QuotaSnapshotPath:  envOr("UNBOUND_QUOTA_SNAPSHOT", filepath.Join(t3Home, "quota-plugin", "snapshot.json")),
		ImportDSHGateways:  true,
		ProtectedDaemons: []string{
			"t3code",
			"t3-unbound",
			"t3-quota-bridge",
			"t3-subagent-roster",
			"dsh-web",
			"note-ai-v2",
			"mcp-auth-proxy",
			"desktop-commander-bridge",
			"tailscaled",
			"sshd",
		},
		SelfHostDaemons:     []string{"t3code"},
		TierOverrides:       map[string]string{},
		CustomGateways:      []CustomGateway{},
		InjectT3SettingsTab: true,
	}
}

type Manager struct {
	mu      sync.RWMutex
	homeDir string
	cfg     Config
}

func NewManager(homeDir string) (*Manager, error) {
	if homeDir == "" {
		homeDir = DefaultHomeDir()
	}
	if err := os.MkdirAll(homeDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(homeDir, "sessions"), 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		homeDir: homeDir,
		cfg:     Default(),
	}
	_ = m.Reload()
	return m, nil
}

func (m *Manager) HomeDir() string {
	return m.homeDir
}

func (m *Manager) ConfigPath() string {
	return filepath.Join(m.homeDir, "config.json")
}

func (m *Manager) Get() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneConfig(m.cfg)
}

func (m *Manager) Reload() error {
	raw, err := os.ReadFile(m.ConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return m.Save(m.Get())
		}
		return err
	}
	base := Default()
	if err := json.Unmarshal(raw, &base); err != nil {
		return err
	}
	normalize(&base)
	m.mu.Lock()
	m.cfg = base
	m.mu.Unlock()
	return nil
}

func (m *Manager) Save(next Config) error {
	normalize(&next)
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(m.ConfigPath(), append(data, '\n'), 0o600); err != nil {
		return err
	}
	m.mu.Lock()
	m.cfg = next
	m.mu.Unlock()
	return nil
}

func (m *Manager) SetModelSelection(routeID string, enabled bool) (Config, error) {
	cfg := m.Get()
	routeID = strings.TrimSpace(routeID)
	if routeID == "" {
		return cfg, nil
	}
	cfg.DisabledModels = removeStr(cfg.DisabledModels, routeID)
	cfg.EnabledModels = removeStr(cfg.EnabledModels, routeID)
	if enabled {
		cfg.EnabledModels = append(cfg.EnabledModels, routeID)
	} else {
		cfg.DisabledModels = append(cfg.DisabledModels, routeID)
	}
	err := m.Save(cfg)
	return m.Get(), err
}

func (m *Manager) IsProjectTrusted(dir string, isACP bool) bool {
	cfg := m.Get()
	if isACP && cfg.TrustACPWorkspaces {
		return true
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	for k, v := range cfg.TrustedProjects {
		if v != "trusted" {
			continue
		}
		cleanK := filepath.Clean(expandHome(k))
		if abs == cleanK || strings.HasPrefix(abs, cleanK+string(filepath.Separator)) {
			return true
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		fhCfg := filepath.Join(h, ".freehand", "config.json")
		if raw, err := os.ReadFile(fhCfg); err == nil {
			var parsed struct {
				Projects map[string]string `json:"projects"`
			}
			if json.Unmarshal(raw, &parsed) == nil {
				for k, v := range parsed.Projects {
					if v != "trusted" {
						continue
					}
					cleanK := filepath.Clean(expandHome(k))
					if abs == cleanK || strings.HasPrefix(abs, cleanK+string(filepath.Separator)) {
						return true
					}
				}
			}
		}
	}
	return false
}

func normalize(c *Config) {
	if c.SchemaVersion <= 0 {
		c.SchemaVersion = 1
	}
	if c.DefaultEffort == "" {
		c.DefaultEffort = "high"
	}
	if c.DefaultTimeoutSec <= 0 || c.DefaultTimeoutSec > MaxTimeoutSec {
		c.DefaultTimeoutSec = DefaultTimeoutSec
	}
	if c.ToolOutputMaxChars < 4000 {
		c.ToolOutputMaxChars = MaxToolOutputChar
	}
	if c.QuotaBridgeURL == "" {
		c.QuotaBridgeURL = DefaultQuotaURL
	}
	if c.TrustedProjects == nil {
		c.TrustedProjects = map[string]string{}
	}
	if c.TierOverrides == nil {
		c.TierOverrides = map[string]string{}
	}
	if c.EnabledModels == nil {
		c.EnabledModels = []string{}
	}
	if c.DisabledModels == nil {
		c.DisabledModels = []string{}
	}
	if len(c.ProtectedDaemons) == 0 {
		c.ProtectedDaemons = Default().ProtectedDaemons
	}
	if len(c.SelfHostDaemons) == 0 {
		c.SelfHostDaemons = []string{"t3code"}
	}
}

func removeStr(list []string, target string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}

func cloneConfig(c Config) Config {
	raw, _ := json.Marshal(c)
	var out Config
	_ = json.Unmarshal(raw, &out)
	normalize(&out)
	return out
}

func writeAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".cfg-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, dst)
}

func expandHome(p string) string {
	if p == "~" {
		if h, err := os.UserHomeDir(); err == nil {
			return h
		}
	}
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}
