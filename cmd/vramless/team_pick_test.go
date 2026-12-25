package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/models"
)

// fill takes the team's GPU until only left units are free. Alice holds 1M.
func fill(t *testing.T, h *harness, left int) {
	t.Helper()
	capacity := currentCapacity("qwen4-35b-team-1m")
	for i := range capacity.Units - team.Context1M.Units() - left {
		m := team.Member{UserID: fmt.Sprintf("m%d", i), Username: fmt.Sprintf("m%d", i), Context: team.Context512K}
		if res, err := teamStore(h).Join(t.Context(), m, capacity); err != nil || !res.Admitted {
			t.Fatalf("%+v, %v", res, err)
		}
	}
}

// asks makes the harness a terminal, with every tier to choose from: Budget 1,
// Premium 2, Team 3, Frontier only 4.
func asks(t *testing.T, h *harness) {
	t.Helper()
	h.env.terminal = func(io.Reader) bool { return true }
	base := gpuCatalog(t)
	h.load = func() (*catalog.Catalog, error) {
		c, err := base()
		if err != nil {
			return nil, err
		}
		shipped, err := models.Load()
		if err != nil {
			return nil, err
		}
		for _, m := range shipped.Models {
			if (m.Tier == catalog.TierBudget || m.Tier == catalog.TierPremium) && m.Enabled() {
				c.Models = append(c.Models, m)
			}
		}
		return c, nil
	}
}

func (h *harness) config() *config.Config {
	h.t.Helper()
	path, err := config.DefaultPath()
	if err != nil {
		h.t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		h.t.Fatal(err)
	}
	return cfg
}

func reserves(t *testing.T, h *harness, username string, want team.Context) {
	t.Helper()
	members, err := teamStore(h).ListMembers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(members, func(m team.Member) bool { return m.Username == username && m.Context == want }) {
		t.Errorf("no %s with %s in %+v", username, want, members)
	}
}

func TestInitOffersTheTeamThatExists(t *testing.T) {
	_, bob := aliceAndBob(t)
	asks(t, on(bob))

	// Team; join; 512K; the username; no frontier model.
	out, err := bob.init("\n3\ny\n2\n\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Your account has a team, dev, on qwen4-35b · FP8 (connected now: alice). Join it?",
		"1. 1M · the full context", "2. 512K")
	if strings.Contains(out, "Which model") {
		t.Errorf("a team that exists has its model:\n%s", out)
	}
	s := bob.config().Stacks["dev"]
	if !s.IsTeam() || s.Team == nil || s.Team.Username != "bob" || s.Team.Context != int(team.Context512K) {
		t.Fatalf("stack = %+v, team %+v", s, s.Team)
	}

	// up uses the answers, and asks nothing about the team.
	out, err = bob.run(newUpCmd(bob.load, bob.env), "", "--no-code")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Joined team dev as bob · 512K context")
	reserves(t, bob, "bob", team.Context512K)
	if s := bob.config().Stacks["dev"]; s.Team.Context != int(team.Context512K) {
		t.Errorf("team = %+v", s.Team)
	}
}

func TestInitGoesBackFromTheTeam(t *testing.T) {
	_, bob := aliceAndBob(t)
	asks(t, on(bob))
	// Team; not joining; Team; join; back; Budget, its first model and
	// context; no frontier model.
	out, err := bob.init("\n3\nn\n3\ny\n3\n1\n1\n1\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if n := strings.Count(out, "Which tier?"); n != 3 {
		t.Errorf("the tier question came %d times, want 3:\n%s", n, out)
	}
	// dev is the team's, so Budget is a stack of its own, on its own port.
	contains(t, out, "dev is the team's", "vramless up --stack solo-bob")
	cfg := bob.config()
	s, ok := cfg.Stacks["solo-bob"]
	if !ok || s.IsTeam() || !strings.Contains(s.Model, "budget") {
		t.Fatalf("stacks = %+v", cfg.Stacks)
	}
	if strings.Contains(bob.configFile(), "dev:") {
		t.Errorf("the team's stack was written too:\n%s", bob.configFile())
	}
}

func TestOnly512KIsOfferedWhenNothingElseFits(t *testing.T) {
	alice, bob := aliceAndBob(t)
	fill(t, alice, 1)
	asks(t, on(bob))
	out, err := bob.init("\n3\ny\n1\n\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "1. 512K", "Only 512K fits now")
	if strings.Contains(out, "1M · the full context") {
		t.Errorf("1M is offered:\n%s", out)
	}
	if s := bob.config().Stacks["dev"]; s.Team == nil || s.Team.Context != int(team.Context512K) {
		t.Errorf("team = %+v", s.Team)
	}
}

func TestAFullTeamOffersTheOtherTiers(t *testing.T) {
	alice, bob := aliceAndBob(t)
	fill(t, alice, 0)
	asks(t, on(bob))
	// Team; full: Premium; its first model and context; no frontier model.
	out, err := bob.init("\n3\n2\n1\n1\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "The GPU of team dev is full. Move to another tier?", "1. Budget", "2. Premium", "coming in v1.0")
	if s := bob.config().Stacks["solo-bob"]; s.IsTeam() || !strings.Contains(s.Model, "premium") {
		t.Errorf("solo = %+v", s)
	}

	// up --tier team asks the same, and stops on "Not now".
	out, err = bob.run(newUpCmd(bob.load, bob.env), "3\n", "--tier", "team", "--no-code")
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("%v\n%s", err, out)
	}
	contains(t, out, "is full", "3. Not now")
	if bob.applies != 0 {
		t.Error("a full team changed AWS")
	}
}

func TestUpAsksTheContextBeforeAnythingIsMade(t *testing.T) {
	h := newHarness(t)
	asks(t, h)
	out, err := h.run(newUpCmd(h.load, h.env), "3\n", "--tier", "team", "--no-code")
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Which context do you want to reserve?")
	if h.applies != 0 || h.configFile() != "" {
		t.Errorf("%d applies, config:\n%s", h.applies, h.configFile())
	}
}

// A team under another name than this computer's stack: joining moves there,
// with a port of its own when this computer already has a stack.
func TestJoiningATeamUnderAnotherName(t *testing.T) {
	_, bob := aliceAndBob(t)
	asks(t, on(bob))
	writeConfig(t, bob.home, "stacks: {mine: {model: qwen4-35b-budget-1m}}\n")
	out, err := bob.run(newUpCmd(bob.load, bob.env), "y\n2\n\n", "--stack", "mine", "--tier", "team", "--no-code")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "The team is stack dev · `vramless up` from now on", "Joined team dev as bob · 512K context")
	if n := strings.Count(out, "Which context"); n != 1 {
		t.Errorf("the context was asked %d times:\n%s", n, out)
	}
	cfg := bob.config()
	if s := cfg.Stacks["mine"]; s.IsTeam() || s.Model != "qwen4-35b-budget-1m" {
		t.Errorf("mine = %+v", s)
	}
	if a, b := cfg.Stacks["mine"].Gateway.Listen, cfg.Stacks["dev"].Gateway.Listen; a == b {
		t.Errorf("both gateways listen on %s", a)
	}
}

// A member who was away released their place: when it is taken, they are asked
// again, or refused when there is no one to ask.
func TestAMemberWhosePlaceWasTaken(t *testing.T) {
	alice, bob := aliceAndBob(t)
	goOffline(alice, time.Hour)
	capacity := currentCapacity("qwen4-35b-team-1m")
	for i := range capacity.Units - 1 {
		m := team.Member{UserID: fmt.Sprintf("m%d", i), Username: fmt.Sprintf("m%d", i), Context: team.Context512K}
		if res, err := teamStore(bob).Join(t.Context(), m, capacity); err != nil || !res.Admitted {
			t.Fatalf("%+v, %v", res, err)
		}
	}
	on(alice)
	if out, err := alice.up("--yes"); err == nil || !strings.Contains(err.Error(), "still take 512K") {
		t.Errorf("%v\n%s", err, out)
	}
	asks(t, alice)
	out, err := alice.run(newUpCmd(alice.load, alice.env), "1\n", "--no-code")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Only 512K fits now", "Welcome back to team dev, alice · 512K context")
	reserves(t, alice, "alice", team.Context512K)
}

// noSpot keeps the team's group empty, with AWS's refusal in its activities.
func noSpot(h *harness) {
	h.cloud.Update(func() {
		h.cloud.Groups["vramless-dev-gpu"].Desired = 0
		h.cloud.Groups["vramless-dev-gpu"].Instances = nil
	})
	h.cloud.OnDesired = func(name string, n int) {
		if name != "vramless-dev-gpu" || n != 1 {
			return
		}
		h.cloud.Update(func() {
			h.cloud.Groups[name].Instances = nil
			refused := activity("There is no Spot capacity available.")
			refused.Start = refused.Start.Add(24 * time.Hour) // after any test clock's start
			h.cloud.Activities = append([]awsx.Activity{refused}, h.cloud.Activities...)
		})
	}
}

func TestATeamWithoutSpotOffersAnOwnGPU(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"waiting for the model", []string{"--no-code"}},
		{"with a fallback", nil}, // up opens opencode without waiting
	} {
		t.Run(tc.name, func(t *testing.T) {
			alice, _ := aliceAndBob(t)
			asks(t, on(alice))
			noSpot(alice)
			alice.env.now = fastClock() // the wait asks after a minute
			// Start it; your own Premium GPU; and then not setting it up.
			out, err := alice.run(newUpCmd(alice.load, alice.env), "y\n3\nn\n", tc.args...)
			if err == nil {
				t.Fatalf("up went on after a no:\n%s", out)
			}
			contains(t, out, "There is no Spot capacity available.", "1. Keep waiting for the team's GPU",
				"2. Your own GPU meanwhile: Budget", "3. Your own GPU meanwhile: Premium", "4. Stop",
				"Your own GPU is stack solo-alice", "vramless up --tier team --stack dev")
			if n := alice.group().Desired; n != 0 {
				t.Errorf("the team's GPU is still asked for: %d", n)
			}
			// Nothing was made after the no, and the membership is still there.
			if s := alice.config().Stacks["dev"]; !s.IsTeam() || s.Team == nil {
				t.Errorf("dev = %+v", s)
			}
		})
	}
}

// The team's GPU stays asked for when a teammate waits for it too.
func TestMovingOffLeavesTheTeamsGPUToTheOthers(t *testing.T) {
	alice, bob := aliceAndBob(t)
	on(bob).mustUp("--tier", "team", "--yes")
	asks(t, on(alice))
	noSpot(alice)
	out, err := alice.run(newUpCmd(alice.load, alice.env), "y\n2\nn\n")
	if err == nil {
		t.Fatalf("up went on after a no:\n%s", out)
	}
	if n := alice.group().Desired; n != 1 {
		t.Errorf("bob's GPU was turned off: %d", n)
	}
}

// "Stop" stops: the GPU is no longer asked for, also on a stack of one's own.
func TestStopWhenThereIsNoSpot(t *testing.T) {
	alice, _ := aliceAndBob(t)
	asks(t, on(alice))
	noSpot(alice)
	out, err := alice.run(newUpCmd(alice.load, alice.env), "y\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Stopped. Nothing is running or billed.")
	if n := alice.group().Desired; n != 0 {
		t.Errorf("the GPU is still asked for: %d", n)
	}
}

func TestTheOfferSaysWhenTheQuotaIsFull(t *testing.T) {
	alice, bob := aliceAndBob(t)
	fill(t, alice, 0)
	asks(t, on(bob))
	bob.cloud.Quotas["L-3819A6DF"] = 16
	bob.cloud.Update(func() {
		bob.cloud.VCPUs["g6.4xlarge"], bob.cloud.VCPUs["gr6.4xlarge"] = 16, 16
	})
	out, err := bob.init("\n3\n1\n1\n1\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "No room in your Spot quota now: this GPU needs 16 vCPUs, and 8 of 16 are in use.")
}

// Two people's own GPUs must not meet on one stack: a computer that doesn't
// have the account's stack asks whose it is.
func TestAStackOfSomeoneElse(t *testing.T) {
	alice := newHarness(t)
	alice.load, alice.env.login = gpuCatalog(t), "alice"
	copiesWeights(alice)
	on(alice).mustUp("--model", "qwen4-35b-team-1m", "--yes")
	before := recorded(t, alice)

	bob := newComputer(t, alice)
	bob.env.login, bob.ip = "Bob Smith", bobIP
	asks(t, on(bob))
	// Budget, its first model and context; dev isn't his; no frontier model.
	out, err := bob.init("\n1\n1\n1\n2\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "already has a stack dev, set up for one person. Is it yours?", "set up solo-bob-smith")
	if cfg := bob.configFile(); !strings.Contains(cfg, "solo-bob-smith:") || strings.Contains(cfg, "dev:") {
		t.Errorf("config:\n%s", cfg)
	}
	if after := recorded(t, alice); after.VramlessVersion != before.VramlessVersion || after.Team {
		t.Errorf("alice's stack changed: %+v", after)
	}

	// up asks it too, and leaves her access alone.
	writeConfig(t, bob.home, "stacks: {}\n")
	out, err = bob.run(newUpCmd(bob.load, bob.env), "2\nn\n", "--tier", "budget", "--no-code")
	if err == nil {
		t.Fatalf("up went on after a no:\n%s", out)
	}
	contains(t, out, "Is it yours?", "Yours is stack solo-bob-smith")
	wantRules(t, alice, testIP)

	// It is his, from another computer: the same stack, as before.
	out, err = bob.init("\n1\n1\n1\n1\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, ok := bob.config().Stacks["solo-bob-smith"]; ok {
		t.Error("a second stack was made")
	}
}

func TestPersonalName(t *testing.T) {
	for login, want := range map[string]string{
		"alice": "solo-alice", "Bob Smith": "solo-bob-smith", "": "solo", "élodie": "solo-lodie",
		"a.very.long.login.name": "solo-a-very-long",
	} {
		if got := personalName("solo", login); got != want {
			t.Errorf("%q: %q, want %q", login, got, want)
		}
	}
}

// A new stack keeps the frontier models, but not those whose key the old stack
// holds.
func TestStackInKeepsTheFrontierModels(t *testing.T) {
	cfg, from := &config.Config{Stacks: map[string]config.Stack{}}, config.Defaults()
	from.Fallback, from.Hybrid = "kimi-k3.1", "ergo"
	if s := stackIn(cfg, "none", "solo-a", from); s.Fallback != "kimi-k3.1" || s.Hybrid != "ergo" {
		t.Errorf("%+v", s)
	}
	from.Provider = config.ProviderOpenRouter
	s := stackIn(cfg, "none", "solo-a", from)
	if s.Fallback != config.FallbackOff || s.Hybrid != config.HybridOff {
		t.Errorf("%+v", s)
	}
	if err := s.Validate(); err != nil {
		t.Error(err)
	}
}
