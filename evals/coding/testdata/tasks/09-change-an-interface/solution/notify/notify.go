// Package notify sends short messages to people.
package notify

import "context"

// Message is what is sent to one person.
type Message struct{ To, Subject, Text string }

// Notifier sends a message to one person. It sends nothing once ctx is done,
// and returns ctx's error.
type Notifier interface {
	Send(ctx context.Context, m Message) error
}
