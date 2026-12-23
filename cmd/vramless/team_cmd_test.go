package main

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/team"
)

// teamConfig is a stack config for a machine that has joined the dev team as
// the given member.
func teamConfig(user, username string, context int) string {
	return "stacks:\n  dev:\n    model: qwen4-35b-team-1m\n    mode: team\n    team:\n      user: " + user +
		"\n      username: " + username + "\n      context: " + strconv.Itoa(context) + "\n"
}

// seedTeam joins the given members in the dev team table.
func seedTeam(t *testing.T, h *harness, members ...team.Member) *team.Dynamo {
	t.Helper()
	store := team.NewDynamo(h.cloud.Clients().DynamoDB, awsx.TeamTableName("dev"))
	for _, m := range members {
		if _, err := store.Join(t.Context(), m, team.Capacity{Measured: false}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestTeamContextChangesTheReservation(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	store := seedTeam(t, h, team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M})

	out, err := h.run(newTeamCmd(h.env), "", "context", "512k")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "Context changed to 512K")
	// The config and the table both record the new context.
	if !strings.Contains(h.configFile(), "context: 524288") {
		t.Errorf("the config lacks the new context:\n%s", h.configFile())
	}
	mem, err := store.GetMember(t.Context(), "u_alice")
	if err != nil {
		t.Fatal(err)
	}
	if mem.Context != team.Context512K {
		t.Errorf("the member reserves %s, want 512K", mem.Context)
	}
}

func TestTeamContextAlreadyThere(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	seedTeam(t, h, team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M})
	out, err := h.run(newTeamCmd(h.env), "", "context", "1m")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "You already reserve the 1M context")
}

func TestTeamLeaveRemovesTheMember(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	store := seedTeam(t, h, team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M})

	out, err := h.run(newTeamCmd(h.env), "", "leave", "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "You left team dev")
	// The member is gone from the table.
	if _, err := store.GetMember(t.Context(), "u_alice"); !errors.Is(err, team.ErrNotFound) {
		t.Errorf("the member is still in the table: %v", err)
	}
	// The config drops the membership and the team mode.
	cfg := h.configFile()
	if strings.Contains(cfg, "team:") || strings.Contains(cfg, "mode: team") {
		t.Errorf("the config still has the team:\n%s", cfg)
	}
}

func TestTeamLeaveWithoutYesNeedsAConfirmation(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	seedTeam(t, h, team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M})
	// No terminal and no --yes: nothing is changed.
	out, err := h.run(newTeamCmd(h.env), "", "leave")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("without a terminal: %v\n%s", err, out)
	}
}

func TestTeamUsageShowsEachMember(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	store := seedTeam(t, h,
		team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M},
		team.Member{UserID: "u_bob", Username: "bob", Context: team.Context512K},
	)
	if err := store.RecordUsage(t.Context(), "u_alice", 1000, 500); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordUsage(t.Context(), "u_bob", 200, 100); err != nil {
		t.Fatal(err)
	}
	out, err := h.run(newTeamCmd(h.env), "", "usage")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "USER", "USERNAME", "alice", "bob", "u_alice", "u_bob", "1,500", "300")
}

func TestTeamUsageJSON(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, teamConfig("u_alice", "alice", 1048576))
	store := seedTeam(t, h, team.Member{UserID: "u_alice", Username: "alice", Context: team.Context1M})
	if err := store.RecordUsage(t.Context(), "u_alice", 10, 5); err != nil {
		t.Fatal(err)
	}
	out, err := h.run(newTeamCmd(h.env), "", "usage", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, `"user_id": "u_alice"`, `"username": "alice"`, `"requests": 1`, `"prompt_tokens": 10`, `"completion_tokens": 5`)
}

func TestTeamCommandsRefuseANonTeamStack(t *testing.T) {
	h := newHarness(t)
	h.load = gpuCatalog(t)
	writeConfig(t, h.home, "stacks: {dev: {model: qwen4-35b-team-1m}}\n") // no mode: team, no team block
	out, err := h.run(newTeamCmd(h.env), "", "usage")
	if err == nil || !strings.Contains(err.Error(), "not a team stack") {
		t.Errorf("a solo stack ran a team command: %v\n%s", err, out)
	}
}
