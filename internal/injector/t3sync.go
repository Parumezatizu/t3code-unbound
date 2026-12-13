package injector

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	ProviderInstanceKey = "acpRegistry_unbound"
	ClientScriptTagAttr = `data-t3-unbound="1"`
)

type RegisterResult struct {
	SettingsPath string `json:"settingsPath"`
	BinaryPath   string `json:"binaryPath"`
	Enabled      bool   `json:"enabled"`
	Changed      bool   `json:"changed"`
	BackupPath   string `json:"backupPath,omitempty"`
}

// IsT3ProviderRegistered checks whether acpRegistry_unbound exists and is enabled in ~/.t3/userdata/settings.json.
func IsT3ProviderRegistered(t3HomeDir string) bool {
	exists, enabled := GetT3ProviderState(t3HomeDir)
	return exists && enabled
}

// GetT3ProviderState returns (exists, enabled) for acpRegistry_unbound in ~/.t3/userdata/settings.json.
func GetT3ProviderState(t3HomeDir string) (exists bool, enabled bool) {
	settingsPath := filepath.Join(t3HomeDir, "userdata", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		return false, false
	}
	var root map[string]interface{}
	if json.Unmarshal(raw, &root) != nil {
		return false, false
	}
	pis, ok := root["providerInstances"].(map[string]interface{})
	if !ok {
		return false, false
	}
	inst, ok := pis[ProviderInstanceKey].(map[string]interface{})
	if !ok {
		return false, false
	}
	en, _ := inst["enabled"].(bool)
	return true, en
}

// RegisterT3Provider idempotently adds or updates acpRegistry_unbound in ~/.t3/userdata/settings.json
// without disturbing existing providers (such as acpRegistry_dsh) or user preferences.
func RegisterT3Provider(t3HomeDir, binaryPath string) (RegisterResult, error) {
	return SetT3ProviderEnabled(t3HomeDir, binaryPath, true)
}

// SetT3ProviderEnabled updates the enabled state (and commandPath) of acpRegistry_unbound in ~/.t3/userdata/settings.json.
func SetT3ProviderEnabled(t3HomeDir, binaryPath string, enabled bool) (RegisterResult, error) {
	settingsDir := filepath.Join(t3HomeDir, "userdata")
	settingsPath := filepath.Join(settingsDir, "settings.json")
	if err := os.MkdirAll(settingsDir, 0o700); err != nil {
		return RegisterResult{}, err
	}

	absBin := binaryPath
	if absBin != "" {
		if resolved, err := filepath.Abs(binaryPath); err == nil {
			absBin = resolved
		}
	}

	fileMode := os.FileMode(0o600)
	if st, err := os.Stat(settingsPath); err == nil {
		fileMode = st.Mode().Perm()
	}

	root := map[string]interface{}{}
	var existingRaw []byte
	if raw, err := os.ReadFile(settingsPath); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		existingRaw = raw
		if err := json.Unmarshal(raw, &root); err != nil {
			return RegisterResult{}, fmt.Errorf("failed to parse %s: %w", settingsPath, err)
		}
	}

	pis, ok := root["providerInstances"].(map[string]interface{})
	if !ok || pis == nil {
		pis = map[string]interface{}{}
	}

	if absBin == "" {
		if prevInst, ok := pis[ProviderInstanceKey].(map[string]interface{}); ok {
			if cfgMap, ok := prevInst["config"].(map[string]interface{}); ok {
				if cp, _ := cfgMap["commandPath"].(string); cp != "" {
					absBin = cp
				}
			}
		}
	}
	if absBin == "" {
		if exe, err := os.Executable(); err == nil {
			absBin = exe
		}
	}

	desired := map[string]interface{}{
		"driver":      "acpRegistry",
		"displayName": "Unbound",
		"enabled":     enabled,
		"config": map[string]interface{}{
			"source":      "local",
			"commandArgs": []string{"acp"},
			"commandPath": absBin,
		},
	}

	prevBytes, _ := json.Marshal(pis[ProviderInstanceKey])
	nextBytes, _ := json.Marshal(desired)
	if string(prevBytes) == string(nextBytes) {
		return RegisterResult{
			SettingsPath: settingsPath,
			BinaryPath:   absBin,
			Enabled:      enabled,
			Changed:      false,
		}, nil
	}

	var backupPath string
	if len(existingRaw) > 0 {
		backupPath = settingsPath + ".unbound.bak"
		if err := writeAtomic(backupPath, existingRaw, fileMode); err != nil {
			return RegisterResult{}, fmt.Errorf("failed to create settings backup: %w", err)
		}
	}

	pis[ProviderInstanceKey] = desired
	root["providerInstances"] = pis

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return RegisterResult{}, err
	}
	if err := writeAtomic(settingsPath, append(encoded, '\n'), fileMode); err != nil {
		return RegisterResult{}, err
	}

	return RegisterResult{
		SettingsPath: settingsPath,
		BinaryPath:   absBin,
		Enabled:      enabled,
		Changed:      true,
		BackupPath:   backupPath,
	}, nil
}

// GetT3HiddenModels reads providerModelPreferences.acpRegistry_unbound.hiddenModels from ~/.t3/userdata/settings.json.
// Returns (hiddenSlugs, true) if providerModelPreferences.acpRegistry_unbound exists, or (nil, false) otherwise.
func GetT3HiddenModels(t3HomeDir string) ([]string, bool) {
	settingsPath := filepath.Join(t3HomeDir, "userdata", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		return nil, false
	}
	var root map[string]interface{}
	if json.Unmarshal(raw, &root) != nil {
		return nil, false
	}
	pmp, ok := root["providerModelPreferences"].(map[string]interface{})
	if !ok {
		return nil, false
	}
	entry, ok := pmp[ProviderInstanceKey].(map[string]interface{})
	if !ok {
		return nil, false
	}
	rawHidden, ok := entry["hiddenModels"].([]interface{})
	if !ok {
		return []string{}, true
	}
	out := make([]string, 0, len(rawHidden))
	seen := map[string]bool{}
	for _, item := range rawHidden {
		s, _ := item.(string)
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, true
}

// SetT3HiddenModels atomically updates providerModelPreferences.acpRegistry_unbound.hiddenModels in ~/.t3/userdata/settings.json
// so T3 Code's fs.watch immediately updates both the Chat Model Picker and Settings -> Agents -> Unbound -> Models toggles.
func SetT3HiddenModels(t3HomeDir string, hiddenSlugs []string) error {
	settingsPath := filepath.Join(t3HomeDir, "userdata", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	fileMode := os.FileMode(0o600)
	if st, err := os.Stat(settingsPath); err == nil {
		fileMode = st.Mode().Perm()
	}
	var root map[string]interface{}
	if err := json.Unmarshal(raw, &root); err != nil {
		return err
	}

	norm := make([]string, 0, len(hiddenSlugs))
	seen := map[string]bool{}
	for _, s := range hiddenSlugs {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			norm = append(norm, s)
		}
	}
	sort.Strings(norm)

	pmp, ok := root["providerModelPreferences"].(map[string]interface{})
	if !ok || pmp == nil {
		if len(norm) == 0 {
			return nil
		}
		pmp = map[string]interface{}{}
	}
	entry, ok := pmp[ProviderInstanceKey].(map[string]interface{})
	if !ok || entry == nil {
		if len(norm) == 0 {
			return nil
		}
		entry = map[string]interface{}{}
	}

	// Compare existing hiddenModels to avoid spurious fs.watch writes when already identical
	if curSlice, ok := entry["hiddenModels"].([]interface{}); ok {
		cur := make([]string, 0, len(curSlice))
		for _, v := range curSlice {
			if sv, _ := v.(string); strings.TrimSpace(sv) != "" {
				cur = append(cur, strings.TrimSpace(sv))
			}
		}
		sort.Strings(cur)
		if strings.Join(cur, "\x00") == strings.Join(norm, "\x00") {
			return nil
		}
	}

	entry["hiddenModels"] = norm
	pmp[ProviderInstanceKey] = entry
	root["providerModelPreferences"] = pmp

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(settingsPath, append(encoded, '\n'), fileMode)
}

// SyncT3ACPCacheModels updates ~/.t3/caches/acpRegistry_unbound.json IF that cache file already exists,
// keeping T3 Code's cached models list and configOptions aligned immediately after model selection toggles.
func SyncT3ACPCacheModels(t3HomeDir string, modelOptions []map[string]interface{}, currentModel string) {
	cachePath := filepath.Join(t3HomeDir, "caches", ProviderInstanceKey+".json")
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		return
	}
	var doc map[string]interface{}
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	changed := false

	// 1. Update T3 Code's native provider cache `models` array (used by Settings -> Agents -> Models & Picker)
	if existingModels, ok := doc["models"].([]interface{}); ok {
		capsBySlug := map[string]interface{}{}
		var defaultCaps interface{}
		for _, item := range existingModels {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			slug, _ := m["slug"].(string)
			if caps, hasCaps := m["capabilities"]; hasCaps && caps != nil {
				capsBySlug[slug] = caps
				if defaultCaps == nil {
					defaultCaps = caps
				}
			}
		}
		if defaultCaps == nil {
			defaultCaps = map[string]interface{}{
				"optionDescriptors": []map[string]interface{}{
					{
						"id":           "reasoning_effort",
						"label":        "Reasoning",
						"type":         "select",
						"role":         "reasoning",
						"currentValue": "high",
						"options": []map[string]interface{}{
							{"id": "low", "label": "Low"},
							{"id": "medium", "label": "Medium"},
							{"id": "high", "label": "High"},
							{"id": "xhigh", "label": "Extra High"},
						},
					},
				},
			}
		}
		nextModels := make([]map[string]interface{}, 0, len(modelOptions))
		for i, opt := range modelOptions {
			slug, _ := opt["value"].(string)
			name, _ := opt["name"].(string)
			if slug == "" {
				continue
			}
			if name == "" {
				name = slug
			}
			caps := capsBySlug[slug]
			if caps == nil {
				caps = defaultCaps
			}
			entry := map[string]interface{}{
				"slug":         slug,
				"name":         name,
				"isCustom":     false,
				"capabilities": caps,
			}
			if (currentModel != "" && slug == currentModel) || (currentModel == "" && i == 0) {
				entry["isDefault"] = true
			}
			nextModels = append(nextModels, entry)
		}
		// Preserve any user-defined custom models in the cache
		for _, item := range existingModels {
			if m, ok := item.(map[string]interface{}); ok {
				if isCustom, _ := m["isCustom"].(bool); isCustom {
					nextModels = append(nextModels, m)
				}
			}
		}
		doc["models"] = nextModels
		changed = true
	}

	// 2. Update configOptions array if present in cache
	if opts, ok := doc["configOptions"].([]interface{}); ok {
		for _, item := range opts {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if m["id"] == "model" || m["category"] == "model" {
				m["options"] = modelOptions
				if currentModel != "" {
					m["currentValue"] = currentModel
				}
				changed = true
			}
		}
	}
	if changed {
		if encoded, err := json.MarshalIndent(doc, "", "  "); err == nil {
			_ = writeAtomic(cachePath, append(encoded, '\n'), 0o600)
		}
	}
}

// DiscoverT3ClientDirs finds installed T3 Code client directories under ~/.t3/runtime/versions/*/client (newest first).
func DiscoverT3ClientDirs(t3HomeDir string) []string {
	pattern := filepath.Join(t3HomeDir, "runtime", "versions", "*", "client")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}
	var dirs []string
	for _, m := range matches {
		if st, err := os.Stat(filepath.Join(m, "index.html")); err == nil && !st.IsDir() {
			dirs = append(dirs, m)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	return dirs
}

// InstallClientAssets copies t3-unbound.js into a T3 Code client directory (for same-origin desktop + LAN/Tailscale loading)
// and idempotently injects <script defer src="/t3-unbound.js" data-t3-unbound="1"></script> while preserving quota & roster tags.
func InstallClientAssets(clientDir string, scriptContent []byte) (bool, error) {
	indexHTML := filepath.Join(clientDir, "index.html")
	if _, err := os.Stat(indexHTML); err != nil {
		return false, err
	}
	jsDst := filepath.Join(clientDir, "t3-unbound.js")
	if err := writeAtomic(jsDst, scriptContent, 0o644); err != nil {
		return false, err
	}
	return InjectClientScript(indexHTML, "/t3-unbound.js")
}

// WriteClientStateSnapshot writes sanitized display-only overview JSON to <clientDir>/t3-unbound-state.json
// so LAN/Tailscale browsers on :3773 can read Unbound's status even when 127.0.0.1:18795 is local to the host.
func WriteClientStateSnapshot(t3HomeDir string, sanitizedJSON []byte) {
	for _, dir := range DiscoverT3ClientDirs(t3HomeDir) {
		_ = writeAtomic(filepath.Join(dir, "t3-unbound-state.json"), sanitizedJSON, 0o644)
	}
}

// UnregisterT3Provider cleanly removes acpRegistry_unbound from ~/.t3/userdata/settings.json.
func UnregisterT3Provider(t3HomeDir string) (bool, error) {
	settingsPath := filepath.Join(t3HomeDir, "userdata", "settings.json")
	fileMode := os.FileMode(0o600)
	if st, err := os.Stat(settingsPath); err == nil {
		fileMode = st.Mode().Perm()
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	var root map[string]interface{}
	if err := json.Unmarshal(raw, &root); err != nil {
		return false, err
	}
	pis, ok := root["providerInstances"].(map[string]interface{})
	if !ok {
		return false, nil
	}
	if _, exists := pis[ProviderInstanceKey]; !exists {
		return false, nil
	}
	delete(pis, ProviderInstanceKey)
	root["providerInstances"] = pis
	if pmp, ok := root["providerModelPreferences"].(map[string]interface{}); ok {
		delete(pmp, ProviderInstanceKey)
		root["providerModelPreferences"] = pmp
	}
	_ = os.Remove(filepath.Join(t3HomeDir, "caches", ProviderInstanceKey+".json"))

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return false, err
	}
	if err := writeAtomic(settingsPath, append(encoded, '\n'), fileMode); err != nil {
		return false, err
	}
	return true, nil
}

// InjectClientScript optionally injects the companion script tag into a T3 Code client index.html
// while preserving data-t3-dsh-quota="1" and data-t3-subagent-roster="1" verbatim.
func InjectClientScript(indexHTMLPath, scriptSrc string) (bool, error) {
	raw, err := os.ReadFile(indexHTMLPath)
	if err != nil {
		return false, err
	}
	html := string(raw)
	tag := fmt.Sprintf(`<script defer src="%s" %s></script>`, scriptSrc, ClientScriptTagAttr)
	if strings.Contains(html, ClientScriptTagAttr) {
		// If scriptSrc changed, update line in place
		if strings.Contains(html, tag) {
			return false, nil
		}
		lines := strings.Split(html, "\n")
		for i, line := range lines {
			if strings.Contains(line, ClientScriptTagAttr) {
				lines[i] = "  " + tag
			}
		}
		return true, writeAtomic(indexHTMLPath, []byte(strings.Join(lines, "\n")), 0o644)
	}
	target := "</body>"
	idx := strings.LastIndex(strings.ToLower(html), target)
	if idx < 0 {
		return false, fmt.Errorf("missing </body> in %s", indexHTMLPath)
	}
	updated := html[:idx] + "  " + tag + "\n" + html[idx:]
	if err := writeAtomic(indexHTMLPath, []byte(updated), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveClientScript removes only the data-t3-unbound="1" script tag and companion files from client dir,
// leaving t3code-quota-plugin and t3code-subagent-roster untouched.
func RemoveClientScript(indexHTMLPath string) (bool, error) {
	raw, err := os.ReadFile(indexHTMLPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	lines := strings.Split(string(raw), "\n")
	var kept []string
	removed := false
	for _, line := range lines {
		if strings.Contains(line, ClientScriptTagAttr) {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	clientDir := filepath.Dir(indexHTMLPath)
	_ = os.Remove(filepath.Join(clientDir, "t3-unbound.js"))
	_ = os.Remove(filepath.Join(clientDir, "t3-unbound-state.json"))
	if !removed {
		return false, nil
	}
	return true, writeAtomic(indexHTMLPath, []byte(strings.Join(kept, "\n")), 0o644)
}

func writeAtomic(dst string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".t3sync-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	_ = tmp.Chmod(perm)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, dst)
}
