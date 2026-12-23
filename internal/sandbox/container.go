package sandbox

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

var containerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// ContainerCLI finds the container command: docker, or on macOS Apple's
// container when docker is absent. Both take the same run and exec flags here.
func ContainerCLI() (string, error) {
	if path, err := exec.LookPath("docker"); err == nil {
		return path, nil
	}
	if runtime.GOOS == "darwin" {
		if path, err := exec.LookPath("container"); err == nil {
			return path, nil
		}
	}
	return "", errors.New("no container command found (docker, or Apple's container on macOS)")
}

// wrapContainer runs cmd inside a running container with docker exec (or
// container exec),
// in the same working directory (the project is mounted at the same path).
// The command gets the container's environment, not the host's; only the
// client itself receives the DOCKER_* settings it needs.
func wrapContainer(cmd *exec.Cmd, name string) error {
	if !containerName.MatchString(name) {
		return errors.New("sandbox container name is invalid")
	}
	cli, err := ContainerCLI()
	if err != nil {
		return fmt.Errorf("sandbox container is set but %w", err)
	}
	args := []string{cli, "exec", "-i"}
	if cmd.Dir != "" {
		args = append(args, "-w", cmd.Dir)
	}
	args = append(args, name, cmd.Path)
	cmd.Args = append(args, cmd.Args[1:]...)
	cmd.Path = cli
	env := []string{}
	for _, kv := range cmd.Env {
		if k, _, _ := strings.Cut(kv, "="); k == "PATH" || k == "HOME" {
			env = append(env, kv)
		}
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "DOCKER_") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	return nil
}
