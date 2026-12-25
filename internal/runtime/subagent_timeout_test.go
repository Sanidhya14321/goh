package runtime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/session"
)

// A subagent that reaches its time limit between actions gives the parent
// what it has; it used to end the parent's run as "tool interrupted".
func TestSubagentTimeLimitDoesNotEndTheRun(t *testing.T) {
	defer func(d time.Duration) { childTimeout = d }(childTimeout)
	childTimeout = 300 * time.Millisecond
	a, _ := testAgent(t)
	a.Approve = func(context.Context, core.Permission) (core.Decision, error) { return core.Decision{Allow: true}, nil }
	a.ChildModelFactory = func(core.Config, *session.Store) Model {
		return modelFunc(func(ctx context.Context, _ []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
			<-ctx.Done()
			return core.Reply{}, ctx.Err()
		})
	}
	parentTurns := 0
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		if parentTurns++; parentTurns == 1 {
			return answer(toolCall("t", "task", map[string]any{"description": "look", "prompt": "look around slowly", "subagent_type": "explore"})), nil
		}
		if last := h[len(h)-1].Content; !strings.Contains(last, "timed_out") {
			t.Errorf("parent saw %s", last)
		}
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), "go"); status != "completed" || parentTurns != 2 {
		t.Fatal(status, err, parentTurns)
	}
}
