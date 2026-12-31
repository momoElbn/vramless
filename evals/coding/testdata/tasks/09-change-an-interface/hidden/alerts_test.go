package alerts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"example.com/alerts/billing"
	"example.com/alerts/notify"
	"example.com/alerts/signup"
)

func TestSend(t *testing.T) {
	var mail, sms strings.Builder
	all := notify.All{notify.Email{Queue: &mail}, notify.SMS{Modem: &sms}}
	if err := billing.Remind(t.Context(), all, "ana", 1205); err != nil {
		t.Error(err)
	}
	if err := signup.Welcome(t.Context(), all, []string{"bo", "cy"}); err != nil {
		t.Error(err)
	}
	wantMail := "To: ana\nSubject: Your invoice\n\nYou owe 12.05 $.\n" +
		"To: bo\nSubject: Welcome\n\nWelcome to the shop!\n" +
		"To: cy\nSubject: Welcome\n\nWelcome to the shop!\n"
	if mail.String() != wantMail {
		t.Errorf("mail:\n%s\nwant:\n%s", &mail, wantMail)
	}
	if want := "ana|You owe 12.05 $.\nbo|Welcome to the shop!\ncy|Welcome to the shop!\n"; sms.String() != want {
		t.Errorf("SMS:\n%s\nwant:\n%s", &sms, want)
	}
}

func TestSendAfterTheEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out strings.Builder
	for name, n := range map[string]notify.Notifier{
		"email": notify.Email{Queue: &out}, "sms": notify.SMS{Modem: &out}, "all": notify.All{notify.Email{Queue: &out}},
	} {
		if err := n.Send(ctx, notify.Message{To: "ana", Text: "hello"}); !errors.Is(err, context.Canceled) {
			t.Errorf("%s: err = %v, want %v", name, err, context.Canceled)
		}
	}
	if out.Len() > 0 {
		t.Errorf("sent %q", &out)
	}
}
