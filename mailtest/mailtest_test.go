package mailtest_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mailtest"
)

// recorder is a testing.TB that keeps the failures reported to it.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

type welcome struct{ name string }

func (w welcome) Build() mail.Message { return mail.Message{Subject: "Welcome, " + w.name} }

type receipt struct{}

func (receipt) Build() mail.Message { return mail.Message{Subject: "Receipt"} }

func send(t *testing.T, fake *mailtest.Fake, mailables ...mail.Mailable) {
	t.Helper()
	mailer, err := mail.New(mail.Options{Transports: map[string]mail.Transport{"log": fake}})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mailables {
		if err := mailer.To(mail.Address{Email: "taylor@laravel.com"}).Send(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAssertionsPassForWhatWasSent(t *testing.T) {
	fake := mailtest.New(t)
	send(t, fake, welcome{"Taylor"}, welcome{"Abigail"})

	mailtest.AssertSent[welcome](fake)
	mailtest.AssertSent(fake, func(m welcome, email *mail.Email) bool {
		return m.name == "Abigail" && email.Subject == "Welcome, Abigail" && email.HasTo("taylor@laravel.com")
	})
	mailtest.AssertSentTimes[welcome](fake, 2)
	mailtest.AssertNotSent[receipt](fake)
	if sent := mailtest.Sent[welcome](fake); len(sent) != 2 || sent[1].Mailable.name != "Abigail" {
		t.Errorf("Sent returned %+v", sent)
	}
}

func TestAssertionsFailWithWhatWasSent(t *testing.T) {
	failing := &recorder{TB: t}
	fake := mailtest.New(failing)
	send(t, fake, welcome{"Taylor"})

	mailtest.AssertSent[receipt](fake)
	mailtest.AssertSent(fake, func(m welcome, _ *mail.Email) bool { return m.name == "Abigail" })
	mailtest.AssertSentTimes[welcome](fake, 2)
	mailtest.AssertNotSent[welcome](fake)
	fake.AssertNothingSent()

	want := []string{
		"expected a mailtest_test.receipt to be sent, but none was",
		"expected a matching mailtest_test.welcome to be sent",
		"expected mailtest_test.welcome to be sent 2 times, but it was sent 1 times",
		"expected no mailtest_test.welcome to be sent, but 1 were",
		"expected no email, but 1 were sent",
	}
	if len(failing.failures) != len(want) {
		t.Fatalf("got %d failures, want %d: %q", len(failing.failures), len(want), failing.failures)
	}
	for i, failure := range failing.failures {
		if !strings.Contains(failure, want[i]) || (i != 3 && !strings.Contains(failure, `mailtest_test.welcome to taylor@laravel.com: "Welcome, Taylor"`)) {
			t.Errorf("failure %d is %q, want it to contain %q and the sent email", i, failure, want[i])
		}
	}
}
