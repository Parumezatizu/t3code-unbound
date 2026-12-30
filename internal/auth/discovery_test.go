package auth

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Parumezatizu/t3code-unbound/internal/config"
	"github.com/Parumezatizu/t3code-unbound/internal/tier"
)

func clearProviderEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"CODEX_HOME",
		"OPENCODE_GO_API_KEY",
		"OPENCODE_API_KEY",
		"ANTHROPIC_API_KEY",
		"ANTHROPIC_AUTH_TOKEN",
		"ANTHROPIC_OAUTH_TOKEN",
		"GEMINI_API_KEY",
		"GOOGLE_API_KEY",
		"OPENAI_API_KEY",
		"CUSTOM_GW_TOKEN",
	}
	for _, k := range keys {
		t.Setenv(k, "")
	}
}

func makeTestJWT(accountID string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]interface{}{
		"https://api.openai.com/auth": map[string]interface{}{
			"chatgpt_account_id": accountID,
		},
	})
	body := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return hdr + "." + body + ".sig"
}

func TestSaveAPIKeyPermissionsPrecedenceAndZeroSecretLeak(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	clearProviderEnv(t)

	ubHome := filepath.Join(fakeHome, ".unbound")
	cfgMgr, err := config.NewManager(ubHome)
	if err != nil {
		t.Fatal(err)
	}
	res := NewResolver(ubHome, cfgMgr)

	// 1. SaveAPIKey writes 0600 auth.json and deletes on empty value
	storedSecret := "sk-ant-stored-secret-112233"
	if err := res.SaveAPIKey("anthropic", "  "+storedSecret+"  "); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(ubHome, "auth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on auth.json, got %o", st.Mode().Perm())
	}

	cred, ok := res.ResolveCredential("anthropic")
	if !ok || cred.Token != storedSecret || cred.Source != "~/.unbound/auth.json" {
		t.Fatalf("unexpected resolved credential from auth.json: ok=%v cred=%+v", ok, cred)
	}

	// 2. Environment variable takes precedence over auth.json
	envSecret := "sk-ant-env-override-999"
	t.Setenv("ANTHROPIC_API_KEY", envSecret)
	credEnv, ok := res.ResolveCredential("anthropic")
	if !ok || credEnv.Token != envSecret || credEnv.Source != "env:ANTHROPIC_API_KEY" {
		t.Fatalf("expected env precedence, got ok=%v cred=%+v", ok, credEnv)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")

	// 3. Codex OAuth discovery from CODEX_HOME/auth.json + JWT account_id extraction
	codexDir := filepath.Join(fakeHome, ".codex")
	_ = os.MkdirAll(codexDir, 0o700)
	jwtTok := makeTestJWT("acct_jwt_extracted_42")
	_ = os.WriteFile(filepath.Join(codexDir, "auth.json"), []byte(`{"tokens":{"access_token":"`+jwtTok+`"}}`), 0o600)

	codexCred, ok := res.ResolveCredential("openai-codex")
	if !ok || codexCred.Token != jwtTok || codexCred.AccountID != "acct_jwt_extracted_42" || codexCred.Source != "~/.codex/auth.json" {
		t.Fatalf("unexpected codex OAuth resolution: ok=%v cred=%+v", ok, codexCred)
	}

	// 4. DiscoverCatalog tier filtering, ordering, and zero secret leak in ProviderStatus JSON
	frontierOnly, statuses := res.DiscoverCatalog(false)
	allModels, _ := res.DiscoverCatalog(true)
	if len(allModels) <= len(frontierOnly) {
		t.Fatalf("expected includeLower=true (%d) to return more models than includeLower=false (%d)", len(allModels), len(frontierOnly))
	}
	for _, m := range frontierOnly {
		if m.Classification.BaseTier == tier.TierLower {
			t.Fatalf("lower-tier model %q should be excluded when includeLower=false", m.RouteID)
		}
	}
	// Verify Frontier models sort ahead of Lower models
	sawLower := false
	for _, m := range allModels {
		if m.Classification.BaseTier == tier.TierLower {
			sawLower = true
		} else if sawLower && m.Classification.BaseTier == tier.TierFrontier {
			t.Fatalf("frontier model %q appeared after lower-tier model", m.RouteID)
		}
	}

	statusBytes, _ := json.Marshal(statuses)
	if strings.Contains(string(statusBytes), storedSecret) || strings.Contains(string(statusBytes), jwtTok) {
		t.Fatalf("raw secret leaked in ProviderStatus JSON: %s", string(statusBytes))
	}

	// 5. FindModel matches both full routeId and bare modelId, and key deletion clears provider
	if m, ok := res.FindModel("anthropic/claude-opus-5-5"); !ok || m.ModelID != "claude-opus-5-5" {
		t.Fatalf("FindModel by routeId failed: ok=%v m=%+v", ok, m)
	}
	if m, ok := res.FindModel("gpt-6.3-astra"); !ok || m.Provider != "openai-codex" {
		t.Fatalf("FindModel by bare modelId failed: ok=%v m=%+v", ok, m)
	}
	if err := res.SaveAPIKey("anthropic", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := res.ResolveCredential("anthropic"); ok {
		t.Fatalf("expected anthropic credential removed after empty SaveAPIKey")
	}
}

func TestParseDSHPatchYAMLAndCustomGatewayResolution(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	clearProviderEnv(t)

	patchYAML := `
# Sample DSH custom gateway patch
providers:
  local-vllm:
    baseUrl: "http://127.0.0.1:8000/v1"
    api: openai-completions
    apiKey: "${CUSTOM_GW_TOKEN}"
    models:
      - id: "qwen3.8-max"
        name: "Qwen 3.8 Max Local"
        contextWindow: 131072
        maxTokens: 32768
  ignored-incomplete:
    baseUrl: ""
`
	gateways := ParseDSHPatchYAML(patchYAML)
	if len(gateways) != 1 {
		t.Fatalf("expected 1 valid gateway parsed, got %d: %+v", len(gateways), gateways)
	}
	gw := gateways[0]
	if gw.ID != "local-vllm" || gw.BaseURL != "http://127.0.0.1:8000/v1" || gw.APIKeyEnv != "CUSTOM_GW_TOKEN" || len(gw.Models) != 1 {
		t.Fatalf("unexpected parsed gateway: %+v", gw)
	}
	if gw.Models[0].ContextWindow != 131072 || gw.Models[0].MaxTokens != 32768 {
		t.Fatalf("unexpected model limits: %+v", gw.Models[0])
	}

	// Verify ~/.dsh/profiles/acp/*.patch.yml auto-import + secret:// guard in .credentials.yaml
	dshAcpDir := filepath.Join(fakeHome, ".dsh", "profiles", "acp")
	_ = os.MkdirAll(dshAcpDir, 0o700)
	_ = os.WriteFile(filepath.Join(dshAcpDir, "local.patch.yml"), []byte(patchYAML), 0o600)
	_ = os.WriteFile(filepath.Join(fakeHome, ".dsh", ".credentials.yaml"), []byte(
		"OPENAI_API_KEY: \"secret://vault/openai\"\nGOOGLE_API_KEY: \"AIza-dsh-test-key\"\n",
	), 0o600)

	ubHome := filepath.Join(fakeHome, ".unbound")
	cfgMgr, err := config.NewManager(ubHome)
	if err != nil {
		t.Fatal(err)
	}
	res := NewResolver(ubHome, cfgMgr)

	// secret:// reference must NOT be treated as a usable raw API key
	if _, ok := res.ResolveCredential("openai"); ok {
		t.Fatalf("secret:// URI reference in .credentials.yaml must not resolve as a literal API key")
	}
	// Plain key in .credentials.yaml resolves cleanly
	if gCred, ok := res.ResolveCredential("google"); !ok || gCred.Token != "AIza-dsh-test-key" || gCred.Source != "~/.dsh/.credentials.yaml" {
		t.Fatalf("expected google credential from .credentials.yaml, got ok=%v cred=%+v", ok, gCred)
	}

	t.Setenv("CUSTOM_GW_TOKEN", "gw-tok-777")
	gwCred, ok := res.ResolveCredential("local-vllm")
	if !ok || gwCred.Token != "gw-tok-777" || gwCred.Source != "env:CUSTOM_GW_TOKEN" {
		t.Fatalf("expected custom gateway env token, got ok=%v cred=%+v", ok, gwCred)
	}
	if m, ok := res.FindModel("local-vllm/qwen3.8-max"); !ok || m.ContextWindow != 131072 {
		t.Fatalf("expected imported DSH gateway model in catalog, got ok=%v m=%+v", ok, m)
	}
}
