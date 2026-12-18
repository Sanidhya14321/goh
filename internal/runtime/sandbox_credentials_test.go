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
	// Not under the system temporary folder: sandboxed commands may write
	// there, and Landlock's grants are unions, so a home inside it would stay
	// readable on Linux.
	home, err := os.MkdirTemp(".", "credhome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if home, err = filepath.Abs(home); err != nil {
		t.Fatal(err)
	}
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

// Where the sandbox cannot hide a folder inside a writable one (Linux), a
// project that contains the credential folders (goh started in ~) must ask
// before auto commands, so they count as nested restrictions.
func TestCredentialFoldersCountAsNestedRestrictions(t *testing.T) {
	home := testutil.TempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	a := &Agent{Config: core.Defaults()}
	found := false
	for _, d := range a.nestedRestrictions(home) {
		found = found || d == filepath.Join(home, ".ssh")
	}
	if !found {
		t.Fatal("~/.ssh is not a nested restriction of ~")
	}
	if got := a.nestedRestrictions(filepath.Join(home, "work")); len(got) != 0 {
		for _, d := range got {
			if strings.HasPrefix(d, home+string(filepath.Separator)+".") {
				t.Fatal("a project beside the credential folders is restricted:", got)
			}
		}
	}
}
