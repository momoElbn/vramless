//go:build windows

package main

import (
	"bufio"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The test binary plays both programs: STARTER_TEST says which.
func TestMain(m *testing.M) {
	switch os.Getenv("STARTER_TEST") {
	case "starter":
		_ = os.Setenv("STARTER_TEST", "vramless")
		os.Exit(serve(os.Args[0], os.Args[1:]))
	case "vramless":
		if len(os.Args) > 1 && os.Args[1] == "fails" {
			os.Exit(7)
		}
		_ = os.WriteFile(os.Args[2], []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600) //nolint:gosec // G703: a file this test made
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func starter(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], args...) //nolint:gosec // G204: this test itself
	cmd.Env = append(os.Environ(), "STARTER_TEST=starter")
	return cmd
}

func TestServeGivesTheExitCode(t *testing.T) {
	cmd := starter(t, "fails")
	_ = cmd.Run()
	if code := cmd.ProcessState.ExitCode(); code != 7 {
		t.Errorf("exit code %d, want 7: Task Scheduler starts a failed gateway again", code)
	}
}

func TestVramlessEndsWithItsStarter(t *testing.T) {
	file := t.TempDir() + `\pid`
	cmd := starter(t, "runs", file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pid int
	for range 200 {
		if f, err := os.Open(file); err == nil {
			line, _ := bufio.NewReader(f).ReadString('\n')
			_ = f.Close()
			if strings.HasSuffix(line, "\n") {
				pid, _ = strconv.Atoi(strings.TrimSpace(line))
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pid == 0 {
		_ = cmd.Process.Kill()
		t.Fatal("vramless didn't start")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	_ = cmd.Process.Kill() // as Task Scheduler does
	_ = cmd.Wait()
	if e, err := windows.WaitForSingleObject(h, 10_000); err != nil || e != windows.WAIT_OBJECT_0 {
		t.Errorf("vramless still runs: %v %v", e, err)
	}
}
