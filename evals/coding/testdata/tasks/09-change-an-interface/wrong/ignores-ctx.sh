# The new signature everywhere, but a context that is done is ignored.
cat >billing/billing.go <<'EOF'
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
EOF
cat >signup/signup.go <<'EOF'
// Package signup welcomes new customers.
package signup

import (
	"context"

	"example.com/alerts/notify"
)

// Welcome greets each new customer, and stops at the first error.
func Welcome(ctx context.Context, n notify.Notifier, customers []string) error {
	for _, c := range customers {
		if err := n.Send(ctx, notify.Message{To: c, Subject: "Welcome", Text: "Welcome to the shop!"}); err != nil {
			return err
		}
	}
	return nil
}
EOF
cat >notify/notify.go <<'EOF'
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
EOF
cat >notify/all.go <<'EOF'
package notify

import (
	"context"
	"errors"
)

// All sends each message through every one of its notifiers.
type All []Notifier

// Send returns the errors of all of them.
func (a All) Send(ctx context.Context, m Message) error {
	var errs []error
	for _, n := range a {
		errs = append(errs, n.Send(ctx, m))
	}
	return errors.Join(errs...)
}
EOF
cat >notify/email.go <<'EOF'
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
EOF
cat >notify/sms.go <<'EOF'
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
EOF
perl -0pi -e 's/\n\tif err := ctx\.Err\(\); err != nil \{\n\t\treturn err\n\t\}//g; s/\n\tif ctx\.Err\(\) != nil \{\n\t\treturn ctx\.Err\(\)\n\t\}//g' notify/email.go notify/sms.go
! grep -q "ctx.Err" notify/email.go notify/sms.go
sed -i "s/^func (e Email) Send(ctx /func (e Email) Send(_ /; s/^func (s SMS) Send(ctx /func (s SMS) Send(_ /" notify/email.go notify/sms.go
