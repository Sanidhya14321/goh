package runtime

import (
	"context"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// Thinking models sometimes put their closing words in the reasoning channel
// only, which arrives as an empty reply. In a benchmark that failed 9 of 12
// runs whose work was already done.
func TestEmptyReplyIsAskedAgain(t *testing.T) {
	run := func(empties int) (status string, err error, asked int, last string) {
		a, _ := testAgent(t)
		a.Grants["create_file"] = true
		turn := 0
		a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
			turn++
			if m := h[len(h)-1]; m.Automatic && m.Content == emptyReplyPrompt {
				asked++
			}
			if turn == 1 {
				return answer(toolCall("c", "create_file", map[string]any{"path": "a.txt", "content": "x\n"})), nil
			}
			if turn <= 1+empties {
				return core.Reply{Message: core.Message{Role: "assistant"}, Finish: "stop"}, nil
			}
			return core.Reply{Message: core.Message{Role: "assistant", Content: "Wrote a.txt."}, Finish: "stop"}, nil
		})
		status, err = a.Run(context.Background(), "write a.txt")
		return status, err, asked, a.History[len(a.History)-1].Content
	}
	if status, err, asked, last := run(1); status != "completed" || asked != 1 || last != "Wrote a.txt." {
		t.Fatalf("one empty reply: %s %v, asked %d, last %q", status, err, asked, last)
	}
	if status, err, asked, _ := run(9); status != "failed" || err == nil || asked != emptyReplyRetries {
		t.Fatalf("a model that stays empty: %s %v, asked %d", status, err, asked)
	}
}
