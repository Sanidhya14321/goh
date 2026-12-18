package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/tools"
)

// Phase review S3: once a run has read untrusted outside content (a web
// page, search results, MCP output), session approvals for tools that can
// send data out stop applying for the rest of that run, so an injected
// instruction cannot use an earlier approval to send data away unseen.
func TestUntrustedInputSuspendsEgressSessionGrants(t *testing.T) {
	a, _ := testAgent(t)
	a.Config.Experiments = []string{core.ExperimentTaintedApprovals}
	asks := 0
	a.Approve = func(context.Context, core.Permission) (core.Decision, error) {
		asks++
		return core.Decision{Allow: true, Session: true}, nil
	}
	p := core.Permission{Tool: "websearch", Arguments: json.RawMessage(`{"query":"x"}`)}
	a.Permission(context.Background(), p)
	a.Permission(context.Background(), p)
	if asks != 1 {
		t.Fatalf("asked %d times before any untrusted input", asks)
	}
	a.noteUntrusted(toolCall("m", "mcp_read_resource", map[string]any{}), tools.Result{Content: "resource"})
	a.Permission(context.Background(), p)
	if asks != 2 {
		t.Fatal("session grant still applied after reading MCP output")
	}
	// Reading project files is not outside content.
	b, _ := testAgent(t)
	b.noteUntrusted(toolCall("r", "read_file", map[string]any{}), tools.Result{Content: "x"})
	if b.tainted {
		t.Fatal("a file read tainted the run")
	}
}
