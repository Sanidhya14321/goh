package runtime

import (
	"encoding/json"
	"strings"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/session"
)

// --- fresh-attempt ---------------------------------------------------------

// Models lose most of their debugging ability after two or three tries in one
// conversation (the Debugging Decay Index, arXiv:2506.18403). In goh's own
// benchmark logs a third of a small model's script errors were the error it
// had just had, after retyping the same script. When a command fails with the
// error it failed with before, the earlier tries leave the model's view: it
// goes on from the request, what it read, the files as they are now and the
// latest error. The journal keeps everything.

// freshAttempt drops the superseded tries after a repeated failure.
func (a *Agent) freshAttempt(defs []core.Tool) error {
	if !a.Config.Experiment(core.ExperimentFreshAttempt) {
		return nil
	}
	view, dropped := dropFailedAttempts(a.History)
	if dropped == 0 {
		return nil
	}
	before, after := a.estimate(a.modelHistory(), defs), a.estimate(a.withTaskContext(view), defs)
	d := session.Compaction{Messages: view, Before: before, After: after, Estimator: "UTF-8 bytes (conservative)", Method: "failed_attempts"}
	if e := d.SealReceipt(nil); e != nil {
		return e
	}
	if e := a.Store.Append("context_compacted", d); e != nil {
		return e
	}
	a.History, a.counted = view, tokenAnchor{}
	a.event("context_compacted", map[string]any{"before": before, "after": after, "manual": false, "method": "failed_attempts", "dropped": dropped})
	return nil
}

// dropFailedAttempts returns history without the superseded turns of the
// current request, if its last result repeats an earlier failure. A turn (an
// assistant message and its results) goes only when nothing in it still
// counts: failed commands that ended in the same error, and changes to files
// written again in full since.
func dropFailedAttempts(history []core.Message) ([]core.Message, int) {
	results := map[string]string{}
	start, last := 0, -1
	for i, m := range history {
		switch {
		case m.Role == "user" && !m.Automatic:
			start = i + 1
		case m.Role == "assistant":
			last = i
		case m.Role == "tool":
			results[m.ToolCallID] = m.Content
		}
	}
	if last < start || len(history[last].ToolCalls) == 0 {
		return history, 0
	}
	calls := history[last].ToolCalls
	failure := failureLine(calls[len(calls)-1], results)
	if failure == "" {
		return history, 0
	}
	rewritten := map[string]bool{} // files written in full after the turn looked at
	drop := map[int]bool{}
	repeated := false
	for i := last; i >= start; i-- {
		if history[i].Role != "assistant" || len(history[i].ToolCalls) == 0 {
			continue
		}
		stale := i != last
		for _, c := range history[i].ToolCalls {
			switch c.Function.Name {
			case "shell":
				same := failureLine(c, results) == failure
				repeated = repeated || same && i != last
				stale = stale && same
			case "write_file", "create_file", "edit_file":
				stale = stale && rewritten[changedPath(c)]
			default:
				stale = false
			}
		}
		for _, c := range history[i].ToolCalls {
			var r struct {
				Error bool `json:"error"`
			}
			if c.Function.Name == "write_file" && json.Unmarshal([]byte(results[c.ID]), &r) == nil && !r.Error {
				rewritten[changedPath(c)] = true
			}
		}
		drop[i] = stale
	}
	if !repeated {
		return history, 0
	}
	var out []core.Message
	dropped, skipping := 0, false
	for i, m := range history {
		if m.Role != "tool" {
			skipping = drop[i]
			if skipping {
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

// failureLine is the last line a failed command printed, where programs name
// the error ("KeyError: 'service'"). A line without a colon ("FAIL", "exit
// status 1") does not say which error it was.
func failureLine(c core.Call, results map[string]string) string {
	if c.Function.Name != "shell" {
		return ""
	}
	var envelope struct {
		Content string `json:"content"`
	}
	var r struct {
		ExitCode int    `json:"exit_code"`
		Output   string `json:"output"`
	}
	if json.Unmarshal([]byte(results[c.ID]), &envelope) != nil || json.Unmarshal([]byte(envelope.Content), &r) != nil || r.ExitCode == 0 {
		return ""
	}
	out := strings.TrimSpace(r.Output)
	line := strings.TrimSpace(out[strings.LastIndex(out, "\n")+1:])
	if !strings.Contains(line, ":") {
		return ""
	}
	return line
}
