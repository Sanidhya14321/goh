package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/session"
)

// Phase review P2-L1: with the independent-review experiment, a run that
// changed files is checked once by a fresh read-only child before it ends; a
// failing verdict goes back to the model once, and a passing one ends the run.
func TestIndependentReviewHandsBackOnce(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.Experiments = []string{core.ExperimentIndependentReview}
	off := false
	a.Config.CompletionCheck = &off
	a.Grants["create_file"] = true
	reviews := 0
	var reviewPrompt string
	a.ChildModelFactory = func(core.Config, *session.Store) Model {
		reviews++
		return modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
			for _, m := range h {
				if m.Role == "user" {
					reviewPrompt = m.Content
				}
			}
			verdict := `{"verdict":"fail","problems":["greet.txt says hi, the request asked for hello"]}`
			return core.Reply{Message: core.Message{Role: "assistant", Content: verdict}, Finish: "stop"}, nil
		})
	}
	var handback string
	turn := 0
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		turn++
		if turn == 1 {
			return answer(toolCall("c", "create_file", map[string]any{"path": "greet.txt", "content": "hi\n"})), nil
		}
		if last := h[len(h)-1]; last.Role == "user" && strings.Contains(last.Content, "independent review") {
			handback = last.Content
		}
		return answer(), nil
	})
	status, err := a.Run(context.Background(), "write hello to greet.txt")
	if status != "completed" {
		t.Fatal(status, err)
	}
	if reviews != 1 || !strings.Contains(reviewPrompt, "write hello to greet.txt") || !strings.Contains(reviewPrompt, "greet.txt") {
		t.Fatalf("reviews %d, prompt %q", reviews, reviewPrompt)
	}
	if !strings.Contains(handback, "says hi") {
		t.Fatalf("failing verdict not handed back: %q", handback)
	}
}
