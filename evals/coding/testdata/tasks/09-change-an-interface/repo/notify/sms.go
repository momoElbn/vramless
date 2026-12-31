package notify

import (
	"fmt"
	"io"
)

// SMS writes messages to a modem.
type SMS struct{ Modem io.Writer }

// Send sends the text.
func (s SMS) Send(to, text string) error {
	_, err := fmt.Fprintf(s.Modem, "%s|%s\n", to, text)
	return err
}
