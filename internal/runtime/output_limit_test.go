package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/provider"
)

// Three of twenty benchmark runs ended with nothing delivered because one
// reply was longer than the output limit.
func TestReplyOverTheOutputLimitIsRetriedInSmallerSteps(t *testing.T) {
	for name, tc := range map[string]struct {
		cutOff int
		want   string
	}{"recovers": {2, "completed"}, "gives up": {99, "budget_exhausted"}} {
		t.Run(name, func(t *testing.T) {
			a, root := testAgent(t)
			a.Grants["create_file"] = true
			requests, told := 0, 0
			a.Provider = modelFunc(func(_ context.Context, h []core.Message, _ []core.Tool, _ func(string)) (core.Reply, error) {
				requests++
				if last := h[len(h)-1]; last.Role == "user" && last.Automatic && last.Content == outputLimitPrompt {
					told++
				}
				switch {
				case requests <= tc.cutOff:
					return core.Reply{}, &provider.FinishError{Reason: "length"}
				case requests == tc.cutOff+1:
					return answer(toolCall("a", "create_file", map[string]any{"path": "out.txt", "content": "x"})), nil
				}
				return answer(), nil
			})
			status, err := a.Run(context.Background(), "go")
			if status != tc.want || told != outputLimitRetries {
				t.Fatalf("status %s (%v), told %d times", status, err, told)
			}
			_, statErr := os.Stat(filepath.Join(root, "out.txt"))
			if tc.want == "completed" && statErr != nil {
				t.Fatal(statErr)
			}
			if tc.want != "completed" && (requests != outputLimitRetries+1 || !strings.Contains(err.Error(), "length")) {
				t.Fatalf("%d requests, error %v", requests, err)
			}
		})
	}
}
