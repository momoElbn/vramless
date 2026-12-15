package meter

import (
	"context"
	"errors"
	"slices"
	"time"
)

// SyncUptime brings the stack's uptime rows in line with the instances that
// run now: it opens a row for each new one and ends the open rows of the
// others. endOf says when an instance that is gone stopped; a zero time means
// now, the first time anyone noticed.
func SyncUptime(ctx context.Context, s Store, stack string, running []Uptime, now time.Time, endOf func(instanceID string) time.Time) error {
	rows, err := s.Uptimes(ctx, Filter{Stack: stack})
	if err != nil {
		return err
	}
	open := map[string]bool{}
	known := map[string]bool{}
	for _, r := range rows {
		known[r.InstanceID] = true
		if r.End.IsZero() {
			open[r.InstanceID] = true
		}
	}
	var errs []error
	for _, r := range running {
		if known[r.InstanceID] {
			continue
		}
		r.Stack, r.End = stack, time.Time{}
		errs = append(errs, s.AddUptime(ctx, r))
	}
	for id := range open {
		if slices.ContainsFunc(running, func(r Uptime) bool { return r.InstanceID == id }) {
			continue
		}
		end := time.Time{}
		if endOf != nil {
			end = endOf(id)
		}
		if end.IsZero() {
			end = now
		}
		errs = append(errs, s.EndUptime(ctx, stack, id, end))
	}
	return errors.Join(errs...)
}
