package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

func TestManualCompactDurableWithoutToolStartup(t *testing.T) {
	a := contextAgent(t)
	a.Config.ContextWindow = 131072
	for _, m := range []core.Message{{Role: "user", Content: "fix parser"}, {Role: "assistant", Content: strings.Repeat("older investigation. ", 100)}, {Role: "user", Content: "verify parser"}, {Role: "assistant", Content: "recent group one"}, {Role: "assistant", Content: "recent group two"}} {
		if e := a.commit(m); e != nil {
			t.Fatal(e)
		}
	}
	original := len(a.Store.Records())
	a.Provider = &summaryModel{summary: "Parser work state retained; run tests next."}
	a.Todos = []core.Todo{{Content: "verify parser", Status: "pending", Priority: "high"}}
	calls := 0
	a.ExternalFactory = func() External { calls++; return nil }
	var events []core.Event
	a.Emit = func(e core.Event) { events = append(events, e) }
	status, e := a.Compact(context.Background())
	if e != nil || status != "completed" {
		t.Fatal(status, e)
	}
	if calls != 0 {
		t.Fatal("manual compact launched integrations")
	}
	if len(a.Store.Records()) <= original {
		t.Fatal("summary not durable")
	}
	if a.History[1].Role == "system" {
		t.Fatal("summary elevated to trusted instructions")
	}
	if !strings.Contains(lastContent(a.modelHistory()), "verify parser") {
		t.Fatal("task state lost")
	}
	terminal, compacted := 0, 0
	for _, event := range events {
		if event.Type == "run_finished" {
			terminal++
		}
		if event.Type == "context_compacted" {
			compacted++
		}
	}
	if terminal != 1 || compacted != 1 || events[len(events)-1].Type != "run_finished" {
		t.Fatal("manual lifecycle incorrect")
	}
	resumed, e := New(a.Config, a.Store)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(resumed.History[1].Content, "Parser work state") {
		t.Fatal("manual summary not resumed")
	}
}
func TestManualCompactFailureAndPendingProtection(t *testing.T) {
	a := contextAgent(t)
	a.Provider = &summaryModel{summary: "ok"}
	if status, e := a.Compact(context.Background()); e == nil || status != "failed" {
		t.Fatal("empty session compacted")
	}
	if e := a.commit(core.Message{Role: "user", Content: "task"}); e != nil {
		t.Fatal(e)
	}
	if e := a.Store.Append("tool_start", map[string]any{"id": "uncertain", "name": "shell"}); e != nil {
		t.Fatal(e)
	}
	if status, e := a.Compact(context.Background()); e == nil || status != "failed" {
		t.Fatal("compacted uncertain effects")
	}
}

// Review P2: a first request over the soft compaction trigger but under the
// hard ceiling, with nothing older to shrink, is sent unchanged.
func TestFittingFirstRequestIsSentUnchanged(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.ContextWindow = 131072
	a.Config.CompactionThreshold = 10                // soft trigger ~13k tokens
	prompt := strings.Repeat("context line. ", 4000) // ~56k bytes
	calls := 0
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		calls++
		if !strings.Contains(h[len(h)-1].Content, "context line.") {
			t.Fatal("prompt was changed")
		}
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), prompt); status != "completed" || calls != 1 {
		t.Fatal(status, err, calls)
	}
}

// Review P2: manual compaction never grows a short conversation, and a
// repeated one is a no-op.
func TestRepeatedManualCompactIsNoOp(t *testing.T) {
	a := contextAgent(t)
	a.Config.ContextWindow = 131072
	for _, m := range []core.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}} {
		a.commit(m)
	}
	a.Provider = &summaryModel{summary: strings.Repeat("A long summary of a tiny chat. ", 50)}
	before := len(a.History)
	for i := 0; i < 2; i++ {
		if status, err := a.Compact(context.Background()); status != "completed" || err != nil {
			t.Fatal(status, err)
		}
		if len(a.History) != before || a.History[1].Content != "hi" {
			t.Fatalf("round %d changed a short conversation: %+v", i, a.History)
		}
	}
}

// Phase review P4-3: the sectioned-summary experiment asks for fixed
// sections; without it the free-form instruction is unchanged.
func TestSectionedSummaryExperiment(t *testing.T) {
	for _, on := range []bool{false, true} {
		a := contextAgent(t)
		a.Config.ContextWindow = 131072
		if on {
			a.Config.Experiments = []string{core.ExperimentSectionedSummary}
		}
		for _, m := range []core.Message{{Role: "user", Content: "fix parser"}, {Role: "assistant", Content: strings.Repeat("older investigation. ", 100)}, {Role: "user", Content: "verify"}, {Role: "assistant", Content: "one"}, {Role: "assistant", Content: "two"}} {
			a.commit(m)
		}
		model := &summaryModel{summary: "state"}
		a.Provider = model
		if status, e := a.Compact(context.Background()); status != "completed" {
			t.Fatal(status, e)
		}
		system := model.seen[0].Content
		if got := strings.Contains(system, "## Next step"); got != on {
			t.Fatalf("experiment %v: %q", on, system)
		}
	}
}
