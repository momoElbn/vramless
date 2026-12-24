package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/tf"
)

// Two computers on one team stack (Phase 12). What one does must not shut the
// other out, change the GPU they share or turn it off.

const bobIP = "198.51.100.9"

// copiesWeights makes the fake CPU instance copy the weights of gpuCatalog's
// model.
func copiesWeights(h *harness) {
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	h.cloud.OnDesired = func(name string, n int) {
		g, _ := h.cloud.Group(name)
		if n == 1 && len(g.Instances) > 0 && g.Instances[0].Type == "m7i.xlarge" {
			h.cloud.Update(func() { h.cloud.Buckets[testBucket][marker] = awsfake.Object{} })
		}
	}
}

// on makes the process this computer's: the config is found
// through the home directory.
func on(h *harness) *harness {
	h.t.Helper()
	h.t.Setenv("HOME", h.home)
	h.t.Setenv("USERPROFILE", h.home) // Windows
	return h
}

// aliceAndBob is a team Alice made, on dev, and Bob's computer on another
// network, which hasn't joined yet.
func aliceAndBob(t *testing.T) (alice, bob *harness) {
	t.Helper()
	alice = newHarness(t)
	alice.load, alice.env.login = gpuCatalog(t), "alice"
	copiesWeights(alice)
	bob = newComputer(t, alice)
	bob.load, bob.env.login, bob.ip = gpuCatalog(t), "bob", bobIP
	on(alice).mustUp("--tier", "team", "--yes")
	return alice, bob
}

func teamStore(h *harness) *team.Dynamo {
	return team.NewDynamo(h.cloud.Clients().DynamoDB, awsx.TeamTableName("dev"))
}

// goOffline makes every member's last heartbeat older than the window.
func goOffline(h *harness, ago time.Duration) {
	h.t.Helper()
	store := teamStore(h)
	store.SetNow(func() time.Time { return time.Now().Add(-ago) })
	members, err := store.ListMembers(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, m := range members {
		if err := store.Heartbeat(h.t.Context(), m.UserID); err != nil {
			h.t.Fatal(err)
		}
	}
}

func wantRules(t *testing.T, h *harness, ips ...string) {
	t.Helper()
	var want []string
	for _, ip := range ips {
		want = append(want, ip+"/32")
	}
	got := h.cloud.CIDRs()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("port 443 is open to %v, want %v", got, want)
	}
}

func recorded(t *testing.T, h *harness) tf.Vars {
	t.Helper()
	v, err := recordedVars(t.Context(), h.cloud.Clients(), awsfake.Account, testRegion, "dev")
	if err != nil || v == nil {
		t.Fatalf("recorded variables = %v, %v", v, err)
	}
	return *v
}

func TestTeammatesOnTwoNetworksAreBothLetIn(t *testing.T) {
	alice, bob := aliceAndBob(t)
	on(bob).mustUp("--tier", "team", "--yes")
	wantRules(t, bob, testIP, bobIP)
	on(alice).mustUp("--yes")
	wantRules(t, alice, testIP, bobIP)

	// The gateways: a rule another program removed comes back, though this
	// computer's address is the same as before.
	members, err := teamStore(alice).ListMembers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(members, func(m team.Member) bool { return m.Username == "alice" })
	moved := 0
	u := &awsx.Updater{
		EC2: alice.cloud, Stack: "dev", IP: alice.env.publicIP, Logger: discardLogger(),
		Allowed: teamAddresses(teamStore(alice), members[i].UserID, time.Now), OnChange: func() { moved++ },
	}
	if err := u.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := awsx.AllowOnly(t.Context(), alice.cloud, "sg-dev", netip.MustParseAddr(bobIP), nil); err != nil {
		t.Fatal(err)
	}
	if err := u.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantRules(t, alice, testIP, bobIP)
	if moved != 1 {
		t.Errorf("OnChange ran %d times, want once, when this computer's rule came back", moved)
	}

	// Alice's laptop moves: her old address goes, Bob's stays.
	alice.ip = "192.0.2.44"
	if err := u.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantRules(t, alice, "192.0.2.44", bobIP)

	// A teammate not heard from for more than a day loses the rule.
	goOffline(alice, 25*time.Hour)
	if err := u.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantRules(t, alice, "192.0.2.44")
}

// A gateway still running after its member left doesn't touch the rules.
func TestAGatewayWhoseMemberLeftDoesNotOpenThePort(t *testing.T) {
	alice, bob := aliceAndBob(t)
	on(bob).mustUp("--tier", "team", "--yes")
	if out, err := on(bob).run(newTeamCmd(bob.env), "", "leave", "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantRules(t, alice, testIP)
	u := &awsx.Updater{
		EC2: bob.cloud, Stack: "dev", IP: bob.env.publicIP, Logger: discardLogger(),
		Allowed: teamAddresses(teamStore(bob), "u_gone", time.Now),
	}
	if err := u.Sync(t.Context()); !errors.Is(err, team.ErrNotFound) {
		t.Errorf("err = %v, want member not found", err)
	}
	wantRules(t, alice, testIP)
	if !onATeam(t.Context(), bob.cloud.Clients(), testRegion, "dev") {
		t.Error("a gateway with a solo config doesn't see that the stack is a team's")
	}
}

func TestJoiningKeepsTheTeamsSettings(t *testing.T) {
	alice, bob := aliceAndBob(t)
	before, vars := alice.group(), recorded(t, alice)
	agentKey := "agent/" + releaseVersion() + "/vramless-agent"
	var agent string
	alice.cloud.Update(func() { agent = string(alice.cloud.Buckets[testBucket][agentKey].Data) })

	// Bob's config, his agent and his version's Terraform all differ.
	writeConfig(t, bob.home, "stacks: {dev: {model: qwen4-35b-team-1m, idle_timeout: 30m}}\n")
	bob.otherModule = true
	other := filepath.Join(t.TempDir(), "vramless-agent")
	if err := os.WriteFile(other, append([]byte(agent), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envAgentBinary, other)
	out := on(bob).mustUp("--tier", "team", "--yes")
	contains(t, out, "Joined team dev as bob", "keeps that setup", "--team-update")
	if bob.applies != 0 {
		t.Errorf("joining applied Terraform %d times", bob.applies)
	}
	after := bob.group()
	if after.TemplateVersion != before.TemplateVersion || len(after.Instances) != 1 || after.Instances[0].ID != before.Instances[0].ID {
		t.Errorf("joining changed the GPU: %+v, was %+v", after, before)
	}
	if got := recorded(t, bob); got.IdleTimeout != vars.IdleTimeout || got.AgentSHA256 != vars.AgentSHA256 {
		t.Errorf("recorded = %+v, was %+v", got, vars)
	}
	alice.cloud.Update(func() {
		if got := string(alice.cloud.Buckets[testBucket][agentKey].Data); got != agent {
			t.Error("the agent the team's instance checks was overwritten")
		}
	})
	contains(t, bob.configFile(), "idle_timeout: 15m")

	// A member's own change is said, not applied, and not thrown away.
	writeConfig(t, bob.home, strings.Replace(bob.configFile(), "idle_timeout: 15m", "idle_timeout: 45m", 1))
	contains(t, on(bob).mustUp("--yes"), "keeps its own idle_timeout (15m", "45m", "--team-update")
	contains(t, bob.configFile(), "idle_timeout: 45m")
	if bob.applies != 0 {
		t.Error("a member's config changed the team's GPU")
	}
}

func TestTeamUpdateChangesTheGPUWhenNobodyIsOn(t *testing.T) {
	alice, bob := aliceAndBob(t)
	on(bob).mustUp("--tier", "team", "--yes")
	writeConfig(t, bob.home, strings.Replace(bob.configFile(), "idle_timeout: 15m", "idle_timeout: 45m", 1))

	out, err := on(bob).up("--team-update", "--yes")
	if err == nil || !strings.Contains(err.Error(), "alice is connected") {
		t.Fatalf("an update with alice connected: %v\n%s", err, out)
	}
	if bob.applies != 0 || alice.group().Desired != 1 {
		t.Error("the refused update changed the GPU")
	}
	goOffline(alice, time.Hour)
	on(bob).mustUp("--team-update", "--yes")
	if v := recorded(t, bob); v.IdleTimeout != "45m" || !v.Team || bob.applies != 1 {
		t.Errorf("recorded = %+v after %d applies", v, bob.applies)
	}
	if len(alice.cloud.Tables) == 0 {
		t.Error("the team table is gone")
	}
}

func TestTeamUpdateNeedsATeam(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	if out, err := h.up("--team-update", "--yes"); err == nil || !strings.Contains(err.Error(), "has no team") {
		t.Errorf("%v\n%s", err, out)
	}
}

// Another tier's model, no GPU, or a solo config: none may take the team's
// stack, and a refused command leaves the config as it was.
func TestATeamsStackCannotBecomeOnePersons(t *testing.T) {
	alice, bob := aliceAndBob(t)
	member := alice.configFile()
	for _, tc := range []struct {
		h    *harness
		args []string
	}{
		{alice, []string{"--model", "dev-tiny", "--yes"}},
		{alice, []string{"--gpu", "off", "--yes"}},
		{bob, []string{"--yes"}},
		{bob, []string{"--model", "dev-tiny", "--yes"}},
		{bob, []string{"--gpu", "off", "--yes"}},
	} {
		out, err := on(tc.h).up(tc.args...)
		if err == nil || !strings.Contains(err.Error(), "vramless up --tier team --stack dev") {
			t.Errorf("%s: up %v: %v\n%s", tc.h.env.login, tc.args, err, out)
		}
	}
	if v := recorded(t, alice); !v.Team || alice.applies != 1 || bob.applies != 0 || alice.group().Desired != 1 {
		t.Errorf("the team changed: %+v", v)
	}
	if got := alice.configFile(); got != member {
		t.Errorf("a refused up changed the config:\n%s\nwas\n%s", got, member)
	}
}

func TestDownNeverTurnsOffATeamsGPU(t *testing.T) {
	_, bob := aliceAndBob(t)
	on(bob).mustUp("--tier", "team", "--yes")
	down := func(args ...string) (string, error) {
		t.Helper()
		return on(bob).run(newDownCmd(bob.env), "", args...)
	}
	if out, err := down(); err != nil || bob.group().Desired != 1 {
		t.Fatalf("a member's down: %v, desired %d\n%s", err, bob.group().Desired, out)
	}
	if out, err := bob.run(newTeamCmd(bob.env), "", "leave", "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// Bob's config says solo now; the stack is still the team's.
	out, err := down()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "is a team's")
	if bob.group().Desired != 1 {
		t.Error("the down of someone who left turned off the team's GPU")
	}
	// With S3 unreadable, this computer's own record says so.
	bob.cloud.Update(func() { bob.cloud.Errors["GetObject"] = errors.New("denied") })
	if out, err := down(); err != nil || bob.group().Desired != 1 {
		t.Errorf("with no S3: %v, desired %d\n%s", err, bob.group().Desired, out)
	}
	bob.cloud.Update(func() { delete(bob.cloud.Errors, "GetObject") })

	// --remove names what goes, though the config says solo.
	bob.env.terminal = func(io.Reader) bool { return true }
	out, err = on(bob).run(newDownCmd(bob.env), "n\n", "--remove")
	if err == nil {
		t.Error("removed after a no")
	}
	contains(t, out, "this deletes the team")
	if bob.destroys != 0 {
		t.Error("destroyed after a no")
	}
}

// One person's 96 GB stack from before Phase 12 stays theirs: the old model id
// is the team tier's model now.
func TestAnOldSoloStackStaysSolo(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	copiesWeights(h)
	writeConfig(t, h.home, "stacks: {dev: {model: qwen4-35b, mode: solo}}\n")
	h.mustUp("--yes")
	if h.planned.Team || strings.Contains(h.configFile(), "mode: team") {
		t.Errorf("a solo stack became a team: %+v\n%s", h.planned, h.configFile())
	}
	wantRules(t, h, testIP)

	// init with its own answers again (Team is where the question starts):
	// sharing is a question, and Enter is no.
	h.env.terminal = func(io.Reader) bool { return true }
	out, err := h.init("1\n1\n\n4\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "stays yours alone")
	contains(t, h.configFile(), "mode: solo")
	h.env.terminal = func(io.Reader) bool { return false }

	if out, err := h.run(newDownCmd(h.env), ""); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if h.group().Desired != 0 {
		t.Error("down left one person's GPU on")
	}

	// Asked for, it becomes a team's.
	contains(t, h.mustUp("--tier", "team", "--yes"), "makes it a team's", "Joined team dev")
	if !recorded(t, h).Team {
		t.Error("--tier team didn't make a team")
	}
}

// A teammate who joins while the first one's copy of the weights runs must not
// stop it.
func TestJoiningDuringTheWeightsCopyWaits(t *testing.T) {
	alice, bob := aliceAndBob(t)
	marker := "models/Qwen/Test-35B-FP8/" + strings.Repeat("c", 40) + ".complete"
	alice.cloud.Update(func() { delete(alice.cloud.Buckets[testBucket], marker) })
	out, err := on(bob).up("--tier", "team", "--yes")
	if err == nil || !strings.Contains(err.Error(), "still being copied") {
		t.Fatalf("%v\n%s", err, out)
	}
	if bob.group().Desired != 1 {
		t.Error("joining stopped the copy")
	}
}

// A member who isn't asked joins under their login name, on every system.
func TestTheLoginNameIsTheDefaultUsername(t *testing.T) {
	if name := realCloudEnv().login; name == "" || strings.Contains(name, `\`) {
		t.Errorf("login name = %q", name)
	}
}

func TestUsageSpanTakesDays(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	for since, want := range map[string]string{"": "2026-12-23", "0s": "2026-12-23", "7d": "2026-12-16", "36h": "2026-12-21"} {
		span, err := newUsageSpan(since, now)
		if err != nil {
			t.Errorf("--since %q: %v", since, err)
			continue
		}
		if got := team.Day(span.start); got != want || !span.start.Equal(span.start.Truncate(24*time.Hour)) {
			t.Errorf("--since %q starts at %s, want the start of %s", since, span.start, want)
		}
	}
	if _, err := newUsageSpan("soon", now); err == nil {
		t.Error("--since soon: no error")
	}
}

// Without the network at login, the invitations start once it is there, and
// stop with the gateway.
func TestTeamInvitesRetryTheAccount(t *testing.T) {
	cloud := awsfake.New(testRegion)
	cloud.Update(func() {
		cloud.Errors["GetCallerIdentity"] = errors.New("no network")
		cloud.Buckets[awsx.StateBucketName(awsfake.Account, testRegion)] = map[string]awsfake.Object{
			"team-a/stack.tfvars.json": {Data: []byte(`{"stack":"team-a","team":true}`)},
		}
	})
	notifier := &fakeNotifier{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		runTeamInvites(ctx, cloud.Clients(), testRegion, "mine", notifier, discardLogger(), time.Millisecond)
		close(done)
	}()
	time.Sleep(10 * time.Millisecond)
	if notifier.count() != 0 {
		t.Error("notified without an account")
	}
	cloud.Update(func() { delete(cloud.Errors, "GetCallerIdentity") })
	for deadline := time.Now().Add(5 * time.Second); notifier.count() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no invitation once the account could be read")
		}
	}
	cancel()
	<-done
}

// With the measured capacity, a member the GPU has no room for is refused and
// told what fits; one who disconnects makes room.
func TestJoiningAFullTeamIsRefused(t *testing.T) {
	alice, bob := aliceAndBob(t) // alice reserves 1M
	capacity := currentCapacity("qwen4-35b-team-1m")
	if !capacity.Measured {
		t.Fatal("no measured capacity")
	}
	store := teamStore(alice)
	fill := func(name string, c team.Context) {
		if res, err := store.Join(t.Context(), team.Member{UserID: name, Username: name, Context: c}, capacity); err != nil || !res.Admitted {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
	}
	left := capacity.Units - team.Context1M.Units()
	for ; left > 1; left-- {
		fill(fmt.Sprintf("m%d", left), team.Context512K)
	}
	out, err := on(bob).up("--tier", "team", "--yes") // asks for 1M; half of it is left
	if err == nil || !strings.Contains(err.Error(), "still take 512K") {
		t.Errorf("%v\n%s", err, out)
	}
	fill("last", team.Context512K)
	out, err = on(bob).up("--tier", "team", "--yes")
	if err == nil || !strings.Contains(err.Error(), "vramless down") {
		t.Errorf("%v\n%s", err, out)
	}
	goOffline(alice, time.Hour)
	contains(t, on(bob).mustUp("--tier", "team", "--yes"), "Joined team dev as bob")
}
