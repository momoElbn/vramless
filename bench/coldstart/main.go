// Command coldstart measures cold starts of a deployed stack: N times, it
// wakes the GPU from zero, waits for the first token of a streamed request,
// and puts the group back to zero. Each cycle records the instance type, zone
// and Spot price, every boot time the agent reports, the time to the first
// token, whether the boot copied weights from Hugging Face, the launches AWS
// refused before one worked, and the instance's billed time (launch to the
// start of its termination) next to the agent's uptime. A cycle wakes the
// group only once the last instance has left it: a terminating instance
// still counts against the Spot vCPU quota, and a wake that can't launch
// isn't the cold start this measures. The result goes to
// bench/results/coldstart-<date>.json.
//
// The stack must be set up (`vramless up --no-code`, which also opens port
// 443 to this machine), with its weights in the bucket. Each cycle runs a
// Spot instance: it is billed. Ctrl-C puts the group to zero before leaving.
//
//	go run ./bench/coldstart -stack dev -n 5
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/momoElbn/vramless/bench/internal/live"
	"github.com/momoElbn/vramless/internal/agent"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/version"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

// Result is what bench/results/ keeps of a run.
type Result struct {
	Date            string  `json:"date"`
	Stack           string  `json:"stack"`
	Region          string  `json:"region"`
	Model           string  `json:"model"`
	Revision        string  `json:"revision"`
	Engine          string  `json:"engine"`
	Image           string  `json:"image"`
	GPUProfile      string  `json:"gpu_profile"`
	VramlessVersion string  `json:"vramless_version"`
	Cycles          []Cycle `json:"cycles"`
}

// Cycle is one wake from zero.
type Cycle struct {
	Instance     string     `json:"instance"`
	InstanceType string     `json:"instance_type"`
	AZ           string     `json:"az"`
	SpotPrice    *float64   `json:"spot_price_usd_per_hour"` // at launch; null when AWS didn't say
	WakeAt       time.Time  `json:"wake_at"`                 // when the group was set to 1
	Boot         agent.Boot `json:"boot"`
	FirstTokenAt *time.Time `json:"first_token_at"`
	// ColdStartS is from the wake to the first token: what a person waits.
	ColdStartS *float64 `json:"cold_start_s"`
	// BootS is each boot step in seconds after the launch.
	BootS map[string]float64 `json:"boot_s"`
	// Mirrored is whether the agent copied weights into the bucket during
	// this boot: traffic to Hugging Face.
	Mirrored bool `json:"mirrored"`
	// FailedLaunches are the launches the group's activity shows failing
	// between the wake and the launch that worked, such as a Spot request
	// AWS couldn't fill.
	FailedLaunches []FailedLaunch `json:"failed_launches"`
	// AgentUptimeS is the agent's uptime_s at its last answer before the
	// group went to zero; BilledS is from the launch to the start of the
	// instance's termination, as the group's activity says (AWS stops
	// billing once an instance shuts down).
	AgentUptimeS int64      `json:"agent_uptime_s"`
	OffAt        *time.Time `json:"off_at"`
	TerminatedAt *time.Time `json:"terminated_at"`
	BilledS      *float64   `json:"billed_s"`
	// GoneAt is when the group stopped listing the instance, the end of its
	// shutdown. The next cycle waits for it.
	GoneAt *time.Time `json:"gone_at"`
	Error  string     `json:"error,omitempty"`
}

// FailedLaunch is one launch the group's activity shows failing.
type FailedLaunch struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

const (
	bootTimeout = 75 * time.Minute // longer than the agent's own boot timeout
	offTimeout  = 15 * time.Minute
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "coldstart:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		stack = flag.String("stack", "dev", "the stack, as in ~/.vramless/config.yaml")
		n     = flag.Int("n", 5, "cold starts to measure")
		out   = flag.String("out", "", "the result file (default bench/results/coldstart-<date>.json)")
	)
	flag.Parse()
	if *n < 1 {
		return errors.New("-n must be at least 1")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	s, err := live.Open(ctx, *stack)
	if err != nil {
		return err
	}
	group := awsx.GroupName(s.Name)
	// However it ends, the GPU is off.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := awsx.SetDesired(ctx, s.Clients.ASG, group, 0); err != nil {
			fmt.Fprintf(os.Stderr, "coldstart: set the group to 0: %v\nrun `vramless down --stack %s`\n", err, s.Name)
		}
	}()

	r := Result{
		Date: time.Now().UTC().Format(time.DateOnly), Stack: s.Name, Region: s.Region, Model: s.Model.ID,
		Revision: s.Model.Revision, Engine: string(s.Model.EngineName()), Image: s.Model.Image, GPUProfile: string(s.Model.Tier),
		VramlessVersion: version.Get().Version,
	}
	if *out == "" {
		name := "coldstart-"
		if s.Model.ID == "qwen4-35b-budget" { // the name Phase 9B's live check asks for
			name += "budget-"
		}
		*out = filepath.Join("bench", "results", name+r.Date+".json")
	}
	for i := range *n {
		fmt.Printf("cycle %d of %d: waiting for the group to be at 0 and empty...\n", i+1, *n)
		if err := awsx.SetDesired(ctx, s.Clients.ASG, group, 0); err != nil {
			return err
		}
		if _, err := live.Wait(ctx, s.Source, offTimeout, live.Cold); err != nil {
			return fmt.Errorf("the group didn't reach 0: %w", err)
		}
		if _, err := empty(ctx, s, offTimeout); err != nil {
			return err
		}
		c := cycle(ctx, s)
		r.Cycles = append(r.Cycles, c)
		if err := save(*out, r); err != nil { // after every cycle: a cut run keeps what it measured
			return err
		}
		if c.Error != "" {
			fmt.Printf("cycle %d: %s\n", i+1, c.Error)
		} else {
			fmt.Printf("cycle %d: %s in %s, first token %.0f s after the wake\n", i+1, c.InstanceType, c.AZ, *c.ColdStartS)
		}
		if ctx.Err() != nil {
			break
		}
	}
	fmt.Printf("written to %s\n", *out)
	return nil
}

// cycle wakes the GPU, times the first token and turns it off again. A
// failure is recorded in the cycle, which still ends with the group at 0.
func cycle(ctx context.Context, s *live.Stack) Cycle {
	c := Cycle{WakeAt: time.Now().UTC()}
	if err := s.Source.Wake(ctx); err != nil {
		c.Error = "wake: " + err.Error()
		return c
	}
	var serving asg.Instance
	_, err := live.Wait(ctx, s.Source, bootTimeout, func(st asg.Status) bool {
		for _, in := range st.Instances {
			if in.Health != nil && in.Health.Mirror != nil {
				c.Mirrored = true
			}
		}
		return live.Ready(st)
	})
	if err == nil {
		if _, err = s.FirstToken(ctx); err == nil {
			at := time.Now().UTC()
			c.FirstTokenAt = &at
			c.ColdStartS = seconds(at.Sub(c.WakeAt))
		}
	}
	if err != nil {
		c.Error = err.Error()
	}
	// The boot times, and the agent's uptime, at its last answer.
	if st, perr := s.Source.Poll(ctx); perr == nil {
		for _, in := range st.Instances {
			if in.Health != nil {
				serving = in
			}
		}
	}
	if serving.Health != nil {
		c.Instance, c.InstanceType, c.AZ = serving.ID, serving.Type, serving.AZ
		c.Boot, c.BootS, c.AgentUptimeS = serving.Health.Boot, bootSeconds(serving.Health.Boot), serving.Health.UptimeS
		if p, err := pricing.SpotAt(ctx, s.Clients.EC2, serving.Type, serving.AZ, serving.Launch); err == nil {
			c.SpotPrice = &p
		}
	}

	off := time.Now().UTC()
	c.OffAt = &off
	group := awsx.GroupName(s.Name)
	if err := awsx.SetDesired(context.WithoutCancel(ctx), s.Clients.ASG, group, 0); err != nil {
		c.Error = join(c.Error, "turn off: "+err.Error())
		return c
	}
	if _, err := live.Wait(context.WithoutCancel(ctx), s.Source, offTimeout, live.Cold); err != nil {
		c.Error = join(c.Error, "turn off: "+err.Error())
		return c
	}
	if acts, err := awsx.Activities(context.WithoutCancel(ctx), s.Clients.ASG, group); err == nil {
		c.FailedLaunches = failedLaunches(acts, c.WakeAt, c.Boot.Launch)
		if c.Instance != "" {
			if end := awsx.Terminated(acts, c.Instance); !end.IsZero() {
				end = end.UTC()
				c.TerminatedAt = &end
				if c.Boot.Launch != nil {
					c.BilledS = seconds(end.Sub(*c.Boot.Launch))
				}
			}
		}
	}
	gone, err := empty(context.WithoutCancel(ctx), s, offTimeout)
	if err != nil {
		c.Error = join(c.Error, err.Error())
		return c
	}
	c.GoneAt = &gone
	return c
}

// empty waits until the group lists no instance, terminating ones included,
// and returns when it saw that.
func empty(ctx context.Context, s *live.Stack, timeout time.Duration) (time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	group := awsx.GroupName(s.Name)
	for {
		g, err := awsx.DescribeGroup(ctx, s.Clients.ASG, group)
		if err == nil && len(g.Instances) == 0 {
			return time.Now().UTC(), nil
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return time.Time{}, fmt.Errorf("wait for the group to be empty: %w (last error: %w)", ctx.Err(), err)
			}
			return time.Time{}, fmt.Errorf("an instance is still in the group after %s: %w", timeout, ctx.Err())
		case <-time.After(live.Poll):
		}
	}
}

// failedLaunches returns the failed launches of the activity, oldest first,
// from the wake to the launch (or to now, when nothing launched).
func failedLaunches(acts []awsx.Activity, wake time.Time, launch *time.Time) []FailedLaunch {
	var out []FailedLaunch
	for _, a := range slices.Backward(acts) {
		if a.Status != "Failed" || !strings.HasPrefix(a.Description, "Launching a new EC2 instance") || a.Start.Before(wake) {
			continue
		}
		if launch != nil && a.Start.After(*launch) {
			continue
		}
		out = append(out, FailedLaunch{At: a.Start.UTC(), Message: a.Message})
	}
	return out
}

func bootSeconds(b agent.Boot) map[string]float64 {
	out := map[string]float64{}
	if b.Launch == nil {
		return out
	}
	for name, at := range map[string]*time.Time{"agent": b.Agent, "image": b.Image, "weights": b.Weights, "ready": b.Ready} {
		if at != nil {
			out[name] = *seconds(at.Sub(*b.Launch))
		}
	}
	return out
}

func seconds(d time.Duration) *float64 {
	s := d.Round(100 * time.Millisecond).Seconds()
	return &s
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

func save(path string, r Result) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644) //nolint:gosec // G306: a result file meant to be committed
}
