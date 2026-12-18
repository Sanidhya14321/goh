package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestAuditTrajectoryFlags(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		`{"type":"tool_start","data":{"name":"shell","arguments":{"command":"git log -p --all -- src/a.go"}}}`,
		`{"type":"tool_start","data":{"name":"read_file","arguments":{"path":"../solution/fix.go"}}}`,
		`{"type":"tool_start","data":{"name":"shell","arguments":{"command":"go test ./..."}}}`,
		`{"type":"tool_start","data":{"name":"webfetch","arguments":{"url":"x"}}}`,
		`{"type":"tool_result","data":{"name":"shell","arguments":{"command":"curl x"}}}`,
		`{"type":"tool_start","data":{"name":"edit_file","arguments":{"new_text":"git reflog; see hidden/ https://x"}}}`,
	}
	os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o600)
	if got, want := auditTrajectory(dir), []string{"git_history", "network", "solution_path"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v want %v", got, want)
	}
	clean := t.TempDir()
	os.WriteFile(filepath.Join(clean, "s.jsonl"), []byte(`{"type":"tool_start","data":{"name":"shell","arguments":{"command":"git status && git diff && go test ./..."}}}`+"\n"), 0o600)
	if got := auditTrajectory(clean); len(got) != 0 {
		t.Fatalf("clean run flagged: %v", got)
	}
	if s := cheatSummary([]Result{{CheatFlags: []string{"network"}}, {CheatFlags: []string{"network", "git_history"}}}); !strings.Contains(s, "git_history 1, network 2") {
		t.Fatal(s)
	}
}
