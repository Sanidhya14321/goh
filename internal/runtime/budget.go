package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Budget awareness. A run capped by max_run_seconds, max_tool_calls or
// max_run_tokens tells the model how much is left when a budget crosses
// half, three quarters and nine tenths of its limit, so it can plan the
// rest of the run instead of being stopped mid-task. "Budget-Aware Tool-Use
// Enables Effective Agent Scaling" (arXiv:2511.17006) shows an agent that
// sees its remaining budget uses it better; here the note is sent at most
// three times per budget, on the newest tool result, so earlier requests
// stay byte-identical for the prompt cache. Every run has a turn limit, so
// that one is mentioned only from three quarters on.

var budgetMarks = []int{50, 75, 90}

// budgetState is per-run: the highest mark already reported per budget,
// and when the run began.
type budgetState struct {
	started  time.Time
	reported map[string]int
	turns    int // model turns begun
}

func (a *Agent) resetBudget(started time.Time) {
	a.budget = budgetState{started: started, reported: map[string]int{}}
}

// budgetNote returns one line when a budget has crossed a mark not yet
// reported, or "". Only the top-level run reports: child tasks share the
// parent's time and stop with their own error.
func (a *Agent) budgetNote(ctx context.Context) string {
	if a.depth != 0 || a.budget.reported == nil {
		return ""
	}
	var parts []string
	crossed, top := false, 0
	check := func(name string, used, limit float64, left string) {
		if limit <= 0 {
			return
		}
		pct := int(used * 100 / limit)
		mark := 0
		for _, m := range budgetMarks {
			if pct >= m {
				mark = m
			}
		}
		if mark > a.budget.reported[name] {
			a.budget.reported[name] = mark
			crossed = true
		}
		if mark > 0 {
			top = max(top, pct)
			parts = append(parts, left)
		}
	}
	if s := a.Config.MaxRunSeconds; s > 0 {
		used := time.Since(a.budget.started).Seconds()
		if d, ok := ctx.Deadline(); ok {
			used = float64(s) - time.Until(d).Seconds()
		}
		left := max(0, float64(s)-used)
		check("time", used, float64(s), fmt.Sprintf("%s of %s left", shortDuration(left), shortDuration(float64(s))))
	}
	if n := a.Config.MaxTurns; a.budget.turns*4 >= n*3 {
		check("turns", float64(a.budget.turns), float64(n), fmt.Sprintf("%d of %d model turns left", max(0, n-a.budget.turns), n))
	}
	if n := a.Config.MaxToolCalls; n > 0 {
		check("tool_calls", float64(a.toolCalls), float64(n), fmt.Sprintf("%d of %d tool calls left", max(0, n-a.toolCalls), n))
	}
	if n := a.Config.MaxRunTokens; n > 0 {
		check("tokens", float64(a.runTokens), float64(n), fmt.Sprintf("%d of %d tokens left", max(0, n-a.runTokens), n))
	}
	if limit := a.Config.MaxRunCost; limit > 0 {
		check("cost", a.runCost, limit, fmt.Sprintf("$%.2f of $%.2f left", max(0, limit-a.runCost), limit))
	}
	if !crossed {
		return ""
	}
	advice := "Plan the remaining work to fit."
	if top >= 90 {
		advice = "Finish now: make sure the required results are in place."
	}
	note := "Run budget: " + strings.Join(parts, "; ") + ". " + advice
	if top >= 75 {
		if missing := a.missingNamedFiles(ctx); len(missing) > 0 {
			note += " Named in the request but not in the project yet: " + strings.Join(missing, ", ") + "."
		}
	}
	return note
}

// namedFile matches a file name with an extension, with or without folders.
// URLs, globs and placeholders such as <name>.txt are not names.
var namedFile = regexp.MustCompile(`(^|[^\w./*<{:>-])(/?(?:[\w.-]+/)*[\w.-]*\w\.[A-Za-z][A-Za-z0-9]{0,7})`)

// notNameEnd is what cannot follow a file name: a longer word, a folder, a
// glob or a call such as os.path.join(.
var notNameEnd = regexp.MustCompile(`[\w/*(]`)

// missingNamedFiles lists up to eight files the request names that no path in
// the project ends with, so a name relative to a subfolder counts as present.
func (a *Agent) missingNamedFiles(ctx context.Context) []string {
	names := namedFile.FindAllStringSubmatchIndex(a.runPrompt, -1)
	if len(names) == 0 || a.Tools == nil {
		return nil
	}
	r := a.Tools.Execute(ctx, "list_files", json.RawMessage(`{"limit":1000}`))
	var project struct {
		Files     []string `json:"files"`
		Truncated bool     `json:"truncated"`
	}
	if r.Error || json.Unmarshal([]byte(r.Content), &project) != nil || project.Truncated {
		return nil
	}
	var missing []string
	has := func(files []string, name string) bool {
		return slices.ContainsFunc(files, func(f string) bool { return f == name || strings.HasSuffix(f, "/"+name) })
	}
	for _, m := range names {
		if m[1] < len(a.runPrompt) && notNameEnd.MatchString(a.runPrompt[m[1]:m[1]+1]) {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a.runPrompt[m[4]:m[5]], filepath.ToSlash(a.Store.Project)+"/"), "./")
		if len(missing) == 8 || has(project.Files, name) || has(missing, name) {
			continue
		}
		path := filepath.FromSlash(name)
		if !filepath.IsAbs(path) {
			path = filepath.Join(a.Store.Project, path)
		}
		// The listing leaves out ignored files, such as build output.
		if _, err := os.Stat(path); err != nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// shortDuration renders seconds as "45s", "12m" or "1h05m".
func shortDuration(sec float64) string {
	s := int(sec + 0.5)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	default:
		return fmt.Sprintf("%dh%02dm", s/3600, s/60%60)
	}
}
