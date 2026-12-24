package runtime

import (
	"context"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// In benchmark logs 84 of 93 closing checks asked for tests after runs that
// wrote only reports and tables; 68 were answered "no tests apply".
func TestCompletionCheckForDocuments(t *testing.T) {
	for _, tc := range []struct {
		paths []string
		want  string
	}{
		{[]string{"report.md", "out/state.JSON", "rows.csv"}, documentCheckPrompt},
		{[]string{"report.md", "main.go"}, completionCheckPrompt},
		{[]string{"Makefile"}, completionCheckPrompt},
	} {
		a, _ := testAgent(t)
		a.Config.CompletionCheck = nil
		a.Grants["create_file"] = true
		turn, got := 0, ""
		a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
			turn++
			if turn <= len(tc.paths) {
				return answer(toolCall("c", "create_file", map[string]any{"path": tc.paths[turn-1], "content": "{}\n"})), nil
			}
			if last := h[len(h)-1]; last.Role == "user" && last.Automatic {
				got = last.Content
			}
			return answer(), nil
		})
		if status, err := a.Run(context.Background(), "go"); status != "completed" {
			t.Fatal(status, err)
		}
		if got != tc.want {
			t.Errorf("%v: got %q", tc.paths, got)
		}
	}
}
