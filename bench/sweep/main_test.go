package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
)

// fakeLlama is an agent in front of llama.cpp: ready, serving 262144 tokens,
// with timings in its answers. It counts the answers that came from its
// cache: none should.
func fakeLlama(t *testing.T, launch time.Time, cached *atomic.Int32) *httptest.Server {
	t.Helper()
	at := func(s int) *time.Time { v := launch.Add(time.Duration(s) * time.Second); return &v }
	var prompts firstLines
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			_ = json.NewEncoder(w).Encode(agent.Health{State: agent.Ready, Model: "qwen4-35b-budget",
				Boot: agent.Boot{Launch: at(0), Agent: at(40), Image: at(100), Weights: at(200), Ready: at(300)}})
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"qwen4-35b-budget","owned_by":"llamacpp","meta":{"n_ctx":262144}}]}`)
		case "/v1/chat/completions":
			var req struct {
				Messages  []struct{ Content string } `json:"messages"`
				MaxTokens int                        `json:"max_tokens"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			first, _, _ := strings.Cut(req.Messages[0].Content, "\n")
			if !prompts.add(first) {
				cached.Add(1)
			}
			n := len(req.Messages[0].Content) / 4
			_, _ = io.WriteString(w, `{"usage":{"prompt_tokens":`+strconv.Itoa(n)+`,"completion_tokens":`+strconv.Itoa(req.MaxTokens)+`},
				"timings":{"cache_n":0,"prompt_n":`+strconv.Itoa(n)+`,"prompt_ms":1000,"prompt_per_second":`+strconv.Itoa(n)+`,
				"predicted_n":`+strconv.Itoa(req.MaxTokens)+`,"predicted_ms":100,"predicted_per_second":`+strconv.Itoa(req.MaxTokens*10)+`}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// firstLines is a set of the prompts' first lines.
type firstLines struct{ seen map[string]bool }

func (s *firstLines) add(line string) bool {
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if s.seen[line] {
		return false
	}
	s.seen[line] = true
	return true
}

func TestMeasure(t *testing.T) {
	live.Poll = time.Millisecond
	launch := time.Now().UTC().Truncate(time.Second)
	var cached atomic.Int32
	srv := fakeLlama(t, launch, &cached)
	sum := sha256.Sum256(srv.Certificate().Raw)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(p)

	cloud := awsfake.New("ca-central-1")
	cloud.Deploy("dev", []string{"g6.4xlarge"}, "1")
	cloud.Update(func() { cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(sum[:]) })
	if err := awsx.SetDesired(t.Context(), cloud.Clients().ASG, awsx.GroupName("dev"), 1); err != nil {
		t.Fatal(err)
	}
	s, err := live.New("dev", "ca-central-1", catalog.Model{ID: budgetModel, Engine: catalog.EngineLlamaCpp}, cloud.Clients(), port, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := sourcePrompt("../..", promptBytes)
	if err != nil {
		t.Fatal(err)
	}

	pt := Point{Context: 262144}
	measure(t.Context(), s, &pt, prompt)
	if pt.Error != "" {
		t.Fatalf("measure: %s", pt.Error)
	}
	if pt.Served != 262144 || pt.InstanceType != "g6.4xlarge" || pt.BootS["ready"] != 300 {
		t.Errorf("served %d on %s, boot %v", pt.Served, pt.InstanceType, pt.BootS)
	}
	if len(pt.Prefill) != runs || len(pt.Decode) != runs {
		t.Fatalf("%d prefills and %d answers, want %d of each", len(pt.Prefill), len(pt.Decode), runs)
	}
	if pt.Prefill[0].PromptTokens < 15000 || pt.Decode[0].OutputTokens != decodeTokens {
		t.Errorf("prefill of %d tokens, answer of %d", pt.Prefill[0].PromptTokens, pt.Decode[0].OutputTokens)
	}
	if pt.DecodeTokensPerS == nil || *pt.DecodeTokensPerS != decodeTokens*10 || pt.PrefillTokensPerS == nil {
		t.Errorf("medians: prefill %v, decode %v", pt.PrefillTokensPerS, pt.DecodeTokensPerS)
	}
	if n := cached.Load(); n != 0 {
		t.Errorf("%d prompts started like an earlier one: the engine would take them from its cache", n)
	}
}

func TestMedian(t *testing.T) {
	ts := func(vs ...float64) []live.Timing {
		var out []live.Timing
		for _, v := range vs {
			out = append(out, live.Timing{PredictedPerS: v})
		}
		return out
	}
	get := func(t live.Timing) float64 { return t.PredictedPerS }
	for _, tc := range []struct {
		in   []live.Timing
		want float64
	}{{ts(3, 1, 2), 2}, {ts(4, 1, 3, 2), 2.5}, {ts(0, 5), 5}} {
		if got := median(tc.in, get); got == nil || *got != tc.want {
			t.Errorf("median(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if median(ts(0), get) != nil {
		t.Error("a median of nothing measured")
	}
}

// -write takes only a context the sweep served and timed, and puts it in the
// catalog with the file's name.
func TestWriteContext(t *testing.T) {
	data, err := os.ReadFile("../../models/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cat := filepath.Join(dir, "catalog.yaml")
	if err := os.WriteFile(cat, data, 0o600); err != nil { //nolint:gosec // G703: a file in the test's temporary directory
		t.Fatal(err)
	}
	speed := 20.0
	result := filepath.Join(dir, "budget-context-test.json")
	if err := save(result, Result{Model: budgetModel, Points: []Point{
		{Context: 262144, Served: 262144, DecodeTokensPerS: &speed},
		{Context: 524288, Served: 524288, DecodeTokensPerS: &speed, Error: "the model isn't ready"},
		{Context: 1048576, Served: 900000, DecodeTokensPerS: &speed},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{131072, 524288, 1048576} {
		if err := writeContext(cat, result, n); err == nil {
			t.Errorf("-write %d was taken", n)
		}
	}
	if err := writeContext(cat, result, 262144); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(cat)
	if !strings.Contains(string(after), "context: 262144   # measured: "+filepath.ToSlash(result)) || !strings.Contains(string(after), `args: [CONTEXT=262144, FAMILY=qwen4-35b-a3b`) {
		t.Errorf("the catalog:\n%s", after)
	}
}

// -write refuses a result whose contexts ran on more than one instance type:
// the catalog's context applies to every type of the profile.
func TestWriteContextRefusesMixedInstanceTypes(t *testing.T) {
	data, err := os.ReadFile("../../models/catalog.yaml")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cat := filepath.Join(dir, "catalog.yaml")
	if err := os.WriteFile(cat, data, 0o600); err != nil { //nolint:gosec // G703: a file in the test's temporary directory
		t.Fatal(err)
	}
	result := filepath.Join(dir, "budget-context-test.json")
	speed := 20.0
	if err := save(result, Result{Model: budgetModel, Points: []Point{
		{Context: 262144, Served: 262144, InstanceType: "g6.4xlarge", DecodeTokensPerS: &speed},
		{Context: 524288, Served: 524288, InstanceType: "g7.4xlarge", DecodeTokensPerS: &speed},
	}}); err != nil {
		t.Fatal(err)
	}
	err = writeContext(cat, result, 262144)
	if err == nil || !strings.Contains(err.Error(), "g6.4xlarge") || !strings.Contains(err.Error(), "g7.4xlarge") {
		t.Errorf("writeContext = %v, want a refusal naming both types", err)
	}
}

func TestRanOn(t *testing.T) {
	got := ranOn([]Point{{InstanceType: "g6.4xlarge"}, {Error: "no instance"}, {InstanceType: "g4dn.4xlarge"}, {InstanceType: "g6.4xlarge"}})
	if !slices.Equal(got, []string{"g6.4xlarge", "g4dn.4xlarge"}) {
		t.Errorf("ranOn = %v", got)
	}
}

func TestParseInts(t *testing.T) {
	if got, err := parseInts("131072, 262144"); err != nil || len(got) != 2 || got[1] != 262144 {
		t.Errorf("= %v, %v", got, err)
	}
	for _, bad := range []string{"", "1024", "lots"} {
		if _, err := parseInts(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if joinInts(defaultContexts) != "131072,262144,524288,1048576" {
		t.Error(joinInts(defaultContexts))
	}
}
