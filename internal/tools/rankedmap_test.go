package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Phase review K3: with RankedMap, an unfiltered repo_map orders files by
// PageRank over who-references-whose-definitions, so a limit keeps the
// widely used code and drops what nothing references.
func TestRankedRepoMapKeepsReferencedCode(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) { os.WriteFile(filepath.Join(root, name), []byte("package demo\n"+body), 0600) }
	write("a.go", "func A() { Helper(); Format() }\n")
	write("b.go", "func B() { Helper() }\n")
	write("c.go", "func C() { Helper(); Format() }\n")
	write("util.go", "func Helper() {}\nfunc Format() {}\n")
	write("zz_unused.go", "func Unused() {}\n")
	names := func(ranked bool) []string {
		e, _ := New(root, t.TempDir())
		e.RankedMap = ranked
		out := decodeEfficiency(t, e.Execute(context.Background(), "repo_map", json.RawMessage(`{"limit":2}`)))
		var got []string
		for _, s := range out["symbols"].([]any) {
			got = append(got, s.(map[string]any)["name"].(string))
		}
		if ranked && out["ranking"] != "pagerank" {
			t.Fatal(out)
		}
		return got
	}
	if got := names(true); len(got) != 2 || got[0] != "Helper" || got[1] != "Format" {
		t.Fatalf("ranked: %v", got)
	}
	if got := names(false); got[0] != "A" {
		t.Fatalf("unranked order changed: %v", got)
	}
}
