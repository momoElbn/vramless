package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
)

// An engine that keeps exiting is not a slow load: up fails with what the
// engine said and the next commands (#22).
func TestUpFailsWhenTheEngineKeepsExiting(t *testing.T) {
	h := newHarness(t)
	h.agentState = agent.Starting
	h.agentExits = &agent.EngineExits{Count: 3, Status: "exited 1", Last: "ggml_cuda: cudaMalloc failed: out of memory\nsrv: exiting"}
	start := time.Now()
	out, err := h.up("--model", "dev-tiny", "--yes", "--no-code")
	if err == nil {
		t.Fatalf("up succeeded with a crash-looping engine:\n%s", out)
	}
	for _, want := range []string{"keeps exiting", "3 times", "exited 1", "cudaMalloc failed: out of memory", "`vramless logs`", "`vramless down`"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("it took %v: it waited for the boot timeout", time.Since(start))
	}
	// Two failed exits are still a start that may recover.
	h = newHarness(t)
	h.agentExits = &agent.EngineExits{Count: 2, Status: "exited 1"}
	if out, err := h.up("--model", "dev-tiny", "--yes", "--no-code"); err != nil {
		t.Errorf("two exits failed up: %v\n%s", err, out)
	}
}

// An instance that leaves the group mid-boot is named, and up keeps waiting
// for the replacement (#22).
func TestUpSaysWhenTheInstanceIsTakenBack(t *testing.T) {
	h := newHarness(t)
	h.agentState = agent.Starting
	var old string
	h.onHealth = func(n int) {
		h.cloud.Update(func() {
			g := h.cloud.Groups[awsx.GroupName("dev")]
			switch {
			case n == 3 && len(g.Instances) == 1:
				old = g.Instances[0].ID
				g.Instances[0].ID = "i-replacement"
				h.cloud.Activities = append([]awsx.Activity{{
					Description: "Terminating EC2 instance: " + old, Status: "Successful", Start: time.Now(),
					Cause: "At 2026-12-17T14:33:00Z an instance was taken out of service in response to an EC2 health check indicating it has been terminated or stopped.",
				}}, h.cloud.Activities...)
			case n == 6:
				h.mu.Lock()
				h.agentState = agent.Ready
				h.mu.Unlock()
			}
		})
	}
	out, err := h.up("--model", "dev-tiny", "--yes", "--no-code")
	if err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	if old == "" {
		t.Fatal("the instance was never replaced")
	}
	contains(t, out, "The instance "+old+" went away while starting (AWS took the Spot instance back): another is starting.", "model ready")
	if strings.Contains(out, "can't start an instance") {
		t.Errorf("a reclaimed instance was called a failure to start:\n%s", out)
	}
}

// An up on a stack whose instance is starting keeps it: nothing sets the
// desired capacity to 0 unless the launch template really changed (#22).
func TestUpKeepsAWarmingInstance(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.agentState = agent.Starting
	h.cloud.Update(func() { h.cloud.Groups[awsx.GroupName("dev")].Instances[0].ID = "i-warming" })
	calls := len(h.cloud.Calls())
	h.onHealth = func(n int) {
		if n == 3 {
			h.mu.Lock()
			h.agentState = agent.Ready
			h.mu.Unlock()
		}
	}
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	if slices.Contains(h.cloud.Calls()[calls:], "SetDesiredCapacity 0") {
		t.Errorf("up turned off a warming instance: %v", h.cloud.Calls()[calls:])
	}
	var ids []string
	h.cloud.Update(func() {
		for _, i := range h.cloud.Groups[awsx.GroupName("dev")].Instances {
			ids = append(ids, i.ID)
		}
	})
	if !slices.Equal(ids, []string{"i-warming"}) {
		t.Errorf("instances = %v, want the warming one kept", ids)
	}
}

// status names a crash-looping engine as a problem to fix.
func TestStatusNamesAnEngineThatKeepsExiting(t *testing.T) {
	h := newHarness(t)
	h.mustUp("--model", "dev-tiny", "--yes", "--no-code")
	h.agentState = agent.Starting
	h.agentExits = &agent.EngineExits{Count: 5, Status: "exited 1"}
	contains(t, h.status(), "the model's engine exited 5 times on", "exited 1", "vramless logs")
}
