package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Sanidhya14321/goh/internal/core"
)

// repeatLimit is how many identical consecutive calls (same tool and exact
// arguments) are allowed before the user is asked, as in OpenCode's doom-loop
// guard. Repetition is a common failure of tool-using agents (SWE-agent); a
// stuck model otherwise spends its whole turn budget.
const repeatLimit = 3

const repeatStopped = "Stopped: this exact call was repeated"

// alternateStopped marks the other stuck shape: two calls taking turns
// (A B A B …), which the identical-call count never sees (OpenHands' stuck
// detector checks the same pattern).
const alternateStopped = "Stopped: two calls were repeated alternately"

// redirectLimit is how many stuck calls an unattended run answers with "try
// something else", as a user would, before it stops. Stopping at the first one
// left the rest of the task undone.
const redirectLimit = 3

// checkRepeat returns a non-empty tool result text when the call must not run.
// From the third identical call on, the user must approve it even if the tool
// itself is already granted; without an interactive approver the call is
// refused, and the run stops once redirectLimit refusals did not help.
// A "session" approval of repeated_call allows repeats for the rest of the
// session. Returned errors are journal failures.
func (a *Agent) checkRepeat(ctx context.Context, c core.Call, preview string) (string, error) {
	key := callKey(c)
	if key == a.lastCall {
		a.repeats++
	} else {
		a.lastCall, a.repeats = key, 1
	}
	if c.Function.Name == "question" || c.Function.Name == "job_output" {
		return "", nil
	}
	a.recentCalls = append(a.recentCalls, key)
	if len(a.recentCalls) > 2*repeatLimit {
		a.recentCalls = a.recentCalls[1:]
	}
	if a.repeats < repeatLimit && alternating(a.recentCalls) {
		a.recentCalls = nil // ask once per stretch, not on every later call
		return a.askStuck(ctx, c, preview, fmt.Sprintf("The model has alternated between two calls %d times in a row (this %s call is one of them). It may be stuck.", repeatLimit, c.Function.Name), alternateStopped+"; nobody was available to approve it.")
	}
	if a.repeats < repeatLimit {
		return "", nil
	}
	return a.askStuck(ctx, c, preview, fmt.Sprintf("The model has requested this exact %s call %d times in a row. It may be stuck.", c.Function.Name, a.repeats), fmt.Sprintf("%s %d times; nobody was available to approve it.", repeatStopped, a.repeats))
}

// alternating reports a full window of two distinct calls taking turns.
func alternating(keys []string) bool {
	if len(keys) < 2*repeatLimit || keys[0] == keys[1] {
		return false
	}
	for i := 2; i < len(keys); i++ {
		if keys[i] != keys[i-2] {
			return false
		}
	}
	return true
}

// askStuck asks the user whether a call that looks stuck may run again.
func (a *Agent) askStuck(ctx context.Context, c core.Call, preview, why, unattended string) (string, error) {
	if len(preview) > 2048 {
		preview = strings.ToValidUTF8(preview[:2048], "") + "…"
	}
	d, err := a.Permission(ctx, core.Permission{Tool: "repeated_call",
		Preview:   fmt.Sprintf("%s\n\n%s\n\nAllow it again?", why, preview),
		Arguments: []byte(c.Function.Arguments)})
	switch {
	case errors.Is(err, errPermission):
		if a.redirects < redirectLimit {
			a.redirects++
			return fmt.Sprintf("Not executed: this %s call repeats earlier ones that did not help. Do something different: read the last results for what is actually wrong and change that, or leave this step, finish the rest of the task and say what is still wrong.", c.Function.Name), nil
		}
		return unattended, nil
	case err != nil:
		if ctx.Err() != nil {
			return "Not executed: run interrupted", nil
		}
		return "", err
	case !d.Allow:
		return fmt.Sprintf("Permission denied: the user declined repeating this exact %s call. Try a different approach.", c.Function.Name), nil
	}
	return "", nil
}

// callKey identifies a call for repetition checks: the tool name and its
// arguments in canonical JSON form, so key order or spacing changes do not
// disguise a repeat.
func callKey(c core.Call) string {
	var v any
	if json.Unmarshal([]byte(c.Function.Arguments), &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			return c.Function.Name + "\x00" + string(b)
		}
	}
	return c.Function.Name + "\x00" + c.Function.Arguments
}
