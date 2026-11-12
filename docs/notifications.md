# Notifications

- [Introduction](#introduction)
- [Writing notifications](#writing-notifications)
    - [Mail messages](#mail-messages)
    - [Choosing channels for each notifiable](#choosing-channels)
- [Notifiables](#notifiables)
- [Sending notifications](#sending-notifications)
    - [Queueing notifications](#queueing-notifications)
    - [Sending after the commit](#sending-after-the-commit)
    - [Sending after the response](#sending-after-the-response)
    - [On-demand notifications](#on-demand-notifications)
- [Channels of your own](#channels-of-your-own)
    - [Writing a channel](#writing-a-channel)
    - [Sending through your channel](#sending-through-your-channel)
    - [Channels in packages](#channels-in-packages)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Your application often needs to tell users that something happened. When a customer pays an invoice, you might email them and post the payment to their team's Discord server. A notification describes that event once, with one message for each channel, and Laravel delivers each message to each user or team you name.

Laravel sends notifications by email, and through [channels you write](#channels-of-your-own) or that packages add, such as Discord. It has no database or broadcast channel yet, so it doesn't keep notifications for your users to read later.

Keep notifications short and informational. To send one email with its own layout and attachments, such as an order receipt, send it with [mail](mail.md) directly.

<a name="writing-notifications"></a>
## Writing notifications

A notification is a type that holds the data its messages need, with a `Messages` method that builds what one notifiable receives. You may keep your notifications in a package such as `app/notifications`, one file for each.

Say your application has an `Invoice` model. This notification tells a user that their invoice is paid:

```go
// notifications/invoice_paid.go
package notifications

import (
	"fmt"

	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/notification"

	"app/models"
)

type InvoicePaid struct {
	Invoice models.Invoice
}

func (n InvoicePaid) Messages(user *models.User) (notification.Messages, error) {
	return notification.Messages{
		Mail: mail.Message{
			Subject: fmt.Sprintf("Invoice #%d is paid", n.Invoice.ID),
			Text:    fmt.Sprintf("Hi %s, thanks for paying invoice #%d.", user.Name, n.Invoice.ID),
		},
	}, nil
}
```

The method's argument is the notifiable that receives the messages, here a `*models.User`, and its type decides who the notification can go to. To tell teams too, write a second notification type whose `Messages` takes a `*models.Team`.

Laravel calls `Messages` once for each notifiable, in the code that sends the notification, before it sends anything. Load what the messages need before you send, since `Messages` takes no context and can't query the database. An error it returns fails the send before any message goes out.

<a name="mail-messages"></a>
### Mail messages

`Mail` holds the email one notifiable receives. It may be a `mail.Message` or any mailable of your own, which [Mail](mail.md) describes along with views, subjects, and attachments. Laravel addresses the email to the notifiable's [mail address](#notifiables), so the message doesn't name a recipient.

A `mail.Message` with a subject and text is enough for a short notice. For an email with a view, such as one that uses Laravel's mail layout and a button, return a [mailable](mail.md#writing-mailables) of your own:

```go
// mails/invoice_paid.go
package mails

import (
	"fmt"

	"github.com/laravel/go-framework/mail"
)

type InvoicePaidEmail struct {
	Name      string
	InvoiceID int64
}

func (m InvoicePaidEmail) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("Invoice #%d is paid", m.InvoiceID),
		View:    invoicePaid(m.Name, m.InvoiceID),
	}
}
```

`invoicePaid` is a templ component in the same package, as [Mail views](mail.md#mail-views) describes. The notification returns the mailable as its `Mail`, as in `Mail: mails.InvoicePaidEmail{Name: user.Name, InvoiceID: n.Invoice.ID}`.

<a name="choosing-channels"></a>
### Choosing channels for each notifiable

A notifiable receives each channel whose field `Messages` fills in. Some users would rather not get a Discord message for every invoice. To let them choose, leave that message out for them. Say your users table has a `discord_alerts` column that users set on their settings page:

```go
func (n InvoicePaid) Messages(user *models.User) (notification.Messages, error) {
	messages := notification.Messages{
		Mail: mail.Message{Subject: fmt.Sprintf("Invoice #%d is paid", n.Invoice.ID)},
	}
	if user.DiscordAlerts && n.Invoice.Total >= 10_000 {
		messages.Channels = append(messages.Channels, discord.Message{Content: fmt.Sprintf("Invoice #%d is paid.", n.Invoice.ID)})
	}

	return messages, nil
}
```

`discord.Message` is a message on a [channel of your own](#channels-of-your-own), which you write once for every notification.

<a name="notifiables"></a>
## Notifiables

A notifiable is a type that receives notifications, such as `*models.User` or `*models.Team`. To receive email, it has the `MailAddress` method that [mail recipients](mail.md#recipients) have. The skeleton's `User` model already has one, in `models/user.go`, so a user receives notification email out of the box:

```go
// models/user.go
func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}
```

Give any other notifiable a `MailAddress` method of its own, such as a team that receives its invoices at a billing address. When `MailAddress` returns the zero `mail.Address`, the send skips email for that notifiable without an error. Each [channel of your own](#channels-of-your-own) asks for a method of its own in the same way.

Sending a notification whose messages a notifiable can't receive, such as an email to a type without `MailAddress`, panics with the method to add, since the program can never deliver it.

<a name="sending-notifications"></a>
## Sending notifications

To send a notification, call `Send` on the application's notifier, `r.Notifier()`, with the request's context, the notification, and its notifiables. This handler charges an invoice and tells the customer:

```go
// handlers/invoices/pay.go
package invoices

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/notification"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/notifications"
)

func Pay(r *web.Request) *web.Response {
	invoice, err := model.Find[models.Invoice](r.Context(), r.DB(), r.PathValue("invoice"))
	if err != nil {
		return web.Fail(err)
	}
	customer, err := model.Find[models.User](r.Context(), r.DB(), invoice.UserID)
	if err != nil {
		return web.Fail(err)
	}

	// Charge the invoice...

	if err := r.Notifier().Send(r.Context(), notifications.InvoicePaid{Invoice: invoice}, &customer); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/invoices")
}
```

`Send` takes any number of notifiables, so to tell a list of users, spread the slice, as in `r.Notifier().Send(ctx, n, users...)`. Code outside a request, such as a [command](console.md), uses `app.Notifier()` in place of `r.Notifier()`.

`Send` builds every message for every notifiable before it sends any, so a template error sends nothing. Then it sends each message in turn and waits for its provider to accept it. If a provider fails, `Send` stops and returns the provider's error, and the messages before it stay sent.

<a name="queueing-notifications"></a>
### Queueing notifications

To answer the visitor straight away and let a [queue worker](queues.md#running-the-worker) deliver the notification, call `Queue` in place of `Send`:

```go
if err := r.Notifier().Queue(r.Context(), notifications.InvoicePaid{Invoice: invoice}, &customer); err != nil {
	return web.Fail(err)
}
```

`Queue` builds and renders every message now, as `Send` does, so a template error queues nothing. Then it queues one job for each notifiable and channel, and the worker delivers each one on its own: if Discord is down, the email still goes out, and only the Discord message retries. Each job tries three times, ten seconds and then a minute apart.

A notification's email goes through [queued mail](mail.md#queueing-mail), to the connection and queue that `MAIL_QUEUE_CONNECTION` and `MAIL_QUEUE` name. A message on a [channel of your own](#channels-of-your-own) is stored as JSON, encrypted with your application key, and goes to the queue's default connection and queue. `OnConnection`, `OnQueue`, and `Delay` change them for every message of one notification:

```go
err := r.Notifier().
	OnQueue("notifications").
	Delay(5*time.Minute).
	Queue(r.Context(), notifications.InvoicePaid{Invoice: invoice}, &customer)
```

If a job can't be queued, `Queue` returns its error, and the jobs before it stay queued.

<a name="sending-after-the-commit"></a>
### Sending after the commit

When you mark the invoice paid inside a [transaction](database.md#transactions), the email shouldn't go out until the transaction commits, or a rollback leaves the customer with an email about a payment that didn't happen. Send from `tx.AfterCommit`, which holds the function until the commit and drops it on a rollback:

```go
err = r.DB().Transaction(r.Context(), func(tx *db.DB) error {
	if _, err := tx.Table("invoices").Where("id", "=", invoice.ID).Update(r.Context(), db.Values{"paid": true}); err != nil {
		return err
	}

	return tx.AfterCommit(r.Context(), func(ctx context.Context) error {
		return r.Notifier().Send(ctx, notifications.InvoicePaid{Invoice: invoice}, &customer)
	})
})
```

If the send fails, `Transaction` returns its error in a `*db.AfterCommitError`, and the invoice stays paid.

<a name="sending-after-the-response"></a>
### Sending after the response

Without a queue worker, you may still let the visitor go first: send from [`r.OnFinish`](context.md#running-work-after-the-response), which runs once the response has been sent. The request's context has ended by then, so give `Send` one that hasn't:

```go
ctx := context.WithoutCancel(r.Context())
notifier := r.Notifier()

r.OnFinish(func() {
	if err := notifier.Send(ctx, notifications.InvoicePaid{Invoice: invoice}, &customer); err != nil {
		slog.ErrorContext(ctx, "Could not notify the customer.", "error", err)
	}
})
```

A notification sent this way isn't retried, and a deploy that stops the server partway through loses it. A [queued notification](#queueing-notifications) has neither problem.

<a name="on-demand-notifications"></a>
### On-demand notifications

Sometimes a notification goes to someone who isn't one of your models, such as your operations mailbox. `notification.Routes` is a notifiable that names an address for each channel:

```go
ops := notification.Routes{"mail": mail.Address{Name: "Operations", Email: "ops@example.com"}}

err := app.Notifier().Send(ctx, notifications.Deployed{Version: version}, ops)
```

A notification sent on demand takes `notification.Routes` as its `Messages` argument. Each key is a channel's name, and its value is the channel's route type, such as a `mail.Address` for `"mail"`. Channels the routes don't name are skipped.

<a name="channels-of-your-own"></a>
## Channels of your own

Your users may want notifications where Laravel has no channel, such as Discord. You may write that channel once, and your notifications build its messages next to their email.

<a name="writing-a-channel"></a>
### Writing a channel

A channel has a name, a method its notifiables implement to give their route, and a function that sends one message to one route. `notification.NewChannel` builds it from the three. This channel posts messages to a Discord webhook:

```go
// notifications/discord/discord.go
package discord

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"

	"github.com/laravel/go-framework/notification"
)

// Notifiable receives Discord notifications at a webhook URL.
type Notifiable interface {
	DiscordWebhookURL() string
}

type Message struct {
	Content string `json:"content"`
}

func (m Message) Validate() error {
	if len([]rune(m.Content)) > 2000 {
		return errors.New("a Discord message holds at most 2,000 characters")
	}

	return nil
}

var Channel = notification.NewChannel("discord", Notifiable.DiscordWebhookURL, send)

func send(ctx context.Context, webhookURL string, message Message) error {
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("discord: the webhook answered %s", res.Status)
	}

	return nil
}
```

The send function's argument types are the channel's route and message types. A notifiable whose method returns the zero route, such as an empty URL, doesn't receive the channel.

When the message type has a `Validate() error` method, as `Message` does, Laravel validates each message as the notification builds it. A message the provider would refuse then fails in the code that sends it, and in your tests, before anything is sent.

A [queued notification](#queueing-notifications) stores each route and message as JSON until a worker sends it, so both types must encode to JSON and decode back, as a string and a struct with `json` tags do. The worker finds the channel by its name, so keep the name the same while messages wait in the queue. When the send function fails, the job tries again, unless its error has a `Permanent() bool` method that returns true, such as for a webhook that no longer exists. Then the job fails without another try.

List the channel in your application's options, in `bootstrap/app.go`:

```go
NotificationChannels: []notification.Channel{discord.Channel},
```

<a name="sending-through-your-channel"></a>
### Sending through your channel

A notification sends through the channel by adding the channel's message to `Channels`. Laravel finds the channel by the message's type:

```go
func (n InvoicePaid) Messages(user *models.User) (notification.Messages, error) {
	return notification.Messages{
		Mail:     mail.Message{Subject: fmt.Sprintf("Invoice #%d is paid", n.Invoice.ID)},
		Channels: []any{discord.Message{Content: fmt.Sprintf("Invoice #%d is paid.", n.Invoice.ID)}},
	}, nil
}
```

The notifiable implements the channel's interface. Say your users table has a nullable `discord_webhook_url` column:

```go
func (u *User) DiscordWebhookURL() string {
	if u.DiscordWebhook == nil {
		return ""
	}

	return *u.DiscordWebhook
}
```

<a name="channels-in-packages"></a>
### Channels in packages

A [package](packages.md) adds its channels in its `Register` method, and every application that installs the package may send through them:

```go
func (p *Package) Register(app *laravel.Registrar) error {
	app.NotificationChannels(discord.Channel)

	return nil
}
```

The application fails to start when two channels share a name or a message type.

<a name="testing"></a>
## Testing

Most tests should check that your code sent a notification, not that a provider delivered it. A `notificationtest.Fake` records notifications instead of sending them. Give it to the application as its `Notifications` option:

```go
package invoices_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/notificationtest"

	"app/bootstrap"
	"app/models"
	"app/notifications"
)

func TestPayingAnInvoiceNotifiesTheCustomer(t *testing.T) {
	fake := notificationtest.New(t)
	options := bootstrap.Options()
	options.Notifications = fake
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)
	customer := &models.User{Name: "Taylor", Email: "taylor@laravel.com"}

	// Create the customer and their invoice...

	client.Post("/invoices/1/pay", nil).AssertRedirect("/invoices")

	notificationtest.AssertSentTo[notifications.InvoicePaid](fake, customer)
	notificationtest.AssertSentToWhere(fake, customer, func(sent notificationtest.Sent[notifications.InvoicePaid]) bool {
		return sent.Mail.Subject == "Invoice #1 is paid"
	})
}
```

The fake still builds, renders, and validates each message as a real send would, so a template error or a Discord message that's too long fails the test. It tells notifiables apart by their address and routes, so the test's own `customer` matches the user the handler loaded.

The fake records one `notificationtest.Sent` for each notifiable. Its `Notification` field is the notification, `Mail` is the rendered email, or `nil` when the notifiable received none, and `notificationtest.Message[discord.Message](sent)` returns the message on a channel of your own.

| Assertion | Checks |
| --- | --- |
| `AssertSent[T](fake)` | A notification of type `T` was sent at least once |
| `AssertSentTo[T](fake, notifiable)` | A notification of type `T` was sent to this notifiable |
| `AssertSentToWhere(fake, notifiable, match)` | A notification sent to this notifiable matches `match` |
| `AssertNotSentTo[T](fake, notifiable)` | No notification of type `T` was sent to this notifiable |
| `AssertSentWhere(fake, match)` | A notification, for one notifiable, matches `match` |
| `AssertSentTimes[T](fake, count)` | Notifications of type `T` reached exactly `count` notifiables |
| `AssertNotSent[T](fake)` | No notification of type `T` was sent |
| `fake.AssertNothingSent()` | No notification was sent |

`notificationtest.SentOf[T](fake)` returns each recorded notification of type `T`, in order, for checks of your own. A failing assertion lists every notification the fake recorded.

The fake records a [queued notification](#queueing-notifications) in place of queueing it, so the test needs no worker. The assertions cover queued notifications too, and `sent.Queued` tells the two apart:

```go
notificationtest.AssertSentToWhere(fake, customer, func(sent notificationtest.Sent[notifications.InvoicePaid]) bool {
	return sent.Queued
})
```
