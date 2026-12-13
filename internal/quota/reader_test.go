package quota

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQuotaPluginIntegrationAndStandaloneFallback(t *testing.T) {
	// 1. Standalone mode when t3code-quota-plugin is NOT installed (unreachable port + no file)
	standaloneRdr := NewReader(true, "http://127.0.0.1:1", filepath.Join(t.TempDir(), "nonexistent.json"))
	st := standaloneRdr.Fetch()
	if st.Available || st.Mode != "standalone" {
		t.Fatalf("expected clean standalone fallback, got %+v", st)
	}
	mr := standaloneRdr.MatchForModel("openai-codex", "gpt-6.3-astra")
	if mr.Available || mr.FormattedMeter != "" {
		t.Fatalf("expected empty meter in standalone mode, got %+v", mr)
	}

	// 2. Live HTTP /snapshot from t3code-quota-plugin
	reset5h := time.Now().Add(2*time.Hour + 15*time.Minute).UnixMilli()
	reset1w := time.Now().Add(4*24*time.Hour + 6*time.Hour).UnixMilli()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/snapshot" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"version": 1,
				"fetchedAt": 1797150000000,
				"providers": {
					"codex": {
						"id": "codex",
						"provider": "codex",
						"status": "ok",
						"windows": [
							{"id":"5h","tier":"five_hour","label":"5-hour","usedPercent":18,"remainingPercent":82,"resetAt":` + itoa64(reset5h) + `},
							{"id":"1w","tier":"weekly","label":"Weekly","usedPercent":38,"remainingPercent":62,"resetAt":` + itoa64(reset1w) + `}
						]
					},
					"antigravity": {
						"id": "antigravity",
						"provider": "antigravity",
						"status": "ok",
						"windows": [
							{"id":"g5h","tier":"five_hour","label":"Gemini 5h","pool":"gemini","card":"Gemini","usedPercent":10,"remainingPercent":90},
							{"id":"c5h","tier":"five_hour","label":"Claude 5h","pool":"claude_gpt","card":"Claude & GPT","usedPercent":45,"remainingPercent":55}
						]
					}
				}
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	httpRdr := NewReader(true, srv.URL, "")
	liveSt := httpRdr.Fetch()
	if !liveSt.Available || liveSt.Mode != "plugin-http" {
		t.Fatalf("expected plugin-http status, got %+v", liveSt)
	}

	codexMeter := httpRdr.MatchForModel("openai-codex", "gpt-6.3-astra")
	if !codexMeter.Available || !strings.Contains(codexMeter.FormattedMeter, "5h:82%") || !strings.Contains(codexMeter.FormattedMeter, "1w:62%") {
		t.Fatalf("unexpected codex meter: %+v", codexMeter)
	}

	gemMeter := httpRdr.MatchForModel("google", "gemini-4-carbon")
	if !gemMeter.Available || !strings.Contains(gemMeter.FormattedMeter, "5h:90%") {
		t.Fatalf("unexpected gemini pool meter: %+v", gemMeter)
	}

	claudeMeter := httpRdr.MatchForModel("anthropic", "claude-opus-5-5")
	if !claudeMeter.Available || !strings.Contains(claudeMeter.FormattedMeter, "5h:55%") {
		t.Fatalf("unexpected claude_gpt pool meter: %+v", claudeMeter)
	}

	// 3. File fallback (~/.t3/quota-plugin/snapshot.json) when HTTP daemon is stopped
	snapFile := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(snapFile, []byte(`{
		"version": 1,
		"fetchedAt": 1797150000000,
		"providers": {
			"opencode-go": {
				"id": "opencode-go",
				"provider": "opencode-go",
				"status": "ok",
				"windows": [
					{"id":"5h","tier":"five_hour","label":"5-hour","usedPercent":25,"remainingPercent":75}
				]
			}
		}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fileRdr := NewReader(true, "http://127.0.0.1:1", snapFile)
	fileSt := fileRdr.Fetch()
	if !fileSt.Available || fileSt.Mode != "plugin-file" {
		t.Fatalf("expected plugin-file fallback, got %+v", fileSt)
	}
	ocMeter := fileRdr.MatchForModel("opencode-go", "mimo-v2.6-pro")
	if !ocMeter.Available || ocMeter.FormattedMeter != "quota 5h:75%" {
		t.Fatalf("unexpected opencode-go file meter: %+v", ocMeter)
	}
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [32]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
