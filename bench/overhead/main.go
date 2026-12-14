// Command overhead measures what the gateway adds to a request.
//
// It starts the mock backend (internal/backend/mock, no latency, tokens back
// to back) behind a plain HTTP server, starts the real `vramless serve` in
// front of it, and sends the same chat requests both straight to the mock and
// through the gateway, alternating in rounds so that drift on the machine
// hits both the same. The overhead is the gateway's latency minus the direct
// latency at each percentile. The result goes to bench/results/.
//
//	go run ./bench/overhead -out bench/results/gateway-overhead-$(date +%F).json
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
)

const apiKey = "bench-key"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "overhead:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		bin         = flag.String("bin", "", "path to the vramless binary (default: build cmd/vramless)")
		n           = flag.Int("n", 4000, "measured requests per case and target")
		warmup      = flag.Int("warmup", 400, "requests per case and target that are sent first and not counted")
		concurrency = flag.Int("concurrency", 8, "parallel requests in the concurrent cases")
		out         = flag.String("out", "", "write the result here (default: print it)")
	)
	flag.Parse()
	if *n < 100 || *warmup < 0 || *concurrency < 2 {
		return errors.New("need -n >= 100, -warmup >= 0 and -concurrency >= 2")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if *bin == "" {
		dir, err := os.MkdirTemp("", "vramless-bench-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		*bin = filepath.Join(dir, "vramless")
		build := exec.CommandContext(ctx, "go", "build", "-o", *bin, "./cmd/vramless") //nolint:gosec // G204: -o is a temp path this program made
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		if msg, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("build vramless (run from the repository root): %w\n%s", err, msg)
		}
	}

	mockBackend := mock.New(mock.Config{})
	mockSrv := &http.Server{Handler: mockHandler(mockBackend), ReadHeaderTimeout: 10 * time.Second}
	mockLn, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go func() { _ = mockSrv.Serve(mockLn) }()
	defer mockSrv.Close()
	directURL := "http://" + mockLn.Addr().String() + "/v1"

	gatewayURL, stop, err := startGateway(ctx, *bin, directURL)
	if err != nil {
		return err
	}
	defer stop()

	client := &http.Client{Transport: &http.Transport{
		MaxIdleConns:        4 * *concurrency,
		MaxIdleConnsPerHost: 4 * *concurrency,
		DisableCompression:  true,
	}}

	res := result{
		Benchmark: "gateway-overhead",
		Date:      time.Now().Format("2006-01-02"),
		Commit:    gitDescribe(ctx),
		GoVersion: runtime.Version(),
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		NumCPU:    runtime.NumCPU(),
		Backend: backendInfo{
			Kind:       "internal/backend/mock behind a local HTTP server",
			LatencyMS:  0,
			TokenRate:  "back to back",
			Tokens:     len(mock.DefaultTokens),
			StreamedAs: "one SSE event per token, a finish event, a usage event, then [DONE]",
		},
		Gateway: "vramless serve (the real binary, built from cmd/vramless): key check, router, SSE relay, SQLite usage row, JSON request log, Prometheus metrics; no fallback, no tracing",
		Method: "Each case alternates rounds of requests straight to the mock and through the gateway. " +
			"overhead = gateway minus direct at each percentile. Times are microseconds. " +
			"stream cases also report time to the first SSE event (ttft). Everything runs on one machine over loopback.",
		RequestsPerTarget: *n,
		Warmup:            *warmup,
	}

	type spec struct {
		name        string
		stream      bool
		concurrency int
	}
	for _, s := range []spec{
		{"non-streamed, sequential", false, 1},
		{"streamed, sequential", true, 1},
		{fmt.Sprintf("non-streamed, %d in parallel", *concurrency), false, *concurrency},
		{fmt.Sprintf("streamed, %d in parallel", *concurrency), true, *concurrency},
	} {
		fmt.Fprintf(os.Stderr, "case: %s\n", s.name)
		c, err := measure(ctx, client, directURL, gatewayURL, s.stream, s.concurrency, *n, *warmup)
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
		c.Name, c.Stream, c.Concurrency = s.name, s.stream, s.concurrency
		res.Cases = append(res.Cases, c)
	}

	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if *out == "" {
		_, err = os.Stdout.Write(data)
		return err
	}
	return os.WriteFile(*out, data, 0o644) //nolint:gosec // G306: a result file meant to be committed
}

// result is the committed JSON file.
type result struct {
	Benchmark         string      `json:"benchmark"`
	Date              string      `json:"date"`
	Commit            string      `json:"commit"`
	GoVersion         string      `json:"go_version"`
	GOOS              string      `json:"goos"`
	GOARCH            string      `json:"goarch"`
	NumCPU            int         `json:"num_cpu"`
	Backend           backendInfo `json:"backend"`
	Gateway           string      `json:"gateway"`
	Method            string      `json:"method"`
	RequestsPerTarget int         `json:"requests_per_target_per_case"`
	Warmup            int         `json:"warmup_per_target_per_case"`
	Cases             []caseStats `json:"cases"`
}

type backendInfo struct {
	Kind       string `json:"kind"`
	LatencyMS  int    `json:"latency_ms"`
	TokenRate  string `json:"token_rate"`
	Tokens     int    `json:"tokens_per_answer"`
	StreamedAs string `json:"streamed_as"`
}

type caseStats struct {
	Name        string `json:"name"`
	Stream      bool   `json:"stream"`
	Concurrency int    `json:"concurrency"`

	Direct   stats `json:"direct"`
	Gateway  stats `json:"gateway"`
	Overhead stats `json:"overhead"`
	// TTFT is the time to the first SSE event; streamed cases only.
	TTFT *ttftStats `json:"ttft,omitempty"`
}

type ttftStats struct {
	Direct   stats `json:"direct"`
	Gateway  stats `json:"gateway"`
	Overhead stats `json:"overhead"`
}

// stats are percentiles in microseconds (Errors counts failed requests).
type stats struct {
	P50    int64 `json:"p50_us"`
	P95    int64 `json:"p95_us"`
	P99    int64 `json:"p99_us"`
	Mean   int64 `json:"mean_us"`
	Errors int   `json:"errors,omitempty"`
}

func (a stats) minus(b stats) stats {
	return stats{P50: a.P50 - b.P50, P95: a.P95 - b.P95, P99: a.P99 - b.P99, Mean: a.Mean - b.Mean}
}

// sample is one request: total time, time to the first event, and whether it worked.
type sample struct {
	total, ttft time.Duration
	err         error
}

func summarize(samples []sample, pick func(sample) time.Duration) stats {
	var s stats
	var us []int64
	var sum int64
	for _, x := range samples {
		if x.err != nil {
			s.Errors++
			continue
		}
		v := pick(x).Microseconds()
		us = append(us, v)
		sum += v
	}
	if len(us) == 0 {
		return s
	}
	slices.Sort(us)
	rank := func(p float64) int64 { // nearest rank
		i := int(p*float64(len(us))+0.999999) - 1
		return us[min(max(i, 0), len(us)-1)]
	}
	s.P50, s.P95, s.P99, s.Mean = rank(0.50), rank(0.95), rank(0.99), sum/int64(len(us))
	return s
}

// rounds is how many times a case alternates between the two targets.
const rounds = 10

func measure(ctx context.Context, client *http.Client, directURL, gatewayURL string, stream bool, conc, n, warmup int) (caseStats, error) {
	body := chatBody(stream)
	// Warm up both targets: connections, caches, the SQLite file.
	for _, base := range []string{directURL, gatewayURL} {
		if warmup > 0 {
			if bad := countErrors(sendBatch(ctx, client, base, body, stream, conc, warmup)); bad > 0 {
				return caseStats{}, fmt.Errorf("%d of %d warm-up requests to %s failed", bad, warmup, base)
			}
		}
	}
	var direct, gateway []sample
	per := n / rounds
	for r := 0; r < rounds; r++ {
		direct = append(direct, sendBatch(ctx, client, directURL, body, stream, conc, per)...)
		gateway = append(gateway, sendBatch(ctx, client, gatewayURL, body, stream, conc, per)...)
	}
	if bad := countErrors(direct) + countErrors(gateway); bad > 0 {
		return caseStats{}, fmt.Errorf("%d requests failed; a result with failures would not be a measurement", bad)
	}
	total := func(s sample) time.Duration { return s.total }
	ttft := func(s sample) time.Duration { return s.ttft }
	c := caseStats{Direct: summarize(direct, total), Gateway: summarize(gateway, total)}
	c.Overhead = c.Gateway.minus(c.Direct)
	if stream {
		t := &ttftStats{Direct: summarize(direct, ttft), Gateway: summarize(gateway, ttft)}
		t.Overhead = t.Gateway.minus(t.Direct)
		c.TTFT = t
	}
	return c, nil
}

func countErrors(ss []sample) int {
	n := 0
	for _, s := range ss {
		if s.err != nil {
			n++
		}
	}
	return n
}

// sendBatch sends count requests, conc at a time, and returns their samples.
func sendBatch(ctx context.Context, client *http.Client, base string, body []byte, stream bool, conc, count int) []sample {
	out := make([]sample, count)
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = sendOne(ctx, client, base, body, stream)
			}
		}()
	}
	for i := range out {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}

func sendOne(ctx context.Context, client *http.Client, base string, body []byte, stream bool) sample {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return sample{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return sample{err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return sample{err: fmt.Errorf("status %d", resp.StatusCode)}
	}
	if !stream {
		if _, err := io.Copy(io.Discard, resp.Body); err != nil {
			return sample{err: err}
		}
		d := time.Since(start)
		return sample{total: d, ttft: d}
	}
	var s sample
	sawFirst, sawDone := false, false
	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadString('\n')
		if strings.HasPrefix(line, "data:") {
			if !sawFirst {
				sawFirst = true
				s.ttft = time.Since(start)
			}
			if strings.TrimSpace(strings.TrimPrefix(line, "data:")) == "[DONE]" {
				sawDone = true
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return sample{err: err}
		}
	}
	if !sawDone {
		return sample{err: errors.New("stream ended without [DONE]")}
	}
	s.total = time.Since(start)
	return s
}

func chatBody(stream bool) []byte {
	b := map[string]any{
		"model": "dev-tiny",
		"messages": []map[string]string{
			{"role": "system", "content": "You are a coding agent."},
			{"role": "user", "content": "Say hello."},
		},
		"stream": stream,
	}
	if stream {
		b["stream_options"] = map[string]any{"include_usage": true} // the gateway adds it; so does the direct side
	}
	out, err := json.Marshal(b)
	if err != nil {
		panic(err)
	}
	return out
}

// mockHandler serves the mock backend over HTTP the way an OpenAI server does.
func mockHandler(b backend.Backend) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var req struct {
			Model  string `json:"model"`
			Stream bool   `json:"stream"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s, err := b.Chat(r.Context(), &backend.Request{Path: backend.PathChatCompletions, Model: req.Model, Stream: req.Stream, Body: body})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer s.Close()
		w.Header().Set("Content-Type", s.ContentType())
		fl, _ := w.(http.Flusher)
		for {
			part, err := s.Next()
			if err != nil {
				return // io.EOF: done
			}
			if _, err := w.Write(part); err != nil {
				return
			}
			if fl != nil && req.Stream {
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"dev-tiny","object":"model"}]}`)
	})
	return mux
}

// startGateway runs `vramless serve` against backendURL in a throwaway home
// directory and returns its OpenAI base URL and a stop function.
func startGateway(ctx context.Context, bin, backendURL string) (string, func(), error) {
	home, err := os.MkdirTemp("", "vramless-bench-home-")
	if err != nil {
		return "", nil, err
	}
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	cfgDir := filepath.Join(home, ".vramless")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return "", nil, err
	}
	cfg := fmt.Sprintf("stacks:\n  dev:\n    model: dev-tiny\n    gateway: { listen: %q }\n", addr)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		return "", nil, err
	}

	gctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(gctx, bin, "serve", "--backend-url", backendURL)
	cmd.Env = []string{"HOME=" + home, "VRAMLESS_API_KEY=" + apiKey, "PATH=" + os.Getenv("PATH")}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		return "", nil, err
	}
	stop := func() {
		cancel()
		_ = cmd.Wait()
		_ = os.RemoveAll(home)
	}
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/metrics", nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			return "http://" + addr + "/v1", stop, nil
		}
	}
	stop()
	return "", nil, errors.New("the gateway did not come up")
}

func gitDescribe(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "git", "describe", "--always", "--dirty", "--abbrev=12").Output()
	if err != nil {
		slog.Warn("git describe failed", slog.String("error", err.Error()))
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}
