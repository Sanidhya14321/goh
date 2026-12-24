package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/session"
)

// A script rewritten in full that fails with the same error again: the model
// then sees the request, what it read, the latest script and the latest error,
// not its earlier tries. Reads and changes that still stand are kept.
func TestFreshAttemptDropsSupersededTries(t *testing.T) {
	run := func(on bool, errors []string) (seen []core.Message, a *Agent) {
		a, _ = testAgent(t)
		if on {
			a.Config.Experiments = []string{core.ExperimentFreshAttempt}
		}
		a.Approve = func(context.Context, core.Permission) (core.Decision, error) { return core.Decision{Allow: true}, nil }
		steps := []core.Reply{answer(toolCall("keep", "create_file", map[string]any{"path": "notes.txt", "content": "kept\n"}))}
		for i, e := range errors {
			n := string(rune('1' + i))
			steps = append(steps,
				answer(toolCall("w"+n, "write_file", map[string]any{"path": "solve.sh", "content": "echo '" + e + "' >&2; exit 1 # try " + n + "\n"})),
				answer(toolCall("r"+n, "shell", map[string]any{"command": "sh solve.sh"})))
		}
		turn := 0
		a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
			seen = append([]core.Message(nil), h...)
			if turn++; turn <= len(steps) {
				return steps[turn-1], nil
			}
			return answer(), nil
		})
		if status, err := a.Run(context.Background(), "solve it"); status != "completed" {
			t.Fatal(status, err)
		}
		return seen, a
	}
	view := func(h []core.Message) string {
		var b strings.Builder
		for _, m := range h {
			for _, c := range m.ToolCalls {
				b.WriteString(c.ID + " ")
			}
		}
		return strings.TrimSpace(b.String())
	}
	same := []string{"KeyError: a", "KeyError: a"}
	h, a := run(true, same)
	if got := view(h); got != "keep w2 r2" {
		t.Fatal("repeated error:", got)
	}
	a.Store.Close() // a resumed session sees the same view
	store, err := session.Open(a.Config.SessionDir, a.Store.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if resumed, err := New(a.Config, store); err != nil || view(resumed.History) != "keep w2 r2" {
		t.Fatal("resumed:", err)
	}
	if h, _ := run(false, same); view(h) != "keep w1 r1 w2 r2" {
		t.Fatal("off by default:", view(h))
	}
	if h, _ := run(true, []string{"KeyError: a", "KeyError: b"}); view(h) != "keep w1 r1 w2 r2" {
		t.Fatal("a new error is progress:", view(h))
	}
	if h, _ := run(true, []string{"FAIL", "FAIL"}); view(h) != "keep w1 r1 w2 r2" {
		t.Fatal("a bare status names no error:", view(h))
	}
}
