package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// Claude 5.x models answer 400 when a replayed thinking block no longer
// matches the conversation before it. One resend without thinking recovers;
// any other 400 is reported at once.
func TestAnthropicRecoversFromStaleThinking(t *testing.T) {
	for _, tc := range []struct {
		message  string
		requests int
		ok       bool
	}{
		{"messages.1.content.0: Invalid `signature` in `thinking` block. The block is bound to a different conversation.", 2, true},
		{"max_tokens: too large", 1, false},
	} {
		var bodies []string
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			if len(bodies) == 1 {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": tc.message}})
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, anthroStart()+anthroText("recovered")+anthroFinish("end_turn")+anthroStop())
		}))
		cfg := core.Config{Protocol: "anthropic_messages", Endpoint: s.URL, Model: "claude-haiku-5-5", OutputBudget: 4096}
		call := anthroCall("toolu_1", "read_file", `{"path":"a"}`)
		history := []core.Message{{Role: "user", Content: "go"},
			{Role: "assistant", AnthropicThinking: []json.RawMessage{json.RawMessage(`{"type":"thinking","thinking":"","signature":"sig-old"}`)}, ToolCalls: []core.Call{call}, ResponsesRoute: responsesRoute(cfg)},
			{Role: "tool", ToolCallID: "toolu_1", Content: "{}"}}
		reply, err := New(cfg).Complete(context.Background(), history, nil, nil)
		s.Close()
		if len(bodies) != tc.requests || (err == nil) != tc.ok {
			t.Fatalf("%q: %d requests, err %v", tc.message, len(bodies), err)
		}
		if !strings.Contains(bodies[0], "sig-old") {
			t.Fatal("first request must replay thinking")
		}
		if tc.ok && (strings.Contains(bodies[1], "sig-old") || reply.Message.Content != "recovered") {
			t.Fatalf("resend kept thinking or lost the reply: %+v", reply.Message)
		}
		if history[1].AnthropicThinking == nil {
			t.Fatal("the caller's history was changed")
		}
	}
}
