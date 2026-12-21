package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

func runNotifyTest(t *testing.T, goos string, run func(ctx context.Context, name string, args ...string) ([]byte, error)) (string, error) {
	t.Helper()
	cmd := newNotifyTestCmd(cloudEnv{goos: goos, notifyRun: run})
	// No arguments of its own: cobra would otherwise parse the test binary's
	// flags (go test passes -update and the like).
	cmd.SetArgs([]string{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	err := cmd.Execute()
	return out.String(), err
}

func TestNotifyTestShowsBothNotifications(t *testing.T) {
	var mu sync.Mutex
	var calls [][]string
	out, err := runNotifyTest(t, "linux", func(_ context.Context, name string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, append([]string{name}, args...))
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0][0] != "notify-send" {
		t.Fatalf("calls = %v", calls)
	}
	if !strings.Contains(calls[0][len(calls[0])-1], "GPU model is ready") ||
		!strings.Contains(calls[1][len(calls[1])-1], "AWS reclaimed the GPU") ||
		!strings.Contains(calls[1][len(calls[1])-1], "Amazon Bedrock") {
		t.Fatalf("texts = %v", calls)
	}
	if strings.Count(out, "sent") != 2 {
		t.Fatalf("output:\n%s", out)
	}
}

func TestNotifyTestSaysWhatIsMissing(t *testing.T) {
	out, err := runNotifyTest(t, "linux", func(context.Context, string, ...string) ([]byte, error) {
		return nil, exec.ErrNotFound
	})
	if err == nil || !strings.Contains(out, "install notify-send") {
		t.Fatalf("err = %v, output:\n%s", err, out)
	}
}

func TestNotifyTestShowsWhyANotificationFailed(t *testing.T) {
	out, err := runNotifyTest(t, "linux", func(context.Context, string, ...string) ([]byte, error) {
		return []byte("Vramless notification: not allowed"), errors.New("exit status 1")
	})
	if err == nil || !strings.Contains(out, "failed:") || !strings.Contains(out, "not allowed") {
		t.Fatalf("err = %v, output:\n%s", err, out)
	}
}

func TestNotifyTestIsAHiddenCommand(t *testing.T) {
	if !newNotifyTestCmd(cloudEnv{}).Hidden {
		t.Fatal("notify-test belongs under `help --all`, not in the everyday commands")
	}
}
