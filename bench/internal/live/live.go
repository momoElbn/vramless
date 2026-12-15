// Package live is what the benchmarks that run against a deployed stack share
// (bench/coldstart, bench/context): the stack as the gateway sees it, its
// agent reached with the pinned certificate, a first token timed, the context
// vLLM serves, and that context written into the catalog.
//
// It uses the AWS credentials of the shell, like the CLI, and reaches the
// agent from this machine, so `vramless up` must have opened port 443 to it.
package live

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/backend/vllm"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/wake"
	"github.com/momoElbn/vramless/internal/wake/asg"
	"github.com/momoElbn/vramless/models"
)

// Poll is how often the stack is looked at while waiting.
var Poll = 2 * time.Second

// Stack is a deployed stack.
type Stack struct {
	Name, Region string
	Model        catalog.Model
	Clients      *awsx.Clients
	Source       *asg.Source
	key          string
}

// Open finds the stack in ~/.vramless/config.yaml and reads its API key.
func Open(ctx context.Context, name string) (*Stack, error) {
	path, err := config.DefaultPath()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	_, st, err := cfg.Current(func(k string) string {
		if k == config.EnvStack {
			return name
		}
		return os.Getenv(k)
	})
	if err != nil {
		return nil, err
	}
	cat, err := models.Load()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(cat.Models, func(m catalog.Model) bool { return m.ID == st.Model })
	if i < 0 {
		return nil, fmt.Errorf("stack %s serves %q, which the catalog doesn't have", name, st.Model)
	}
	clients, err := awsx.Load(ctx, st.Region)
	if err != nil {
		return nil, err
	}
	key, err := awsx.ReadAPIKey(ctx, clients.SSM, name)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w; run `vramless up --stack %s` first", name, err, name)
	}
	return New(name, st.Region, cat.Models[i], clients, 0, key)
}

// New is a stack whose agent answers on port (0 means 443) with key.
func New(name, region string, model catalog.Model, clients *awsx.Clients, port int, key string) (*Stack, error) {
	src, err := asg.New(asg.Config{ASG: clients.ASG, EC2: clients.EC2, SSM: clients.SSM, Stack: name, Port: port, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		return nil, err
	}
	return &Stack{Name: name, Region: region, Model: model, Clients: clients, Source: src, key: key}, nil
}

// Wait polls the stack until done says so, or until timeout. Every look is
// passed to done.
func Wait(ctx context.Context, src *asg.Source, timeout time.Duration, done func(asg.Status) bool) (asg.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		st, err := src.Poll(ctx)
		if err == nil && done(st) {
			return st, nil
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return st, fmt.Errorf("%w (last error: %w)", ctx.Err(), err)
			}
			return st, fmt.Errorf("still %s after %s: %w", st.State, timeout, ctx.Err())
		case <-time.After(Poll):
		}
	}
}

// Ready reports whether a look found the GPU serving.
func Ready(st asg.Status) bool { return st.State == wake.Ready }

// Cold reports whether a look found the group at 0 with no instance left.
func Cold(st asg.Status) bool { return st.State == wake.Cold && len(st.Instances) == 0 }

// Agent returns a client for the ready agent, trusting only its certificate,
// and the base URL of its /v1.
func (s *Stack) Agent() (*http.Client, string, error) {
	base, cert, ok := s.Source.Endpoint()
	if !ok {
		return nil, "", errors.New("the GPU isn't ready: run `vramless up` first")
	}
	pin, err := vllm.ParseCertSHA256(cert)
	if err != nil {
		return nil, "", err
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: vllm.PinnedTLS(pin)}}, base, nil
}

// FirstToken sends a short streamed chat request to the agent and returns
// how long the first generated token (answer or reasoning) took to arrive.
func (s *Stack) FirstToken(ctx context.Context) (time.Duration, error) {
	client, base, err := s.Agent()
	if err != nil {
		return 0, err
	}
	body, _ := json.Marshal(map[string]any{
		"model":      s.Model.ID,
		"messages":   []map[string]string{{"role": "user", "content": "Reply with the word ready."}},
		"max_tokens": 64,
		"stream":     true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("first request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("first request: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if HasToken(sc.Text()) {
			return time.Since(start), nil
		}
	}
	if err := sc.Err(); err != nil {
		return 0, fmt.Errorf("first request: %w", err)
	}
	return 0, errors.New("first request: the stream ended without a token")
}

// HasToken reports whether an SSE line carries generated text: answer or
// reasoning, under the field names vLLM uses.
func HasToken(line string) bool {
	data, ok := strings.CutPrefix(line, "data: ")
	if !ok || data == "[DONE]" {
		return false
	}
	var chunk struct {
		Choices []struct {
			Delta map[string]any `json:"delta"`
		} `json:"choices"`
	}
	if json.Unmarshal([]byte(data), &chunk) != nil {
		return false
	}
	for _, c := range chunk.Choices {
		for _, field := range []string{"content", "reasoning_content", "reasoning"} {
			if s, _ := c.Delta[field].(string); s != "" {
				return true
			}
		}
	}
	return false
}

// MaxModelLen asks vLLM, through the agent, for the context it serves the
// stack's model with.
func (s *Stack) MaxModelLen(ctx context.Context) (int, error) {
	client, base, err := s.Agent()
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("list the models: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("list the models: %s", resp.Status)
	}
	return ParseMaxModelLen(body, s.Model.ID)
}

// ParseMaxModelLen reads max_model_len for model from vLLM's /v1/models.
func ParseMaxModelLen(body []byte, model string) (int, error) {
	var list struct {
		Data []struct {
			ID          string `json:"id"`
			MaxModelLen int    `json:"max_model_len"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return 0, fmt.Errorf("vLLM's model list: %w", err)
	}
	for _, m := range list.Data {
		if m.ID == model && m.MaxModelLen > 0 {
			return m.MaxModelLen, nil
		}
	}
	return 0, fmt.Errorf("vLLM's model list has no max_model_len for %s", model)
}

// MaxOutput is the most one answer may take of a context: a quarter of it, at
// most 32768 tokens (PLAN.md, Model catalog).
func MaxOutput(context int) int { return min(context/4, 32768) }

// SetContext writes a measured context into the catalog file at path: the
// model's `--max-model-len` argument, and its `context` and `max_output`,
// with a comment naming the result file. The file is parsed afterwards, so a
// change that would break it is refused.
func SetContext(path, model string, context int, result string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := setContext(string(data), model, context, result)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return os.WriteFile(path, []byte(out), info.Mode().Perm()) // the file keeps its mode
}

func setContext(file, model string, context int, result string) (string, error) {
	lines := strings.Split(file, "\n")
	start := slices.Index(lines, "  - id: "+model)
	if start < 0 {
		// The id line may carry a comment.
		start = slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "  - id: "+model+" ") })
	}
	if start < 0 {
		return "", fmt.Errorf("no model %s", model)
	}
	end := start + 1
	for end < len(lines) && (strings.HasPrefix(lines[end], "    ") || strings.TrimSpace(lines[end]) == "") {
		end++
	}
	block := slices.Clone(lines[start:end])

	n := strconv.Itoa(context)
	argsEnd, replaced := -1, false
	inArgs := false
	var kept []string
	for _, l := range block {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "context:") || strings.HasPrefix(trimmed, "max_output:") {
			continue // written again below
		}
		if strings.HasPrefix(trimmed, "vllm_args:") {
			inArgs = true
		}
		if inArgs {
			for _, old := range []string{"--max-model-len, auto", `--max-model-len, "`} {
				i := strings.Index(l, old)
				if i < 0 {
					continue
				}
				rest := l[i+len("--max-model-len, "):]
				j := strings.IndexAny(rest, ",]")
				if j < 0 {
					j = len(rest)
				}
				l = l[:i] + `--max-model-len, "` + n + `"` + rest[j:]
				replaced = true
				break
			}
		}
		kept = append(kept, l)
		if inArgs && strings.HasSuffix(strings.SplitN(trimmed, " #", 2)[0], "]") {
			inArgs, argsEnd = false, len(kept)
		}
	}
	if !replaced || argsEnd < 0 {
		return "", fmt.Errorf("model %s has no --max-model-len in its vllm_args", model)
	}
	add := []string{
		fmt.Sprintf("    context: %d   # measured: %s", context, result),
		fmt.Sprintf("    max_output: %d", MaxOutput(context)),
	}
	kept = slices.Insert(kept, argsEnd, add...)
	out := strings.Join(slices.Concat(lines[:start], kept, lines[end:]), "\n")

	cat, err := catalog.Parse([]byte(out))
	if err != nil {
		return "", fmt.Errorf("the catalog would no longer parse: %w", err)
	}
	for _, m := range cat.Models {
		if m.ID == model && (m.Context != context || m.MaxOutput != MaxOutput(context)) {
			return "", fmt.Errorf("model %s reads context %d, max_output %d after the change", model, m.Context, m.MaxOutput)
		}
	}
	return out, nil
}
