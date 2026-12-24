package provider

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

func TestAnthropicThinkingRoundTrip(t *testing.T) {
	wire := anthroStart() +
		anthroBlock(0, map[string]any{"type": "thinking", "thinking": "", "signature": ""}) +
		anthroDelta(0, map[string]any{"type": "thinking_delta", "thinking": "Need to read "}) +
		anthroDelta(0, map[string]any{"type": "thinking_delta", "thinking": "the file."}) +
		anthroDelta(0, map[string]any{"type": "signature_delta", "signature": "sig-abc"}) +
		anthroClose(0) +
		anthroBlock(1, map[string]any{"type": "redacted_thinking", "data": "opaque"}) + anthroClose(1) +
		anthroBlock(2, map[string]any{"type": "tool_use", "id": "toolu_1", "name": "read_file", "input": map[string]any{"path": "a"}}) + anthroClose(2) +
		anthroFinish("tool_use") + anthroStop()
	var streamed strings.Builder
	reply, err := parseAnthropic(strings.NewReader(wire), nil, func(s string) { streamed.WriteString(s) })
	if err != nil {
		t.Fatal(err)
	}
	if streamed.String() != "Need to read the file." {
		t.Fatalf("streamed thinking %q", streamed.String())
	}
	if len(reply.Message.AnthropicThinking) != 2 || len(reply.Message.ToolCalls) != 1 {
		t.Fatalf("%+v", reply.Message)
	}
	if !strings.Contains(string(reply.Message.AnthropicThinking[0]), `"thinking":"Need to read the file."`) || !strings.Contains(string(reply.Message.AnthropicThinking[0]), `"signature":"sig-abc"`) {
		t.Fatal(string(reply.Message.AnthropicThinking[0]))
	}
	cfg := anthroConfig()
	cfg.OutputBudget, cfg.ThinkingBudget = 4096, 2048
	reply.Message.ResponsesRoute = responsesRoute(cfg) // as the client tags it
	history := []core.Message{{Role: "user", Content: "go"}, reply.Message, {Role: "tool", ToolCallID: "toolu_1", Content: "{}"}}
	b, err := EncodeAnthropic(cfg, history, nil)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Thinking map[string]any `json:"thinking"`
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal(b, &body)
	if body.Thinking["budget_tokens"].(float64) != 2048 || body.Thinking["type"] != "enabled" {
		t.Fatal(string(b))
	}
	assistant := body.Messages[1].Content
	if assistant[0]["type"] != "thinking" || assistant[0]["signature"] != "sig-abc" || assistant[1]["type"] != "redacted_thinking" || assistant[2]["type"] != "tool_use" {
		t.Fatal("thinking blocks must lead the assistant turn verbatim", assistant)
	}
	// Current models think even when not configured and need their blocks
	// back during tool use; the request carries no thinking setting then.
	cfg.ThinkingBudget = 0
	b, _ = EncodeAnthropic(cfg, history, nil)
	if !strings.Contains(string(b), "sig-abc") || strings.Contains(string(b), `"budget_tokens"`) {
		t.Fatal("stored thinking blocks must be replayed without a thinking setting:", string(b))
	}
	cfg.AnthropicThinking, cfg.ReasoningEffort = "adaptive", "xhigh"
	b, _ = EncodeAnthropic(cfg, history, nil)
	if !strings.Contains(string(b), `"thinking":{"type":"adaptive","display":"summarized"}`) || !strings.Contains(string(b), `"output_config":{"effort":"xhigh"}`) {
		t.Fatal("adaptive thinking request:", string(b))
	}
	chat := chatWireMessages(history, "")
	if strings.Contains(mustJSON(t, chat), "anthropic_thinking") {
		t.Fatal("chat wire messages must not carry thinking (stripped before encoding)")
	}
}

func TestThinkingBudgetValidation(t *testing.T) {
	c := core.Defaults()
	c.Protocol, c.Endpoint, c.Model, c.ContextWindow, c.OutputBudget = "anthropic_messages", "https://api.anthropic.com/v1/messages", "m", 200000, 8000
	for _, bad := range []int{500, 8000, 9000} {
		c.ThinkingBudget = bad
		if c.Validate() == nil {
			t.Fatal("accepted", bad)
		}
	}
	c.ThinkingBudget = 4000
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Protocol, c.Endpoint = "chat_completions", "https://api.openai.com/v1/chat/completions"
	if c.Validate() == nil {
		t.Fatal("thinking_budget accepted for chat completions")
	}
}

func TestAnthropicThinkingStaysOnItsRoute(t *testing.T) {
	cfg := anthroConfig()
	cfg.OutputBudget = 4096
	thinking := json.RawMessage(`{"type":"thinking","thinking":"t","signature":"sig-route"}`)
	call := core.Call{ID: "toolu_1", Type: "function"}
	call.Function.Name, call.Function.Arguments = "read_file", `{"path":"a"}`
	assistant := core.Message{Role: "assistant", AnthropicThinking: []json.RawMessage{thinking}, ToolCalls: []core.Call{call}, ResponsesRoute: responsesRoute(cfg)}
	history := []core.Message{{Role: "user", Content: "go"}, assistant, {Role: "tool", ToolCallID: "toolu_1", Content: "{}"}}
	if b, _ := EncodeAnthropic(cfg, history, nil); !strings.Contains(string(b), "sig-route") {
		t.Fatal("thinking dropped on its own route")
	}
	other := cfg
	other.BaseURL = "https://other.example/v1"
	if b, _ := EncodeAnthropic(other, history, nil); strings.Contains(string(b), "sig-route") {
		t.Fatal("thinking replayed to another endpoint")
	}
}

func TestAnthropicUntaggedThinkingIsNeverReplayed(t *testing.T) {
	cfg := anthroConfig()
	cfg.OutputBudget, cfg.ThinkingBudget = 4096, 2048
	thinking := json.RawMessage(`{"type":"thinking","thinking":"legacy","signature":"sig-legacy"}`)
	call := core.Call{ID: "toolu_1", Type: "function"}
	call.Function.Name, call.Function.Arguments = "read_file", `{"path":"a"}`
	// Saved before route tagging: no ResponsesRoute.
	assistant := core.Message{Role: "assistant", AnthropicThinking: []json.RawMessage{thinking}, ToolCalls: []core.Call{call}}
	history := []core.Message{{Role: "user", Content: "go"}, assistant, {Role: "tool", ToolCallID: "toolu_1", Content: "{}"}}
	for _, c := range []core.Config{cfg, func() core.Config { o := cfg; o.BaseURL, o.ThinkingBudget = "https://other.example/v1", 0; return o }()} {
		b, err := EncodeAnthropic(c, history, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "sig-legacy") || strings.Contains(string(b), "legacy") {
			t.Fatal("untagged thinking replayed:", string(b))
		}
		// Without the thinking behind the pending tool calls, the request
		// continues the loop without thinking rather than being rejected.
		if strings.Contains(string(b), `"thinking":{`) {
			t.Fatal("thinking enabled for a tool loop with no replayable thinking:", string(b))
		}
	}
	// A new user prompt after the loop may think again.
	next := append(append([]core.Message{}, history...), core.Message{Role: "assistant", Content: "done"}, core.Message{Role: "user", Content: "more"})
	if b, _ := EncodeAnthropic(cfg, next, nil); !strings.Contains(string(b), `"budget_tokens":2048`) {
		t.Fatal("thinking disabled for a fresh prompt:", string(b))
	}
}
