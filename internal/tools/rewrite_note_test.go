package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// In a benchmark a small model retyped a 200-line script for each one-line
// fix until it ran out of time.
func TestWriteFileNotesNeedlessRewrites(t *testing.T) {
	e, err := New(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for i := range 40 {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	write := func(name string, lines []string) string {
		raw, _ := json.Marshal(map[string]string{"path": name, "content": strings.Join(lines, "\n") + "\n"})
		r := e.Execute(context.Background(), "write_file", raw)
		if r.Error {
			t.Fatal(r.Content)
		}
		var body struct{ Note string }
		if err := json.Unmarshal([]byte(r.Content), &body); err != nil {
			t.Fatal(err)
		}
		return body.Note
	}
	if n := write("a.py", lines); n != "" {
		t.Errorf("new file: %q", n)
	}
	lines[20] = "fixed"
	if n := write("a.py", lines); !strings.Contains(n, "39 of its 40 lines") || !strings.Contains(n, "edit_file") {
		t.Errorf("one line changed: %q", n)
	}
	if n := write("a.py", lines); !strings.Contains(n, "nothing changed") {
		t.Errorf("same content: %q", n)
	}
	for i := range 20 {
		lines[i] = fmt.Sprintf("new %d", i)
	}
	if n := write("a.py", lines); n != "" {
		t.Errorf("half rewritten: %q", n)
	}
	write("short.py", lines[:10])
	if n := write("short.py", append([]string{"x"}, lines[1:10]...)); n != "" {
		t.Errorf("short file: %q", n)
	}
}
