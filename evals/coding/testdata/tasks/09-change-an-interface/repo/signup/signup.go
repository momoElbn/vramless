// Package signup welcomes new customers.
package signup

import "example.com/alerts/notify"

// Welcome greets each new customer, and stops at the first error.
func Welcome(n notify.Notifier, customers []string) error {
	for _, c := range customers {
		if err := n.Send(c, "Welcome to the shop!"); err != nil {
			return err
		}
	}
	return nil
}
