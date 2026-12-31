package main

import (
	"bytes"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const text = "The lamp, the été and the lamp: a table. Été! Tables (a) of a lamp"

func TestProgram(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "wordcount")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	for name, tc := range map[string]struct {
		args []string
		want string
		code int
	}{
		"no flag":       {nil, "3 a\n3 lamp\n3 the\n2 été\n1 and\n1 of\n1 table\n1 tables\n", 0},
		"-min 1":        {[]string{"-min", "1"}, "3 a\n3 lamp\n3 the\n2 été\n1 and\n1 of\n1 table\n1 tables\n", 0},
		"-min 3":        {[]string{"-min", "3"}, "3 lamp\n3 the\n2 été\n1 and\n1 table\n1 tables\n", 0},
		"-min 4":        {[]string{"-min=4"}, "3 lamp\n1 table\n1 tables\n", 0},
		"-min and -top": {[]string{"-min", "4", "-top", "2"}, "3 lamp\n1 table\n", 0},
		"-min 40":       {[]string{"-min", "40"}, "", 0},
		"-min 0":        {[]string{"-min", "0"}, "", 2},
		"-min -1":       {[]string{"-min", "-1"}, "", 2},
		"-top 0":        {[]string{"-top", "0"}, "", 2},
	} {
		cmd := exec.Command(bin, tc.args...)
		cmd.Stdin = strings.NewReader(text)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		code := 0
		var exit *exec.ExitError
		if err := cmd.Run(); errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if out.String() != tc.want || code != tc.code {
			t.Errorf("%s: exit code %d, want %d; printed\n%swant\n%s", name, code, tc.code, &out, tc.want)
		}
		if (errOut.Len() > 0) != (tc.code != 0) {
			t.Errorf("%s: standard error: %q", name, &errOut)
		}
	}
}
