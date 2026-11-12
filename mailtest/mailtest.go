// Package mailtest records the email an application sends, so a test can
// assert on it without reaching a provider. Set a [Fake] as the
// application's Mail option:
//
//	func TestShippingEmailsTheCustomer(t *testing.T) {
//		fake := mailtest.New(t)
//		options := bootstrap.Options()
//		options.Mail = fake
//		client := laraveltest.New(t, options)
//
//		client.Post("/orders/1/ship").AssertRedirect("/orders/1")
//
//		mailtest.AssertSent(fake, func(m mails.OrderShipped, email *mail.Email) bool {
//			return email.HasTo("taylor@laravel.com")
//		})
//	}
//
// The fake records the rendered email, so a view that fails to render
// fails the send, and assertions can read the HTML and text bodies.
package mailtest

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/laravel/go-framework/mail"
)

// A Fake is a mail transport that records each email in place of sending
// it. It's safe for concurrent use.
type Fake struct {
	t testing.TB

	mu     sync.Mutex
	emails []*mail.Email
}

// New returns a fake that fails t when an assertion fails.
func New(t testing.TB) *Fake {
	return &Fake{t: t}
}

// Send records the email.
func (f *Fake) Send(_ context.Context, email *mail.Email) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emails = append(f.emails, email)

	return nil
}

// Emails returns every email the fake recorded, in the order they were
// sent.
func (f *Fake) Emails() []*mail.Email {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]*mail.Email(nil), f.emails...)
}

// AssertNothingSent fails the test when any email was sent.
func (f *Fake) AssertNothingSent() {
	f.t.Helper()
	if emails := f.Emails(); len(emails) > 0 {
		f.t.Errorf("mailtest: expected no email, but %d were sent:\n%s", len(emails), describe(emails))
	}
}

// Sent returns the mailables of type M that were sent, and the emails
// rendered from them, in the order they were sent.
func Sent[M mail.Mailable](f *Fake) []Email[M] {
	var sent []Email[M]
	for _, email := range f.Emails() {
		if mailable, ok := email.Mailable.(M); ok {
			sent = append(sent, Email[M]{Mailable: mailable, Email: email})
		}
	}

	return sent
}

// An Email is a mailable of type M that was sent, and the email rendered
// from it.
type Email[M mail.Mailable] struct {
	Mailable M
	*mail.Email
}

// AssertSent fails the test unless a mailable of type M was sent. With a
// match function, one of them must also match:
//
//	mailtest.AssertSent[mails.Welcome](fake)
//	mailtest.AssertSent(fake, func(m mails.OrderShipped, email *mail.Email) bool {
//		return m.Order.ID == order.ID && email.HasTo("taylor@laravel.com")
//	})
func AssertSent[M mail.Mailable](f *Fake, match ...func(M, *mail.Email) bool) {
	f.t.Helper()
	for _, sent := range Sent[M](f) {
		if len(match) == 0 || match[0](sent.Mailable, sent.Email) {
			return
		}
	}

	what := "a"
	if len(match) > 0 {
		what = "a matching"
	}
	f.t.Errorf("mailtest: expected %s %s to be sent, but none was. Sent:\n%s", what, typeName[M](), describe(f.Emails()))
}

// AssertSentTimes fails the test unless exactly count mailables of type M
// were sent.
func AssertSentTimes[M mail.Mailable](f *Fake, count int) {
	f.t.Helper()
	if sent := len(Sent[M](f)); sent != count {
		f.t.Errorf("mailtest: expected %s to be sent %d times, but it was sent %d times. Sent:\n%s", typeName[M](), count, sent, describe(f.Emails()))
	}
}

// AssertNotSent fails the test when a mailable of type M was sent.
func AssertNotSent[M mail.Mailable](f *Fake) {
	f.t.Helper()
	if sent := len(Sent[M](f)); sent > 0 {
		f.t.Errorf("mailtest: expected no %s to be sent, but %d were", typeName[M](), sent)
	}
}

func typeName[M any]() string {
	return reflect.TypeFor[M]().String()
}

func describe(emails []*mail.Email) string {
	if len(emails) == 0 {
		return "  (nothing)"
	}

	var lines []string
	for _, email := range emails {
		var to []string
		for _, address := range email.To {
			to = append(to, address.Email)
		}
		lines = append(lines, fmt.Sprintf("  %T to %s: %q", email.Mailable, strings.Join(to, ", "), email.Subject))
	}

	return strings.Join(lines, "\n")
}
