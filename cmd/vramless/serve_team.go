package main

// The team side of the gateway (Phase 12). A Team-tier stack is the same
// shared GPU as a solo stack — every member runs the normal local gateway and
// the agent is unchanged — but each member's gateway also keeps the team's
// shared state alive: it sends a heartbeat so `vramless status` and the
// admission count it active, records its own requests' tokens to the team
// table, and tells the person when a team GPU appears in their account.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/api"
	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/notify"
	"github.com/momoElbn/vramless/internal/team"
)

const (
	// teamHeartbeatInterval is how often the gateway says it is running. It
	// is a third of the team store's offline window, so a member whose gateway
	// stops is offline shortly after.
	teamHeartbeatInterval = team.DefaultHeartbeatAfter / 3

	// teamInviteInterval is how often the gateway looks for a team to join.
	teamInviteInterval = 60 * time.Second

	// teamRecordTimeout bounds one team usage write; it never fails a request.
	teamRecordTimeout = 5 * time.Second
)

// InviteTitle and inviteBody are the desktop notification's text: a team GPU
// is available, and the command that joins it.
const (
	InviteTitle = "Vramless"
	inviteBody  = "A team GPU is available in your account (%s). Join with: vramless up --tier team --stack %s"
)

// teamMeter records a completion request to the local usage database and, for
// a team stack, to the team's table as well, as this member's usage. The team
// write is best effort: a failure is logged, never fails the request.
type teamMeter struct {
	inner  api.Recorder
	store  team.Store
	user   string
	logger *slog.Logger
}

var _ api.Recorder = (*teamMeter)(nil)

func (m *teamMeter) Record(ctx context.Context, r meter.Request) error {
	err := m.inner.Record(ctx, r)
	tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), teamRecordTimeout)
	defer cancel()
	if uerr := m.store.RecordUsage(tctx, m.user, r.PromptTokens, r.CompletionTokens); uerr != nil {
		m.logger.Warn("record the team usage", slog.String("error", uerr.Error()))
	}
	return err
}

// runTeamHeartbeat says the member's gateway is running every interval, until
// ctx ends. A failure is logged and retried: the member simply reads as offline
// once the window passes.
func runTeamHeartbeat(ctx context.Context, store team.Store, user string, logger *slog.Logger, interval time.Duration) {
	if interval <= 0 {
		interval = teamHeartbeatInterval
	}
	// Say it now, so the member is active from the first moment.
	beat(ctx, store, user, logger)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat(ctx, store, user, logger)
		}
	}
}

func beat(ctx context.Context, store team.Store, user string, logger *slog.Logger) {
	bctx, cancel := context.WithTimeout(ctx, teamRecordTimeout)
	defer cancel()
	if err := store.Heartbeat(bctx, user); err != nil {
		logger.Warn("team heartbeat", slog.String("error", err.Error()))
	}
}

// teamInvite tells the person, once per team, when a Team-tier stack appears in
// their account and is not the stack this gateway serves. It is best effort: a
// failure is logged, and the notification is never sent twice for one team.
type teamInvite struct {
	clients  *awsx.Clients
	account  string
	region   string
	stack    string // the stack this gateway serves; never invited
	notifier notify.Notifier
	logger   *slog.Logger

	mu       sync.Mutex
	notified map[string]bool
}

// runTeamInvites looks the account up, again each interval until it can be
// read (at login the network may not be there yet), then looks for teams.
func runTeamInvites(ctx context.Context, clients *awsx.Clients, region, stack string, notifier notify.Notifier, logger *slog.Logger, interval time.Duration) {
	for said := false; ; {
		account, err := awsx.Account(ctx, clients.STS)
		if err == nil {
			newTeamInvite(clients, account, region, stack, notifier, logger).run(ctx, interval)
			return
		}
		if ctx.Err() == nil && !said {
			said = true
			logger.Warn("look up the account for team invitations", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// onATeam reports whether the stack is a team's while this gateway isn't a
// member's: it left, or its config was changed. Such a gateway must leave the
// team's security group alone, as opening it to this computer only would shut
// the members out. An account that can't be read is a no: a person's own GPU
// needs its rule.
func onATeam(ctx context.Context, clients *awsx.Clients, region, stack string) bool {
	account, err := awsx.Account(ctx, clients.STS)
	if err != nil {
		return false
	}
	rec, err := recordedVars(ctx, clients, account, region, stack)
	return err == nil && rec != nil && rec.Team
}

func newTeamInvite(clients *awsx.Clients, account, region, stack string, notifier notify.Notifier, logger *slog.Logger) *teamInvite {
	return &teamInvite{clients: clients, account: account, region: region, stack: stack, notifier: notifier, logger: logger, notified: map[string]bool{}}
}

// run looks for a team every interval and notifies once per new one, until ctx
// ends.
func (ti *teamInvite) run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = teamInviteInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ti.check(ctx)
		}
	}
}

// check looks for teams once. It is separate from run so a test can call it
// directly.
func (ti *teamInvite) check(ctx context.Context) {
	teams, err := discoverTeams(ctx, ti.clients, ti.account, ti.region)
	if err != nil {
		ti.logger.Warn("look for team stacks", slog.String("error", err.Error()))
		return
	}
	for _, name := range teams {
		if name == ti.stack {
			continue // this gateway serves it
		}
		ti.mu.Lock()
		seen := ti.notified[name]
		ti.notified[name] = true
		ti.mu.Unlock()
		if seen {
			continue
		}
		ti.logger.Info("a team GPU is available", slog.String("stack", name))
		if err := ti.notifier.Notify(ctx, InviteTitle, fmt.Sprintf(inviteBody, ti.region, name)); err != nil && !errors.Is(err, notify.ErrUnavailable) {
			ti.logger.Warn("show the team notification", slog.String("error", err.Error()))
		}
	}
}
