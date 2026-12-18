package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// The runtime appends session task state as a final user message after tool
// results, keeping the system prefix cache-stable. Every encoder must accept it.
func TestEncodersAcceptTrailingStateAfterToolResults(t *testing.T) {
	cfg := core.Defaults()
	cfg.Model = "fixture"
	call := core.Call{ID: "call_1", Type: "function"}
	call.Function.Name, call.Function.Arguments = "read_file", `{"path":"a"}`
	history := []core.Message{
		{Role: "system", Content: "framing"},
		{Role: "user", Content: "do it"},
		{Role: "assistant", ToolCalls: []core.Call{call}},
		{Role: "tool", ToolCallID: "call_1", Content: `{"content":"x"}`},
		{Role: "user", Content: "[Session state, not a new request] Current session task list"},
	}
	a, err := EncodeAnthropic(cfg, history, nil)
	if err != nil || !strings.Contains(string(a), "Session state") || !strings.Contains(string(a), "tool_result") {
		t.Fatal("anthropic", err, string(a))
	}
	r, err := encodeResponses(cfg, history, nil)
	if err != nil || !strings.Contains(string(r), "Session state") || !strings.Contains(string(r), "function_call_output") {
		t.Fatal("responses", err, string(r))
	}
}

// The trailing task state is rebuilt every request, so the cache breakpoint
// must sit on the block before it; otherwise each turn writes a prefix that
// the next request can never read.
func TestAnthropicCacheBreakpointSkipsVolatileState(t *testing.T) {
	cfg := core.Defaults()
	cfg.Model = "fixture"
	call := core.Call{ID: "call_1", Type: "function"}
	call.Function.Name, call.Function.Arguments = "read_file", `{"path":"a"}`
	history := []core.Message{
		{Role: "system", Content: "framing"},
		{Role: "user", Content: "do it"},
		{Role: "assistant", ToolCalls: []core.Call{call}},
		{Role: "tool", ToolCallID: "call_1", Content: `{"content":"x"}`},
		{Role: "user", Content: "[Session state, not a new request] list", Volatile: true},
	}
	b, err := EncodeAnthropic(cfg, history, nil)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	last := body.Messages[len(body.Messages)-1].Content
	if len(last) != 2 || last[0]["type"] != "tool_result" || last[0]["cache_control"] == nil || last[1]["cache_control"] != nil {
		t.Fatalf("breakpoint must be on the tool result, not the state: %s", b)
	}
}
