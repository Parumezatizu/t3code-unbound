package injector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegisterT3ProviderAndPreserveExistingPlugins(t *testing.T) {
	t3Home := t.TempDir()
	userData := filepath.Join(t3Home, "userdata")
	_ = os.MkdirAll(userData, 0o700)

	// Pre-populate settings.json with acpRegistry_dsh
	initialSettings := `{
  "providerInstances": {
    "acpRegistry_dsh": {
      "driver": "acpRegistry",
      "displayName": "DSH",
      "enabled": true
    }
  },
  "theme": "dark"
}`
	settingsPath := filepath.Join(userData, "settings.json")
	_ = os.WriteFile(settingsPath, []byte(initialSettings), 0o600)

	res, err := RegisterT3Provider(t3Home, "/home/test/.t3/unbound/unbound")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || !IsT3ProviderRegistered(t3Home) {
		t.Fatalf("expected provider to be registered, got %+v", res)
	}

	// Second call must be idempotent (Changed == false)
	res2, err := RegisterT3Provider(t3Home, "/home/test/.t3/unbound/unbound")
	if err != nil || res2.Changed {
		t.Fatalf("expected idempotent no-op on second call, got changed=%v err=%v", res2.Changed, err)
	}

	// Verify acpRegistry_dsh and theme were preserved
	afterRaw, _ := os.ReadFile(settingsPath)
	afterStr := string(afterRaw)
	if !strings.Contains(afterStr, `"acpRegistry_dsh"`) || !strings.Contains(afterStr, `"theme": "dark"`) {
		t.Fatalf("existing settings were lost:\n%s", afterStr)
	}

	// Verify index.html injection preserves t3code-quota-plugin and t3code-subagent-roster
	indexPath := filepath.Join(t3Home, "index.html")
	origHTML := `<!doctype html><html><body>
  <div id="root"></div>
  <script defer src="/t3-quota-plugin.js" data-t3-dsh-quota="1"></script>
  <script defer src="/t3-subagent-roster.js" data-t3-subagent-roster="1"></script>
</body></html>`
	_ = os.WriteFile(indexPath, []byte(origHTML), 0o644)

	injChanged, err := InjectClientScript(indexPath, "http://127.0.0.1:18795/t3-unbound.js")
	if err != nil || !injChanged {
		t.Fatalf("expected client script injection, got changed=%v err=%v", injChanged, err)
	}
	remChanged, err := RemoveClientScript(indexPath)
	if err != nil || !remChanged {
		t.Fatalf("expected client script removal, got changed=%v err=%v", remChanged, err)
	}
	finalHTMLBytes, _ := os.ReadFile(indexPath)
	finalHTML := string(finalHTMLBytes)
	if !strings.Contains(finalHTML, `data-t3-dsh-quota="1"`) || !strings.Contains(finalHTML, `data-t3-subagent-roster="1"`) {
		t.Fatalf("quota or roster plugin script tag was disturbed:\n%s", finalHTML)
	}
	if strings.Contains(finalHTML, `data-t3-unbound="1"`) {
		t.Fatalf("unbound tag remained after removal:\n%s", finalHTML)
	}

	// Verify SetT3HiddenModels & GetT3HiddenModels round-trip cleanly without disturbing existing settings
	if err := SetT3HiddenModels(t3Home, []string{"google/gemini-2.5-pro", "codex/gpt-5-codex"}); err != nil {
		t.Fatal(err)
	}
	hidden, hasPrefs := GetT3HiddenModels(t3Home)
	if !hasPrefs || len(hidden) != 2 || hidden[0] != "codex/gpt-5-codex" || hidden[1] != "google/gemini-2.5-pro" {
		t.Fatalf("unexpected GetT3HiddenModels result: hasPrefs=%v hidden=%v", hasPrefs, hidden)
	}
}
