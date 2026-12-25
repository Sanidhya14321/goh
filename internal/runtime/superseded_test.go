package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// addTurn appends one tool call and its result.
func addTurn(a *Agent, id, tool, args, result string) {
	call := core.Call{ID: id, Type: "function"}
	call.Function.Name, call.Function.Arguments = tool, args
	a.History = append(a.History, core.Message{Role: "assistant", ToolCalls: []core.Call{call}}, core.Message{Role: "tool", ToolCallID: id, Content: result})
}

func draft(path string, n int) string {
	return fmt.Sprintf(`{"path":%q,"content":%q}`, path, strings.Repeat(fmt.Sprintf("draft %d\n", n), 600))
}

// Whole-file drafts the model has replaced since are dead weight: tool-output
// masking cannot touch them, so goh paid for a summary instead.
func TestCompactionDropsSupersededWrites(t *testing.T) {
	const ok, failed = `{"content":"{}"}`, `{"content":"no","error":true}`
	a := contextAgent(t)
	a.Config.Experiments = []string{core.ExperimentDropSuperseded}
	a.History = append(a.History, core.Message{Role: "user", Content: "active task"})
	addTurn(a, "other", "write_file", draft("kept.py", 0), ok)
	for i := 1; i <= 4; i++ {
		addTurn(a, fmt.Sprint("w", i), "write_file", draft("clean.py", i), ok)
	}
	addTurn(a, "e", "edit_file", `{"path":"clean.py","old_text":"a","new_text":"b"}`, ok)
	addTurn(a, "w5", "write_file", draft("clean.py", 5), ok)
	addTurn(a, "w6", "write_file", draft("clean.py", 6), failed) // replaced nothing
	addTurn(a, "run", "shell", `{"command":"python3 clean.py"}`, ok)
	addTurn(a, "run2", "shell", `{"command":"python3 clean.py"}`, ok)
	m := &summaryModel{summary: "unused"}
	a.Provider = m
	if err := a.compact(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, h := range a.History {
		for _, c := range h.ToolCalls {
			left = append(left, c.ID)
		}
	}
	if got := strings.Join(left, " "); got != "other w5 w6 run run2" {
		t.Error("turns left:", got)
	}
	if a.History[1].Content != "active task" {
		t.Error("request lost")
	}
	if m.seen != nil {
		t.Error("asked for a summary")
	}
}

// The provider counted these tokens exactly, so only what came after the
// count needs a safety margin on top of the request ceiling's own.
func TestCountedTokensAreNotPadded(t *testing.T) {
	a := contextAgent(t)
	defs := []core.Tool{{Type: "function"}}
	size, _ := requestBytes(a.History, defs)
	a.bytesPerToken = 1
	a.counted = tokenAnchor{model: a.Config.Model, bytes: size, tokens: 100}
	if got := a.estimate(a.History, defs); got != 100 {
		t.Errorf("estimate %d for 100 counted tokens", got)
	}
}
