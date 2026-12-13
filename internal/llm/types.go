package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Parumezatizu/t3code-unbound/internal/auth"
	"github.com/Parumezatizu/t3code-unbound/internal/transcript"
)

const (
	BashToolName        = "bash"
	BashToolDescription = "Execute a bash command in a persistent working directory environment. Returns combined stdout/stderr and exit code."
)

func BashToolParametersSchema() map[string]interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"command": map[string]interface{}{
				"type":        "string",
				"description": "The bash command or script to execute.",
			},
			"timeout_s": map[string]interface{}{
				"type":        "integer",
				"description": "Optional timeout in seconds (default 120).",
			},
			"description": map[string]interface{}{
				"type":        "string",
				"description": "Optional short label (<60 chars) shown in the client tool activity feed.",
			},
		},
		"required": []string{"command"},
	}
}

type Request struct {
	SessionID      string
	Model          auth.ModelEntry
	Credential     auth.ResolvedCredential
	SystemPrompt   string
	Items          []transcript.Item
	DynamicMeter   string // appended exclusively to the final user/tool item to preserve prefix cache
	Effort         string
	ImageLoader    func(ref transcript.ImageRef) (mediaType, b64 string, err error)
	OnThoughtDelta func(delta string)
	OnTextDelta    func(delta string)
}

type Usage struct {
	InputTokens         int `json:"inputTokens"`
	UncachedInputTokens int `json:"uncachedInputTokens"`
	CachedInputTokens   int `json:"cachedInputTokens"`
	OutputTokens        int `json:"outputTokens"`
	TotalTokens         int `json:"totalTokens"`
}

type Response struct {
	AssistantItem transcript.Item
	Usage         Usage
	StopReason    string // "end_turn" | "tool_use" | "max_tokens"
}

type ProviderHTTPError struct {
	Provider   string
	StatusCode int
	Message    string
}

func (e *ProviderHTTPError) Error() string {
	return fmt.Sprintf("%s HTTP %d: %s", e.Provider, e.StatusCode, e.Message)
}

func IsBadRequestError(err error) bool {
	if err == nil {
		return false
	}
	if pe, ok := err.(*ProviderHTTPError); ok {
		return pe.StatusCode == 400 || pe.StatusCode == 422
	}
	return false
}

// Stream dispatches the streaming inference call using the model's native wire protocol.
func Stream(ctx context.Context, req Request) (Response, error) {
	switch req.Model.Protocol {
	case auth.ProtoCodexResponses:
		return streamOpenAIResponses(ctx, req, true)
	case auth.ProtoOpenAIResponses:
		return streamOpenAIResponses(ctx, req, false)
	case auth.ProtoOpenAICompletions:
		return streamOpenAIChat(ctx, req)
	case auth.ProtoAnthropicMessages:
		return streamAnthropic(ctx, req)
	case auth.ProtoGoogleGemini:
		return streamGemini(ctx, req)
	default:
		return streamOpenAIChat(ctx, req)
	}
}

// itemsWithDynamicMeter returns a shallow copy of items with req.DynamicMeter appended
// only to the very last user or tool item so earlier turns keep 100% identical byte prefixes.
func itemsWithDynamicMeter(items []transcript.Item, meter string) []transcript.Item {
	out := make([]transcript.Item, len(items))
	copy(out, items)
	meter = strings.TrimSpace(meter)
	if meter == "" || len(out) == 0 {
		return out
	}
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role == "user" || out[i].Role == "tool" {
			cp := out[i]
			if cp.Text == "" {
				cp.Text = meter
			} else {
				cp.Text = cp.Text + "\n\n" + meter
			}
			out[i] = cp
			break
		}
	}
	return out
}

func parseJSONArgs(raw string) map[string]interface{} {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]interface{}{}
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &out); err == nil && out != nil {
		return out
	}
	return map[string]interface{}{"_raw": raw}
}

func sanitizeErrBody(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 420 {
		s = s[:420] + "..."
	}
	return s
}
