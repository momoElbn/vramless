package notify

import (
	"context"
	"fmt"
	"io"
)

// SMS writes messages to a modem. They have no subject.
type SMS struct{ Modem io.Writer }

// Send sends the text.
func (s SMS) Send(ctx context.Context, m Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(s.Modem, "%s|%s\n", m.To, m.Text)
	return err
}
