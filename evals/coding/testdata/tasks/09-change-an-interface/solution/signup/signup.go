// Package signup welcomes new customers.
package signup

import (
	"context"

	"example.com/alerts/notify"
)

// Welcome greets each new customer, and stops at the first error.
func Welcome(ctx context.Context, n notify.Notifier, customers []string) error {
	for _, c := range customers {
		if err := n.Send(ctx, notify.Message{To: c, Subject: "Welcome", Text: "Welcome to the shop!"}); err != nil {
			return err
		}
	}
	return nil
}
