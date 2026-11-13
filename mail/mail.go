// Package mail sends email. Each kind of email is a [Mailable], a type
// whose Build method returns the [Message] to send, with a templ view as
// its body:
//
//	type OrderShipped struct {
//		Order models.Order
//	}
//
//	func (m OrderShipped) Build() mail.Message {
//		return mail.Message{
//			Subject: "Your order has shipped",
//			View:    mails.OrderShipped(m.Order),
//		}
//	}
//
// A handler sends it through the application's [Mailer]:
//
//	err := r.Mailer().To(customer).Send(r.Context(), OrderShipped{Order: order})
//
// The mailer renders the view, generates a plain text version of it, and
// hands the [Email] to a [Transport], such as Resend's, Amazon SES's, an
// SMTP server's, or the log's.
package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/urls"
)

// A Mailable is a kind of email, such as an order confirmation. Build
// returns the message to send. [Message] is a mailable too, for an email
// that needs no type of its own.
type Mailable interface {
	Build() Message
}

// A Transport delivers rendered email, such as through a provider's API.
// Send returns the provider's error, and the mailer returns it to the code
// that sent the email.
type Transport interface {
	Send(ctx context.Context, email *Email) error
}

// Options are what [New] builds a mailer from.
type Options struct {
	// Config is the application's configuration. Its Mail section names
	// the default mailer, the sender, and the failover mailer's mailers,
	// and the mail layout shows its application's name.
	Config *config.Config
	// Transports are the mailers by name, such as "resend" and "log".
	Transports map[string]Transport
	// URLs generates the URLs that mail views link to, rooted at APP_URL.
	URLs *urls.Generator
	// Disks opens the storage disk with a name, for attachments made with
	// AttachDisk. Nil means such attachments fail.
	Disks func(name string) (fs.FS, error)
	// Queue pushes the email that [Mailer.Queue] renders to the queue.
	// laravel.New sets it. Nil means Queue fails.
	Queue QueueFunc
	// Logger receives a debug line for each email sent, and a warning
	// for each mailer that a failover mailer moves past. Nil means
	// [slog.Default].
	Logger *slog.Logger
}

// A Mailer sends email through one of the application's mailers, to the
// recipients that [Mailer.To], [Mailer.CC], and [Mailer.BCC] add. Handlers
// get the application's mailer from r.Mailer(), and code outside a request
// from app.Mailer(). Each method returns a new mailer and leaves the one
// it's called on as it was, so one mailer can be shared freely.
type Mailer struct {
	app  *app
	name string

	to, cc, bcc []Address
	placement   placement
}

// app is what every mailer of an application shares.
type app struct {
	transports map[string]Transport
	from       Address
	config     *config.Config
	urls       *urls.Generator
	disks      func(name string) (fs.FS, error)
	queue      QueueFunc
	logger     *slog.Logger
}

// New returns a mailer that sends through the default mailer that
// config.Mail.Mailer names. It fails when no transport has that name, or
// when the failover mailer names a mailer that doesn't exist.
func New(options Options) (*Mailer, error) {
	cfg := options.Config
	if cfg == nil {
		cfg = config.Default()
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	generator := options.URLs
	if generator == nil {
		generator = &urls.Generator{Root: cfg.App.URL, Key: cfg.App.Key, PreviousKeys: cfg.App.PreviousKeys, Ignore: cfg.App.SignedURLIgnore}
	}
	transports := maps.Clone(options.Transports)
	if transports == nil {
		transports = map[string]Transport{}
	}

	var errs []error
	if len(cfg.Mail.Failover) > 0 {
		failover := failover{logger: logger}
		for _, name := range cfg.Mail.Failover {
			transport, ok := transports[name]
			if !ok || name == "failover" {
				errs = append(errs, fmt.Errorf("mail: the failover mailer names %q, which isn't a mailer: use one of %s", name, names(transports)))
				continue
			}
			failover.mailers = append(failover.mailers, named{name, transport})
		}
		transports["failover"] = failover
	}
	if _, ok := transports[cfg.Mail.Mailer]; !ok {
		errs = append(errs, fmt.Errorf("laravel: MAIL_MAILER is set to %q, which isn't a mailer: use one of %s", cfg.Mail.Mailer, names(transports)))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	return &Mailer{
		app: &app{
			transports: transports,
			from:       Address{Name: cfg.Mail.FromName, Email: cfg.Mail.FromAddress},
			config:     cfg,
			urls:       generator,
			disks:      options.Disks,
			queue:      options.Queue,
			logger:     logger,
		},
		name: cfg.Mail.Mailer,
	}, nil
}

func names(transports map[string]Transport) string {
	return strings.Join(slices.Sorted(maps.Keys(transports)), ", ")
}

// Name returns the name of the mailer that m sends through.
func (m *Mailer) Name() string {
	return m.name
}

// Use returns a mailer that sends through the mailer named name, such as
// "ses", in place of the default:
//
//	err := r.Mailer().Use("ses").To(customer).Send(ctx, mails.OrderShipped{Order: order})
//
// It panics when the application has no mailer named name, since a
// misspelled name is a mistake in the program.
func (m *Mailer) Use(name string) *Mailer {
	if _, ok := m.app.transports[name]; !ok {
		panic(fmt.Sprintf("mail: there's no mailer named %q: use one of %s", name, names(m.app.transports)))
	}
	c := m.clone()
	c.name = name

	return c
}

// To returns a mailer that also sends to recipients, such as a user whose
// type has a MailAddress method.
func (m *Mailer) To(recipients ...Recipient) *Mailer {
	c := m.clone()
	c.to = appendAddresses(c.to, recipients)

	return c
}

// CC returns a mailer that also sends a carbon copy to recipients.
func (m *Mailer) CC(recipients ...Recipient) *Mailer {
	c := m.clone()
	c.cc = appendAddresses(c.cc, recipients)

	return c
}

// BCC returns a mailer that also sends a blind carbon copy to recipients.
func (m *Mailer) BCC(recipients ...Recipient) *Mailer {
	c := m.clone()
	c.bcc = appendAddresses(c.bcc, recipients)

	return c
}

func (m *Mailer) clone() *Mailer {
	c := *m
	c.to, c.cc, c.bcc = slices.Clip(c.to), slices.Clip(c.cc), slices.Clip(c.bcc)

	return &c
}

func appendAddresses(addresses []Address, recipients []Recipient) []Address {
	for _, recipient := range recipients {
		addresses = append(addresses, recipient.MailAddress())
	}

	return addresses
}

// Send renders the mailable and sends it, and returns once the mailer's
// transport has accepted it. A view that fails to render, an invalid
// address, or an email without recipients fails before anything reaches
// the transport.
//
// The caller waits for the provider. To answer the visitor first, use
// [Mailer.Queue], which a worker sends.
func (m *Mailer) Send(ctx context.Context, mailable Mailable) error {
	email, err := m.Render(ctx, mailable)
	if err != nil {
		return err
	}

	return m.SendEmail(ctx, email)
}

// Render returns the email that Send would hand the transport, without
// sending it, such as to preview a mail view in the browser or to check a
// mailable in a test. The email's recipients are the mailer's and the
// message's own.
func (m *Mailer) Render(ctx context.Context, mailable Mailable) (*Email, error) {
	message := mailable.Build()
	email := &Email{
		ID:           uuid.NewV7().String(),
		Mailable:     mailable,
		MailableName: fmt.Sprintf("%T", mailable),
		From:         message.From,
		ReplyTo:      slices.Clone(message.ReplyTo),
		To:           slices.Concat(message.To, m.to),
		CC:           slices.Concat(message.CC, m.cc),
		BCC:          slices.Concat(message.BCC, m.bcc),
		Subject:      message.Subject,
		Text:         message.Text,
		Attachments:  slices.Clone(message.Attachments),
		Headers:      message.Headers,
		Tags:         message.Tags,
		Options:      message.Options,
	}
	if email.From == (Address{}) {
		email.From = m.app.from
	}
	for _, id := range slices.Sorted(maps.Keys(message.Inline)) {
		image := message.Inline[id]
		image.contentID = id
		email.Attachments = append(email.Attachments, image)
	}
	if err := m.bind(email); err != nil {
		return nil, err
	}
	if err := email.check(); err != nil {
		return nil, err
	}
	email.From = email.From.ascii()
	for _, list := range [][]Address{email.ReplyTo, email.To, email.CC, email.BCC} {
		for i := range list {
			list[i] = list[i].ascii()
		}
	}

	if message.View != nil {
		html, err := m.render(ctx, message, false)
		if err != nil {
			return nil, err
		}
		email.HTML = html
	}
	if email.Text == "" && message.View != nil {
		marked, err := m.render(ctx, message, true)
		if err != nil {
			return nil, err
		}
		email.Text = textFromHTML(marked)
	}

	return email, nil
}

// render renders the message's view, as the HTML body or as the markup of
// its text version.
func (m *Mailer) render(ctx context.Context, message Message, text bool) (string, error) {
	ctx = viewrequest.With(ctx, viewApp{config: m.app.config, urls: m.app.urls})
	if text {
		ctx = context.WithValue(ctx, textKey{}, true)
	}

	var html bytes.Buffer
	if err := message.View.Render(ctx, &html); err != nil {
		return "", fmt.Errorf("mail: the email's view failed to render: %w", err)
	}

	return html.String(), nil
}

// SendEmail sends an email that [Mailer.Render] returned, through m's
// mailer. A notification renders its email for every recipient first and
// then sends each, so that one view that fails sends nothing. It fails
// when the email has no recipients.
func (m *Mailer) SendEmail(ctx context.Context, email *Email) error {
	if len(email.To)+len(email.CC)+len(email.BCC) == 0 {
		return errors.New("mail: the email has no recipients: add them with To, or in the message")
	}
	// An email decoded from JSON, such as a queued one, comes without its
	// open disks and base path.
	bound := *email
	bound.Attachments = slices.Clone(email.Attachments)
	if err := m.bind(&bound); err != nil {
		return err
	}
	email = &bound

	if err := m.app.transports[m.name].Send(ctx, email); err != nil {
		return fmt.Errorf("mail: the %s mailer didn't send the email: %w", m.name, err)
	}
	m.app.logger.DebugContext(ctx, "Mail sent", "mailer", m.name, "id", email.ID, "mailable", email.MailableName)

	return nil
}

// bind readies the email's attachments to read.
func (m *Mailer) bind(email *Email) error {
	for i, attachment := range email.Attachments {
		bound, err := attachment.bind(m.app.config.App.BasePath, m.app.disks)
		if err != nil {
			return err
		}
		email.Attachments[i] = bound
	}

	return nil
}

// viewApp is what the view package's helpers read in a mail view, where
// there's no request: the configuration, and URLs rooted at APP_URL.
type viewApp struct {
	config *config.Config
	urls   *urls.Generator
}

func (a viewApp) Config() *config.Config { return a.config }

func (a viewApp) URLs() *urls.Generator { return a.urls }

type textKey struct{}

// IsText reports whether a mail view is rendering for the email's plain
// text version. Every view renders twice, once for the HTML body and once
// as markup that becomes the text body, so a view may leave out what has
// no place in text:
//
//	if !mail.IsText(ctx) {
//		<img src={ heroURL } alt=""/>
//	}
func IsText(ctx context.Context) bool {
	text, _ := ctx.Value(textKey{}).(bool)

	return text
}
