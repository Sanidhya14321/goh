package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
)

// A failed run used to show its error twice, once as raw JSON.
func TestRunErrorIsShownOnceAsText(t *testing.T) {
	m := &model{width: 100, height: 30}
	m.Update(core.Event{Type: "error", Data: map[string]any{"message": `the "window" is too small`}})
	m.Update(doneMsg{status: "failed", err: errors.New(`the "window" is too small`)})
	if n := strings.Count(m.log, `the "window" is too small`); n != 1 || strings.Contains(m.log, "{") {
		t.Fatalf("%d times: %q", n, m.log)
	}
}
