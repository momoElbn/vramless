package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/evals"
	"github.com/momoElbn/vramless/evals/internal/chat"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/models"
)

// opened is a stack that is up: the gateway, the name a request uses, and
// the API key. The key stays in memory.
type opened struct {
	baseURL, model, key string
	maxOutput           int
	build               catalog.Model
}

func (o *opened) wipe() { o.key = "" }

// openStack finds the stack as the benchmarks do, then checks that the
// gateway is this stack and that one small request is answered by the GPU.
func openStack(ctx context.Context, name string) (*opened, error) {
	path, err := config.DefaultPath()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	st, ok := cfg.Stacks[name]
	if !ok {
		return nil, fmt.Errorf("stack %s isn't in the config", name)
	}
	cat, err := models.Load()
	if err != nil {
		return nil, err
	}
	m, ok := cat.Find(st.Model)
	if !ok {
		return nil, fmt.Errorf("stack %s serves %q, which the catalog doesn't have", name, st.Model)
	}
	clients, err := awsx.Load(ctx, st.Region)
	if err != nil {
		return nil, err
	}
	key, err := awsx.ReadAPIKey(ctx, clients.SSM, name)
	if err != nil {
		return nil, fmt.Errorf("stack %s: %w", name, err)
	}
	out := &opened{
		baseURL:   "http://" + st.Gateway.Listen + "/v1",
		model:     servedName(m),
		key:       key,
		maxOutput: m.MaxOutput,
		build:     m,
	}
	if err := checkGateway(ctx, out, name); err != nil {
		out.wipe()
		return nil, err
	}
	return out, nil
}

func servedName(m catalog.Model) string {
	if m.ServedName != "" {
		return m.ServedName
	}
	return m.ID
}

func fillBuild(r *evals.Result, m catalog.Model) {
	r.Model = m.ID
	r.HFRepo, r.Revision, r.Engine, r.Image, r.Args = m.HFRepo, m.Revision, string(m.EngineName()), m.Image, m.Args
}

// resultName is the name a result file keeps: the catalog id of a stack, or
// the name a server was asked for.
func resultName(stack bool, model string, build catalog.Model) string {
	if stack {
		return build.ID
	}
	return model
}

func checkGateway(ctx context.Context, o *opened, stack string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(o.baseURL, "/v1")+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("evals: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("evals: the gateway isn't answering: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("evals: GET /healthz: HTTP %d", resp.StatusCode)
	}
	var health struct {
		Stack string `json:"stack"`
	}
	if err := json.Unmarshal(body, &health); err != nil {
		return fmt.Errorf("evals: GET /healthz: %w", err)
	}
	if health.Stack != stack {
		return fmt.Errorf("evals: the gateway serves stack %q, not %q", health.Stack, stack)
	}
	if err := ready(ctx, &chat.Client{BaseURL: o.baseURL, Key: o.key, Model: o.model, HTTP: &http.Client{}}); err != nil {
		return fmt.Errorf("evals: the GPU didn't answer: %w", err)
	}
	return nil
}

// ready sends one small request, once: a server that doesn't answer it is
// the wrong address or isn't up, and nothing is waited for. Later trouble is
// waited for (serverWaits).
func ready(ctx context.Context, client *chat.Client) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := client.Complete(ctx, chat.Request{
		Messages: []chat.Message{{Role: "user", Content: "Reply with the word ready."}}, MaxTokens: 8,
	})
	return err
}

// sameRun reports, as an error, what keeps a run from going on from the file
// scored: another model, suite, build or output limit. Its scores and the new
// ones would be put together under the build the file names.
func sameRun(scored, now evals.Result) error {
	var diff []string
	add := func(field, was, is string) {
		if was != is {
			diff = append(diff, fmt.Sprintf("%s %q, not %q", field, was, is))
		}
	}
	add("model", scored.Model, now.Model)
	add("suite", scored.SuiteVersion, now.SuiteVersion)
	add("hf_repo", scored.HFRepo, now.HFRepo)
	add("revision", scored.Revision, now.Revision)
	add("engine", scored.Engine, now.Engine)
	add("image", scored.Image, now.Image)
	if !slices.Equal(scored.Args, now.Args) {
		diff = append(diff, fmt.Sprintf("args %q, not %q", scored.Args, now.Args))
	}
	if scored.MaxOutputTokens != now.MaxOutputTokens {
		diff = append(diff, fmt.Sprintf("max_output_tokens %d, not %d", scored.MaxOutputTokens, now.MaxOutputTokens))
	}
	if len(diff) > 0 {
		return fmt.Errorf("evals: the file is of another run: %s", strings.Join(diff, ", "))
	}
	return nil
}
