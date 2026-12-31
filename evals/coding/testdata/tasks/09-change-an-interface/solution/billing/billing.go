// Package billing reminds customers of what they owe.
package billing

import (
	"context"
	"fmt"

	"example.com/alerts/notify"
)

// Remind sends a customer the amount they owe, in cents.
func Remind(ctx context.Context, n notify.Notifier, customer string, cents int) error {
	return n.Send(ctx, notify.Message{
		To: customer, Subject: "Your invoice", Text: fmt.Sprintf("You owe %d.%02d $.", cents/100, cents%100),
	})
}
