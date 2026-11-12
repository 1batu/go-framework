// Package notificationtest records notifications in tests, in place of
// sending them, and asserts what was sent.
//
// Give the application a [Fake] as its Notifications option:
//
//	func TestPayingAnInvoiceNotifiesTheCustomer(t *testing.T) {
//		notifications := notificationtest.New(t)
//		options := bootstrap.Options()
//		options.Notifications = notifications
//		client := laraveltest.New(t, options, laraveltest.RefreshDatabase)
//
//		client.Post("/invoices/1/pay", nil).AssertRedirect("/invoices/1")
//
//		notificationtest.AssertSentTo[notifications.InvoicePaid](notifications, user)
//	}
//
// The fake still builds, renders, and validates every message, so a
// template error fails the test as it would fail a real send.
package notificationtest

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/notification"
)

// A Fake records notifications for one test. It is a
// [notification.Recorder], and requests may record at the same time.
type Fake struct {
	t    testing.TB
	mu   sync.Mutex
	sent []notification.Sent
}

// New returns a fake that fails t when an assertion fails.
func New(t testing.TB) *Fake {
	return &Fake{t: t}
}

// Record keeps one notifiable's messages.
func (f *Fake) Record(sent notification.Sent) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sent = append(f.sent, sent)
}

// Sent is a notification of type T as one notifiable received it.
type Sent[T any] struct {
	// Notification is the notification.
	Notification T
	// Notifiable is the notifiable that received it.
	Notifiable any
	// Mail is the rendered email, or nil when the notifiable received no
	// email.
	Mail *mail.Email
	// Messages are the messages on package channels, in order. [Message]
	// finds one by its type.
	Messages []any
	// Queued reports whether the notification was queued, with
	// Notifier.Queue, rather than sent.
	Queued bool

	sent notification.Sent
}

// To reports whether notifiable is the one that received the notification,
// by its address and routes on the channels the notification used.
func (s Sent[T]) To(notifiable any) bool {
	return s.sent.To(notifiable)
}

// Message returns the message of type M that the notifiable received, as in
// notificationtest.Message[discord.Message](sent). It returns false when
// the notifiable received none.
func Message[M, T any](sent Sent[T]) (M, bool) {
	for _, message := range sent.Messages {
		if m, ok := message.(M); ok {
			return m, true
		}
	}
	var zero M

	return zero, false
}

// SentOf returns each notification of type T, one for each notifiable that
// received it, in order.
func SentOf[T any](f *Fake) []Sent[T] {
	var sent []Sent[T]
	for _, s := range f.recorded() {
		if n, ok := s.Notification.(T); ok {
			sent = append(sent, Sent[T]{Notification: n, Notifiable: s.Notifiable, Mail: s.Mail, Messages: s.Messages, Queued: s.Queued, sent: s})
		}
	}

	return sent
}

// AssertSent checks that a notification of type T was sent at least once.
func AssertSent[T any](f *Fake) {
	f.t.Helper()

	if len(SentOf[T](f)) == 0 {
		f.fail("no %s was sent", typeName[T]())
	}
}

// AssertSentWhere checks that a notification of type T, for one
// notifiable, matches match.
func AssertSentWhere[T any](f *Fake, match func(sent Sent[T]) bool) {
	f.t.Helper()

	for _, sent := range SentOf[T](f) {
		if match(sent) {
			return
		}
	}
	f.fail("no matching %s was sent", typeName[T]())
}

// AssertSentTo checks that a notification of type T was sent to
// notifiable. Notifiables are told apart by their address and routes, so
// the test's own copy of a user matches the one the handler loaded.
func AssertSentTo[T any](f *Fake, notifiable any) {
	f.t.Helper()

	AssertSentToWhere(f, notifiable, func(Sent[T]) bool { return true })
}

// AssertSentToWhere checks that a notification of type T, sent to
// notifiable, matches match.
func AssertSentToWhere[T any](f *Fake, notifiable any, match func(sent Sent[T]) bool) {
	f.t.Helper()

	for _, sent := range SentOf[T](f) {
		if sent.To(notifiable) && match(sent) {
			return
		}
	}
	f.fail("no matching %s was sent to the %T", typeName[T](), notifiable)
}

// AssertNotSentTo checks that no notification of type T was sent to
// notifiable.
func AssertNotSentTo[T any](f *Fake, notifiable any) {
	f.t.Helper()

	for _, sent := range SentOf[T](f) {
		if sent.To(notifiable) {
			f.fail("a %s was sent to the %T", typeName[T](), notifiable)

			return
		}
	}
}

// AssertSentTimes checks that notifications of type T reached exactly count
// notifiables.
func AssertSentTimes[T any](f *Fake, count int) {
	f.t.Helper()

	if sent := len(SentOf[T](f)); sent != count {
		f.fail("want %s sent %d times, got %d", typeName[T](), count, sent)
	}
}

// AssertNotSent checks that no notification of type T was sent.
func AssertNotSent[T any](f *Fake) {
	f.t.Helper()

	AssertSentTimes[T](f, 0)
}

// AssertNothingSent checks that no notification was sent.
func (f *Fake) AssertNothingSent() {
	f.t.Helper()

	if len(f.recorded()) > 0 {
		f.fail("want no notifications sent")
	}
}

func (f *Fake) recorded() []notification.Sent {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]notification.Sent(nil), f.sent...)
}

// fail fails the test, listing what the fake recorded.
func (f *Fake) fail(format string, args ...any) {
	f.t.Helper()

	recorded := f.recorded()
	lines := make([]string, len(recorded))
	for i, sent := range recorded {
		lines[i] = "\t" + sent.String()
	}
	if len(lines) == 0 {
		lines = []string{"\tnone"}
	}
	f.t.Errorf("%s\nrecorded notifications:\n%s", fmt.Sprintf(format, args...), strings.Join(lines, "\n"))
}

func typeName[T any]() string {
	return reflect.TypeFor[T]().String()
}
