package notificationtest_test

import (
	"fmt"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mailtest"
	"github.com/laravel/go-framework/notification"
	"github.com/laravel/go-framework/notificationtest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

type user struct {
	ID    int
	Email string
}

func (u *user) MailAddress() mail.Address {
	return mail.Address{Email: u.Email}
}

type invoicePaid struct {
	Invoice int
}

func (n invoicePaid) Messages(*user) (notification.Messages, error) {
	return notification.Messages{Mail: mail.Message{Subject: fmt.Sprintf("Invoice #%d is paid", n.Invoice), Text: "Thanks."}}, nil
}

type invoiceOverdue struct{}

func (invoiceOverdue) Messages(*user) (notification.Messages, error) {
	return notification.Messages{Mail: mail.Message{Subject: "Invoice overdue", Text: "Please pay."}}, nil
}

var users = map[string]*user{
	"1": {ID: 1, Email: "taylor@laravel.com"},
	"2": {ID: 2, Email: "abigail@laravel.com"},
}

func pay(r *web.Request) *web.Response {
	customer := users[r.PathValue("user")]
	if err := notification.Send(r.Context(), r.Notifier(), invoicePaid{Invoice: 7}, customer); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func app(t *testing.T, fake *notificationtest.Fake) *laraveltest.Client {
	return laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/users/{user}/pay", pay)
		}},
		Notifications: fake,
	})
}

func TestTheNotificationFakeKeepsEmailFromTheMailFake(t *testing.T) {
	emails := mailtest.New(t)
	notifications := notificationtest.New(t)
	client := laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/users/{user}/pay", pay)
		}},
		Mail:          emails,
		Notifications: notifications,
	})

	client.Post("/api/users/1/pay", nil).AssertNoContent()

	notificationtest.AssertSentTimes[invoicePaid](notifications, 1)
	emails.AssertNothingSent()
}

func TestWithoutTheNotificationFakeEmailReachesTheMailFake(t *testing.T) {
	emails := mailtest.New(t)
	client := laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/users/{user}/pay", pay)
		}},
		Mail: emails,
	})

	client.Post("/api/users/1/pay", nil).AssertNoContent()

	mailtest.AssertSent(emails, func(_ mail.Message, email *mail.Email) bool {
		return email.HasTo("taylor@laravel.com") && email.Subject == "Invoice #7 is paid"
	})
}

func TestTheFakeRecordsWhatAHandlerSent(t *testing.T) {
	notifications := notificationtest.New(t)
	client := app(t, notifications)

	client.Post("/api/users/1/pay", nil).AssertNoContent()

	notificationtest.AssertSent[invoicePaid](notifications)
	notificationtest.AssertSentTo[invoicePaid](notifications, &user{ID: 1, Email: "taylor@laravel.com"})
	notificationtest.AssertSentToWhere(notifications, users["1"], func(sent notificationtest.Sent[invoicePaid]) bool {
		return sent.Notification.Invoice == 7 && sent.Mail.Subject == "Invoice #7 is paid"
	})
	notificationtest.AssertNotSentTo[invoicePaid](notifications, users["2"])
	notificationtest.AssertSentTimes[invoicePaid](notifications, 1)
	notificationtest.AssertNotSent[invoiceOverdue](notifications)
}

// recorder is a testing.TB that keeps the failures reported to it, to test
// the assertions that fail.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestFailingAssertionsListWhatWasSent(t *testing.T) {
	failing := &recorder{TB: t}
	notifications := notificationtest.New(failing)
	client := app(t, notifications)

	client.Post("/api/users/1/pay", nil).AssertNoContent()

	notificationtest.AssertSentTo[invoicePaid](notifications, users["2"])
	notificationtest.AssertNotSentTo[invoicePaid](notifications, users["1"])
	notificationtest.AssertSentTimes[invoicePaid](notifications, 2)
	notificationtest.AssertSent[invoiceOverdue](notifications)
	notifications.AssertNothingSent()

	if len(failing.failures) != 5 {
		t.Fatalf("%d assertions failed, want 5: %q", len(failing.failures), failing.failures)
	}
	for _, failure := range failing.failures {
		if !strings.Contains(failure, `notificationtest_test.invoicePaid by mail to taylor@laravel.com: "Invoice #7 is paid"`) {
			t.Errorf("the failure %q doesn't list the recorded notification", failure)
		}
	}
}

func TestTheFakeStillRendersEveryMessage(t *testing.T) {
	notifications := notificationtest.New(t)
	client := laraveltest.New(t, laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/broken", func(r *web.Request) *web.Response {
				return web.Fail(notification.Send(r.Context(), r.Notifier(), invoicePaid{Invoice: 7}, &user{Email: "taylor at laravel.com"}))
			})
		}},
		Notifications: notifications,
	})

	client.Post("/api/broken", nil).AssertStatus(500)

	notifications.AssertNothingSent()
}
