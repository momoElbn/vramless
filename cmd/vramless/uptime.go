package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

// uptimeRecorder keeps the usage database's uptime rows in step with the
// instances the gateway sees. The Spot price isn't looked up yet, so the rows
// have none.
type uptimeRecorder struct {
	store   meter.Store
	stack   string
	clients *awsx.Clients
	logger  *slog.Logger
	now     func() time.Time

	mu   sync.Mutex
	seen *string // the instances the database was last synced to
}

func (u *uptimeRecorder) record(ctx context.Context, instances []asg.Instance) {
	var running []meter.Uptime
	var ids []string
	for _, i := range instances {
		if i.Launch.IsZero() {
			return // EC2 doesn't know it yet: next time
		}
		ids = append(ids, i.ID)
		running = append(running, meter.Uptime{InstanceID: i.ID, Type: i.Type, AZ: i.AZ, Start: i.Launch})
	}
	slices.Sort(ids)
	key := strings.Join(ids, ",")

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.seen != nil && *u.seen == key {
		return
	}
	// An instance that went while the gateway wasn't looking ended when the
	// group says it did.
	var activities []awsx.Activity
	asked := false
	endOf := func(id string) time.Time {
		if !asked {
			asked = true
			var err error
			if activities, err = awsx.Activities(ctx, u.clients.ASG, awsx.GroupName(u.stack)); err != nil {
				u.logger.Warn("read the scaling activity", slog.String("error", err.Error()))
			}
		}
		return awsx.Terminated(activities, id)
	}
	if err := meter.SyncUptime(ctx, u.store, u.stack, running, u.now(), endOf); err != nil {
		u.logger.Warn("record uptime", slog.String("error", err.Error()))
		return
	}
	u.seen = &key
}
