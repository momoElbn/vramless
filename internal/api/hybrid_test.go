package api

// Phase 10B: opencode's plan agent asks for the hybrid model by name, and
// the gateway answers it from the frontier provider, whatever the GPU does.

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/backend"
	"github.com/momoElbn/vramless/internal/backend/mock"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/router"
	"github.com/momoElbn/vramless/internal/wake"
)

const hybridReq = `{"model":"vramless/ergo","stream":true,"messages":[{"role":"user","content":"plan it"}]}`

func hybridRig(t *testing.T, hybrid backend.Backend) (*rig, *mock.Backend) {
	t.Helper()
	gpu := gpuMock()
	g := newRig(t, gpu, func(c *router.Config) {
		c.ColdPolicy = config.ColdFallback
		c.Fallback = fallbackMock()
		c.Hybrid, c.HybridModels, c.HybridName = hybrid, []string{"vramless/ergo"}, meter.BackendOpenRouter
	}, func(c *Config) { c.Models = []string{"vramless/test", "vramless/ergo"} })
	return g, gpu
}

func TestHybridThroughTheGateway(t *testing.T) {
	g, gpu := hybridRig(t, fallbackMock())
	g.state.Set(wake.Cold)
	r := post(t, g.url+"/v1/chat/completions", hybridReq)
	if r.status != http.StatusOK || r.header.Get(HeaderBackend) != meter.BackendOpenRouter || !strings.Contains(r.body, "fallback") {
		t.Fatalf("status %d, backend %q, body %s", r.status, r.header.Get(HeaderBackend), r.body)
	}
	if g.state.Wakes() != 0 || len(gpu.Requests()) != 0 {
		t.Errorf("the hybrid request woke the GPU (%d) or reached it (%d)", g.state.Wakes(), len(gpu.Requests()))
	}
	// The GPU's model still follows the cold policy.
	checkAnswer(t, post(t, g.url+"/v1/chat/completions", streamReq), router.BackendFallback)

	rows := g.rows(t, 2)
	if h := rows[0]; h.Model != "vramless/ergo" || h.Backend != meter.BackendOpenRouter || h.FallbackReason != "" || h.Status != http.StatusOK {
		t.Errorf("hybrid row = %+v", h)
	}
	if f := rows[1]; f.Model != "vramless/test" || f.FallbackReason != router.ReasonCold {
		t.Errorf("fallback row = %+v", f)
	}
	if !strings.Contains(g.logs.String(), `"hybrid":true`) {
		t.Errorf("the log line doesn't mark the hybrid request: %s", g.logs)
	}

	models := send(t, http.MethodGet, g.url+"/v1/models", "")
	if !strings.Contains(models.body, `"vramless/ergo"`) {
		t.Errorf("GET /v1/models doesn't list the hybrid model: %s", models.body)
	}
}

func TestHybridRefusalThroughTheGateway(t *testing.T) {
	refusal := &backend.HTTPError{StatusCode: http.StatusPaymentRequired, RetryAfter: "12",
		Body: []byte(`{"error":{"code":402,"message":"Insufficient credits","metadata":{"limit_source":"openrouter_credits"}}}`)}
	g, gpu := hybridRig(t, failing(refusal))
	r := post(t, g.url+"/v1/chat/completions", hybridReq)
	if r.status != http.StatusPaymentRequired || r.header.Get("Retry-After") != "12" {
		t.Fatalf("status %d, Retry-After %q, body %s", r.status, r.header.Get("Retry-After"), r.body)
	}
	var body errorBody
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatalf("body %s: %v", r.body, err)
	}
	if body.Error.Code == nil || *body.Error.Code != "payment" || !strings.Contains(body.Error.Message, "wasn't sent to another model") {
		t.Errorf("error = %+v", body.Error)
	}
	if len(gpu.Requests()) != 0 {
		t.Error("the refused hybrid request reached the GPU")
	}
	if row := g.rows(t, 1)[0]; row.Status != http.StatusPaymentRequired || row.Model != "vramless/ergo" {
		t.Errorf("row = %+v", row)
	}
}
