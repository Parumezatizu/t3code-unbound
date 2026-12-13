package transcript

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type ImageRef struct {
	MediaType  string `json:"media_type"`
	Path       string `json:"path,omitempty"`        // relative to session dir, e.g. "attachments/img_1.png"
	DataBase64 string `json:"data_base64,omitempty"` // optional inline base64 fallback
}

type ThinkingBlock struct {
	Thinking  string `json:"thinking"`
	Signature string `json:"signature,omitempty"`
}

type ToolCall struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Arguments        map[string]interface{} `json:"arguments"`
	ThoughtSignature string                 `json:"thought_signature,omitempty"` // Gemini 4 functionCall thoughtSignature
}

type Item struct {
	ID                string          `json:"id,omitempty"`
	Role              string          `json:"role"`                         // "user" | "assistant" | "tool"
	Text              string          `json:"text,omitempty"`               // message text or tool output
	Thinking          string          `json:"thinking,omitempty"`           // reasoning / thought text
	ThinkingSignature string          `json:"thinking_signature,omitempty"` // Anthropic signature or OpenAI encrypted_content
	ThinkingBlocks    []ThinkingBlock `json:"thinking_blocks,omitempty"`    // 1-to-1 Anthropic interleaved thinking blocks if >1
	ReasoningItemID   string          `json:"reasoning_item_id,omitempty"`  // OpenAI Responses reasoning item id
	Images            []ImageRef      `json:"images,omitempty"`             // user image attachments
	ToolCalls         []ToolCall      `json:"tool_calls,omitempty"`         // assistant tool calls
	ToolCallID        string          `json:"tool_call_id,omitempty"`       // tool result correlation id
	ToolName          string          `json:"tool_name,omitempty"`          // e.g. "bash"
	IsError           bool            `json:"is_error,omitempty"`           // tool call error status
}

type EditReconcileResult struct {
	EditedByModel     bool   `json:"editedByModel"`
	RestoredFromGood  bool   `json:"restoredFromGood"`
	ItemsBefore       int    `json:"itemsBefore"`
	ItemsAfter        int    `json:"itemsAfter"`
	NoticeForToolText string `json:"noticeForToolText,omitempty"`
}

type Manager struct {
	mu         sync.Mutex
	sessionDir string
	items      []Item
	imgSeq     int
}

func NewManager(sessionDir string) (*Manager, error) {
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(sessionDir, ".state"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(sessionDir, "attachments"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(sessionDir, "outputs"), 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		sessionDir: sessionDir,
		items:      []Item{},
	}
	if _, err := os.Stat(m.TranscriptPath()); err == nil {
		if loaded, err := readTranscriptFile(m.TranscriptPath()); err == nil {
			m.items = sanitizePairing(loaded)
		}
	} else {
		_ = m.Flush()
	}
	return m, nil
}

func (m *Manager) SessionDir() string {
	return m.sessionDir
}

func (m *Manager) TranscriptPath() string {
	return filepath.Join(m.sessionDir, "transcript.json")
}

func (m *Manager) LastGoodPath() string {
	return filepath.Join(m.sessionDir, ".state", "transcript.last_good.json")
}

func (m *Manager) Items() []Item {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneItems(m.items)
}

func (m *Manager) Append(it Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items = append(m.items, cloneItem(it))
	return m.flushLocked()
}

func (m *Manager) DiskSHA256() string {
	raw, err := os.ReadFile(m.TranscriptPath())
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (m *Manager) Flush() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.flushLocked()
}

func (m *Manager) flushLocked() error {
	data, err := json.MarshalIndent(m.items, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.TranscriptPath(), append(data, '\n'), 0o600)
}

// MarkLastGood snapshots a verified provider-accepted transcript to .state/transcript.last_good.json.
func (m *Manager) MarkLastGood() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := json.MarshalIndent(m.items, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(m.LastGoodPath(), append(data, '\n'), 0o600)
}

// SaveImageAttachment materializes a base64-encoded image to attachments/img_<N>.<ext>
// so transcript.json stays compact and readable for model self-editing.
func (m *Manager) SaveImageAttachment(mediaType, b64Data string) (ImageRef, error) {
	m.mu.Lock()
	m.imgSeq++
	seq := m.imgSeq
	m.mu.Unlock()

	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64Data))
	if err != nil {
		return ImageRef{}, err
	}
	ext := ".png"
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image/jpeg", "image/jpg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	case "image/gif":
		ext = ".gif"
	}
	rel := filepath.Join("attachments", fmt.Sprintf("img_%d%s", seq, ext))
	full := filepath.Join(m.sessionDir, rel)
	if err := writeFileAtomic(full, raw, 0o600); err != nil {
		return ImageRef{}, err
	}
	if mediaType == "" {
		mediaType = "image/png"
	}
	return ImageRef{
		MediaType: mediaType,
		Path:      rel,
	}, nil
}

// LoadImageBase64 loads the base64 representation of an ImageRef when sending to an LLM provider.
func (m *Manager) LoadImageBase64(ref ImageRef) (mediaType string, b64 string, err error) {
	mt := ref.MediaType
	if mt == "" {
		mt = "image/png"
	}
	if ref.DataBase64 != "" {
		return mt, ref.DataBase64, nil
	}
	if ref.Path == "" {
		return "", "", errors.New("empty image reference")
	}
	target := ref.Path
	if !filepath.IsAbs(target) {
		target = filepath.Join(m.sessionDir, target)
	}
	cleanSess, _ := filepath.Abs(m.sessionDir)
	cleanTarg, _ := filepath.Abs(target)
	if cleanTarg != cleanSess && !strings.HasPrefix(cleanTarg, cleanSess+string(filepath.Separator)) {
		return "", "", errors.New("image path outside session directory")
	}
	raw, err := os.ReadFile(cleanTarg)
	if err != nil {
		return "", "", err
	}
	return mt, base64.StdEncoding.EncodeToString(raw), nil
}

// ReconcileAfterToolBatch detects whether the bash command edited transcript.json on disk.
func (m *Manager) ReconcileAfterToolBatch(preHash string, activeAssistant Item, toolResults []Item) (EditReconcileResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	beforeCount := len(m.items)
	curHash := m.diskSHA256Unlocked()

	if preHash != "" && curHash == preHash {
		m.items = append(m.items, cloneItems(toolResults)...)
		err := m.flushLocked()
		return EditReconcileResult{
			EditedByModel: false,
			ItemsBefore:   beforeCount,
			ItemsAfter:    len(m.items),
		}, err
	}

	editedItems, parseErr := readTranscriptFile(m.TranscriptPath())
	if parseErr != nil {
		notice := fmt.Sprintf("[unbound: transcript.json edit failed JSON validation (%v); restored last valid transcript while preserving this command's output]", parseErr)
		recovered := m.items
		if good, err := readTranscriptFile(m.LastGoodPath()); err == nil && len(good) > 0 {
			recovered = ensureActiveAssistantTail(good, activeAssistant)
		}
		clonedTools := cloneItems(toolResults)
		if len(clonedTools) > 0 {
			clonedTools[len(clonedTools)-1].Text += "\n" + notice
		}
		recovered = append(recovered, clonedTools...)
		m.items = sanitizePairing(recovered)
		_ = m.flushLocked()
		return EditReconcileResult{
			EditedByModel:     true,
			RestoredFromGood:  true,
			ItemsBefore:       beforeCount,
			ItemsAfter:        len(m.items),
			NoticeForToolText: notice,
		}, nil
	}

	firstDiff := findFirstDiffIndex(m.items, editedItems)
	if firstDiff >= 0 {
		for i := firstDiff; i < len(editedItems); i++ {
			clearItemSignatures(&editedItems[i])
		}
	}

	editedItems = ensureActiveAssistantTail(editedItems, activeAssistant)
	if firstDiff >= 0 && len(editedItems) > 0 {
		clearItemSignatures(&editedItems[len(editedItems)-1])
	}
	editedItems = append(editedItems, cloneItems(toolResults)...)
	m.items = sanitizePairing(editedItems)
	err := m.flushLocked()

	return EditReconcileResult{
		EditedByModel: true,
		ItemsBefore:   beforeCount,
		ItemsAfter:    len(m.items),
	}, err
}

// RollbackToLastGoodPreservingTail recovers from an upstream HTTP 400 after a self-edit
// by restoring .state/transcript.last_good.json AND re-attaching tailItems (with signatures cleared).
func (m *Manager) RollbackToLastGoodPreservingTail(tailItems []Item) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	good, err := readTranscriptFile(m.LastGoodPath())
	if err != nil || len(good) == 0 {
		stripped := false
		for i := range m.items {
			if hasAnySignature(m.items[i]) {
				clearItemSignatures(&m.items[i])
				stripped = true
			}
		}
		if stripped {
			return true, m.flushLocked()
		}
		return false, nil
	}

	cleanTail := cloneItems(tailItems)
	for i := range cleanTail {
		clearItemSignatures(&cleanTail[i])
	}

	merged := append([]Item{}, good...)
	for _, ti := range cleanTail {
		if !containsSameTailItem(merged, ti) {
			merged = append(merged, ti)
		}
	}
	m.items = sanitizePairing(merged)
	return true, m.flushLocked()
}

func (m *Manager) ApproximateBytes() int {
	if info, err := os.Stat(m.TranscriptPath()); err == nil {
		return int(info.Size())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, _ := json.Marshal(m.items)
	return len(raw)
}

func (m *Manager) diskSHA256Unlocked() string {
	raw, err := os.ReadFile(m.TranscriptPath())
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func clearItemSignatures(it *Item) {
	it.ThinkingSignature = ""
	it.ReasoningItemID = ""
	it.ThinkingBlocks = nil
	for j := range it.ToolCalls {
		it.ToolCalls[j].ThoughtSignature = ""
	}
}

func hasAnySignature(it Item) bool {
	if it.ThinkingSignature != "" || it.ReasoningItemID != "" || len(it.ThinkingBlocks) > 0 {
		return true
	}
	for _, tc := range it.ToolCalls {
		if tc.ThoughtSignature != "" {
			return true
		}
	}
	return false
}

func readTranscriptFile(path string) ([]Item, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var items []Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	for i, it := range items {
		switch it.Role {
		case "user", "assistant", "tool":
		default:
			return nil, fmt.Errorf("item[%d] has invalid role %q", i, it.Role)
		}
	}
	return items, nil
}

func ensureActiveAssistantTail(items []Item, activeAssistant Item) []Item {
	if len(activeAssistant.ToolCalls) == 0 {
		return items
	}
	cp := cloneItem(activeAssistant)
	clearItemSignatures(&cp)
	wantID := activeAssistant.ToolCalls[0].ID
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Role == "assistant" {
			for _, tc := range items[i].ToolCalls {
				if tc.ID == wantID {
					return append(items[:i], cp)
				}
			}
			break
		}
	}
	return append(items, cp)
}

func sanitizePairing(items []Item) []Item {
	var out []Item
	i := 0
	for i < len(items) {
		it := cloneItem(items[i])
		if it.Role == "tool" {
			i++
			continue
		}
		if it.Role == "assistant" && len(it.ToolCalls) > 0 {
			j := i + 1
			resultsByID := map[string]Item{}
			for j < len(items) && items[j].Role == "tool" {
				if items[j].ToolCallID != "" {
					resultsByID[items[j].ToolCallID] = cloneItem(items[j])
				}
				j++
			}
			if j == len(items) && len(resultsByID) == 0 {
				out = append(out, it)
				break
			}
			out = append(out, it)
			for _, tc := range it.ToolCalls {
				if res, ok := resultsByID[tc.ID]; ok {
					out = append(out, res)
				} else {
					out = append(out, Item{
						Role:       "tool",
						ToolCallID: tc.ID,
						ToolName:   tc.Name,
						Text:       "[pruned from transcript.json]",
					})
				}
			}
			i = j
			continue
		}
		out = append(out, it)
		i++
	}
	return out
}

func findFirstDiffIndex(oldItems, newItems []Item) int {
	limit := len(oldItems)
	if len(newItems) < limit {
		limit = len(newItems)
	}
	for i := 0; i < limit; i++ {
		a, _ := json.Marshal(oldItems[i])
		b, _ := json.Marshal(newItems[i])
		if string(a) != string(b) {
			return i
		}
	}
	if len(newItems) != len(oldItems) {
		return limit
	}
	return -1
}

func containsSameTailItem(items []Item, cand Item) bool {
	if len(items) == 0 {
		return false
	}
	for i := len(items) - 1; i >= 0 && i >= len(items)-6; i-- {
		if items[i].Role == cand.Role {
			if cand.Role == "tool" && cand.ToolCallID != "" && items[i].ToolCallID == cand.ToolCallID {
				return true
			}
			if cand.Role == "assistant" && len(cand.ToolCalls) > 0 && len(items[i].ToolCalls) > 0 &&
				items[i].ToolCalls[0].ID == cand.ToolCalls[0].ID {
				return true
			}
		}
	}
	return false
}

func cloneItems(in []Item) []Item {
	if in == nil {
		return nil
	}
	out := make([]Item, len(in))
	for i := range in {
		out[i] = cloneItem(in[i])
	}
	return out
}

func cloneItem(it Item) Item {
	raw, _ := json.Marshal(it)
	var cp Item
	_ = json.Unmarshal(raw, &cp)
	return cp
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tr-*")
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
