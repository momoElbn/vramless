// Package notify sends short messages to people.
package notify

// Notifier sends a message to one person.
type Notifier interface {
	Send(to, text string) error
}
