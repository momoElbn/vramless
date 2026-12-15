package live

import (
	"os"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/catalog"
)

func TestHasToken(t *testing.T) {
	for line, want := range map[string]bool{
		`data: {"choices":[{"delta":{"role":"assistant"}}]}`:           false,
		`data: {"choices":[{"delta":{"content":""}}]}`:                 false,
		`data: {"choices":[{"delta":{"content":"ready"}}]}`:            true,
		`data: {"choices":[{"delta":{"reasoning_content":"Let me"}}]}`: true,
		`data: {"choices":[{"delta":{"reasoning":"Let me"}}]}`:         true,
		`data: [DONE]`: false,
		`: keep-alive`: false,
		`data: {oops`:  false,
	} {
		if got := HasToken(line); got != want {
			t.Errorf("HasToken(%s) = %v", line, got)
		}
	}
}

func TestParseMaxModelLen(t *testing.T) {
	body := []byte(`{"object":"list","data":[{"id":"vramless/qwen4-35b","max_model_len":1000},{"id":"qwen4-35b","max_model_len":1000}]}`)
	if n, err := ParseMaxModelLen(body, "qwen4-35b"); n != 1000 || err != nil {
		t.Errorf("= %d, %v", n, err)
	}
	if _, err := ParseMaxModelLen(body, "dev-tiny"); err == nil {
		t.Error("a model that isn't listed has a context")
	}
	if _, err := ParseMaxModelLen([]byte("<html>"), "qwen4-35b"); err == nil {
		t.Error("HTML parsed")
	}
}

func TestMaxOutput(t *testing.T) {
	for context, want := range map[int]int{8192: 2048, 100_000: 25_000, 1_048_576: 32768} {
		if got := MaxOutput(context); got != want {
			t.Errorf("MaxOutput(%d) = %d, want %d", context, got, want)
		}
	}
}

// The measured context goes into the shipped catalog, and only into the
// model it is for. The numbers are made up. (The budget model measures its
// context from Phase 9B, which serves it with llama.cpp.)
func TestSetContextOnTheCatalog(t *testing.T) {
	data, err := os.ReadFile("../../../models/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"qwen4-35b"} {
		out, err := setContext(string(data), model, 12345, "bench/results/test.json")
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		cat, err := catalog.Parse([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range cat.Models {
			args := strings.Join(m.VLLMArgs, " ")
			switch m.ID {
			case model:
				if m.Context != 12345 || m.MaxOutput != 3086 || !strings.Contains(args, "--max-model-len 12345") || strings.Contains(args, "--max-model-len auto") {
					t.Errorf("%s: context %d, max_output %d, args %s", model, m.Context, m.MaxOutput, args)
				}
			case "dev-tiny":
				if m.Context != 32768 || !strings.Contains(args, "--max-model-len 32768") {
					t.Errorf("%s changed dev-tiny: %d, %s", model, m.Context, args)
				}
			default:
				if m.Context != 0 {
					t.Errorf("%s changed %s", model, m.ID)
				}
			}
		}
		if !strings.Contains(out, "context: 12345   # measured: bench/results/test.json") {
			t.Errorf("no comment naming the result")
		}

		// Measuring again replaces the values.
		again, err := setContext(out, model, 2048, "bench/results/again.json")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(again, "12345") || strings.Count(again, "context: 2048") != 1 {
			t.Errorf("a second measurement:\n%s", again)
		}
	}
	if _, err := setContext(string(data), "nope", 1, "x"); err == nil {
		t.Error("an unknown model was changed")
	}
}
