package coding

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// box is where the model's commands run.
type box interface {
	// exec runs a program in dir (empty: the project) and returns its output,
	// both streams together. The error is a box that doesn't work, not a
	// program that fails.
	exec(ctx context.Context, c command) (output string, code int, err error)
}

type command struct {
	argv    []string
	dir     string
	stdin   []byte
	timeout time.Duration
}

const (
	label     = "vramless-eval"
	maxOutput = 1 << 20 // of one command, kept
	// timedOut is the exit code of timeout(1).
	timedOut = 124
)

// container is a box in Docker: no network, no rights, and limits on memory and
// processes. Nothing of this machine is mounted in it.
type container struct{ name string }

// BuildImage builds the sandbox's image, unless this version of it is there.
func BuildImage(ctx context.Context, fsys fs.FS, log io.Writer) (string, error) {
	dockerfile, err := fs.ReadFile(fsys, "coding/sandbox/Dockerfile")
	if err != nil {
		return "", fmt.Errorf("coding: %w", err)
	}
	sum := sha256.Sum256(dockerfile)
	image := label + ":" + hex.EncodeToString(sum[:])[:12]
	if exec.CommandContext(ctx, "docker", "image", "inspect", image).Run() == nil {
		return image, nil
	}
	cmd := exec.CommandContext(ctx, "docker", "build", "--tag", image, "--label", label, "-")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(dockerfile), log, log
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("coding: build the sandbox's image: %w", err)
	}
	return image, nil
}

// start starts a container that ends by itself after life, so that a runner
// that is killed leaves none behind.
func start(ctx context.Context, image string, life time.Duration) (*container, error) {
	c := &container{name: label + "-" + strings.ToLower(rand.Text())}
	out, err := exec.CommandContext(ctx, "docker", "run", "--detach", "--rm", "--init", "--name", c.name, "--label", label, //nolint:gosec // G204: the runner's own values
		"--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--memory", "3g", "--pids-limit", "1024", "--cpus", "4",
		image, "sleep", strconv.Itoa(int(life.Seconds()))).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("coding: start a container: %w: %s", err, bytes.TrimSpace(out))
	}
	return c, nil
}

// remove deletes the container, also when the run was interrupted.
func (c *container) remove() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "rm", "--force", c.name).CombinedOutput() //nolint:gosec // G204: the runner's own name
	if err != nil {
		return fmt.Errorf("coding: remove %s: %w: %s", c.name, err, bytes.TrimSpace(out))
	}
	return nil
}

func (c *container) exec(ctx context.Context, cmd command) (string, int, error) {
	args := []string{"exec", "--interactive"}
	if cmd.dir != "" {
		args = append(args, "--workdir", cmd.dir)
	}
	// timeout(1) ends the program inside: stopping `docker exec` doesn't.
	args = append(args, c.name, "timeout", "--kill-after=5", strconv.FormatFloat(cmd.timeout.Seconds(), 'f', 0, 64))
	ctx, cancel := context.WithTimeout(ctx, cmd.timeout+15*time.Second)
	defer cancel()
	out, code, err := runCommand(exec.CommandContext(ctx, "docker", append(args, cmd.argv...)...), cmd.stdin) //nolint:gosec // G204: the model's command is an argument, and runs in the container
	if err == nil && code != 0 && strings.HasPrefix(out, "Error response from daemon") {
		return "", -1, fmt.Errorf("coding: %s", strings.TrimSpace(out)) // Docker's own failure, as when the container is gone
	}
	return out, code, err
}

// runCommand runs cmd and returns its output and exit code.
func runCommand(cmd *exec.Cmd, stdin []byte) (string, int, error) {
	out := &capped{}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), out, out
	cmd.WaitDelay = 5 * time.Second // a process left in the background holds the output open
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil, errors.Is(err, exec.ErrWaitDelay):
		return out.String(), 0, nil
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return out.String(), exit.ExitCode(), nil
	}
	return out.String(), -1, fmt.Errorf("coding: run a command: %w", err)
}

// capped keeps the first maxOutput bytes and drops the rest.
type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := maxOutput - c.Len(); room > 0 {
		_, _ = c.Buffer.Write(p[:min(len(p), room)]) // a bytes.Buffer never fails
	}
	return len(p), nil
}
