package notify

import "errors"

// All sends each message through every one of its notifiers.
type All []Notifier

// Send returns the errors of all of them.
func (a All) Send(to, text string) error {
	var errs []error
	for _, n := range a {
		errs = append(errs, n.Send(to, text))
	}
	return errors.Join(errs...)
}
