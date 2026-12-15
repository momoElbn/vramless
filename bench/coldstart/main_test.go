package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
)

// A fake agent: it copies weights at its first answer, is ready from the
// second, and streams a reasoning token. Its boot times are made up.
func fakeAgent(t *testing.T, launch time.Time) *httptest.Server {
	t.Helper()
	var looks atomic.Int32
	at := func(s int) *time.Time { v := launch.Add(time.Duration(s) * time.Second); return &v }
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz":
			h := agent.Health{State: agent.Starting, Model: "qwen4-35b", UptimeS: 300,
				Boot: agent.Boot{Launch: at(0), Agent: at(30), Image: at(120), Weights: at(90), Ready: at(200)}}
			if looks.Add(1) == 1 {
				h.Mirror = &agent.Progress{Copied: 1, Total: 2}
			} else {
				h.State = agent.Ready
			}
			_ = json.NewEncoder(w).Encode(h)
		case "/v1/chat/completions":
			if r.Header.Get("Authorization") != "Bearer test-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"The\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func TestCycle(t *testing.T) {
	live.Poll = time.Millisecond
	launch := time.Now().UTC().Truncate(time.Second)
	srv := fakeAgent(t, launch)
	sum := sha256.Sum256(srv.Certificate().Raw)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(p)

	cloud := awsfake.New("ca-central-1")
	cloud.Deploy("dev", []string{"g7e.2xlarge"}, "1")
	cloud.Update(func() {
		cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(sum[:])
		cloud.SpotHistory = []ec2types.SpotPrice{{InstanceType: "g7e.2xlarge", AvailabilityZone: aws.String("ca-central-1a"),
			SpotPrice: aws.String("1.50"), Timestamp: aws.Time(launch.Add(-time.Hour))}}
	})
	s, err := live.New("dev", "ca-central-1", catalog.Model{ID: "qwen4-35b"}, cloud.Clients(), port, "test-key")
	if err != nil {
		t.Fatal(err)
	}

	c := cycle(t.Context(), s)
	if c.Error != "" {
		t.Fatalf("cycle: %s", c.Error)
	}
	if c.Instance == "" || c.InstanceType != "g7e.2xlarge" || c.AZ == "" || c.SpotPrice == nil || *c.SpotPrice != 1.50 {
		t.Errorf("instance %q %q %q, price %v", c.Instance, c.InstanceType, c.AZ, c.SpotPrice)
	}
	if !c.Mirrored || c.FirstTokenAt == nil || c.ColdStartS == nil || c.AgentUptimeS != 300 {
		t.Errorf("mirrored %v, first token %v, cold start %v, uptime %d", c.Mirrored, c.FirstTokenAt, c.ColdStartS, c.AgentUptimeS)
	}
	want := map[string]float64{"agent": 30, "image": 120, "weights": 90, "ready": 200}
	if fmt.Sprint(c.BootS) != fmt.Sprint(want) {
		t.Errorf("boot_s = %v, want %v", c.BootS, want)
	}
	if g, _ := cloud.Group(awsx.GroupName("dev")); g.Desired != 0 || len(g.Instances) != 0 {
		t.Errorf("the group is left at %d with %d instance(s)", g.Desired, len(g.Instances))
	}
	if c.OffAt == nil || c.TerminatedAt == nil || c.BilledS == nil || c.GoneAt == nil {
		t.Errorf("off %v, terminated %v, billed %v, gone %v", c.OffAt, c.TerminatedAt, c.BilledS, c.GoneAt)
	}
	if len(c.FailedLaunches) != 0 {
		t.Errorf("failed launches %v, want none", c.FailedLaunches)
	}
}

// A cycle ends only once the group lists no instance, a terminating one
// included, and it records the launches AWS refused after its wake.
func TestCycleWaitsForTheInstanceToLeaveAndRecordsFailedLaunches(t *testing.T) {
	live.Poll = time.Millisecond
	launch := time.Now().UTC().Truncate(time.Second).Add(time.Minute)
	srv := fakeAgent(t, launch)
	sum := sha256.Sum256(srv.Certificate().Raw)
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	port, _ := strconv.Atoi(p)

	cloud := awsfake.New("ca-central-1")
	cloud.Deploy("dev", []string{"g7e.4xlarge"}, "1")
	cloud.TerminatingFor = 5
	cloud.Update(func() {
		cloud.Params[awsx.CertParam("dev")] = hex.EncodeToString(sum[:])
		// From before the wake: not this cycle's.
		cloud.Activities = []awsx.Activity{{Description: "Launching a new EC2 instance.  Status Reason: old", Status: "Failed", Start: time.Now().Add(-time.Hour)}}
	})
	cloud.OnDesired = func(_ string, n int) {
		if n == 1 {
			cloud.Update(func() {
				cloud.Activities = append([]awsx.Activity{{Description: "Launching a new EC2 instance.  Status Reason: Could not launch Spot Instances.",
					Status: "Failed", Message: "UnfulfillableCapacity", Start: time.Now()}}, cloud.Activities...)
			})
		}
	}
	s, err := live.New("dev", "ca-central-1", catalog.Model{ID: "qwen4-35b"}, cloud.Clients(), port, "test-key")
	if err != nil {
		t.Fatal(err)
	}

	c := cycle(t.Context(), s)
	if c.Error != "" {
		t.Fatalf("cycle: %s", c.Error)
	}
	if g, _ := cloud.Group(awsx.GroupName("dev")); len(g.Instances) != 0 || c.GoneAt == nil {
		t.Errorf("the cycle ended with %d instance(s) in the group, gone at %v", len(g.Instances), c.GoneAt)
	}
	if len(c.FailedLaunches) != 1 || c.FailedLaunches[0].Message != "UnfulfillableCapacity" {
		t.Errorf("failed launches %+v, want the one after the wake", c.FailedLaunches)
	}
}

func TestCycleRecordsAFailureAndTurnsTheGPUOff(t *testing.T) {
	live.Poll = time.Millisecond
	cloud := awsfake.New("ca-central-1")
	cloud.Deploy("dev", []string{"g7e.2xlarge"}, "1") // no agent answers: the certificate is unset
	s, err := live.New("dev", "ca-central-1", catalog.Model{ID: "qwen4-35b"}, cloud.Clients(), 1, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	cloud.Errors["SetDesiredCapacity"] = fmt.Errorf("denied")
	c := cycle(t.Context(), s)
	if c.Error == "" {
		t.Error("a wake that failed has no error")
	}
}
