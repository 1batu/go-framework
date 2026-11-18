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
    - [Outlook](#outlook)
    - [Plain text versions](#plain-text-versions)
    - [Customizing the layout and components](#customizing-the-layout)
    - [Previewing mail](#previewing-mail)
- [Sending mail](#sending-mail)
    - [Recipients](#recipients)
    - [Queueing mail](#queueing-mail)
    - [Sending in the background](#sending-in-the-background)
    - [Sending after a commit](#sending-after-a-commit)
- [Attachments](#attachments)
    - [Inline images](#inline-images)
- [Writing a transport](#writing-a-transport)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Most applications email their users, such as an order confirmation when an order ships or a link that resets a forgotten password. With package `mail`, you describe each kind of email as a mailable, a type whose `Build` method returns the message to send, with a [view](views.md) as its body. Then you send it through Resend, Amazon SES, an SMTP server, or a transport of your own.

Laravel renders the view, generates a plain text version of it, and hands the email to the mailer's transport. Name the recipients with `mail.To`, and send with the `ctx` you have: `r` in a handler, or the `ctx` that a job or command received:

```go
err := mail.To(customer).Send(r, mails.OrderShipped{Order: order})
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
err := mail.Use("ses").To(customer).Send(r, mails.OrderShipped{Order: order})
```

<a name="resend"></a>
### Resend

[Resend](https://resend.com) needs only an API key, so it's the shortest path from the `log` mailer to real email. Set `RESEND_KEY` to your API key, and select the mailer:

```ini
MAIL_MAILER=resend
RESEND_KEY=re_123
```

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

The `ses` mailer sends through Amazon SES's API, in the region that `AWS_DEFAULT_REGION` names:

```ini
MAIL_MAILER=ses
AWS_DEFAULT_REGION=us-east-1
SES_CONFIGURATION_SET=transactional
```

On a server with an IAM role, such as an EC2 instance, an ECS task, or an EKS pod, that's all it needs, because Laravel finds the role's credentials the way an [S3 disk](filesystem.md#aws-credentials) does. Elsewhere, set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, or name a profile with `AWS_PROFILE`. Without `AWS_DEFAULT_REGION`, Laravel finds the region as the AWS command line tool does.

`SES_CONFIGURATION_SET` is optional. SES only sends from addresses and domains that you've verified with it.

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

When your provider has an outage, a failover mailer sends through a backup. List the mailers it tries, in order, in your options' [`configure` function](configuration.md#changing-laravels-configuration):

```go
// bootstrap/app.go
func configure(cfg *config.Config, env *config.Env) {
	cfg.Mail.Failover = []string{"resend", "ses"}
}
```

Then select it as your mailer:

```ini
MAIL_MAILER=failover
```

The failover mailer logs a warning each time a mailer fails, and moves on to the next. When every mailer fails, `Send` returns their errors together.

<a name="writing-mailables"></a>
## Writing mailables

A mailable is a type that describes one kind of email. Keep your mailables in a package such as `app/mails`, and the views they render in `resources/views/mails`. Say your application has an `Order` [model](models.md). This mailable is the email a customer gets when their order ships:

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
		View:    "mails.order-shipped",
		Data:    m.Order,
	}
}
```

`mails.order-shipped` names the email's view, `resources/views/mails/order-shipped.html`, which [Mail views](#mail-views) shows, and `Data` is what the view displays.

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
| `View` | The name of the view that renders the HTML body, such as `mails.order-shipped`. Laravel generates the text body from it too. |
| `Data` | What `View` and `TextView` display. |
| `TextView` | The name of a [`.txt` view](#plain-text-versions) that renders the text body, in place of the generated one. |
| `HTML` | An HTML body you built yourself, such as with a Markdown renderer, for an email without a `View`. |
| `Text` | The plain text body, in place of the generated one. With `Text` and no `View`, the email has only a text body. |
| `Attachments` | [Files to attach](#attachments). |
| `Inline` | [Images that the HTML shows](#inline-images), by content ID. |
| `Headers` | Custom headers, such as `List-Unsubscribe`. |
| `Tags` | Names and values that the provider stores with the email, for filtering and webhooks. |
| `Options` | Options for one transport, such as a [Resend template](#transport-options). |

A message is a mailable too, so an email that needs no type of its own may be a `mail.Message`. A command that imports data could report that it finished:

```go
err := mail.To(mail.Address{Email: "ops@example.com"}).Send(ctx, mail.Message{
	Subject: "Import finished",
	Text:    "The nightly import finished.",
})
```

<a name="mail-views"></a>
## Mail views

A mail view is an `html/template` file in `resources/views`, like any other [view](views.md). It renders Laravel's email frame with `{{template "mail::layout" .}}`, and fills the frame's `content` block with its body. The frame has a header that shows your logo or `APP_NAME` and links to `APP_URL`, and a footer:

```html
<!-- resources/views/mails/order-shipped.html -->

{{template "mail::layout" .}}

{{define "content"}}
<h1>Your order shipped</h1>
<p>Order #{{.ID}} is on its way.</p>
{{template "mail::panel" (render "eta" .)}}
{{template "mail::button" (dict "Label" "Track your order" "URL" (route "orders.show" "order" .ID))}}
{{end}}

{{define "eta"}}Arriving {{.ETA}}{{end}}
```

The mailable's `Data` is the view's `.`, here the order. Each email renders from a set of its own, so another email's `content` block never shows in this one.

Mail views render without a request, since email often sends from a job or a command. `route` and `url` work in them, with URLs rooted at `APP_URL` even when a handler sends the email, and so does `config`. `vendorAsset` works too, so a package's mail may link its own images. The functions that read the request, such as `old` and `csrfField`, fail the render in a mail view.

To show your logo in the header, set `MAIL_LOGO_URL` to a public URL. Use a PNG 64 pixels tall and at most 400 pixels wide, because Gmail and Outlook don't show SVG images.

<a name="mail-components"></a>
### Mail components

Laravel's `mail` views hold components for the parts most emails share. A component takes one value, so give the button its settings with `dict`, and give the components that wrap content a block of your own, rendered with `render`:

| Component | Shows |
| --- | --- |
| `{{template "mail::button" (dict "Label" "Pay" "URL" .URL)}}` | A link styled as a button. Add `"Secondary" true` for a white button with a border, or `"Align" "center"` or `"right"` to move it. |
| `{{template "mail::panel" (render "eta" .)}}` | A box that sets its content apart. |
| `{{template "mail::table" (render "items" .)}}` | A wrapper for an HTML `<table>`, which the layout styles as a data table. |
| `{{template "mail::subcopy" (render "link" .)}}` | Fine print below the body, for the layout's `subcopy` block. |
| `{{template "mail::header"}}` | The header row that the layout shows. |
| `{{template "mail::footer" "Acme Inc."}}` | The footer that the layout shows. |

`render` runs one of the view's own `{{define}}` blocks and returns its HTML, escaped as the block's markup requires, so a table's rows may loop over your data:

```html
{{template "mail::table" (render "items" .)}}

{{define "items"}}
<table>
<tr><th>Item</th><th>Qty</th><th>Amount</th></tr>
{{range .Items}}<tr><td>{{.Name}}</td><td>{{.Qty}}</td><td>{{.Amount}}</td></tr>{{end}}
</table>
{{end}}
```

<a name="outlook"></a>
### Outlook

Outlook on Windows draws email with Word, so emails often give it markup of its own in conditional comments, such as a fixed-width table. `html/template` drops every comment a view writes, so write them with `mso`, which wraps your markup in `<!--[if mso]>` and `<![endif]-->`:

```html
{{mso `<table width="560"><tr><td>`}}
<p>Only Outlook sees the table around this paragraph.</p>
{{mso `</td></tr></table>`}}
```

`mso` writes its markup as it is, without escaping, so give it only text you write in the view, never data. The layout already sets Outlook's DPI this way.

<a name="plain-text-versions"></a>
### Plain text versions

Some people read email as plain text, and spam filters trust an email more when it has a text body, so Laravel generates one from every view. The order email above becomes:

```text
Acme: https://acme.test

Your order shipped
==================

Order #42 is on its way.

    Arriving Friday

Track your order: https://acme.test/orders/42

© Acme. All rights reserved.
```

Laravel renders the view a second time to make the text, and `isText` is true during that render, so your own views may leave out markup that has no place in text:

```html
{{if not isText}}<img src="https://acme.test/images/hero.png" alt="">{{end}}
```

To write the text body yourself, add a `.txt` view with the same name, `resources/views/mails/order-shipped.txt`, and set the message's `TextView`. `text/template` renders it, which escapes nothing, so `&` and `<` show as they are:

```text
Your order #{{.ID}} shipped, and arrives {{.ETA}}.

Track it at {{route "orders.show" "order" .ID}}
```

For a text body that needs no view, set the message's `Text`.

<a name="customizing-the-layout"></a>
<a name="customizing-mail-components"></a>
### Customizing the layout and components

To change one part of the frame for one email, define the layout's block of that name in the email's view. The layout has `head`, for tags such as a `<style>` block, `header`, `subcopy`, for fine print above the footer, and `footer`:

```html
{{define "footer"}}{{template "mail::footer" (render "preferences" .)}}{{end}}

{{define "preferences"}}Acme Inc. · <a href="{{url "/settings/email"}}">Email preferences</a>{{end}}
```

To change a part of every email, replace Laravel's view of it. `vendor:publish` copies a component into `resources/views/vendor/mail`, as in `go run . vendor:publish mail button`, and you change your copy. Run it without a component's name to copy all of them. Laravel then renders your file wherever any email, including Laravel's own password reset and verification emails, renders that component, and keeps its own for the rest. This `resources/views/vendor/mail/button.html` makes every button a rose-red pill:

```html
{{if isText}}
<p><a href="{{.URL}}">{{.Label}}</a></p>
{{else}}
<table class="action" align="center" cellpadding="0" cellspacing="0" role="presentation" style="margin: 8px auto 24px;">
<tr>
<td align="center" bgcolor="#e11d48" style="border-radius: 999px; background-color: #e11d48;">
<a href="{{.URL}}" target="_blank" rel="noopener" style="display: inline-block; padding: 14px 28px; border-radius: 999px; color: #ffffff; font-size: 15px; font-weight: 700; text-decoration: none;">{{.Label}} →</a>
</td>
</tr>
</table>
{{end}}
```

Keep the `isText` branch, so the text version still shows the button's label and URL. The application fails to start when a file in `vendor/mail` doesn't replace one of Laravel's views, such as a misspelled `buton.html`. Replace `layout.html` the same way to change the frame of every email. Set its styles inline, because some mail clients ignore `<style>` blocks.

<a name="previewing-mail"></a>
### Previewing mail

While you design an email, you'll want to see it in your browser without sending it to an inbox. `Render` returns the `*mail.Email` that a transport would receive, without sending it, so a route that you register only in the local environment can return its HTML:

```go
// handlers/mailpreview/mailpreview.go
package mailpreview

import (
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/mails"
	"app/models"
)

func OrderShipped(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}

	email, err := mail.Render(r, mails.OrderShipped{Order: order})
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
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/mails"
	"app/models"
)

func Ship(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}
	customer, err := model.Find[models.User](r, order.UserID)
	if err != nil {
		return web.Fail(err)
	}

	// Ship the order...

	if err := mail.To(customer).Send(r, mails.OrderShipped{Order: order}); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`Send` renders the email before anything reaches the provider, so a view that fails to render, an invalid address, or an email without recipients fails in the code that sends. It returns once the provider has accepted the email, and returns the provider's error when it doesn't. A failed send isn't retried, so for email that must arrive, [queue it](#queueing-mail) instead.

A [queued job](queues.md), a [command](console.md), or a function deeper in your application sends the same way, with the `ctx` it received. Code that runs outside a request links to `APP_URL`.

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
mailer := mail.To(user).CC(mail.Address{Email: "sales@example.com"}).BCC(mail.Address{Email: "audit@example.com"})
```

A mailable may name recipients of its own, in its message's `To`, `CC`, and `BCC`, and Laravel adds them to those of the mailer.

<a name="queueing-mail"></a>
### Queueing mail

`Send` makes the handler wait for the provider, which usually takes a few hundred milliseconds, and a failed send isn't retried. To answer the visitor first and let a [queue worker](queues.md#running-the-worker) send the email, call `Queue` in place of `Send`:

```go
if err := mail.To(customer).Queue(r, mails.OrderShipped{Order: order}); err != nil {
	return web.Fail(err)
}
```

`Queue` renders the email now, so a view that fails to render or an email without recipients fails in the code that queues, as with `Send`. The job holds the rendered email, encrypted with your application key, and a worker sends it through the same mailer. It tries three times, ten seconds and then a minute apart. When the provider rejects the email for good, such as an address that doesn't exist, the job fails without another try, and you'll find it with `queue:failed`.

The job holds where each attachment's file is, not the file, so the file must still be there when the worker sends. `AttachData` is the exception, and keeps its bytes in the job. `Queue` fails for an attachment from `AttachFS`, which it can't store, so attach the file with `AttachDisk`, `AttachFile`, or `AttachData` instead.

Queued email goes to the connection and queue that `MAIL_QUEUE_CONNECTION` and `MAIL_QUEUE` name. `OnConnection`, `OnQueue`, and `Delay` change them for one email, and `Delay` holds the email before a worker may send it:

```go
err := mail.To(customer).
	OnQueue("mail").
	Delay(10*time.Minute).
	Queue(r, mails.OrderShipped{Order: order})
```

`Send` ignores all three, and sends at once.

<a name="sending-in-the-background"></a>
<a name="sending-after-the-response"></a>
### Sending in the background

Without a queue worker, you may still let the visitor go first, and send the email as [background work](context.md#background-work). In the `Ship` handler above, the handler returns without waiting for the provider:

```go
r.Background(func(ctx context.Context) error {
	return mail.To(customer).Send(ctx, mails.OrderShipped{Order: order})
})

return web.Back()
```

Laravel reports a failed send, and the server waits for the email when it shuts down. But a failed send isn't retried, and one that a crash interrupts is lost. A queued email has neither problem, so use `Queue` for email that must arrive.

<a name="sending-after-a-commit"></a>
### Sending after a commit

An email about data that you write in a [transaction](database.md#transactions) should only go out once the transaction commits, so a rollback doesn't tell the customer about an order that doesn't exist. `Queue` already waits when you pass it the transaction's `ctx`: the job joins the queue at the commit, and a rollback drops it. `Send` doesn't wait, so send from `db.AfterCommit`, which holds the function until the commit and drops it on a rollback:

```go
err := db.Transaction(r, func(ctx context.Context) error {
	if err := model.Create(ctx, &order); err != nil {
		return err
	}

	return db.AfterCommit(ctx, func(ctx context.Context) error {
		return mail.To(customer).Send(ctx, mails.OrderPlaced{Order: order})
	})
})
```

When the send fails, the order stays saved. `Transaction` [reports](errors.md#reporting-and-carrying-on) the error to your report hook and returns `nil`.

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
		View:    "mails.invoice-paid",
		Data:    m.Number,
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

`As` sets the file name that the recipient sees, and `WithMime` the content type, as in `mail.AttachDisk("s3", "contracts/8f3a.pdf").As("Contract.pdf")`. The name defaults to the last part of the path or URL, and the content type to the one the name suggests. An email's attachments may hold up to 25 MiB together. For a file on a storage disk, use `AttachDisk` rather than `AttachFS`, so you may [queue the email](#queueing-mail).

An [uploaded file](requests.md) is deleted once the response has been sent, so attach it with `AttachFile(upload.Path()).As(upload.Name)` only when you send before the handler returns.

<a name="inline-images"></a>
### Inline images

To show an image inside the email, rather than as an attachment, put it in the message's `Inline` under a content ID. The HTML body shows it with a `cid:` URL:

```go
mail.Message{
	Subject: "Welcome to Acme",
	View:    "mails.welcome",
	Inline:  map[string]mail.Attachment{"logo": mail.AttachFile("resources/images/logo.png")},
}
```

```html
<img src="cid:logo" alt="Acme">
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

Add the transport as a mailer in `Options.Mailers`, under the name `MAIL_MAILER` selects. [Your own settings](configuration.md#your-own-settings) shows how to read your own variables, such as the API token:

```go
// bootstrap/app.go
func Options() laravel.Options {
	env := config.ReadEnv(config.Root())

	return laravel.Options{
		Mailers: map[string]mail.Transport{
			"postmark": mails.Postmark{Token: env.String("POSTMARK_TOKEN", "")},
		},
		// ...
	}
}
```

```ini
MAIL_MAILER=postmark
```

A [package](packages.md) adds a mailer of its own from its `Register` method, with `app.Mailer("postmark", transport)`. A mailer in `Options.Mailers` with the same name replaces it, and so does one with the name of Laravel's own, such as `smtp`.

<a name="testing"></a>
## Testing

When you test code that sends email, you want to know which email it sent and to whom, without reaching a provider. `mailtest.New` returns a fake transport that records each email. Give it to `tests.New`, and the application sends every email through it. The fake records the rendered email, so your assertions cover the views, and a view that fails to render fails the test:

```go
package feature_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mailtest"

	"app/mails"
	"app/tests"
)

func TestShippingAnOrderEmailsTheCustomer(t *testing.T) {
	emails := mailtest.New(t)
	client := tests.New(t, laraveltest.RefreshDatabase, emails)

	// Create the user and the order...

	client.Post("/orders/42/ship", nil).AssertRedirect("/orders/42")

	emails.AssertSent(func(m mails.OrderShipped, email *mail.Email) bool {
		return m.Order.ID == 42 && email.HasTo("taylor@laravel.com") && strings.Contains(email.HTML, "Track your order")
	})
}
```

The fake's assertions take the mailable's type, and an optional function that receives the mailable and its rendered email. When you pass the function, Go infers the type from it:

| Method | Asserts or returns |
| --- | --- |
| `AssertSent[T](match...)` | A mailable of type `T` was sent, and matches when you pass `match` |
| `AssertSentTimes[T](count)` | Exactly `count` mailables of type `T` were sent |
| `AssertNotSent[T]()` | No mailable of type `T` was sent or queued |
| `AssertQueued[T](match...)` | A mailable of type `T` was queued, and matches when you pass `match` |
| `AssertQueuedTimes[T](count)` | Exactly `count` mailables of type `T` were queued |
| `AssertNothingSent()` | No email was sent or queued |
| `Sent[T]()` | Each sent mailable of type `T` with its email, in order |
| `Queued[T]()` | Each queued mailable of type `T` with its email and where it went, in order |
| `Emails()`, `QueuedEmails()` | Every email that was sent, or queued, in order |

The email has the fields a transport reads, such as `Subject`, `HTML`, `Text`, and `Attachments`, and `HasTo`, `HasCC`, and `HasBCC` to check recipients. When an assertion fails, the test shows each email that was sent.

The fake records queued email in place of queueing it, so the test needs no worker. Email queued inside a transaction is recorded at the commit, and a rollback drops it, as the queue would. The match function of `AssertQueued` receives a `mail.QueuedEmail`, which is the rendered email with the `Mailer`, `Connection`, `Queue`, and `Delay` it was queued with. An empty `Connection` or `Queue` means the default:

```go
emails.AssertQueued(func(m mails.OrderShipped, email mail.QueuedEmail) bool {
	return m.Order.ID == 42 && email.HasTo("taylor@laravel.com") && email.Queue == "mail"
})
```

To test a mailable on its own, render it with `Render`, as in [Previewing mail](#previewing-mail), and check the email it returns.
