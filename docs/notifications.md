# Notifications

- [Introduction](#introduction)
- [Writing notifications](#writing-notifications)
    - [Mail messages](#mail-messages)
    - [SMS messages](#sms-messages)
    - [Slack messages](#slack-messages)
    - [Choosing channels for each notifiable](#choosing-channels)
- [Notifiables](#notifiables)
- [Sending notifications](#sending-notifications)
    - [Queueing notifications](#queueing-notifications)
    - [Sending after the commit](#sending-after-the-commit)
    - [Sending in the background](#sending-in-the-background)
    - [On-demand notifications](#on-demand-notifications)
- [Channels of your own](#channels-of-your-own)
    - [Writing a channel](#writing-a-channel)
    - [Sending through your channel](#sending-through-your-channel)
    - [Channels in packages](#channels-in-packages)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Your application often needs to tell users that something happened. When a customer pays an invoice, you might email them and post the payment to their team's Discord server. A notification describes that event once, with one message for each channel, and Laravel delivers each message to each user or team you name.

Laravel sends notifications by email, [text message](#sms-messages), and [Slack](#slack-messages), and through [channels you write](#channels-of-your-own) or that packages add, such as Discord. It has no database or broadcast channel yet, so it doesn't keep notifications for your users to read later.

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

`Messages` takes no context and can't query the database, so load what the messages need before you send. An error it returns fails the send before any message goes out.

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
		View:    "mails.invoice-paid",
		Data:    m,
	}
}
```

`mails/invoice-paid` is a view in `resources/views/mails`, as [Mail views](mail.md#mail-views) describes, and reads the mailable's fields, as in `{{.Name}}`. The notification returns the mailable as its `Mail`, as in `Mail: mails.InvoicePaidEmail{Name: user.Name, InvoiceID: n.Invoice.ID}`.

<a name="sms-messages"></a>
### SMS messages

To text a notifiable too, add an `sms.Text` to the notification's `Channels`. Laravel sends it through the default [SMS sender](sms.md#configuration), to the number the notifiable's `SMSNumber` method returns:

```go
func (n InvoicePaid) Messages(user *models.User) (notification.Messages, error) {
	return notification.Messages{
		Mail:     mail.Message{Subject: fmt.Sprintf("Invoice #%d is paid", n.Invoice.ID)},
		Channels: []any{sms.Text{Body: fmt.Sprintf("Invoice #%d is paid.", n.Invoice.ID)}},
	}, nil
}
```

Say your users table has a `phone` column, which holds a number in [E.164 form](sms.md#phone-numbers) or is empty. The `User` model returns it:

```go
// models/user.go
func (u User) SMSNumber() string {
	return u.Phone
}
```

A notifiable whose `SMSNumber` returns `""` doesn't receive the text. A text with an empty `Body` fails the send before anything goes out. To send from another number than `SMS_FROM`, set the text's `From`. To send through a [sender of your own](sms.md#adding-senders), such as the `alerts` sender you keep for on-call pages, set its `Sender`, as in `sms.Text{Body: body, Sender: "alerts"}`. On demand, name the number under `"sms"`, as in `notification.Routes{"sms": "+15555550123"}`.

A [queued notification](#queueing-notifications) sends its text from a worker, which retries it with the same idempotency key, so a retry doesn't text the user twice. The text goes to the connection and queue that `SMS_QUEUE_CONNECTION` and `SMS_QUEUE` name, as the notification's email goes to `MAIL_QUEUE`. In tests, `notificationtest.Message[sms.Text](sent)` returns the text a notifiable received, and `false` when it received none:

```go
sent.AssertSentToWhere(customer, func(paid notificationtest.Sent[notifications.InvoicePaid]) bool {
	text, ok := notificationtest.Message[sms.Text](paid)
	return ok && text.Body == "Invoice #1 is paid."
})
```

<a name="slack-messages"></a>
### Slack messages

To post to Slack, add a `slack.Message` to the notification's `Channels`. Laravel posts it to the route the notifiable's `SlackRoute` method returns, such as a team's channel:

```go
func (n InvoicePaid) Messages(team *models.Team) (notification.Messages, error) {
	return notification.Messages{
		Channels: []any{slack.Message{Text: slack.Markdownf("Invoice #%d was paid by %s", n.Invoice.ID, n.Customer.Name)}},
	}, nil
}
```

[Slack](slack.md) covers setting up a Slack app, routes, Block Kit blocks, and escaping the text that your users wrote. On demand, name the route under `"slack"`, as in `notification.Routes{"slack": slack.Route{Channel: "C0123ABCDEF"}}`.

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

A notifiable is a type that receives notifications, such as `*models.User` or `*models.Team`. To receive email, it has the `MailAddress` method that [mail recipients](mail.md#recipients) have. The skeleton's `User` model already has one, in `models/user.go`, so users receive notification email with no more code:

```go
// models/user.go
func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}
```

Give any other notifiable a `MailAddress` method of its own, such as a team that receives its invoices at a billing address. To receive [text messages](#sms-messages), a notifiable has an `SMSNumber` method, and to receive [Slack messages](#slack-messages), a `SlackRoute` method. When `MailAddress` returns the zero `mail.Address`, the send skips email for that notifiable. Each [channel of your own](#channels-of-your-own) asks for a method of its own in the same way. If a notifiable lacks the method for a message its notification builds, such as `MailAddress` for an email, `Send` panics and names the method to add.

<a name="sending-notifications"></a>
## Sending notifications

To send a notification, pass the request, the notification, and its notifiables to `notification.Send`. This handler charges an invoice and tells the customer:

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
	invoice, err := model.FromRoute[models.Invoice](r, "invoice")
	if err != nil {
		return web.Fail(err)
	}
	customer, err := model.Find[models.User](r, invoice.UserID)
	if err != nil {
		return web.Fail(err)
	}

	// Charge the invoice...

	if err := notification.Send(r, notifications.InvoicePaid{Invoice: invoice}, &customer); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/invoices")
}
```

`Send` takes any number of notifiables, so to tell a list of users, spread the slice, as in `notification.Send(r, n, users...)`. A [command](console.md), a job, or a listener passes the `ctx` it received in place of `r`.

`Send` builds every message for every notifiable before it sends any, so a template error sends nothing. Then it waits for each provider to accept each message. If a provider fails, `Send` returns its error, and the messages before it stay sent.

<a name="queueing-notifications"></a>
### Queueing notifications

To answer the visitor first and let a [queue worker](queues.md#running-the-worker) deliver the notification, call `notification.Queue` in place of `notification.Send`:

```go
if err := notification.Queue(r, notifications.InvoicePaid{Invoice: invoice}, &customer); err != nil {
	return web.Fail(err)
}
```

`Queue` builds and renders every message now, as `Send` does, so a template error queues nothing. Then it queues one job for each notifiable and channel, and the worker delivers each one on its own. If Discord is down, the email still goes out, and only the Discord message retries. Each job tries three times, ten seconds and then a minute apart.

A notification's email goes through [queued mail](mail.md#queueing-mail), to the connection and queue that `MAIL_QUEUE_CONNECTION` and `MAIL_QUEUE` name, and its text message to the ones that `SMS_QUEUE_CONNECTION` and `SMS_QUEUE` name. A message on a [channel of your own](#channels-of-your-own) goes to the queue's default connection and queue, unless the channel [names its own](#queueing-your-channels-messages). `notification.OnConnection`, `notification.OnQueue`, and `notification.Delay` change them for every message of one notification. Start with one, and chain the others before `Queue`:

```go
err := notification.OnQueue("notifications").
	Delay(5*time.Minute).
	Queue(r, notifications.InvoicePaid{Invoice: invoice}, &customer)
```

<a name="sending-after-the-commit"></a>
### Sending after the commit

When you mark the invoice paid inside a [transaction](database.md#transactions), the email shouldn't go out until the transaction commits, or a rollback leaves the customer with an email about a payment that didn't happen. `notification.Queue` already waits when you pass it the transaction's `ctx`: its jobs join the queue at the commit, and a rollback drops them. `Send` doesn't wait, so send from `db.AfterCommit`, which holds the function until the commit and drops it on a rollback:

```go
err = db.Transaction(r, func(ctx context.Context) error {
	if _, err := db.Table("invoices").Where("id", "=", invoice.ID).Update(ctx, db.Values{"paid": true}); err != nil {
		return err
	}

	return db.AfterCommit(ctx, func(ctx context.Context) error {
		return notification.Send(ctx, notifications.InvoicePaid{Invoice: invoice}, &customer)
	})
})
```

If the send fails, the invoice stays paid. `Transaction` [reports](errors.md#reporting-and-carrying-on) the error to your report hook and returns `nil`.

<a name="sending-in-the-background"></a>
<a name="sending-after-the-response"></a>
### Sending in the background

Without a queue worker, you may still let the visitor go first, and send the notification as [background work](context.md#background-work):

```go
r.Background(func(ctx context.Context) error {
	return notification.Send(ctx, notifications.InvoicePaid{Invoice: invoice}, &customer)
})
```

Laravel reports a failed send. A notification sent this way isn't retried, and a crash loses it. A [queued notification](#queueing-notifications) has neither problem.

<a name="on-demand-notifications"></a>
### On-demand notifications

Sometimes a notification goes to someone who isn't one of your models, such as your operations mailbox. `notification.Routes` is a notifiable that names an address for each channel. A [command](console.md) that imports data could tell operations when it finishes:

```go
ops := notification.Routes{"mail": mail.Address{Name: "Operations", Email: "ops@example.com"}}

err := notification.Send(ctx, notifications.ImportFinished{Rows: count}, ops)
```

A notification sent on demand takes `notification.Routes` as its `Messages` argument:

```go
type ImportFinished struct {
	Rows int
}

func (n ImportFinished) Messages(ops notification.Routes) (notification.Messages, error) {
	return notification.Messages{
		Mail: mail.Message{Subject: fmt.Sprintf("Imported %d rows", n.Rows)},
	}, nil
}
```

Each key in the routes is a channel's name, and its value has the channel's route type, such as a `mail.Address` for `"mail"`. Channels that the routes don't name are skipped.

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

A [queued notification](#queueing-notifications) stores each route and message as JSON until a worker sends it, so both types must encode to JSON and decode back, as a string and a struct with `json` tags do. When the send function fails, the job tries again, unless the error has a `Permanent() bool` method that returns true, such as for a webhook that no longer exists.

List the channel in your application's options, in `bootstrap/app.go`:

```go
NotificationChannels: []notification.Channel{discord.Channel},
```

<a name="queueing-your-channels-messages"></a>
To send the channel's [queued messages](#queueing-notifications) through a queue of their own, such as one that a separate worker serves, name it with `OnQueue`, and the connection with `OnConnection`. A notification that names a queue with `notification.OnQueue` still sends its messages there:

```go
NotificationChannels: []notification.Channel{discord.Channel.OnQueue("discord")},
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

Most tests should check that your code sent a notification, not that a provider delivered it. A `notificationtest.Fake` records notifications instead of sending them. Make one with `notificationtest.New`, and give it to `tests.New`:

```go
package feature_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/notificationtest"

	"app/models"
	"app/notifications"
	"app/tests"
)

func TestPayingAnInvoiceNotifiesTheCustomer(t *testing.T) {
	sent := notificationtest.New(t)
	client := tests.New(t, laraveltest.RefreshDatabase, sent)
	customer := &models.User{Name: "Taylor", Email: "taylor@laravel.com"}

	// Create the customer and their invoice...

	client.Post("/invoices/1/pay", nil).AssertRedirect("/invoices")

	sent.AssertSentTo[notifications.InvoicePaid](customer)
	sent.AssertSentToWhere(customer, func(paid notificationtest.Sent[notifications.InvoicePaid]) bool {
		return paid.Mail.Subject == "Invoice #1 is paid"
	})
}
```

The fake still builds, renders, and validates each message as a real send would, so a template error or a Discord message that's too long fails the test. It tells notifiables apart by their address and routes, so the test's own `customer` matches the user the handler loaded.

The fake records one `notificationtest.Sent` for each notifiable. Its `Notification` field is the notification, `Mail` is the rendered email, or `nil` when the notifiable received none, and `notificationtest.Message[discord.Message](sent)` returns the message on a channel of your own, with `false` when the notifiable received none.

| Method | Checks |
| --- | --- |
| `AssertSent[T]()` | A notification of type `T` was sent at least once |
| `AssertSentTo[T](notifiable)` | A notification of type `T` was sent to this notifiable |
| `AssertSentToWhere(notifiable, match)` | A notification sent to this notifiable matches `match` |
| `AssertNotSentTo[T](notifiable)` | No notification of type `T` was sent to this notifiable |
| `AssertSentWhere(match)` | A notification, for one notifiable, matches `match` |
| `AssertSentTimes[T](count)` | Notifications of type `T` reached exactly `count` notifiables |
| `AssertNotSent[T]()` | No notification of type `T` was sent |
| `AssertNothingSent()` | No notification was sent |

The fake's `Sent[T]()` returns each recorded notification of type `T`, in order, for checks of your own. A failing assertion lists every notification the fake recorded.

The fake records a [queued notification](#queueing-notifications) in place of queueing it, so the test needs no worker. A notification queued inside a transaction is recorded at the commit, and a rollback drops it, as the queue would. The assertions cover queued notifications too, and `sent.Queued` tells the two apart:

```go
sent.AssertSentToWhere(customer, func(paid notificationtest.Sent[notifications.InvoicePaid]) bool {
	return paid.Queued
})
```
