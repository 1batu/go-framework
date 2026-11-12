# Mail

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Mailers](#mailers)
    - [Resend](#resend)
        - [Templates and topics](#transport-options)
    - [Amazon SES](#amazon-ses)
    - [SMTP](#smtp)
    - [Failing over](#failing-over)
- [Writing mailables](#writing-mailables)
    - [The message](#the-message)
- [Mail views](#mail-views)
    - [Mail components](#mail-components)
    - [Plain text versions](#plain-text-versions)
    - [Customizing the layout](#customizing-the-layout)
    - [Previewing mail](#previewing-mail)
- [Sending mail](#sending-mail)
    - [Recipients](#recipients)
    - [Queueing mail](#queueing-mail)
    - [Sending after the response](#sending-after-the-response)
    - [Sending after a commit](#sending-after-a-commit)
- [Attachments](#attachments)
    - [Inline images](#inline-images)
- [Writing a transport](#writing-a-transport)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Most applications email their users, such as an order confirmation when an order ships or a link that resets a forgotten password. With package `mail`, you describe each kind of email as a mailable, a type whose `Build` method returns the message to send, with a [templ](views.md) view as its body. Then you send it through Resend, Amazon SES, an SMTP server, or a transport of your own.

Laravel renders the view, generates a plain text version of it, checks every address and header, and hands the result to the mailer's transport. A handler sends with `r.Mailer()`:

```go
err := r.Mailer().To(customer).Send(r.Context(), mails.OrderShipped{Order: order})
```

<a name="configuration"></a>
## Configuration

Most applications only set these variables in `.env`:

| Variable | Sets | Default |
| --- | --- | --- |
| `MAIL_MAILER` | The mailer that email goes through | `log` |
| `MAIL_FROM_ADDRESS`, `MAIL_FROM_NAME` | The sender of every email that doesn't name its own | `hello@example.com`, named after `APP_NAME` |
| `MAIL_LOGO_URL` | The image in the [email header](#mail-views) | None, so the header shows `APP_NAME` |
| `MAIL_QUEUE_CONNECTION`, `MAIL_QUEUE` | Where [queued email](#queueing-mail) goes | The queue's default connection, and that connection's default queue |

Laravel reads them into `cfg.Mail`, which also holds each mailer's settings.

<a name="mailers"></a>
<a name="choosing-a-mailer"></a>
### Mailers

Each mailer sends email through a transport:

| Mailer | Sends email |
| --- | --- |
| `log` | Nowhere. It writes each email to the log. |
| `resend` | Through [Resend's API](#resend). |
| `ses` | Through [Amazon SES](#amazon-ses). |
| `smtp` | Through an [SMTP server](#smtp), such as Mailpit on your machine. |
| `failover` | Through the first of several other mailers that works. See [Failing over](#failing-over). |

The `log` mailer is the default, so a new application sends nothing until you choose a provider. Keep it for local development. It logs each email's sender, recipients, and subject at the `info` level, and the bodies at `debug`, so you can read what your application would have sent.

To send one email through a mailer other than the default, such as `ses`, call `Use` first:

```go
err := r.Mailer().Use("ses").To(customer).Send(r.Context(), mails.OrderShipped{Order: order})
```

`Use` panics when the application has no mailer with that name, since a misspelled name is a mistake in the program.

<a name="resend"></a>
### Resend

[Resend](https://resend.com) needs only an API key, so it's the shortest path from the `log` mailer to real email. Set `RESEND_KEY` to your API key, and select the mailer:

```ini
MAIL_MAILER=resend
RESEND_KEY=re_123
```

Each email's ID goes to Resend as an idempotency key, so a send that you retry after a network error doesn't deliver the email twice.

<a name="transport-options"></a>
#### Templates and topics

Resend can store an email's design as a hosted template, and lets recipients unsubscribe by topic. Package `mail/resend` holds both as options, which you put in a message's `Options`:

```go
import (
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mail/resend"
)

welcome := mail.Message{
	Subject: "Welcome to Acme",
	Options: []mail.TransportOption{resend.Template{ID: "welcome", Variables: map[string]any{"CTA_LINK": "https://acme.test/start"}}},
}

changelog := mail.Message{
	Subject: "What's new in October",
	View:    changelogView("October"),
	Options: []mail.TransportOption{resend.Topic{ID: "product-updates"}},
}
```

A Resend template supplies the body, so the first message has no `View` or `Text`. Other transports ignore Resend's options, so a template email fails on SES, which has no body to send.

<a name="amazon-ses"></a>
### Amazon SES

The `ses` mailer sends through Amazon SES's API in the region in `AWS_DEFAULT_REGION`:

```ini
MAIL_MAILER=ses
AWS_DEFAULT_REGION=us-east-1
SES_CONFIGURATION_SET=transactional
```

On a server with an IAM role, such as an EC2 instance, an ECS task, or an EKS pod, that's all it needs: Laravel finds the role's credentials the way an [S3 disk](filesystem.md#aws-credentials) does. Elsewhere, set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, or name a profile with `AWS_PROFILE`. `SES_CONFIGURATION_SET` is optional, and SES only sends from addresses and domains that you've verified with it.

<a name="smtp"></a>
### SMTP

The `smtp` mailer delivers to an SMTP server. While you develop, a local catcher such as [Mailpit](https://mailpit.axllent.org) shows every email in your browser. Mailpit listens on port `1025`:

```ini
MAIL_MAILER=smtp
MAIL_HOST=127.0.0.1
MAIL_PORT=1025
```

For a provider's SMTP relay, also set `MAIL_USERNAME` and `MAIL_PASSWORD`. The mailer upgrades the connection to TLS when the server offers it, and connects over TLS from the start on port `465`. Set `MAIL_SCHEME` to `smtps` or `smtp` to choose yourself.

<a name="failing-over"></a>
### Failing over

When your provider has an outage, a failover mailer sends through a backup. List the mailers it tries, in order, in `bootstrap/app.go`:

```go
// bootstrap/app.go
func Options() laravel.Options {
	cfg := config.FromEnv(config.ReadEnv(config.Root()))
	cfg.Mail.Failover = []string{"resend", "ses"}

	return laravel.Options{
		Config: cfg,
		// ...
	}
}
```

Then select it as your mailer:

```ini
MAIL_MAILER=failover
```

The failover mailer logs a warning each time a mailer fails, and moves on to the next. When every mailer fails, `Send` returns their errors together.

<a name="writing-mailables"></a>
## Writing mailables

A mailable is a type that describes one kind of email. Keep your mailables, and the views they render, in a package such as `app/mails`. Say your application has an `Order` [model](models.md). This mailable is the email a customer gets when their order ships:

```go
// mails/order_shipped.go
package mails

import (
	"fmt"

	"github.com/laravel/go-framework/mail"

	"app/models"
)

type OrderShipped struct {
	Order models.Order
}

func (m OrderShipped) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("Order #%d has shipped", m.Order.ID),
		View:    orderShipped(m.Order),
	}
}
```

`orderShipped` is the email's view, a templ component in the same package, which [Mail views](#mail-views) shows. Only its mailable renders it, so it may stay unexported.

The mailable's fields are what the email needs to know, so the code that sends it fills them in. Build runs when you send, so a field set from the database shows the data as it is then.

<a name="the-message"></a>
### The message

`mail.Message` holds everything about an email except where it goes. Set the fields your email needs:

| Field | Sets |
| --- | --- |
| `From` | The sender, in place of `MAIL_FROM_ADDRESS` and `MAIL_FROM_NAME`. |
| `ReplyTo` | Addresses that replies go to. |
| `To`, `CC`, `BCC` | Recipients, added to those the code that sends names. |
| `Subject` | The subject. |
| `View` | The HTML body, a templ component. Laravel generates the text body from it too. |
| `Text` | The plain text body, in place of the generated one. With `Text` and no `View`, the email has only a text body. |
| `Attachments` | [Files to attach](#attachments). |
| `Inline` | [Images that the HTML shows](#inline-images), by content ID. |
| `Headers` | Custom headers, such as `List-Unsubscribe`. |
| `Tags` | Names and values that the provider stores with the email, for filtering and webhooks. |
| `Options` | Options for one transport, such as a [Resend template](#transport-options). |

A message is a mailable too, so an email that needs no type of its own may be a `mail.Message`. A command that imports data could report that it finished:

```go
err := app.Mailer().To(mail.Address{Email: "ops@example.com"}).Send(ctx, mail.Message{
	Subject: "Import finished",
	Text:    "The nightly import finished.",
})
```

<a name="mail-views"></a>
## Mail views

A mail view is an ordinary templ component. Wrap its body in `mail.Layout` to give it Laravel's email frame: a header that shows your logo or `APP_NAME` and links to `APP_URL`, and a footer:

```templ
// mails/order_shipped.templ
package mails

import (
	"strconv"

	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/view"

	"app/models"
)

templ orderShipped(order models.Order) {
	@mail.Layout() {
		<h1>Your order shipped</h1>
		<p>Order #{ strconv.FormatInt(order.ID, 10) } is on its way.</p>
		@mail.Panel() {
			Arriving { order.ETA }
		}
		if link, err := view.Route(ctx, "orders.show", "order", order.ID); err == nil {
			@mail.Button("Track your order", link)
		}
	}
}
```

Mail views render without a request, since email often sends from a command. `view.Config`, `view.URL`, and `view.Route` work in them, with URLs rooted at `APP_URL`. The helpers that read the request, such as `view.Old`, `view.CSRFField`, and `view.Vite`, panic in a mail view.

To show your logo in the header, set `MAIL_LOGO_URL` to a public URL. Use a PNG 64 pixels tall and at most 400 pixels wide, because Gmail and Outlook don't show SVG images.

<a name="mail-components"></a>
### Mail components

Package `mail` holds components for the parts most emails share:

| Component | Shows |
| --- | --- |
| `@mail.Button(label, url)` | A link styled as a button. Pass a `mail.ButtonStyle{Secondary: true}` for a white button with a border, or `Align: "center"` or `"right"` to move it. |
| `@mail.Panel() { ... }` | A box that sets its content apart. |
| `@mail.Table() { ... }` | A wrapper for an HTML `<table>`, which the layout styles as a data table. |
| `@mail.Subcopy() { ... }` | Fine print below the body, for the layout's `Subcopy`. |
| `@mail.Header(name, url, logo)` | The header row that `mail.Layout` shows. |
| `@mail.Footer() { ... }` | The footer that `mail.Layout` shows. |

<a name="plain-text-versions"></a>
### Plain text versions

Some people read email as plain text, and spam filters trust an email more when it has a text body. Laravel generates one from every view. It renders the view a second time, with simpler markup for each component, then converts the result to text. The order email above becomes:

```text
Acme: https://acme.test

Your order shipped
==================

Order #42 is on its way.

    Arriving Friday

Track your order: https://acme.test/orders/42

© Acme. All rights reserved.
```

During the second render, `mail.IsText(ctx)` is true, so your own views may leave out markup that has no place in text:

```templ
if !mail.IsText(ctx) {
	<img src="https://acme.test/images/hero.png" alt=""/>
}
```

To write the text body yourself, set the message's `Text`.

<a name="customizing-the-layout"></a>
### Customizing the layout

To give every email the same footer, fine print, or extra CSS, write a layout of your own around `mail.CustomLayout`. Each part of its `mail.Frame` that you set replaces Laravel's:

```templ
// mails/layout.templ
package mails

import (
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/view"
)

templ layout() {
	@mail.CustomLayout(mail.Frame{Footer: footer(), Head: head()}) {
		{ children... }
	}
}

templ footer() {
	@mail.Footer() {
		Acme Inc. · <a href={ templ.SafeURL(view.URL(ctx, "/settings/email")) }>Email preferences</a>
	}
}

templ head() {
	<style>.content h1 { font-size: 20px; }</style>
}
```

Then wrap your views in `@layout()` in place of `@mail.Layout()`. The generated text body uses your parts too. CSS in `Head` may restyle headings, paragraphs, links, lists, and tables. It can't change the components' colors, because some mail clients ignore `<style>` blocks, so the components set their styles inline. To change those, write components of your own, starting from the ones in Laravel's `mail/layout.templ`.

<a name="previewing-mail"></a>
### Previewing mail

While you design an email, you'll want to see it in your browser without sending it to an inbox. `Render` returns the `*mail.Email` that a transport would receive, without sending it, so a route that you register only in the local environment can return its HTML:

```go
// handlers/mailpreview/mailpreview.go
package mailpreview

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/mails"
	"app/models"
)

func OrderShipped(r *web.Request) *web.Response {
	order, err := model.Find[models.Order](r.Context(), r.DB(), r.PathValue("order"))
	if err != nil {
		return web.Fail(err)
	}

	email, err := r.Mailer().Render(r.Context(), mails.OrderShipped{Order: order})
	if err != nil {
		return web.Fail(err)
	}

	return web.HTML(email.HTML)
}
```

<a name="sending-mail"></a>
## Sending mail

To send a mailable, name its recipients with `To` and call `Send`. In this handler, the customer is a `models.User`, which [Recipients](#recipients) makes a recipient:

```go
package orders

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/mails"
	"app/models"
)

func Ship(r *web.Request) *web.Response {
	order, err := model.Find[models.Order](r.Context(), r.DB(), r.PathValue("order"))
	if err != nil {
		return web.Fail(err)
	}
	customer, err := model.Find[models.User](r.Context(), r.DB(), order.UserID)
	if err != nil {
		return web.Fail(err)
	}

	// Ship the order...

	if err := r.Mailer().To(customer).Send(r.Context(), mails.OrderShipped{Order: order}); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`Send` renders the email before anything reaches the provider, so a view that fails to render, an invalid address, or an email without recipients fails in the code that sends. It returns once the provider has accepted the email, and returns the provider's error when it doesn't. A failed send isn't retried, so a handler that must not lose the email may try again, or keep a record of it to send later.

Code outside a request, such as a [command](console.md), sends with `app.Mailer()` in the same way. Code deeper in your application receives the `*mail.Mailer` as an argument or a field, as it receives the database.

<a name="recipients"></a>
### Recipients

`To`, `CC`, and `BCC` take any value with a `MailAddress` method, such as a `mail.Address`. The skeleton's `User` model already has one, in `models/user.go`, so you may pass a user:

```go
// models/user.go
func (u User) MailAddress() mail.Address {
	return mail.Address{Name: u.Name, Email: u.Email}
}
```

Give any other model that receives email a `MailAddress` method of its own, such as a team that emails its billing address.

Each call adds to the recipients and returns a new mailer, so you may chain them, and keep a mailer with recipients to send several emails:

```go
mailer := r.Mailer().To(user).CC(mail.Address{Email: "sales@example.com"}).BCC(mail.Address{Email: "audit@example.com"})
```

A mailable may name recipients of its own, in its message's `To`, `CC`, and `BCC`, and Laravel adds them to those of the mailer.

<a name="queueing-mail"></a>
### Queueing mail

`Send` makes the handler wait for the provider, which usually takes a few hundred milliseconds, and a failed send isn't retried. To answer the visitor straight away and let a [queue worker](queues.md#running-the-worker) send the email, call `Queue` in place of `Send`:

```go
if err := r.Mailer().To(customer).Queue(r.Context(), mails.OrderShipped{Order: order}); err != nil {
	return web.Fail(err)
}
```

`Queue` renders the email now, so a view that fails to render, an invalid address, or an email without recipients fails in the code that queues, as with `Send`. The job holds the rendered email, encrypted with your application key, along with the mailer's name and the mailable's type, such as `mails.OrderShipped`, which stay readable, so the worker's log and a failed job's payload show which email it was. A worker decrypts it with the current key or one of `APP_PREVIOUS_KEYS`, and sends it through the same mailer. The job tries three times, ten seconds and then a minute apart. When the provider rejects the email for good, such as Resend's 422 for an invalid address, the job fails without another try, and you'll find it with `queue:failed`.

Since the worker sends the email later, attachments hold where their file is, not the file itself. The worker reads files from `AttachFile`, storage disks from `AttachDisk`, and URLs from `AttachURL` when it sends, and `AttachData` keeps its bytes in the job. An attachment from `AttachFS` can't be stored, so `Queue` fails for it: attach the file with `AttachDisk`, `AttachFile`, or `AttachData` instead.

Queued email goes to the connection and queue that `MAIL_QUEUE_CONNECTION` and `MAIL_QUEUE` name. `OnConnection`, `OnQueue`, and `Delay` change them for one email, and `Delay` holds the email before a worker may send it:

```go
err := r.Mailer().
	To(customer).
	OnQueue("mail").
	Delay(10*time.Minute).
	Queue(r.Context(), mails.OrderShipped{Order: order})
```

`Send` ignores all three, and sends straight away.

<a name="sending-after-the-response"></a>
### Sending after the response

Without a queue worker, you may still let the visitor go first: send from [`r.OnFinish`](context.md#running-work-after-the-response), which runs once the response has been sent. In the `Ship` handler above, give it a context that stays live after the request, and report a failure, since there's no response left to fail:

```go
mailer := r.Mailer().To(customer)
ctx := context.WithoutCancel(r.Context())

r.OnFinish(func() {
	if err := mailer.Send(ctx, mails.OrderShipped{Order: order}); err != nil {
		r.Report(err)
	}
})

return web.Back()
```

Laravel waits for these functions when the server shuts down, but an email that fails here isn't retried, and one that a crash interrupts is lost. A queued email has neither problem.

<a name="sending-after-a-commit"></a>
### Sending after a commit

An email about data that you write in a [transaction](database.md#transactions) should only send once the transaction commits, so a rollback doesn't tell the customer about an order that doesn't exist. Send it from `tx.AfterCommit`, which waits for the commit and drops the email on a rollback:

```go
err := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
	if err := model.Create(r.Context(), tx, &order); err != nil {
		return err
	}

	return tx.AfterCommit(r.Context(), func(ctx context.Context) error {
		return r.Mailer().To(customer).Send(ctx, mails.OrderPlaced{Order: order})
	})
})
```

When the send fails, `Transaction` returns its error in a `*db.AfterCommitError`, and the order stays saved.

<a name="attachments"></a>
## Attachments

To attach files, list them in the message's `Attachments`. This mailable attaches a PDF your application rendered and your terms of service:

```go
type InvoicePaid struct {
	Number int
	PDF    []byte
}

func (m InvoicePaid) Build() mail.Message {
	return mail.Message{
		Subject: fmt.Sprintf("Invoice #%d", m.Number),
		View:    invoicePaid(m.Number),
		Attachments: []mail.Attachment{
			mail.AttachData(m.PDF, fmt.Sprintf("Invoice-%d.pdf", m.Number)),
			mail.AttachFile("resources/terms.pdf"),
		},
	}
}
```

These functions cover the places a file comes from:

| Function | Attaches | Reads the file |
| --- | --- | --- |
| `AttachData(data, name)` | Bytes you already have | Already in memory |
| `AttachFile(path)` | A file on disk. A relative path is relative to the application's base path | When the email sends |
| `AttachDisk(disk, name)` | A file on one of your application's [storage disks](filesystem.md), by the disk's name | When the email sends |
| `AttachFS(fsys, name)` | A file in any `fs.FS`, such as files you embed | When the email sends |
| `AttachURL(url)` | A file at an HTTPS URL. Resend fetches it itself, and other transports download it | When the email sends |

`As` sets the file name that the recipient sees, and `WithMime` the content type, as in `mail.AttachDisk("s3", "contracts/8f3a.pdf").As("Contract.pdf")`. The name defaults to the last part of the path or URL, and the content type to the one the name suggests. An email's attachments may hold up to 25 MiB together. Prefer `AttachDisk` to `AttachFS` for a file on a disk: an email holds the disk's name and the file's path rather than the file, so it encodes to JSON, while an `fs.FS` has no name to encode.

An [uploaded file](requests.md) is deleted once the response has been sent, so attach it with `AttachFile(upload.Path()).As(upload.Name)` only when you send before the handler returns.

<a name="inline-images"></a>
### Inline images

To show an image inside the email, rather than as an attachment, put it in the message's `Inline` under a content ID. The HTML body shows it with a `cid:` URL:

```go
mail.Message{
	Subject: "Welcome to Acme",
	View:    welcome(),
	Inline:  map[string]mail.Attachment{"logo": mail.AttachFile("resources/images/logo.png")},
}
```

```templ
<img src="cid:logo" alt="Acme"/>
```

<a name="writing-a-transport"></a>
## Writing a transport

To send through another provider, write a transport. A transport is any type with a `Send(ctx, *mail.Email) error` method. This Postmark transport posts each email to Postmark's API:

```go
// mails/postmark.go
package mails

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/laravel/go-framework/mail"
)

type Postmark struct {
	Token string
}

func (p Postmark) Send(ctx context.Context, email *mail.Email) error {
	var to []string
	for _, address := range email.To {
		to = append(to, address.String())
	}
	body, err := json.Marshal(map[string]any{
		"From":     email.From.String(),
		"To":       strings.Join(to, ","),
		"Subject":  email.Subject,
		"HtmlBody": email.HTML,
		"TextBody": email.Text,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.postmarkapp.com/email", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Postmark-Server-Token", p.Token)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Postmark answered %s", res.Status)
	}

	return nil
}
```

The transport receives an email that Laravel has already rendered and checked. For a provider that takes a raw message, `email.MIME(ctx)` returns the email as one, with its attachments read. Return the provider's error from `Send`, and the mailer returns it to the code that sent the email.

A transport may also read options that a message sets in `Options`, as the `resend` transport reads its templates. Define one as a type with a `TransportOption` method that returns its name, and read it in `Send` with `mail.Option`:

```go
type MessageStream struct {
	ID string `json:"id"`
}

func (MessageStream) TransportOption() string { return "postmark.message_stream" }

stream, ok, err := mail.Option[MessageStream](email)
```

The option's value must encode to JSON, since an email that waits in a queue holds its options as JSON.

Add the transport as a mailer in `Options.Mailers`, under the name `MAIL_MAILER` selects:

```go
// bootstrap/app.go
return laravel.Options{
	Mailers: map[string]mail.Transport{
		"postmark": mails.Postmark{Token: env.String("POSTMARK_TOKEN", "")},
	},
	// ...
}
```

```ini
MAIL_MAILER=postmark
```

A [package](packages.md) adds a mailer of its own from its `Register` method, with `app.Mailer("postmark", transport)`. A mailer in `Options.Mailers` with the same name replaces it, and so does one with the name of Laravel's own, such as `smtp`.

<a name="testing"></a>
## Testing

When you test code that sends email, you want to know which email it sent and to whom, without reaching a provider. `mailtest.New` returns a fake transport that records each email, and `Options.Mail` sends every email through it. The fake records the rendered email, so your assertions cover the views, and a view that fails to render fails the test:

```go
package routes_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mailtest"

	"app/bootstrap"
	"app/mails"
)

func TestShippingAnOrderEmailsTheCustomer(t *testing.T) {
	fake := mailtest.New(t)
	options := bootstrap.Options()
	options.Mail = fake
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

	// Create the user and the order...

	client.Post("/orders/42/ship", nil).AssertRedirect("/orders/42")

	mailtest.AssertSent(fake, func(m mails.OrderShipped, email *mail.Email) bool {
		return m.Order.ID == 42 && email.HasTo("taylor@laravel.com") && strings.Contains(email.HTML, "Track your order")
	})
}
```

The assertions take the mailable's type, and an optional function that receives the mailable and its rendered email:

| Function | Asserts or returns |
| --- | --- |
| `mailtest.AssertSent[T](fake, match...)` | A mailable of type `T` was sent, and matches when you pass `match` |
| `mailtest.AssertSentTimes[T](fake, count)` | Exactly `count` mailables of type `T` were sent |
| `mailtest.AssertNotSent[T](fake)` | No mailable of type `T` was sent |
| `mailtest.AssertQueued[T](fake, match...)` | A mailable of type `T` was queued, and matches when you pass `match` |
| `mailtest.AssertQueuedTimes[T](fake, count)` | Exactly `count` mailables of type `T` were queued |
| `mailtest.AssertNotSent[T](fake)` | No mailable of type `T` was sent or queued |
| `fake.AssertNothingSent()` | No email was sent or queued |
| `mailtest.Sent[T](fake)` | Each sent mailable of type `T` with its email, in order |
| `mailtest.Queued[T](fake)` | Each queued mailable of type `T` with its email and where it went, in order |
| `fake.Emails()`, `fake.QueuedEmails()` | Every email that was sent, or queued, in order |

The email has the fields a transport reads, such as `Subject`, `HTML`, `Text`, and `Attachments`, and `HasTo`, `HasCC`, and `HasBCC` to check recipients. When an assertion fails, the test shows each email that was sent.

The fake records queued email in place of queueing it, so the test needs no worker. The match function of `AssertQueued` receives a `mail.QueuedEmail`, which is the rendered email with the `Mailer`, `Connection`, `Queue`, and `Delay` it was queued with. An empty `Connection` or `Queue` means the default:

```go
mailtest.AssertQueued(fake, func(m mails.OrderShipped, email mail.QueuedEmail) bool {
	return m.Order.ID == 42 && email.HasTo("taylor@laravel.com") && email.Queue == "mail"
})
```

To test a mailable on its own, render it with `Render`, as in [Previewing mail](#previewing-mail), and check the email it returns.
