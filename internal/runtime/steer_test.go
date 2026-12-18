package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// Phase review P1-5: a message steered into a running run reaches the model
// at the next request, after the current tool batch, and is journaled once.
func TestSteerReachesNextRequest(t *testing.T) {
	a, _ := testAgent(t)
	calls := 0
	var second []core.Message
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		calls++
		switch calls {
		case 1:
			if err := a.Steer("use the v2 API instead"); err != nil {
				t.Fatal(err)
			}
			return answer(toolCall("1", "list_files", map[string]any{})), nil
		case 2:
			second = h
		}
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), "start"); status != "completed" {
		t.Fatal(status, err)
	}
	last := second[len(second)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "use the v2 API instead") || second[len(second)-2].Role != "tool" {
		t.Fatalf("steering not after the tool batch: %+v", second[len(second)-2:])
	}
	n := 0
	for _, r := range a.Store.Records() {
		if r.Type == "message" && strings.Contains(string(r.Data), "v2 API") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("journaled %d times", n)
	}
	if a.Steer("late") == nil {
		t.Fatal("steer accepted with no active run")
	}
}

// A message steered in while the model writes its final reply is not
// dropped: the run takes one more turn to answer it.
func TestSteerDuringFinalReplyIsAnswered(t *testing.T) {
	a, _ := testAgent(t)
	calls := 0
	var second []core.Message
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		calls++
		if calls == 1 {
			a.Steer("also update the docs")
			return answer(), nil
		}
		second = h
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), "start"); status != "completed" || calls != 2 {
		t.Fatal(status, err, calls)
	}
	if last := second[len(second)-1]; last.Role != "user" || last.Content != "also update the docs" {
		t.Fatalf("steer not delivered: %+v", last)
	}
}
