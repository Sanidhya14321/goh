package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// A chat model's reasoning goes back with its turn, in the field it came in:
// chat templates put it before the tool call it explains, and DeepSeek
// refuses a tool conversation without it.
func TestChatReplaysReasoning(t *testing.T) {
	for _, tc := range []struct{ field, delta, contentType, reply string }{
		{"reasoning", `"reasoning":"why "`, "text/event-stream", ""},
		{"reasoning_content", `"reasoning_content":"why "`, "text/event-stream", ""},
		{"reasoning", `"reasoning":"why ","reasoning_content":"why "`, "text/event-stream", ""}, // both: sent once
		{"reasoning_content", "", "application/json", `{"choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":"","reasoning_content":"why not","tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{}"}}]}}]}`},
	} {
		var bodies []string
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			w.Header().Set("Content-Type", tc.contentType)
			if tc.reply != "" {
				io.WriteString(w, tc.reply)
				return
			}
			io.WriteString(w, `data: {"choices":[{"index":0,"delta":{`+tc.delta+`}}]}`+"\n\n"+
				`data: {"choices":[{"index":0,"delta":{`+strings.ReplaceAll(tc.delta, "why ", "not")+`}}]}`+"\n\n"+
				`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"read_file","arguments":"{}"}}]}}]}`+"\n\n"+
				finish("tool_calls")+"data: [DONE]\n\n")
		}))
		cfg := core.Config{Protocol: "chat_completions", Endpoint: s.URL, Model: "m"}
		history := []core.Message{{Role: "user", Content: "go"}}
		reply, err := New(cfg).Complete(context.Background(), history, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		history = append(history, reply.Message, core.Message{Role: "tool", ToolCallID: "c1", Content: "{}"})
		if _, err := New(cfg).Complete(context.Background(), history, nil, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(bodies[1], `"`+tc.field+`":"why not"`) || strings.Count(bodies[1], "why not") != 1 {
			t.Errorf("%s: reasoning not sent back once: %s", tc.field, bodies[1])
		}
		cfg.Model = "other"
		if _, err := New(cfg).Complete(context.Background(), history, nil, nil); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(bodies[2], "why not") {
			t.Error("another model got this model's reasoning:", bodies[2])
		}
		s.Close()
	}
}

// A server may return reasoning and still refuse it as input.
func TestChatResendsWithoutRefusedReasoning(t *testing.T) {
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if strings.Contains(string(b), "why") {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, textFrame("ok")+finish("stop")+"data: [DONE]\n\n")
	}))
	defer s.Close()
	cfg := core.Config{Protocol: "chat_completions", Endpoint: s.URL, Model: "m"}
	history := []core.Message{{Role: "user", Content: "go"},
		{Role: "assistant", Content: "a", Reasoning: "why", ResponsesRoute: responsesRoute(cfg)}, {Role: "user", Content: "on"}}
	reply, err := New(cfg).Complete(context.Background(), history, nil, nil)
	if err != nil || reply.Message.Content != "ok" || len(bodies) != 2 {
		t.Fatalf("%d requests, reply %q, err %v", len(bodies), reply.Message.Content, err)
	}
	if history[1].Reasoning != "why" {
		t.Fatal("the caller's history was changed")
	}
}
