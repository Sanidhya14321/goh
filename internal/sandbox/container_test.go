package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWrapContainerArgs(t *testing.T) {
	if _, err := ContainerCLI(); err != nil {
		t.Skip(err)
	}
	cmd := exec.Command("/bin/sh", "-c", "echo hi")
	cmd.Dir = "/work/p"
	cmd.Env = []string{"PATH=/usr/bin", "SECRET_TOKEN=x"}
	if err := Wrap(cmd, &Policy{Container: "goh-c1"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(cmd.Args[1:], " ")
	if got != "exec -i -w /work/p goh-c1 /bin/sh -c echo hi" {
		t.Fatalf("args %q", got)
	}
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "SECRET_TOKEN") {
			t.Fatal("host environment passed to the container client")
		}
	}
	if err := Wrap(exec.Command("true"), &Policy{Container: "bad name;rm"}); err == nil {
		t.Fatal("invalid name accepted")
	}
}

func TestContainerCLIPrefersDocker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if _, err := ContainerCLI(); err == nil {
		t.Fatal("found a container command on an empty PATH")
	}
	for _, name := range []string{"container", "docker"} {
		if name == "container" && runtime.GOOS != "darwin" {
			continue
		}
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got, err := ContainerCLI(); err != nil || filepath.Base(got) != name {
			t.Fatalf("got %q, %v; want %s", got, err, name)
		}
	}
}

// Runs only where a container named by GOH_TEST_CONTAINER is running.
func TestContainerExec(t *testing.T) {
	name := os.Getenv("GOH_TEST_CONTAINER")
	if name == "" {
		t.Skip("set GOH_TEST_CONTAINER to a running container")
	}
	cmd := exec.Command("/bin/sh", "-c", "cat /etc/os-release | head -1; test ! -e /Users")
	if err := Wrap(cmd, &Policy{Container: name}); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
}
