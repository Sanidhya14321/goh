package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// A first request that only looks too large at one token per byte is sent:
// goh used to end such a run before the model saw the task.
func TestFirstRequestIsNotRefusedOnAGuess(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.ContextWindow, a.Config.OutputBudget = 32768, 8192
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), strings.Repeat("word ", 4000)); status != "completed" {
		t.Fatal(status, err)
	}
	// Twice the window in tokens at any plausible ratio is still refused.
	b, _ := testAgent(t)
	b.Config.ContextWindow, b.Config.OutputBudget = 32768, 8192
	b.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		t.Fatal("request larger than the window was sent")
		return core.Reply{}, nil
	})
	if status, _ := b.Run(context.Background(), strings.Repeat("word ", 50000)); status != "budget_exhausted" {
		t.Fatal(status)
	}
}

// A resumed session keeps the token ratio its journal shows. At one token per
// byte, a conversation filling a fifth of a window was summarized on resume.
func TestResumedSessionKeepsTokenRatio(t *testing.T) {
	a, _ := testAgent(t)
	reply := func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		r := answer()
		r.Usage = &core.Usage{Prompt: 25000, Completion: 10, Total: 25010}
		return r, nil
	}
	a.Provider = modelFunc(reply)
	if status, err := a.Run(context.Background(), strings.Repeat("word ", 20000)); status != "completed" {
		t.Fatal(status, err)
	}
	c := a.Config
	c.ContextWindow = 100000
	b, err := New(c, a.Store)
	if err != nil {
		t.Fatal(err)
	}
	b.Provider = modelFunc(reply)
	if status, err := b.Run(context.Background(), "go on"); status != "completed" {
		t.Fatal(status, err)
	}
	for _, r := range b.Store.Records() {
		if r.Type == "context_compacted" {
			t.Fatal("a quarter-full window was compacted on resume")
		}
	}
	// Another model's tokenizer says nothing about this one's.
	c.Model = "other"
	if b, err = New(c, a.Store); err != nil || b.bytesPerToken != 0 {
		t.Fatal(b.bytesPerToken, err)
	}
}

// A window that cannot hold goh's own instructions and tools fails on every
// message, "hello" included, so the error has to say what to change.
func TestTooSmallWindowSaysWhatToChange(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.ContextWindow, a.Config.OutputBudget = 5200, 4096
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		return answer(), nil
	})
	status, err := a.Run(context.Background(), "hello")
	if status != "budget_exhausted" || err == nil || !strings.Contains(err.Error(), "context window of 5200 tokens is too small") || !strings.Contains(err.Error(), "/providers") {
		t.Fatal(status, err)
	}
}
