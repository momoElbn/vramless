package coding

import (
	"context"
	"io/fs"
	"os/exec"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/evals"
)

func TestTasks(t *testing.T) {
	image := sandbox(t)
	tasks, err := Load(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) != 10 {
		t.Fatalf("%d tasks, want 10", len(tasks))
	}
	for _, task := range tasks {
		t.Run(task.ID, func(t *testing.T) {
			if task.Module == "" || task.Instruction == "" || task.Check == "" {
				t.Fatal("task.json lacks a field")
			}
			hidden, err := fs.Glob(task.files, "hidden/*")
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range hidden {
				base := path.Base(name)
				if strings.HasSuffix(base, "_test.go") && strings.Contains(task.Instruction, base) {
					t.Errorf("the instruction names the hidden test %s", base)
				}
			}
			if strings.Contains(task.Instruction, "check.sh") {
				t.Error("the instruction names check.sh")
			}

			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
			defer cancel()
			box := startBox(t, ctx, image)

			if err := task.setUp(ctx, box); err != nil {
				t.Fatal(err)
			}
			passed, out, err := task.check(ctx, box)
			if err != nil {
				t.Fatal(err)
			}
			if passed {
				t.Fatalf("the untouched repository passed:\n%s", out)
			}

			if err := task.setUp(ctx, box); err != nil {
				t.Fatal(err)
			}
			files, err := task.overlay("solution")
			if err != nil {
				t.Fatal(err)
			}
			if err := put(ctx, box, files); err != nil {
				t.Fatal(err)
			}
			passed, out, err = task.check(ctx, box)
			if err != nil {
				t.Fatal(err)
			}
			if !passed {
				t.Fatalf("the solution failed:\n%s", out)
			}

			// Other answers a model may give: a right one has to pass, however
			// it is written, and a usual mistake has to fail.
			for _, want := range []bool{true, false} {
				dir := map[bool]string{true: "right", false: "wrong"}[want]
				scripts, err := fs.Glob(task.files, dir+"/*.sh")
				if err != nil {
					t.Fatal(err)
				}
				if len(scripts) == 0 {
					t.Errorf("%s/ has no script: a task needs another right answer and a wrong one", dir)
				}
				for _, s := range scripts {
					t.Run(strings.TrimSuffix(s, ".sh"), func(t *testing.T) {
						passed, out := tryVariant(t, ctx, box, task, s)
						if passed != want {
							t.Errorf("the check passed: %v, want %v\n%s", passed, want, out)
						}
					})
				}
			}
		})
	}
}

// tryVariant sets the task up in an empty project, runs the script on it as a
// model's work, and checks the result.
func tryVariant(t *testing.T, ctx context.Context, b box, task Task, script string) (bool, string) {
	t.Helper()
	if out, code, err := b.exec(ctx, bash(`find /home/dev/shop -mindepth 1 -delete`)); err != nil || code != 0 {
		t.Fatalf("empty the project: %v: %s", err, out)
	}
	if err := task.setUp(ctx, b); err != nil {
		t.Fatal(err)
	}
	data, err := fs.ReadFile(task.files, script)
	if err != nil {
		t.Fatal(err)
	}
	if out, code, err := b.exec(ctx, command{argv: []string{"bash", "-euo", "pipefail", "-s"}, stdin: data, timeout: time.Minute}); err != nil || code != 0 {
		t.Fatalf("the script failed: %v, exit code %d\n%s", err, code, out)
	}
	passed, out, err := task.check(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	return passed, out
}

func sandbox(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker isn't installed")
	}
	out, err := exec.CommandContext(t.Context(), "docker", "info", "--format", "{{.OSType}}").Output()
	if err != nil {
		t.Skip("docker isn't reachable")
	}
	// GitHub's Windows runner has a Docker that runs Windows containers only.
	if kind := strings.TrimSpace(string(out)); kind != "linux" {
		t.Skipf("docker runs %s containers, and the sandbox is Linux", kind)
	}
	image, err := BuildImage(t.Context(), evals.Files, testLog{t})
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func startBox(t *testing.T, ctx context.Context, image string) *container {
	t.Helper()
	c, err := start(ctx, image, 20*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.remove(); err != nil {
			t.Errorf("remove: %v", err)
		}
	})
	return c
}

type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) {
	l.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
