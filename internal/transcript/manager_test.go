package transcript

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSelfEditReconcilePreservesTailAndStripsInvalidatedSignatures(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Seed multi-turn history with cryptographic thinking signatures
	_ = mgr.Append(Item{Role: "user", Text: "run noisy build"})
	_ = mgr.Append(Item{
		Role:              "assistant",
		Thinking:          "running build",
		ThinkingSignature: "sig_turn1",
		ReasoningItemID:   "rs_1",
		ToolCalls:         []ToolCall{{ID: "call_1", Name: "bash", Arguments: map[string]interface{}{"command": "make"}}},
	})
	_ = mgr.Append(Item{Role: "tool", ToolCallID: "call_1", ToolName: "bash", Text: "40KB_STALE_BUILD_LOG"})
	_ = mgr.MarkLastGood()

	// Step 2: assistant decides to prune call_1 from transcript.json
	activeAsst := Item{
		Role:              "assistant",
		Thinking:          "compacting transcript",
		ThinkingSignature: "sig_turn2",
		ReasoningItemID:   "rs_2",
		ToolCalls:         []ToolCall{{ID: "call_2", Name: "bash", Arguments: map[string]interface{}{"command": "compact"}}},
	}
	_ = mgr.Append(activeAsst)
	preHash := mgr.DiskSHA256()

	// Simulate the bash command rewriting transcript.json on disk (dropping call_1 + tool_1!)
	compacted := []Item{
		{Role: "user", Text: "run noisy build (summary: build succeeded)"},
	}
	raw, _ := json.MarshalIndent(compacted, "", "  ")
	if err := os.WriteFile(mgr.TranscriptPath(), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	toolRes := []Item{
		{Role: "tool", ToolCallID: "call_2", ToolName: "bash", Text: "compacted ok"},
	}
	rec, err := mgr.ReconcileAfterToolBatch(preHash, activeAsst, toolRes)
	if err != nil {
		t.Fatal(err)
	}
	if !rec.EditedByModel {
		t.Fatalf("expected EditedByModel=true")
	}

	items := mgr.Items()
	if len(items) != 3 {
		t.Fatalf("expected 3 items (compacted user + active assistant + call_2 result), got %d: %+v", len(items), items)
	}
	// Signature on mutated tail assistant MUST be cleared (#232/#334 fix)
	if items[1].ThinkingSignature != "" || items[1].ReasoningItemID != "" {
		t.Fatalf("expected invalidated signature cleared on tail assistant, got %+v", items[1])
	}
	// Current tool output MUST be preserved (#470 fix)
	if items[2].ToolCallID != "call_2" || items[2].Text != "compacted ok" {
		t.Fatalf("expected call_2 output preserved, got %+v", items[2])
	}

	// Simulate corrupt JSON write -> must restore last_good AND still preserve call_3 output
	activeAsst3 := Item{
		Role:      "assistant",
		ToolCalls: []ToolCall{{ID: "call_3", Name: "bash", Arguments: map[string]interface{}{"command": "bad edit"}}},
	}
	_ = mgr.Append(activeAsst3)
	preHash3 := mgr.DiskSHA256()
	_ = os.WriteFile(mgr.TranscriptPath(), []byte("{corrupt json"), 0o600)

	rec3, err := mgr.ReconcileAfterToolBatch(preHash3, activeAsst3, []Item{
		{Role: "tool", ToolCallID: "call_3", ToolName: "bash", Text: "attempted edit"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rec3.RestoredFromGood {
		t.Fatalf("expected RestoredFromGood=true on corrupt JSON")
	}
	after3 := mgr.Items()
	if after3[len(after3)-1].ToolCallID != "call_3" {
		t.Fatalf("expected call_3 preserved after corrupt recovery, got %+v", after3)
	}
}
