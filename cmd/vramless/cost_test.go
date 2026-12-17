package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/openrouter"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/ui/uitest"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// costNow is the clock of the cost tests.
var costNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// priced is a catalog with made-up round prices, not Bedrock's: Ergo's,
// and Kimi K3.1's at twice them.
func priced(in, out float64) catalogLoader {
	return func() (*catalog.Catalog, error) {
		fb := catalog.Fallback{Profiles: map[catalog.Geo]string{"us": "us.x"}, Prices: map[catalog.Geo]catalog.Prices{"us": {In: in, Out: out}}}
		kimi := catalog.Fallback{Profiles: map[catalog.Geo]string{"us": "us.k"}, Prices: map[catalog.Geo]catalog.Prices{"us": {In: 2 * in, Out: 2 * out}}}
		return &catalog.Catalog{Fallbacks: map[string]catalog.Fallback{"ergo": fb, "kimi-k3.1": kimi}}, nil
	}
}

// seedUsage fills ~/.vramless/usage.db of the isolated home: on the first
// day, a fallback request and a hybrid one (Phase 10B) among the GPU's.
func seedUsage(t *testing.T, home string) {
	t.Helper()
	writeConfig(t, home, "stacks:\n  dev:\n    provider: bedrock\n    hybrid: kimi-k3.1\n") // the catalog's prices
	store, err := meter.OpenSQLite(filepath.Join(home, ".vramless", "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	day1 := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	req := func(stack string, at time.Time, model, backend, session string, prompt, completion, status int) meter.Request {
		return meter.Request{TS: at, Stack: stack, Model: model, Backend: backend, PromptTokens: prompt, CompletionTokens: completion,
			Duration: time.Second, Status: status, SessionID: session}
	}
	fallback := req("dev", day1, "vramless/qwen4-35b", meter.BackendBedrock, "s-one", 1_000_000, 500_000, 200)
	fallback.FallbackReason, fallback.FrontierModel = "cold", "ergo"
	hybrid := req("dev", day1.Add(3*time.Minute), "vramless/kimi-k3.1", meter.BackendBedrock, "s-one", 200_000, 20_000, 200)
	hybrid.FrontierModel = "kimi-k3.1"
	for _, r := range []meter.Request{
		fallback, hybrid,
		req("dev", day1.Add(time.Minute), "vramless/qwen4-35b", meter.BackendGPU, "s-one", 2000, 300, 200),
		req("dev", day1.Add(2*time.Minute), "vramless/qwen4-35b", meter.BackendNone, "s-one", 0, 0, 503),
		req("dev", day1.Add(30*time.Hour), "vramless/qwen4-35b", meter.BackendGPU, "s-two", 5000, 700, 200),
		req("other", day1, "vramless/qwen4-35b", meter.BackendGPU, "s-x", 9, 9, 200),                          // another stack
		req("dev", costNow.Add(-30*24*time.Hour), "vramless/qwen4-35b", meter.BackendGPU, "s-old", 7, 7, 200), // before the span
	} {
		if err := store.Record(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []meter.Uptime{
		{Stack: "dev", InstanceID: "i-1", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: day1, End: day1.Add(2 * time.Hour), SpotPrice: 1.25},
		{Stack: "other", InstanceID: "i-2", Type: "g7e.2xlarge", AZ: "ca-central-1a", Start: day1, End: day1.Add(time.Hour), SpotPrice: 9},
	} {
		if err := store.AddUptime(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
}

func runCost(t *testing.T, load catalogLoader, args ...string) (string, error) {
	t.Helper()
	return runCostOn(t, cloudEnv{}, load, args...)
}

// runCostOn is runCost with a screen: the compact view on a terminal.
func runCostOn(t *testing.T, env cloudEnv, load catalogLoader, args ...string) (string, error) {
	t.Helper()
	cmd := newCostCmd(load, func() time.Time { return costNow }, openrouter.Client{Site: "http://127.0.0.1:1"}, env)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{}, args...)) // never nil: cobra would read os.Args
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil { //nolint:gosec // G301: a test fixture directory
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil { //nolint:gosec // G306: a test fixture
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run `go test ./cmd/vramless -update` to create it)", err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s; run `go test ./cmd/vramless -update` if the change is intended.\ngot:\n%s", path, got)
	}
}

// `vramless cost --json` is read by scripts: its output is pinned by
// golden files.
func TestCostJSONGolden(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	for name, args := range map[string][]string{
		"cost_total.golden.json":      {"--json"},
		"cost_by_session.golden.json": {"--json", "--by", "session"},
		"cost_by_day.golden.json":     {"--json", "--by", "day", "--since", "3d"},
		"cost_by_model.golden.json":   {"--json", "--by", "model"},
	} {
		out, err := runCost(t, priced(1, 2), args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if !json.Valid([]byte(out)) {
			t.Fatalf("%v: not JSON:\n%s", args, out)
		}
		golden(t, name, out)
	}
}

func TestCostJSONWithoutPrices(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	out, err := runCost(t, priced(0, 0), "--json")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "cost_no_prices.golden.json", out)
}

func TestCostTextGolden(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	out, err := runCost(t, priced(1, 2), "--by", "session")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "cost_by_session.golden.txt", out)

	out, err = runCost(t, priced(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "cost_no_prices.golden.txt", out)
}

// Another stack's rows are not this stack's cost, and VRAMLESS_STACK
// picks the stack.
func TestCostStackAndSpan(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	t.Setenv("VRAMLESS_STACK", "other")
	writeConfig(t, home, "stacks: {other: {}}\n")
	out, err := runCost(t, priced(1, 2), "--json")
	if err != nil {
		t.Fatal(err)
	}
	var rep meter.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Stack != "other" || rep.Total.Requests != 1 || rep.GPU.CostUSD != 9 {
		t.Errorf("stack other: %+v", rep)
	}

	// Only the last day.
	t.Setenv("VRAMLESS_STACK", "")
	writeConfig(t, home, "")
	out, err = runCost(t, priced(1, 2), "--json", "--since", "36h")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Total.Requests != 1 || rep.GPU.Hours != 0 {
		t.Errorf("last 36h: %d requests, %v GPU hours; want the one request of day 2 and no uptime", rep.Total.Requests, rep.GPU.Hours)
	}
}

// With no database yet, the report is empty and nothing is created.
func TestCostNoDatabase(t *testing.T) {
	home := isolate(t)
	out, err := runCost(t, priced(1, 2))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "total") || !strings.Contains(out, "GPU: no instance time recorded.") {
		t.Errorf("output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".vramless", "usage.db")); err == nil {
		t.Error("looking at the costs created the database")
	}
}

func TestCostFallbackOff(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	writeConfig(t, home, "stacks: {dev: {cold_policy: wait, fallback: \"off\"}}\n")
	out, err := runCost(t, func() (*catalog.Catalog, error) {
		t.Error("the catalog was read for a stack with no fallback")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "the stack has no fallback") {
		t.Errorf("output:\n%s", out)
	}
}

func TestCostErrors(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--since", "0d"}, "--since"},
		{[]string{"--since", "week"}, "--since"},
		{[]string{"--since", "-5h"}, "--since"},
		{[]string{"--by", "hour"}, "--by"},
		{[]string{"extra"}, "unknown command"},
	} {
		if _, err := runCost(t, priced(1, 2), c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error %v, want one with %q", c.args, err, c.want)
		}
	}
}

func TestParseSince(t *testing.T) {
	for s, want := range map[string]time.Duration{"7d": 7 * 24 * time.Hour, "1d": 24 * time.Hour, "36h": 36 * time.Hour, "90m": 90 * time.Minute} {
		if got, err := parseSince(s); err != nil || got != want {
			t.Errorf("parseSince(%q) = %v, %v; want %v", s, got, err, want)
		}
	}
}

// Through OpenRouter, the cost uses the median price of the zero-retention
// providers, read from OpenRouter, and says it is an estimate.
func TestCostThroughOpenRouter(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	writeConfig(t, home, "stacks:\n  dev:\n    provider: openrouter\n    hybrid: kimi-k3.1\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"model_id":"m/k","service_tier":null,"status":0,"pricing":{"prompt":"0.000001","completion":"0.000004"},"supported_parameters":["tools"]}]`)
	}))
	defer srv.Close()
	load := func() (*catalog.Catalog, error) {
		return &catalog.Catalog{Fallbacks: map[string]catalog.Fallback{"ergo": {OpenRouter: "m/k"}, "kimi-k3.1": {OpenRouter: "m/k"}}}, nil
	}
	cmd := newCostCmd(load, func() time.Time { return costNow }, openrouter.Client{Site: srv.URL}, cloudEnv{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	contains(t, out.String(), "Frontier: ergo on OpenRouter at $1.0000 in and $4.0000 out per 1M tokens, the median of its zero-retention providers now",
		"$3.2800", // 1.2M in at $1, 0.52M out at $4
		"Hybrid: 1 plan agent request(s), 200000 prompt and 20000 completion tokens, $0.2800, kimi-k3.1 on OpenRouter")
}

// On a terminal `cost` draws the compact view (#23): cards, a table with
// thousands separators, and a total that says what is missing from it.
func TestCostOnATerminal(t *testing.T) {
	home := isolate(t)
	seedUsage(t, home)
	env := cloudEnv{screen: func(io.Writer) ui.Env { return ui.Env{Terminal: true, UTF8: true, Width: 100} }}
	for name, args := range map[string][]string{"cost_terminal_by_model.golden.txt": {"--by", "model"}, "cost_terminal.golden.txt": nil} {
		out, err := runCostOn(t, env, priced(1, 2), args...)
		if err != nil {
			t.Fatal(err)
		}
		golden(t, name, strings.Join(uitest.Screen(out), "\n")+"\n")
	}
	// Without prices the total says what it lacks instead of "unknown".
	out, err := runCostOn(t, env, priced(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(uitest.Screen(out), "\n")
	golden(t, "cost_terminal_no_prices.golden.txt", got+"\n")
	if strings.Contains(got, "Total  unknown") {
		t.Errorf("a bare unknown total:\n%s", got)
	}
	// JSON never changes with the screen.
	if j, err := runCostOn(t, env, priced(1, 2), "--json"); err != nil || !strings.HasPrefix(j, "{") {
		t.Errorf("--json on a terminal: %v\n%s", err, j)
	}
}
