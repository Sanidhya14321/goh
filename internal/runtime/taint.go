package runtime

import (
	"strings"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/tools"
)

// noteUntrusted marks the run tainted once a tool returned content from
// outside the project and the user: web pages, search results, MCP output.
// A cheap form of the plan-then-execute and CaMeL defences: after untrusted
// input, actions that can send data out need fresh approval.
func (a *Agent) noteUntrusted(c core.Call, r tools.Result) {
	if r.Error && r.Content == "Permission denied; no operation executed" {
		return // nothing was read
	}
	name := strings.TrimPrefix(c.Function.Name, "child:")
	if name == "webfetch" || name == "websearch" || name == "mcp_read_resource" || a.External != nil && a.External.Has(name) {
		a.tainted = true
	}
}

// egress reports the web tools, which can carry data out in a URL or query.
// MCP tools are not included: their servers were configured by the user, and
// re-asking on every call would make session approvals useless for them.
func (a *Agent) egress(tool string) bool {
	name := strings.TrimPrefix(tool, "child:")
	return a.Config.Experiment(core.ExperimentTaintedApprovals) && (name == "webfetch" || name == "websearch")
}
