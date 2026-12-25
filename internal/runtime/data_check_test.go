package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/testutil"
)

// A benchmark run lost a whole review because one misplaced quote made its
// JSON report unreadable and nothing said so.
func TestBrokenDataFilesAreReported(t *testing.T) {
	testutil.RequireUnixShell(t)
	a, _ := testAgent(t)
	a.Config.CompletionCheck = nil
	a.Grants["create_file"], a.Grants["shell"] = true, true
	turn, reminders, noted := 0, 0, false
	a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
		turn++
		last := h[len(h)-1]
		if last.Role == "user" && strings.HasPrefix(last.Content, dataCheckPrompt) {
			reminders++
			if !strings.Contains(last.Content, "table.csv: line 2 has 1 values for 2 columns") || strings.Contains(last.Content, "report.json") {
				t.Errorf("reminder %q", last.Content)
			}
		}
		switch turn {
		case 1:
			return answer(toolCall("a", "create_file", map[string]any{"path": "report.json", "content": "{\"a\": \"b\" c}"})), nil
		case 2:
			noted = strings.Contains(last.Content, "not valid JSON: line 1") && strings.Contains(last.Content, "a short script")
			return answer(toolCall("b", "shell", map[string]any{"command": "echo '{}' > report.json; printf 'a,b\\n1\\n' > table.csv"})), nil
		}
		return answer(), nil
	})
	if status, err := a.Run(context.Background(), "go"); status != "completed" {
		t.Fatal(status, err)
	}
	if !noted || reminders != 1 {
		t.Fatalf("write result noted the problem: %v; reminders %d, want 1", noted, reminders)
	}
}
