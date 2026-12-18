package agent

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

// The agent runs on the GPU instance, which is Linux, and is built there for
// linux/amd64 only. Its tests use Linux's paths and rename files that are still
// open, which Windows refuses, so they run on Linux and macOS (CI) and are
// skipped on Windows.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		fmt.Println("skipped: vramless-agent runs only on Linux")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
