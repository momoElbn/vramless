package notify

import (
	"context"
	"errors"
)

// All sends each message through every one of its notifiers.
type All []Notifier

// Send returns the errors of all of them.
func (a All) Send(ctx context.Context, m Message) error {
	var errs []error
	for _, n := range a {
		errs = append(errs, n.Send(ctx, m))
	}
	return errors.Join(errs...)
}
