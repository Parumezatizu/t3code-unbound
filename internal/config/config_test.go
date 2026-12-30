package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagerLifecycleNormalizationAndModelSelection(t *testing.T) {
	home := t.TempDir()
	mgr, err := NewManager(home)
	if err != nil {
		t.Fatal(err)
	}

	// Verify config.json created with 0600 permissions
	st, err := os.Stat(mgr.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on config.json, got %o", st.Mode().Perm())
	}

	// Verify out-of-range fields normalize cleanly on Save & Reload
	bad := mgr.Get()
	bad.SchemaVersion = 0
	bad.DefaultEffort = ""
	bad.DefaultTimeoutSec = -10
	bad.ToolOutputMaxChars = 50
	bad.QuotaBridgeURL = ""
	bad.ProtectedDaemons = nil
	bad.SelfHostDaemons = nil
	if err := mgr.Save(bad); err != nil {
		t.Fatal(err)
	}

	got := mgr.Get()
	if got.SchemaVersion != 1 || got.DefaultEffort != "high" ||
		got.DefaultTimeoutSec != DefaultTimeoutSec || got.ToolOutputMaxChars != MaxToolOutputChar ||
		got.QuotaBridgeURL != DefaultQuotaURL || len(got.ProtectedDaemons) == 0 || len(got.SelfHostDaemons) == 0 {
		t.Fatalf("normalization failed: %+v", got)
	}

	// Model selection logic: frontier selected by default, lower-tier unselected unless ShowNonFrontier or explicitly enabled
	if !got.IsModelSelected("anthropic/claude-opus-5-5", false) {
		t.Fatalf("expected frontier model selected by default")
	}
	if got.IsModelSelected("anthropic/claude-sonnet-5-5", true) {
		t.Fatalf("expected lower-tier model unselected by default when ShowNonFrontier=false")
	}

	// Explicitly enable lower-tier model and disable frontier model
	if _, err := mgr.SetModelSelection("anthropic/claude-sonnet-5-5", true); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SetModelSelection("anthropic/claude-opus-5-5", false); err != nil {
		t.Fatal(err)
	}

	// Reload from disk into a fresh Manager instance to verify persistence
	mgr2, err := NewManager(home)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := mgr2.Get()
	if reloaded.IsModelSelected("anthropic/claude-opus-5-5", false) {
		t.Fatalf("expected disabled frontier model to stay unselected after reload")
	}
	if !reloaded.IsModelSelected("anthropic/claude-sonnet-5-5", true) {
		t.Fatalf("expected explicitly enabled lower-tier model to stay selected after reload")
	}
}

func TestIsProjectTrustedACPVsCLI(t *testing.T) {
	fakeUserHome := t.TempDir()
	t.Setenv("HOME", fakeUserHome)

	ubHome := filepath.Join(fakeUserHome, ".unbound")
	mgr, err := NewManager(ubHome)
	if err != nil {
		t.Fatal(err)
	}

	trustedRepo := filepath.Join(fakeUserHome, "work", "trusted-repo")
	subDir := filepath.Join(trustedRepo, "cmd", "api")
	untrustedRepo := filepath.Join(fakeUserHome, "work", "random-repo")

	cfg := mgr.Get()
	cfg.TrustACPWorkspaces = true
	cfg.TrustedProjects[trustedRepo] = "trusted"
	if err := mgr.Save(cfg); err != nil {
		t.Fatal(err)
	}

	// ACP workspace trusted when TrustACPWorkspaces=true
	if !mgr.IsProjectTrusted(untrustedRepo, true) {
		t.Fatalf("expected ACP workspace trusted when TrustACPWorkspaces=true")
	}
	// Non-ACP CLI must NOT trust arbitrary directory
	if mgr.IsProjectTrusted(untrustedRepo, false) {
		t.Fatalf("expected untrusted repo rejected in non-ACP mode")
	}
	// Explicitly trusted repo and its subdirectories must be trusted
	if !mgr.IsProjectTrusted(trustedRepo, false) || !mgr.IsProjectTrusted(subDir, false) {
		t.Fatalf("expected trustedRepo and subDir to be trusted")
	}

	// Disable TrustACPWorkspaces -> untrustedRepo must no longer be trusted even under ACP
	cfg.TrustACPWorkspaces = false
	if err := mgr.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if mgr.IsProjectTrusted(untrustedRepo, true) {
		t.Fatalf("expected ACP workspace untrusted when TrustACPWorkspaces=false")
	}
}
