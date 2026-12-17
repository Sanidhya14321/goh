package runtime

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/sandbox"
)

// credentialDirs are folders under the home folder that hold keys and
// cloud or cluster credentials. Commands an access level runs without asking
// cannot read them (confinedSandbox); approved commands still can.
var credentialDirs = []string{".ssh", ".aws", ".gnupg", ".azure", ".kube", ".docker", ".config/gcloud", ".config/gh"}

// sandboxPolicy turns the user's sandbox setting into a policy: writes only
// in the project, temporary folders and listed paths; GoHarness's own config,
// credentials and session state are unreadable.
func sandboxPolicy(c core.Config, project string) *sandbox.Policy {
	if c.Sandbox == nil || !c.Sandbox.Enabled && c.Sandbox.Container == "" {
		return nil
	}
	if c.Sandbox.Container != "" {
		return &sandbox.Policy{Container: c.Sandbox.Container}
	}
	p := &sandbox.Policy{Network: c.Sandbox.Network, Writable: append([]string{project}, sandbox.TempDirs()...)}
	// Git runs hooks and config-defined commands outside the sandbox, so a
	// sandboxed command must not be able to plant them. The rest of .git stays
	// writable so commands such as git add and git commit still work.
	if info, err := os.Stat(filepath.Join(project, ".git")); err == nil && info.IsDir() {
		p.ReadOnly = []string{filepath.Join(project, ".git", "hooks"), filepath.Join(project, ".git", "config")}
	}
	home, _ := os.UserHomeDir()
	for _, w := range c.Sandbox.Writable {
		if home != "" && (w == "~" || strings.HasPrefix(w, "~/")) {
			w = filepath.Join(home, strings.TrimPrefix(w, "~"))
		}
		p.Writable = append(p.Writable, w)
	}
	if cfg, err := core.UserConfigPath(); err == nil {
		p.Protected = append(p.Protected, filepath.Dir(cfg))
	}
	if c.SessionDir != "" {
		p.Protected = append(p.Protected, filepath.Dir(c.SessionDir))
	}
	// Never hide a folder that contains the project itself. Compare resolved
	// paths: /var/folders/… and /private/var/folders/… are the same place.
	resolved := func(dir string) string {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return r
		}
		return filepath.Clean(dir)
	}
	kept := p.Protected[:0]
	for _, d := range p.Protected {
		if rel, err := filepath.Rel(resolved(d), resolved(project)); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			kept = append(kept, d)
		}
	}
	p.Protected = kept
	return p
}
