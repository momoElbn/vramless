package live

import (
	"os"
	"strings"
	"testing"
	"time"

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
	// llama.cpp: one model, its context in meta.n_ctx, whatever alias it is
	// listed under.
	llama := []byte(`{"object":"list","data":[{"id":"qwen4-35b-budget","object":"model","owned_by":"llamacpp","meta":{"n_ctx":262144,"n_ctx_train":1048576}}]}`)
	if n, err := ParseMaxModelLen(llama, "qwen4-35b-budget"); n != 262144 || err != nil {
		t.Errorf("llama.cpp: %d, %v", n, err)
	}
	// Strata: one model, under its build's name.
	strata := []byte(`{"object":"list","data":[{"id":"qwen4-35b-a3b-ud-iq4_xs","owned_by":"strata","max_model_len":524288,"meta":{"n_ctx":524288}}]}`)
	if n, err := ParseMaxModelLen(strata, "qwen4-35b-budget"); n != 524288 || err != nil {
		t.Errorf("Strata: %d, %v", n, err)
	}
}

// A Strata model's context is its CONTEXT setting, added when it is missing
// and replaced when it is there.
func TestSetContextStrata(t *testing.T) {
	file := `models:
  - id: packed
    hf_repo: Example/Big-GGUF
    revision: 89abcdef0123456789abcdef0123456789abcdef
    instance_types: [g7e.2xlarge]
    root_gb: 40
    engine: strata
    image: ghcr.io/example/strata@sha256:efefefefefefefefefefefefefefefefefefefefefefefefefefefefefefefef
    files: ["Q4/*"]
    args: [MODEL=UD-IQ4_XS, KV=int8]
`
	out, err := setContext(file, "packed", 524288, "bench/results/a.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "args: [CONTEXT=524288, MODEL=UD-IQ4_XS, KV=int8]") {
		t.Errorf("the setting isn't added:\n%s", out)
	}
	again, err := setContext(out, "packed", 1048576, "bench/results/b.json")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalog.Parse([]byte(again))
	if err != nil {
		t.Fatal(err)
	}
	m := cat.Models[0]
	if v, _ := m.Setting("CONTEXT"); v != "1048576" || m.Context != 1048576 || strings.Count(again, "CONTEXT=") != 1 {
		t.Errorf("CONTEXT=%s, context %d:\n%s", v, m.Context, again)
	}
}

// The answer of llama.cpp's server, cut to what Complete reads.
func TestParseTiming(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":16021,"completion_tokens":1},
		"timings":{"cache_n":0,"prompt_n":16021,"prompt_ms":20026.25,"prompt_per_second":800.0,"predicted_n":1,"predicted_ms":30.1,"predicted_per_second":33.2,"draft_n":4,"draft_n_accepted":3}}`)
	got, err := ParseTiming(body, 20500*time.Millisecond)
	want := Timing{PromptTokens: 16021, OutputTokens: 1, PromptMS: 20026.25, PredictedMS: 30.1, PromptPerS: 800, PredictedPerS: 33.2,
		DraftTokens: 4, DraftAccepted: 3, WallS: 20.5}
	if err != nil || got != want {
		t.Errorf("= %+v, %v\nwant %+v", got, err, want)
	}
	// vLLM sends no timings: the usage and the wall time remain.
	got, err = ParseTiming([]byte(`{"usage":{"prompt_tokens":10,"completion_tokens":5}}`), time.Second)
	if err != nil || got.OutputTokens != 5 || got.PredictedPerS != 0 || got.WallS != 1 {
		t.Errorf("vLLM: %+v, %v", got, err)
	}
	if _, err := ParseTiming([]byte(`{"error":{"message":"no"}}`), time.Second); err == nil {
		t.Error("an answer without tokens was timed")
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
// model it is for, through its engine's argument. The numbers are made up.
func TestSetContextOnTheCatalog(t *testing.T) {
	data, err := os.ReadFile("../../../models/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	orig, err := catalog.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	// The value follows the argument: "--max-model-len 12345", "CONTEXT=12345".
	for model, arg := range map[string]string{"qwen4-35b": "--max-model-len ", "qwen4-35b-budget": "CONTEXT="} {
		out, err := setContext(string(data), model, 12345, "bench/results/test.json")
		if err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		cat, err := catalog.Parse([]byte(out))
		if err != nil {
			t.Fatal(err)
		}
		if err := cat.Validate(nil, ""); err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		wantID := model
		if found, ok := cat.Find(model); ok {
			wantID = found.ID
		}
		for i, m := range cat.Models {
			args := strings.Join(m.Args, " ")
			if m.ID != wantID {
				if was := orig.Models[i]; m.Context != was.Context || args != strings.Join(was.Args, " ") {
					t.Errorf("%s changed %s", model, m.ID)
				}
				continue
			}
			if m.Context != 12345 || m.MaxOutput != 3086 || strings.Count(args, arg) != 1 || !strings.Contains(args, arg+"12345") {
				t.Errorf("%s: context %d, max_output %d, args %s", model, m.Context, m.MaxOutput, args)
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
