package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Capturing the mouse for the wheel took text selection away from the
// terminal, so nothing on screen could be copied by dragging.
func TestDraggingCopiesTheTextOnScreen(t *testing.T) {
	var copied string
	defer func(f func(string) tea.Cmd) { setClipboard = f }(setClipboard)
	setClipboard = func(s string) tea.Cmd { copied = s; return nil }

	h := &hostModel{}
	h.Update(tea.WindowSizeMsg{Width: 130, Height: 30})
	m := &model{log: "first alpha line\nsecond 界 line\nthird line"}
	h.show(showScreen{model: m, done: make(chan error, 1)})
	rows := strings.Split(h.View().Content, "\n")
	y := -1
	for i, row := range rows {
		if strings.Contains(row, "first alpha line") {
			y = i
		}
	}
	if y < 0 {
		t.Fatal("transcript not on screen")
	}
	drag := func(x0, y0, x1, y1 int) {
		copied = ""
		h.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x0, Y: y0})
		h.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: x1, Y: y1})
		if x0 != x1 && !strings.Contains(h.View().Content, "\x1b[0;7m") {
			t.Fatal("selection is not highlighted")
		}
		h.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: x1, Y: y1})
	}
	if drag(8, y, 12, y); copied != "alpha" {
		t.Fatalf("one row: %q", copied)
	}
	if drag(12, y, 8, y); copied != "alpha" {
		t.Fatalf("dragged backwards: %q", copied)
	}
	// Several rows: no margin, no padding, nothing from the sidebar.
	if drag(8, y, 10, y+1); copied != "alpha line\nsecond 界" {
		// column 10 is the first cell of the wide character
		t.Fatalf("two rows: %q", copied)
	}
	if !strings.Contains(m.status, "Copied") {
		t.Fatalf("no confirmation: %q", m.status)
	}
	if strings.Contains(h.View().Content, "\x1b[0;7m") {
		t.Fatal("highlight left behind")
	}
	// A plain click copies nothing.
	if drag(8, y, 8, y); copied != "" {
		t.Fatalf("click copied %q", copied)
	}
	// A key ends a selection whose release never arrived.
	h.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 8, Y: y})
	h.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: 12, Y: y})
	h.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.input != "x" || strings.Contains(h.View().Content, "\x1b[0;7m") {
		t.Fatalf("typing after a drag: input %q", m.input)
	}
}

// Terminal.app ignores the clipboard escape sequence, so macOS also gets
// the text through pbcopy.
func TestClipboardAlsoUsesPbcopy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for pbcopy is a shell script")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(filepath.Join(dir, "pbcopy"), []byte("#!/bin/sh\ncat > '"+out+"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	pbcopy("héllo", filepath.Join(dir, "pbcopy"))
	if b, _ := os.ReadFile(out); string(b) != "héllo" {
		t.Fatalf("%q", b)
	}
}
