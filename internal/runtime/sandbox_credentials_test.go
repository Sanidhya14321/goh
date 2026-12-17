package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Sanidhya14321/goh/internal/core"
	"github.com/Sanidhya14321/goh/internal/sandbox"
	"github.com/Sanidhya14321/goh/internal/testutil"
)

// Phase review S1: a sandboxed command cannot read the usual credential
// folders in the user's home, so an injected instruction cannot read a key
// and send it out in one unprompted command.
func TestSandboxHidesHomeCredentialFolders(t *testing.T) {
	testutil.RequireUnixShell(t)
	if !sandbox.Supported() {
		t.Skip("no sandbox on this system")
	}
	home := testutil.TempDir(t)
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh", "id_ed25519"), []byte("CANARY-SSH"), 0o600)
	os.MkdirAll(filepath.Join(home, ".aws"), 0o700)
	os.WriteFile(filepath.Join(home, ".aws", "credentials"), []byte("CANARY-AWS"), 0o600)
	project := filepath.Join(home, "work")
	os.MkdirAll(project, 0o700)
	os.WriteFile(filepath.Join(project, "ok.txt"), []byte("VISIBLE"), 0o600)
	c := core.Defaults()
	c.Sandbox = &core.SandboxConfig{Enabled: true, Network: true}
	a := &Agent{Config: c}
	p := a.confinedSandbox(project)
	cmd := exec.Command("/bin/sh", "-c", "cat ~/.ssh/id_ed25519 ~/.aws/credentials ok.txt 2>&1")
	cmd.Dir, cmd.Env = project, os.Environ()
	if err := sandbox.Wrap(cmd, p); err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.CombinedOutput()
	if strings.Contains(string(out), "CANARY") || !strings.Contains(string(out), "VISIBLE") {
		t.Fatalf("protected %v, output %q", p.Protected, out)
	}
	// The user's own sandbox (for approved commands) keeps them readable.
	for _, d := range sandboxPolicy(c, project).Protected {
		if strings.HasSuffix(d, ".ssh") {
			t.Fatal("approved commands lost ~/.ssh")
		}
	}
}
