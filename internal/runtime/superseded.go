package runtime

import (
	"encoding/json"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/session"
)

// Models that rewrite whole files leave every draft in the conversation as a
// tool call, which observation masking does not touch. In goh's benchmark
// logs drafts replaced since were 26% of the context at compaction, and most
// compactions had to pay for a summary. The current version stays in the
// conversation and on disk, so the older turns are removed as pairs, never
// replaced by a placeholder a model could copy into a file.

// dropSuperseded removes superseded writes from the model's view. The journal
// keeps them.
func (a *Agent) dropSuperseded(defs []core.Tool, before int) error {
	view, dropped := withoutSupersededWrites(a.History)
	if dropped == 0 {
		return nil
	}
	after := a.estimate(a.withTaskContext(view), defs)
	d := session.Compaction{Messages: view, Before: before, After: after, Estimator: "UTF-8 bytes (conservative)", Method: "superseded_writes"}
	if e := d.SealReceipt(nil); e != nil {
		return e
	}
	if e := a.Store.Append("context_compacted", d); e != nil {
		return e
	}
	a.History, a.counted = view, tokenAnchor{}
	a.event("context_compacted", map[string]any{"before": before, "after": after, "manual": false, "method": "superseded_writes", "dropped": dropped})
	return nil
}

// withoutSupersededWrites returns history without the turns that only changed
// files a later write_file replaced in full. The two most recent turns stay.
func withoutSupersededWrites(history []core.Message) ([]core.Message, int) {
	failed := map[string]bool{}
	for _, m := range history {
		var r struct {
			Error bool `json:"error"`
		}
		if m.Role == "tool" {
			failed[m.ToolCallID] = json.Unmarshal([]byte(m.Content), &r) != nil || r.Error
		}
	}
	rewritten, drop, recent := map[string]bool{}, map[int]bool{}, 0
	for i := len(history) - 1; i >= 0; i-- {
		calls := history[i].ToolCalls
		if history[i].Role != "assistant" {
			continue
		}
		recent++
		stale := recent > 2 && len(calls) > 0
		for _, c := range calls {
			switch c.Function.Name {
			case "write_file", "create_file", "edit_file":
				stale = stale && rewritten[changedPath(c)]
			default:
				stale = false
			}
		}
		drop[i] = stale
		for _, c := range calls {
			if bad, known := failed[c.ID]; c.Function.Name == "write_file" && known && !bad {
				rewritten[changedPath(c)] = true
			}
		}
	}
	var out []core.Message
	dropped, skipping := 0, false
	for i, m := range history {
		if m.Role != "tool" {
			if skipping = drop[i]; skipping {
				dropped++
			}
		}
		if !skipping {
			out = append(out, m)
		}
	}
	return out, dropped
}

func changedPath(c core.Call) string {
	var a struct {
		Path string `json:"path"`
	}
	json.Unmarshal([]byte(c.Function.Arguments), &a)
	return a.Path
}
