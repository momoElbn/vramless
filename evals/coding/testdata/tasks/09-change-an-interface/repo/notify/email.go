package notify

import (
	"fmt"
	"io"
)

// Email writes messages to an outgoing mail queue.
type Email struct{ Queue io.Writer }

// Send adds a mail to the queue.
func (e Email) Send(to, text string) error {
	_, err := fmt.Fprintf(e.Queue, "To: %s\n\n%s\n", to, text)
	return err
}
