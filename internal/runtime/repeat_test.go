package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// loopingModel requests the same read forever.
func loopingModel(reads *int) modelFunc {
	return func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		*reads++
		if *reads > 10 {
			return answer(), nil
		}
		return answer(toolCall("loop", "read_file", map[string]any{"path": "a.txt"})), nil
	}
}

func countResults(a *Agent) (ok, blocked int) {
	for _, m := range a.History {
		if m.Role != "tool" {
			continue
		}
		if strings.Contains(m.Content, "repeat") || strings.Contains(m.Content, "declined repeating") {
			blocked++
		} else {
			ok++
		}
	}
	return
}

func TestRepeatedCallStopsHeadlessRun(t *testing.T) {
	a, root := testAgent(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	a.Approve = nil
	reads := 0
	a.Provider = loopingModel(&reads)
	status, err := a.Run(context.Background(), "go")
	if status != "needs_permission" || err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Fatal(status, err)
	}
	if ok, blocked := countResults(a); ok != 2 || blocked != redirectLimit+1 {
		t.Fatal("expected two executions, then refusals, then a stop", ok, blocked)
	}
}

// Benchmark runs scored nothing because one repeated call ended them with
// other files of the task still unwritten.
func TestRepeatedCallIsRedirectedFirst(t *testing.T) {
	a, root := testAgent(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	a.Approve = nil
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		if strings.Contains(h[len(h)-1].Content, "Do something different") {
			return answer(), nil
		}
		return answer(toolCall("loop", "read_file", map[string]any{"path": "a.txt"})), nil
	})
	if status, err := a.Run(context.Background(), "go"); status != "completed" || err != nil {
		t.Fatal(status, err)
	}
	if ok, blocked := countResults(a); ok != 2 || blocked != 1 {
		t.Fatal("expected two executions and one refusal", ok, blocked)
	}
}

func TestRepeatedCallAskEachTimeOrForSession(t *testing.T) {
	for _, session := range []bool{false, true} {
		a, root := testAgent(t)
		os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
		asked := 0
		a.Approve = func(_ context.Context, p core.Permission) (core.Decision, error) {
			if p.Tool != "repeated_call" || !strings.Contains(p.Preview, "may be stuck") {
				t.Fatal("unexpected approval", p.Tool)
			}
			asked++
			return core.Decision{Allow: session, Session: session}, nil
		}
		reads := 0
		a.Provider = loopingModel(&reads)
		status, err := a.Run(context.Background(), "go")
		if status != "completed" || err != nil {
			t.Fatal(status, err)
		}
		ok, blocked := countResults(a)
		if session {
			if asked != 1 || ok != 10 || blocked != 0 {
				t.Fatal("session approval should ask once and allow repeats", asked, ok, blocked)
			}
		} else if asked != 8 || ok != 2 || blocked != 8 {
			t.Fatal("declines should block every further repeat", asked, ok, blocked)
		}
	}
}

func TestDifferentArgumentsResetRepeatCount(t *testing.T) {
	a, root := testAgent(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	a.Approve = nil
	n := 0
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		n++
		if n > 6 {
			return answer(), nil
		}
		args := map[string]any{"path": "a.txt"}
		if n%3 == 0 {
			args["start_line"] = 1
		}
		return answer(toolCall("c", "read_file", args)), nil
	})
	if status, err := a.Run(context.Background(), "go"); status != "completed" || err != nil {
		t.Fatal(status, err)
	}
}

// Phase review P2-L3: a model that alternates between two calls (A B A B …)
// is as stuck as one that repeats one call, and is stopped the same way.
func TestAlternatingCallsStopHeadlessRun(t *testing.T) {
	a, root := testAgent(t)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("y"), 0o600)
	a.Approve = nil
	n := 0
	a.Provider = modelFunc(func(context.Context, []core.Message, []core.Tool, func(string)) (core.Reply, error) {
		if n++; n > 40 {
			return answer(), nil
		}
		path := "a.txt"
		if n%2 == 0 {
			path = "b.txt"
		}
		return answer(toolCall("c", "read_file", map[string]any{"path": path})), nil
	})
	status, err := a.Run(context.Background(), "go")
	if status != "needs_permission" || err == nil || !strings.Contains(err.Error(), "alternat") {
		t.Fatal(status, err, n)
	}
	if ok, _ := countResults(a); ok != (redirectLimit+1)*(repeatLimit*2-1) {
		t.Fatalf("ran %d calls before stopping", ok)
	}
}

// Phase review P1-2: a denial's reason reaches the model with the result.
func TestDeniedToolCarriesTheReason(t *testing.T) {
	a, _ := testAgent(t)
	a.Approve = func(context.Context, core.Permission) (core.Decision, error) {
		return core.Decision{Reason: "use the Makefile target"}, nil
	}
	var seen string
	turn := 0
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		if turn++; turn == 1 {
			return answer(toolCall("1", "shell", map[string]any{"command": "go build ./..."})), nil
		}
		seen = h[len(h)-1].Content
		return answer(), nil
	})
	a.Run(context.Background(), "build")
	if !strings.Contains(seen, "Permission denied") || !strings.Contains(seen, "use the Makefile target") {
		t.Fatalf("%q", seen)
	}
}
