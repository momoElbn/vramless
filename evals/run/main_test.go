package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/evals"
)

// talker is a model that only ever answers in plain text.
func talker(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret-key" {
			http.Error(w, "bad request", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if bytes.Contains(body, []byte(`"stream":true`)) {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Sure."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"Sure."}}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func TestRunWritesTheResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	var out bytes.Buffer
	err := run(t.Context(), []string{"-base-url", talker(t) + "/", "-model", "talker", "-suites", "conformance", "-max-tokens", "4096", "-parallel", "8", "-out", path}, "secret-key", &out, io.Discard)
	if !errors.Is(err, errMissed) {
		t.Fatalf("err = %v, want %v\n%s", err, errMissed, &out)
	}
	for _, want := range []string{"no-call      10 of 10", "valid-json    0 of 15", "all          10 of 50 (20 %)", "Missed: conformance: 10 of 50", "Wrote "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the output lacks %q:\n%s", want, &out)
		}
	}
	r, err := evals.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.Pass || r.Model != "talker" || r.SuiteVersion == "" || r.Conformance.Passed != 10 || len(r.Conformance.Failures) != 80 || r.MaxOutputTokens != 4096 {
		t.Errorf("result: pass %v, model %q, suite %q, %d passed, %d failures, max %d", r.Pass, r.Model, r.SuiteVersion, r.Conformance.Passed, len(r.Conformance.Failures), r.MaxOutputTokens)
	}
	if strings.Contains(fmt.Sprint(r), "secret-key") {
		t.Error("the key is in the result")
	}
}

func TestRunSomeCases(t *testing.T) {
	url := talker(t)
	if err := run(t.Context(), []string{"-base-url", url, "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-cases", "^none-"}, "secret-key", io.Discard, io.Discard); err != nil {
		t.Errorf("the cases it passes: %v", err)
	}
	if err := run(t.Context(), []string{"-base-url", url, "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-cases", "^tool-ask$"}, "secret-key", io.Discard, io.Discard); !errors.Is(err, errMissed) {
		t.Errorf("a case it fails: %v", err)
	}
}

func TestRunTakesTheCatalogLimit(t *testing.T) {
	n, err := outputLimit("dev-tiny", 0)
	if err != nil || n != 4096 {
		t.Errorf("dev-tiny: %d, %v", n, err)
	}
	n, err = outputLimit("qwen4-35b", 0)
	if err != nil || n != 32768 {
		t.Errorf("qwen4-35b: %d, %v", n, err)
	}
	if _, err := outputLimit("talker", 0); err == nil {
		t.Error("a model the catalog doesn't have was given a limit")
	}
}

func TestRunResumesConformance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")
	args := []string{"-base-url", talker(t), "-model", "talker", "-suites", "conformance", "-max-tokens", "8", "-out", path}
	if err := run(t.Context(), args, "secret-key", io.Discard, io.Discard); !errors.Is(err, errMissed) {
		t.Fatalf("first run: %v", err)
	}
	var progress bytes.Buffer
	if err := run(t.Context(), append(args, "-resume", path), "secret-key", io.Discard, &progress); !errors.Is(err, errMissed) {
		t.Fatalf("resume: %v", err)
	}
	if strings.Contains(progress.String(), "no-call") {
		t.Errorf("resume ran the cases again:\n%s", &progress)
	}
}

func TestRunSmoke(t *testing.T) {
	if err := run(t.Context(), []string{"-base-url", talker(t), "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-smoke"}, "secret-key", io.Discard, io.Discard); !errors.Is(err, errMissed) {
		t.Errorf("a model that only talks: %v", err)
	}
}

func TestRunRefuses(t *testing.T) {
	for name, args := range map[string][]string{
		"no server":              {"-model", "m"},
		"no model":               {"-base-url", "http://127.0.0.1:1/v1"},
		"stack and a server":     {"-stack", "dev", "-base-url", "http://127.0.0.1:1/v1", "-model", "m"},
		"stack that isn't there": {"-stack", "no-such-stack"},
		"part of a result":       {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-cases", "none", "-out", "x.json"},
		"no such case":           {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-cases", "nothing-like-it"},
		"a server that's off":    {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-suites", "conformance", "-max-tokens", "8"},
		"no such suite":          {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-suites", "latency"},
		"cases with coding":      {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-cases", "none"},
		"no limit for a name":    {"-base-url", "http://127.0.0.1:1/v1", "-model", "talker", "-suites", "conformance"},
		"resume of two files":    {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-out", "a.json", "-resume", "b.json"},
		"smoke with coding":      {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-smoke"},
		"smoke with cases":       {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-smoke", "-cases", "none"},
		"smoke with a result":    {"-base-url", "http://127.0.0.1:1/v1", "-model", "m", "-suites", "conformance", "-max-tokens", "8", "-smoke", "-out", "x.json"},
	} {
		if err := run(t.Context(), args, "", io.Discard, io.Discard); err == nil || errors.Is(err, errMissed) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A file of another build, or of another output limit, isn't resumed: the
// scores would mix, under the old build's name (review of PR #127).
func TestRunResumeRefusesAnotherRun(t *testing.T) {
	url := talker(t)
	for name, change := range map[string]func(*evals.Result){
		"another build": func(r *evals.Result) {
			r.HFRepo, r.Revision, r.Engine, r.Image = "org/talker", "abc", "vllm", "vllm/vllm-openai:v1"
		},
		"another output limit": func(r *evals.Result) { r.MaxOutputTokens = 16 },
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "result.json")
			args := []string{"-base-url", url, "-model", "talker", "-suites", "conformance", "-max-tokens", "8", "-out", path}
			if err := run(t.Context(), args, "secret-key", io.Discard, io.Discard); !errors.Is(err, errMissed) {
				t.Fatalf("first run: %v", err)
			}
			r, err := evals.Read(path)
			if err != nil {
				t.Fatal(err)
			}
			r.Conformance = nil // what is left to run would be scored on top
			change(&r)
			if err := r.Write(path); err != nil {
				t.Fatal(err)
			}
			if err := run(t.Context(), append(args, "-resume", path), "secret-key", io.Discard, io.Discard); err == nil || errors.Is(err, errMissed) {
				t.Errorf("resume: err = %v, want a refusal", err)
			}
		})
	}
}

func TestSameRun(t *testing.T) {
	scored := evals.Result{Model: "qwen4-35b", SuiteVersion: "848f646d397f", MaxOutputTokens: 32768,
		HFRepo: "org/qwen", Revision: "abc", Engine: "vllm", Image: "vllm/vllm-openai:v1", Args: []string{"--max-model-len", "524288"}}
	if err := sameRun(scored, scored); err != nil {
		t.Errorf("the same run: %v", err)
	}
	for name, change := range map[string]func(*evals.Result){
		"model":        func(r *evals.Result) { r.Model = "muse-glimmer-1.5" },
		"suite":        func(r *evals.Result) { r.SuiteVersion = "000000000000" },
		"hf_repo":      func(r *evals.Result) { r.HFRepo = "org/other" },
		"revision":     func(r *evals.Result) { r.Revision = "def" },
		"engine":       func(r *evals.Result) { r.Engine = "llamacpp" },
		"image":        func(r *evals.Result) { r.Image = "vllm/vllm-openai:v2" },
		"args":         func(r *evals.Result) { r.Args = []string{"--max-model-len", "1048576"} },
		"no build":     func(r *evals.Result) { r.HFRepo, r.Revision, r.Engine, r.Image, r.Args = "", "", "", "", nil },
		"output limit": func(r *evals.Result) { r.MaxOutputTokens = 4096 },
	} {
		now := scored
		now.Args = slices.Clone(scored.Args)
		change(&now)
		if err := sameRun(scored, now); err == nil {
			t.Errorf("%s changed: resumed", name)
		}
	}
}
