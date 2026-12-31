package notify

import (
	"context"
	"fmt"
	"io"
)

// Email writes messages to an outgoing mail queue.
type Email struct{ Queue io.Writer }

// Send adds a mail to the queue.
func (e Email) Send(ctx context.Context, m Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(e.Queue, "To: %s\nSubject: %s\n\n%s\n", m.To, m.Subject, m.Text)
	return err
}
