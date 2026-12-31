// Package billing reminds customers of what they owe.
package billing

import (
	"fmt"

	"example.com/alerts/notify"
)

// Remind sends a customer the amount they owe, in cents.
func Remind(n notify.Notifier, customer string, cents int) error {
	return n.Send(customer, fmt.Sprintf("You owe %d.%02d $.", cents/100, cents%100))
}
