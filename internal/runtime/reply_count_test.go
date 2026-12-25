package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// A reply's size is what the provider counted, not its bytes at the ratio
// learned from dense data read just before. On a 32k window a 30 KB script
// written after three small tables was taken for 20,000 tokens, and the run
// ended as out of context with 12,000 used.
func TestReplySizeFollowsProviderCount(t *testing.T) {
	a, root := testAgent(t)
	a.Config.ContextWindow, a.Config.OutputBudget = 32768, 8192
	os.WriteFile(filepath.Join(root, "data.csv"), []byte(strings.Repeat("S1001,01/05/2025,C001,39.98\n", 110)), 0o600)
	script := strings.Repeat("total = total + parse_amount(row)\n", 900)
	a.Approve = func(context.Context, core.Permission) (core.Decision, error) { return core.Decision{Allow: true}, nil }
	turns, first := 0, 0
	a.Provider = modelFunc(func(_ context.Context, history []core.Message, defs []core.Tool, _ func(string)) (core.Reply, error) {
		if len(defs) == 0 {
			t.Error("asked for a summary with less than half the window used")
			return answer(), nil
		}
		turns++
		size, _ := requestBytes(history, defs)
		var r core.Reply
		switch turns {
		case 1:
			first = size
			r = answer(toolCall("1", "read_file", map[string]any{"path": "data.csv"}))
			r.Usage = &core.Usage{Prompt: 3400, Completion: 60}
		case 2:
			r = answer(toolCall("2", "write_file", map[string]any{"path": "clean.py", "content": script}))
			r.Usage = &core.Usage{Prompt: 3400 + (size-first)*10/18, Completion: 7100}
		default:
			r = answer()
		}
		return r, nil
	})
	if status, err := a.Run(context.Background(), "clean the data"); status != "completed" || turns < 3 {
		t.Fatal(status, err, "turns "+strconv.Itoa(turns))
	}
}

// Compaction changes what the count was for, so it no longer applies.
func TestCompactionDropsReplyCount(t *testing.T) {
	a := contextAgent(t)
	a.History = append(a.History, core.Message{Role: "user", Content: "active task"})
	readGroups(a, 6, 6000)
	a.counted = tokenAnchor{model: a.Config.Model, bytes: 1 << 30, tokens: 1}
	if err := a.compact(context.Background(), nil); err != nil || a.counted.bytes != 0 {
		t.Fatal("stale count kept", err, a.counted)
	}
}
