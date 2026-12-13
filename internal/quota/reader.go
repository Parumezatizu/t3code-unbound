package quota

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Window represents a single rate-limit window (e.g. 5-hour, Weekly, Monthly).
type Window struct {
	ID               string  `json:"id"`
	Tier             string  `json:"tier"`             // "five_hour", "weekly", "monthly", "other"
	Label            string  `json:"label"`            // "5-hour", "Weekly", "Monthly"
	Pool             string  `json:"pool,omitempty"`   // "gemini", "claude_gpt" for antigravity
	Card             string  `json:"card,omitempty"`   // "Gemini", "Claude & GPT"
	UsedPercent      float64 `json:"usedPercent"`      // 0..100
	RemainingPercent float64 `json:"remainingPercent"` // 0..100
	ResetAtMs        int64   `json:"resetAt,omitempty"`
}

type ProviderQuota struct {
	ID       string   `json:"id"`
	Provider string   `json:"provider"`
	Status   string   `json:"status"`
	PlanTier string   `json:"planTier,omitempty"`
	Stale    bool     `json:"stale,omitempty"`
	Windows  []Window `json:"windows"`
}

type Status struct {
	Available   bool                     `json:"available"`
	Mode        string                   `json:"mode"` // "plugin-http", "plugin-http-v1", "plugin-file", "standalone"
	FetchedAtMs int64                    `json:"fetchedAt,omitempty"`
	Providers   map[string]ProviderQuota `json:"providers,omitempty"`
}

type MeterReading struct {
	Available      bool     `json:"available"`
	Source         string   `json:"source"` // "codex", "opencode-go", "antigravity:gemini", "antigravity:claude_gpt"
	FiveHourRemPct *float64 `json:"fiveHourRemainingPct,omitempty"`
	FiveHourReset  string   `json:"fiveHourResetIn,omitempty"`
	WeeklyRemPct   *float64 `json:"weeklyRemainingPct,omitempty"`
	WeeklyReset    string   `json:"weeklyResetIn,omitempty"`
	FormattedMeter string   `json:"formattedMeter,omitempty"` // e.g. "quota 5h:82% (2h14m) 1w:62%"
}

type Reader struct {
	mu           sync.Mutex
	enabled      bool
	bridgeURL    string
	snapshotPath string
	client       *http.Client
	cache        Status
	cachedAt     time.Time
	cacheTTL     time.Duration
}

func NewReader(enabled bool, bridgeURL, snapshotPath string) *Reader {
	return &Reader{
		enabled:      enabled,
		bridgeURL:    strings.TrimRight(strings.TrimSpace(bridgeURL), "/"),
		snapshotPath: strings.TrimSpace(snapshotPath),
		client:       &http.Client{Timeout: 450 * time.Millisecond},
		cacheTTL:     15 * time.Second,
	}
}

func (r *Reader) Configure(enabled bool, bridgeURL, snapshotPath string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabled = enabled
	r.bridgeURL = strings.TrimRight(strings.TrimSpace(bridgeURL), "/")
	r.snapshotPath = strings.TrimSpace(snapshotPath)
	r.cachedAt = time.Time{}
}

// Fetch returns the current subscription quota status if t3code-quota-plugin is active,
// or cleanly returns Mode="standalone", Available=false with zero errors when absent.
func (r *Reader) Fetch() Status {
	r.mu.Lock()
	if !r.enabled {
		r.mu.Unlock()
		return Status{Available: false, Mode: "standalone"}
	}
	if !r.cachedAt.IsZero() && time.Since(r.cachedAt) < r.cacheTTL {
		st := r.cache
		r.mu.Unlock()
		return st
	}
	url := r.bridgeURL
	snapPath := r.snapshotPath
	client := r.client
	r.mu.Unlock()

	var result Status

	// 1. Try t3code-quota-plugin native /snapshot endpoint first
	if url != "" {
		if st, ok := fetchNativeSnapshotHTTP(client, url+"/snapshot"); ok {
			result = st
		} else if st, ok := fetchV1QuotaHTTP(client, url+"/t3-http-quota"); ok {
			result = st
		}
	}

	// 2. Fallback to ~/.t3/quota-plugin/snapshot.json on disk
	if !result.Available && snapPath != "" {
		if st, ok := readSnapshotFile(snapPath); ok {
			result = st
		}
	}

	if !result.Available {
		result = Status{Available: false, Mode: "standalone"}
	}

	r.mu.Lock()
	r.cache = result
	r.cachedAt = time.Now()
	r.mu.Unlock()
	return result
}

// MatchForModel maps the active (provider, modelID) to its corresponding subscription pool
// and formats a compact, non-prescriptive meter segment for the 1-line status footer.
func (r *Reader) MatchForModel(provider, modelID string) MeterReading {
	return MatchStatusForModel(r.Fetch(), provider, modelID, time.Now())
}

func MatchStatusForModel(st Status, provider, modelID string, now time.Time) MeterReading {
	if !st.Available || len(st.Providers) == 0 {
		return MeterReading{Available: false}
	}
	provLower := strings.ToLower(strings.TrimSpace(provider))
	modLower := strings.ToLower(strings.TrimSpace(modelID))

	var targetKey string
	var poolFilter string

	switch {
	case provLower == "openai-codex" || provLower == "codex":
		targetKey = "codex"
	case provLower == "opencode-go" || provLower == "opencode":
		targetKey = "opencode-go"
	case provLower == "antigravity":
		targetKey = "antigravity"
		if strings.Contains(modLower, "gemini") {
			poolFilter = "gemini"
		} else {
			poolFilter = "claude_gpt"
		}
	case provLower == "google" || strings.Contains(modLower, "gemini"):
		if _, ok := st.Providers["antigravity"]; ok {
			targetKey = "antigravity"
			poolFilter = "gemini"
		}
	case provLower == "anthropic" || strings.Contains(modLower, "claude"):
		if _, ok := st.Providers["antigravity"]; ok {
			targetKey = "antigravity"
			poolFilter = "claude_gpt"
		}
	}

	if targetKey == "" {
		return MeterReading{Available: false}
	}
	pq, ok := st.Providers[targetKey]
	if !ok || len(pq.Windows) == 0 {
		return MeterReading{Available: false}
	}

	source := targetKey
	if poolFilter != "" {
		source = targetKey + ":" + poolFilter
	}

	var fiveRem, weekRem *float64
	var fiveReset, weekReset string

	for _, w := range pq.Windows {
		if poolFilter != "" && w.Pool != "" && w.Pool != poolFilter {
			continue
		}
		rem := clampPct(w.RemainingPercent)
		switch w.Tier {
		case "five_hour":
			if fiveRem == nil {
				v := rem
				fiveRem = &v
				fiveReset = formatCountdown(w.ResetAtMs, now)
			}
		case "weekly":
			if weekRem == nil {
				v := rem
				weekRem = &v
				weekReset = formatCountdown(w.ResetAtMs, now)
			}
		}
	}

	if fiveRem == nil && weekRem == nil {
		return MeterReading{Available: false}
	}

	var parts []string
	if fiveRem != nil {
		seg := fmt.Sprintf("5h:%.0f%%", math.Round(*fiveRem))
		if fiveReset != "" {
			seg += "(" + fiveReset + ")"
		}
		parts = append(parts, seg)
	}
	if weekRem != nil {
		seg := fmt.Sprintf("1w:%.0f%%", math.Round(*weekRem))
		if weekReset != "" {
			seg += "(" + weekReset + ")"
		}
		parts = append(parts, seg)
	}

	return MeterReading{
		Available:      true,
		Source:         source,
		FiveHourRemPct: fiveRem,
		FiveHourReset:  fiveReset,
		WeeklyRemPct:   weekRem,
		WeeklyReset:    weekReset,
		FormattedMeter: "quota " + strings.Join(parts, " "),
	}
}

func fetchNativeSnapshotHTTP(client *http.Client, endpoint string) (Status, bool) {
	resp, err := client.Get(endpoint)
	if err != nil {
		return Status{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Status{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return Status{}, false
	}
	st, ok := parseNativeSnapshot(raw, "plugin-http")
	return st, ok
}

func readSnapshotFile(path string) (Status, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > 2*1024*1024 {
		return Status{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Status{}, false
	}
	return parseNativeSnapshot(raw, "plugin-file")
}

func parseNativeSnapshot(raw []byte, mode string) (Status, bool) {
	var payload struct {
		Version   int                      `json:"version"`
		FetchedAt int64                    `json:"fetchedAt"`
		Providers map[string]ProviderQuota `json:"providers"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || len(payload.Providers) == 0 {
		return Status{}, false
	}
	out := make(map[string]ProviderQuota, len(payload.Providers))
	anyWindows := false
	for k, v := range payload.Providers {
		for i := range v.Windows {
			if v.Windows[i].RemainingPercent == 0 && v.Windows[i].UsedPercent < 100 {
				v.Windows[i].RemainingPercent = clampPct(100.0 - v.Windows[i].UsedPercent)
			}
		}
		if len(v.Windows) > 0 {
			anyWindows = true
		}
		out[k] = v
	}
	if !anyWindows {
		return Status{}, false
	}
	return Status{
		Available:   true,
		Mode:        mode,
		FetchedAtMs: payload.FetchedAt,
		Providers:   out,
	}, true
}

// fetchV1QuotaHTTP parses T3 Code's official HttpQuotaResponse v1 payload (/t3-http-quota)
// exposed by t3code-quota-plugin in case only the v1 route is reachable.
func fetchV1QuotaHTTP(client *http.Client, endpoint string) (Status, bool) {
	resp, err := client.Get(endpoint)
	if err != nil {
		return Status{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Status{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return Status{}, false
	}
	var v1 struct {
		Version  int `json:"version"`
		Accounts []struct {
			ID      string `json:"id"`
			Label   string `json:"label"`
			Windows []struct {
				ID          string  `json:"id"`
				Kind        string  `json:"kind"` // "session" -> five_hour, "weekly" -> weekly, "monthly" -> monthly
				Label       string  `json:"label"`
				UsedPercent float64 `json:"usedPercent"`
				ResetsAt    string  `json:"resetsAt,omitempty"`
			} `json:"windows"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(raw, &v1); err != nil || len(v1.Accounts) == 0 {
		return Status{}, false
	}
	providers := map[string]ProviderQuota{}
	anyWindows := false
	for _, acc := range v1.Accounts {
		key := "other"
		idLow := strings.ToLower(acc.ID + " " + acc.Label)
		switch {
		case strings.Contains(idLow, "codex"):
			key = "codex"
		case strings.Contains(idLow, "opencode"):
			key = "opencode-go"
		case strings.Contains(idLow, "antigravity"):
			key = "antigravity"
		}
		pq := ProviderQuota{
			ID:       key,
			Provider: key,
			Status:   "ok",
		}
		for _, w := range acc.Windows {
			tierName := "other"
			switch w.Kind {
			case "session", "five_hour":
				tierName = "five_hour"
			case "weekly":
				tierName = "weekly"
			case "monthly":
				tierName = "monthly"
			}
			var resetMs int64
			if w.ResetsAt != "" {
				if tm, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
					resetMs = tm.UnixMilli()
				}
			}
			pool := ""
			card := ""
			if key == "antigravity" {
				lblLow := strings.ToLower(w.Label)
				if strings.Contains(lblLow, "gemini") {
					pool = "gemini"
					card = "Gemini"
				} else if strings.Contains(lblLow, "claude") || strings.Contains(lblLow, "gpt") {
					pool = "claude_gpt"
					card = "Claude & GPT"
				}
			}
			used := clampPct(w.UsedPercent)
			pq.Windows = append(pq.Windows, Window{
				ID:               w.ID,
				Tier:             tierName,
				Label:            w.Label,
				Pool:             pool,
				Card:             card,
				UsedPercent:      used,
				RemainingPercent: clampPct(100.0 - used),
				ResetAtMs:        resetMs,
			})
			anyWindows = true
		}
		providers[key] = pq
	}
	if !anyWindows {
		return Status{}, false
	}
	return Status{
		Available:   true,
		Mode:        "plugin-http-v1",
		FetchedAtMs: time.Now().UnixMilli(),
		Providers:   providers,
	}, true
}

func formatCountdown(resetAtMs int64, now time.Time) string {
	if resetAtMs <= 0 {
		return ""
	}
	diff := time.UnixMilli(resetAtMs).Sub(now)
	if diff <= 0 {
		return "0m"
	}
	mins := int(diff.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if hours < 48 {
		if remMins == 0 {
			return fmt.Sprintf("%dh", hours)
		}
		return fmt.Sprintf("%dh%dm", hours, remMins)
	}
	days := hours / 24
	remHours := hours % 24
	if remHours == 0 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dd%dh", days, remHours)
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*10) / 10
}
