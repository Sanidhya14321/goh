package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDataProblem(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"a.json", `{"a": [1, 2]}`, ""},
		{"a.json", "{\n  \"a\": \"x\" + \"y\"\n}", "line 2: invalid character '+' after object key:value pair: \"  \\\"a\\\": \\\"x\\\" + \\\"y\\\"\""},
		{"a.json", `{"a": 1} trailing`, "line 1"},
		{"a.json", "", "empty"},
		{"tsconfig.json", "// comments are normal here\n{}", ""},
		{"a.jsonl", "{\"a\":1}\n\n{\"a\":2}\n", ""},
		{"a.jsonl", "{\"a\":1}\n{\"a\":\n", "line 2"},
		{"a.csv", "id,name\n1,\"x, y\"\n2,z\n", ""},
		{"a.csv", "id,name,total\n1,x\n2,y\n", `line 2 has 2 values for 3 columns: id="1", name="x", total=MISSING. Find the first`},
		{"a.csv", "id,why\n1,old, not current\n", `id="1", why="old", EXTRA=" not current". Find the first value that sits under the wrong column: put double quotes`},
		{"a.csv", "one column\nfree text, with a comma\n", ""},
		{"a.tsv", "id\tname\n1\n", `id="1", name=MISSING`},
		{"a.txt", "{", ""},
	} {
		got := dataProblem(c.name, []byte(c.content))
		if (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s %q: got %q, want %q", c.name, c.content, got, c.want)
		}
	}
}

// Files a command wrote are found too; older ones and denied ones are not read.
func TestDataProblemsSince(t *testing.T) {
	root := t.TempDir()
	e, err := New(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.DenyPath = func(rel string, _ bool) bool { return rel == "secret.json" }
	start := time.Now().Add(-time.Minute)
	for name, age := range map[string]time.Duration{"old.json": time.Hour, "new.json": 0, "secret.json": 0} {
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, []byte("{"), 0o644); err != nil {
			t.Fatal(err)
		}
		if at := time.Now().Add(-age); os.Chtimes(p, at, at) != nil {
			t.Fatal("chtimes")
		}
	}
	got := e.DataProblems(start)
	if len(got) != 1 || !strings.HasPrefix(got[0], "new.json: ") {
		t.Fatalf("got %q", got)
	}
}
