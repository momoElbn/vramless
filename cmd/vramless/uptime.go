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
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

// uptimeRecorder keeps the usage database's uptime rows in step with the
// instances the gateway sees. A new row gets the Spot price its instance was
// launched at, in its type and zone; without it the row has none, and
// `vramless cost` leaves that time out of the GPU cost.
type uptimeRecorder struct {
	store   meter.Store
	stack   string
	clients *awsx.Clients
	logger  *slog.Logger
	now     func() time.Time

	mu     sync.Mutex
	seen   *string            // the instances the database was last synced to
	prices map[string]float64 // by instance, once looked up
}

// spotPrice is the Spot price instance i was launched at, or 0 when AWS
// doesn't say; it is asked once per instance.
func (u *uptimeRecorder) spotPrice(ctx context.Context, i asg.Instance) float64 {
	if p, ok := u.prices[i.ID]; ok {
		return p
	}
	p, err := pricing.SpotAt(ctx, u.clients.EC2, i.Type, i.AZ, i.Launch)
	if err != nil {
		u.logger.Warn("read the Spot price", slog.String("instance", i.ID), slog.String("error", err.Error()))
		return 0 // asked again when the instances change
	}
	if u.prices == nil {
		u.prices = map[string]float64{}
	}
	u.prices[i.ID] = p
	return p
}

func (u *uptimeRecorder) record(ctx context.Context, instances []asg.Instance) {
	var ids []string
	for _, i := range instances {
		if i.Launch.IsZero() {
			return // EC2 doesn't know it yet: next time
		}
		ids = append(ids, i.ID)
	}
	slices.Sort(ids)
	key := strings.Join(ids, ",")

	u.mu.Lock()
	defer u.mu.Unlock()
	if u.seen != nil && *u.seen == key {
		return
	}
	running := make([]meter.Uptime, 0, len(instances))
	for _, i := range instances {
		running = append(running, meter.Uptime{InstanceID: i.ID, Type: i.Type, AZ: i.AZ, Start: i.Launch, SpotPrice: u.spotPrice(ctx, i)})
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
