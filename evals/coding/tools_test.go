package coding

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
)

func TestTools(t *testing.T) {
	image := sandbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	box := startBox(t, ctx, image)
	if out, err := save(ctx, box, "hello.go", "package hello\n\nfunc Hello() string { return \"hi\" }\n"); err != nil || out != "" {
		t.Fatalf("save: %q, %v", out, err)
	}

	got, err := runTool(ctx, box, chat.Function{Name: "read", Arguments: `{"path":"hello.go"}`})
	if err != nil || !strings.Contains(got, "func Hello()") {
		t.Errorf("read: %q, %v", got, err)
	}
	got, err = runTool(ctx, box, chat.Function{Name: "write", Arguments: `{"path":"sub/a.txt","content":"one\ntwo\n"}`})
	if err != nil || got != "Wrote sub/a.txt" {
		t.Errorf("write: %q, %v", got, err)
	}
	got, err = runTool(ctx, box, chat.Function{Name: "edit", Arguments: `{"path":"hello.go","oldString":"hi","newString":"hello"}`})
	if err != nil || !strings.Contains(got, "Edited hello.go") {
		t.Errorf("edit: %q, %v", got, err)
	}
	got, err = runTool(ctx, box, chat.Function{Name: "glob", Arguments: `{"pattern":"**/*.go"}`})
	if err != nil || !strings.Contains(got, "hello.go") {
		t.Errorf("glob: %q, %v", got, err)
	}
	got, err = runTool(ctx, box, chat.Function{Name: "grep", Arguments: `{"pattern":"Hello","literal":true}`})
	if err != nil || !strings.Contains(got, "hello.go") {
		t.Errorf("grep: %q, %v", got, err)
	}
	got, err = runTool(ctx, box, chat.Function{Name: "shell", Arguments: `{"command":"echo ok"}`})
	if err != nil || !strings.Contains(got, "ok") {
		t.Errorf("shell: %q, %v", got, err)
	}

	for name, call := range map[string]chat.Function{
		"unknown":     {Name: "browse", Arguments: `{}`},
		"not JSON":    {Name: "read", Arguments: `{`},
		"missing key": {Name: "read", Arguments: `{}`},
	} {
		if _, err := runTool(ctx, box, call); err == nil || !strings.Contains(err.Error(), "invalid tool call") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestGlobRE(t *testing.T) {
	re, err := globRE("**/*.{go,txt}")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.go", "dir/b.txt"} {
		if !re.MatchString(name) {
			t.Errorf("%s didn't match", name)
		}
	}
	if re.MatchString("a.md") {
		t.Error("a.md matched")
	}
}

func TestOfferedToolsAreInTheSuite(t *testing.T) {
	got, err := tools(evals.Files)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(offered) {
		t.Errorf("%d tools, want %d", len(got), len(offered))
	}
}
