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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
)

// The context comes from vLLM's model list, through the agent. The number is
// made up.
func TestMeasure(t *testing.T) {
	live.Poll = time.Millisecond
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			_ = json.NewEncoder(w).Encode(agent.Health{State: agent.Ready})
		case r.URL.Path == "/v1/models" && r.Header.Get("Authorization") == "Bearer test-key":
			_, _ = io.WriteString(w, `{"data":[{"id":"qwen4-35b","max_model_len":54321}]}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.StartTLS()
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().Raw)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(p)

	cloud := awsfake.New("ca-central-1")
	cloud.Deploy("dev", []string{"g7e.2xlarge"}, "1")
	cloud.Update(func() { cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(sum[:]) })
	model := catalog.Model{ID: "qwen4-35b", Revision: strings.Repeat("a", 40), InstanceTypes: []string{"g7e.2xlarge"}}
	s, err := live.New("dev", "ca-central-1", model, cloud.Clients(), port, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	// The GPU is off: there is nothing to measure.
	if _, err := measure(t.Context(), s, 50*time.Millisecond); err == nil || !strings.Contains(err.Error(), "vramless up") {
		t.Errorf("measure with the GPU off: %v", err)
	}
	if err := s.Source.Wake(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := measure(t.Context(), s, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.MaxModelLen != 54321 || r.MaxOutput != live.MaxOutput(54321) || r.InstanceType != "g7e.2xlarge" || r.Model != "qwen4-35b" {
		t.Errorf("result = %+v", r)
	}
}
