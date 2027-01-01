package noconsole

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A program that was started with Hide says whether its console has a window.
func TestHide(t *testing.T) {
	if os.Getenv("NOCONSOLE_CHILD") != "" {
		h, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if h == 0 {
			t.Log("no window")
		}
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=TestHide$", "-test.v") //nolint:gosec // G204: this test itself
	cmd.Env = append(os.Environ(), "NOCONSOLE_CHILD=1")
	Hide(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "no window") {
		t.Errorf("err = %v, it said:\n%s", err, out)
	}
}
