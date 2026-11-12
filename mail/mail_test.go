package mail_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/google/go-cmp/cmp"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/testviews"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mailtest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

type orderShipped struct {
	order int
}

func (m orderShipped) Build() mail.Message {
	return mail.Message{
		Subject: "Your order has shipped",
		View:    testviews.OrderShipped(m.order, "Friday"),
	}
}

type user struct {
	name, email string
}

func (u user) MailAddress() mail.Address {
	return mail.Address{Name: u.name, Email: u.email}
}

func options(t *testing.T, fake *mailtest.Fake) laravel.Options {
	t.Helper()
	cfg := laraveltest.Config()
	cfg.App.Name = "Acme"
	cfg.App.URL = "https://acme.test"
	cfg.Mail.FromName = "Acme"
	options := laravel.Options{
		Config: cfg,
		Routes: laravel.Routes{Web: func(route *routing.Router, cfg *config.Config) {
			route.Post("/orders/{order}/ship", func(r *web.Request) *web.Response {
				customer := user{"Taylor Otwell", "taylor@laravel.com"}
				if err := r.Mailer().To(customer).Send(r.Context(), orderShipped{order: 42}); err != nil {
					return web.Fail(err)
				}

				return web.Redirect("/orders/42")
			}).Name("orders.ship")
			route.Get("/orders/{order}", func(r *web.Request) *web.Response { return web.HTML("") }).Name("orders.show")
		}},
	}
	if fake != nil {
		options.Mail = fake
	}

	return options
}

// newMailer returns the mailer of an application that sends through
// transports, and through the first one by default.
func newMailer(t *testing.T, change func(*laravel.Options)) *mail.Mailer {
	t.Helper()
	o := options(t, nil)
	o.Env = config.NewEnv(nil)
	o.Logger = slog.New(slog.NewTextHandler(t.Output(), nil))
	if change != nil {
		change(&o)
	}
	app, err := laravel.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	return app.Mailer()
}

func TestAMailableRendersItsViewAndATextVersion(t *testing.T) {
	fake := mailtest.New(t)
	client := laraveltest.New(t, options(t, fake))

	client.Post("/orders/42/ship", nil).AssertRedirect("/orders/42")

	sent := mailtest.Sent[orderShipped](fake)
	if len(sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sent))
	}
	email := sent[0]
	if email.Subject != "Your order has shipped" || !email.HasTo("TAYLOR@laravel.com") {
		t.Errorf("subject %q to %v", email.Subject, email.To)
	}
	if email.From != (mail.Address{Name: "Acme", Email: "hello@example.com"}) {
		t.Errorf("from %v, want MAIL_FROM_ADDRESS and MAIL_FROM_NAME", email.From)
	}
	for _, want := range []string{`<h1>Your order shipped</h1>`, `href="https://acme.test/orders/42/track"`, `class="panel"`, `<title>Acme</title>`} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("the HTML body lacks %s:\n%s", want, email.HTML)
		}
	}

	want := `Acme: https://acme.test

Your order shipped
==================

Order #42 is on its way.

    Arriving Friday

Track your order: https://acme.test/orders/42/track

© Acme. All rights reserved.`
	if diff := cmp.Diff(want, email.Text); diff != "" {
		t.Errorf("text body (-want +got):\n%s", diff)
	}
}

func TestAFrameReplacesTheLayoutsParts(t *testing.T) {
	email, err := newMailer(t, nil).Render(context.Background(), mail.Message{View: testviews.Receipt("https://acme.test/receipts/9")})
	if err != nil {
		t.Fatal(err)
	}

	want := "Acme: https://acme.test\n\nThanks for your order.\n\nView receipt: https://acme.test/receipts/9\n\nOr open https://acme.test/receipts/9\n\nAcme Inc."
	if diff := cmp.Diff(want, email.Text); diff != "" {
		t.Errorf("text body (-want +got):\n%s", diff)
	}
	for _, want := range []string{`hero.png`, `align="center"`, `button-secondary`, `Acme Inc.`} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("the HTML body lacks %s", want)
		}
	}
	if strings.Contains(email.HTML, "All rights reserved") {
		t.Error("the default footer still shows")
	}
}

func TestMailViewsReadTheApplicationWithoutARequest(t *testing.T) {
	mailer := newMailer(t, nil)

	email, err := mailer.Render(context.Background(), mail.Message{View: testviews.RoutedMail()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(email.HTML, `href="https://acme.test/orders/7"`) {
		t.Errorf("view.Route in a mail view gave %s", email.HTML)
	}

	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "leave it out of mail views") {
			t.Errorf("CSRFField in a mail view recovered %v", r)
		}
	}()
	_, _ = mailer.Render(context.Background(), mail.Message{View: testviews.CSRFMail()})
}

func TestInternationalDomainsSendInTheirASCIIForm(t *testing.T) {
	email, err := newMailer(t, nil).To(mail.Address{Email: "jürgen@bücher.de"}).Render(context.Background(), mail.Message{Text: "Hallo"})
	if err != nil {
		t.Fatal(err)
	}

	if email.To[0].Email != "jürgen@xn--bcher-kva.de" || !email.HasTo("JÜRGEN@bücher.de") || !email.HasTo("jürgen@xn--bcher-kva.de") {
		t.Errorf("to %v", email.To)
	}
}

func TestAnInvalidEmailFailsBeforeReachingTheTransport(t *testing.T) {
	fake := mailtest.New(t)
	mailer := newMailer(t, func(o *laravel.Options) { o.Mail = fake })
	to := mail.Address{Email: "taylor@laravel.com"}

	cases := map[string]struct {
		mailer  *mail.Mailer
		message mail.Message
		want    string
	}{
		"no recipients":          {mailer, mail.Message{Text: "Hi"}, "has no recipients"},
		"an invalid recipient":   {mailer.To(mail.Address{Email: "taylor"}), mail.Message{Text: "Hi"}, `recipient address "taylor"`},
		"a subject on two lines": {mailer.To(to), mail.Message{Subject: "Hi\r\nBcc: victim@example.com"}, "the subject"},
		"a reserved header":      {mailer.To(to), mail.Message{Headers: map[string]string{"Bcc": "victim@example.com"}}, "the Bcc header comes from"},
		"a header on two lines":  {mailer.To(to), mail.Message{Headers: map[string]string{"X-Campaign": "a\nb"}}, "X-Campaign header"},
		"a tag with spaces":      {mailer.To(to), mail.Message{Tags: map[string]string{"category": "order shipped"}}, "category tag's value"},
		"an HTTP attachment":     {mailer.To(to), mail.Message{Attachments: []mail.Attachment{mail.AttachURL("http://acme.test/a.pdf")}}, "must use HTTPS"},
		"a bad content type":     {mailer.To(to), mail.Message{Attachments: []mail.Attachment{mail.AttachData(nil, "a.pdf").WithMime("application/pdf\r\nBcc: x")}}, "isn't valid"},
		"too much attached": {mailer.To(to), mail.Message{Attachments: []mail.Attachment{
			mail.AttachData(make([]byte, mail.AttachmentLimit), "a.bin"),
			mail.AttachData([]byte("x"), "b.bin"),
		}}, "b.bin takes the email's attachments over 25 MiB"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := tc.mailer.Send(context.Background(), tc.message)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
	fake.AssertNothingSent()
}

func TestUseSendsThroughAnotherMailer(t *testing.T) {
	postmark, ses := mailtest.New(t), mailtest.New(t)
	mailer := newMailer(t, func(o *laravel.Options) {
		o.Config.Mail.Mailer = "postmark"
		o.Mailers = map[string]mail.Transport{"postmark": postmark, "ses": ses}
	})

	if err := mailer.Use("ses").To(mail.Address{Email: "taylor@laravel.com"}).Send(context.Background(), mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	mailtest.AssertSentTimes[mail.Message](ses, 1)
	postmark.AssertNothingSent()

	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), `no mailer named "sse"`) {
			t.Errorf("Use with an unknown name recovered %v", r)
		}
	}()
	mailer.Use("sse")
}

type postmarkPackage struct{ transport mail.Transport }

func (p postmarkPackage) Register(app *laravel.Registrar) error {
	app.Mailer("postmark", p.transport)
	return nil
}

func TestAPackageAddsAMailer(t *testing.T) {
	fromPackage, own := mailtest.New(t), mailtest.New(t)
	to := mail.Address{Email: "taylor@laravel.com"}
	mailer := newMailer(t, func(o *laravel.Options) {
		o.Config.Mail.Mailer = "postmark"
		o.Packages = []laravel.Package{postmarkPackage{fromPackage}}
	})
	if err := mailer.To(to).Send(context.Background(), mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	mailtest.AssertSentTimes[mail.Message](fromPackage, 1)

	mailer = newMailer(t, func(o *laravel.Options) {
		o.Config.Mail.Mailer = "postmark"
		o.Packages = []laravel.Package{postmarkPackage{fromPackage}}
		o.Mailers = map[string]mail.Transport{"postmark": own}
	})
	if err := mailer.To(to).Send(context.Background(), mail.Message{Text: "Hi"}); err != nil {
		t.Fatal(err)
	}
	mailtest.AssertSentTimes[mail.Message](own, 1)
	mailtest.AssertSentTimes[mail.Message](fromPackage, 1)
}

type failing struct{}

func (failing) Send(context.Context, *mail.Email) error { return errors.New("Resend is down") }

func TestTheFailoverMailerTriesEachMailerInTurn(t *testing.T) {
	backup := mailtest.New(t)
	var logs strings.Builder
	mailer := newMailer(t, func(o *laravel.Options) {
		o.Config.Mail.Mailer = "failover"
		o.Config.Mail.Failover = []string{"resend", "ses"}
		o.Mailers = map[string]mail.Transport{"resend": failing{}, "ses": backup}
		o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})

	err := mailer.To(mail.Address{Email: "taylor@laravel.com"}).Send(context.Background(), mail.Message{Text: "Hi"})
	if err != nil {
		t.Fatal(err)
	}
	mailtest.AssertSent[mail.Message](backup)
	if !strings.Contains(logs.String(), "The resend mailer failed") || !strings.Contains(logs.String(), "Resend is down") {
		t.Errorf("logs lack the failover warning:\n%s", logs.String())
	}
}

func TestAnUnknownMailerFailsTheApplication(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Mail.Mailer = "postmark"
	cfg.Mail.Failover = []string{"resend", "sparkpost"}

	_, err := laravel.New(laravel.Options{Config: cfg, Env: config.NewEnv(nil)})
	for _, want := range []string{`MAIL_MAILER is set to "postmark"`, `the failover mailer names "sparkpost"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error containing %s", err, want)
		}
	}
}

func TestTheTextVersionFollowsTheHTMLStructure(t *testing.T) {
	cases := map[string]struct{ html, want string }{
		"paragraphs, links, and headings": {
			"<h1>Your order\n shipped</h1><p>Hi <b>Taylor</b>,\n   order #42 is on its way.</p>" +
				`<p><a href="https://acme.test/track">Track your order</a></p>` +
				`<p>Questions? <a href="mailto:help@acme.test">help@acme.test</a> or <a href="https://acme.test">https://acme.test</a></p>`,
			"Your order shipped\n==================\n\nHi Taylor, order #42 is on its way.\n\nTrack your order: https://acme.test/track\n\nQuestions? help@acme.test or https://acme.test",
		},
		"entities decode once": {
			"<p>Q&amp;A with &lt;b&gt;Ann&lt;/b&gt; &copy; Acme&nbsp;Inc &amp;amp; &#x1F600;</p>",
			"Q&A with <b>Ann</b> © Acme Inc &amp; 😀",
		},
		"layout tables are blocks and data tables are rows": {
			`<table role="presentation"><tr><td>Acme</td></tr><tr><td>Body</td></tr></table>` +
				`<table><thead><tr><th>Item</th><th>Price</th></tr></thead><tbody><tr><td>Mug<td>$12</tr><tr><td>Tee</td><td>$20</td></tr></tbody></table>`,
			"Acme\n\nBody\n\nItem | Price\nMug | $12\nTee | $20",
		},
		"quotes, lists, breaks, and preformatted text": {
			"<blockquote><p>Arriving Friday</p><p>Signed for</p></blockquote>" +
				"<ul><li>One<li>Two</ul><ol><li>First</li><li><p>Second</p><p>more</p></li></ol>" +
				"<p>Line one<br>Line two</p><pre>  keep\n    this</pre><hr>",
			"    Arriving Friday\n\n    Signed for\n\n- One\n- Two\n\n1. First\n2. Second\n   more\n\nLine one\nLine two\n\n  keep\n    this\n\n---",
		},
		"heads, styles, scripts, comments, and images without alt text disappear": {
			`<!DOCTYPE html><html><head><title>Acme</title><style>p { color: red; }</style></head>` +
				`<body><!-- hidden --><script>alert(1)</script><img src="a.png"><img src="b.png" alt="Logo"><p>Shown</p></body></html>`,
			"Logo\n\nShown",
		},
		"broken markup still gives its text": {
			"<p>Open <b>bold</p><p>Next</i> 3 < 4 <",
			"Open bold\n\nNext 3 < 4 <",
		},
	}
	mailer := newMailer(t, nil)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			email, err := mailer.Render(context.Background(), mail.Message{View: templ.Raw(tc.html)})
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, email.Text); diff != "" {
				t.Errorf("text body (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTextReplacesTheGeneratedVersion(t *testing.T) {
	email, err := newMailer(t, nil).Render(context.Background(), mail.Message{View: templ.Raw("<p>Hi</p>"), Text: "Written by hand"})
	if err != nil {
		t.Fatal(err)
	}
	if email.HTML != "<p>Hi</p>" || email.Text != "Written by hand" {
		t.Errorf("html %q, text %q", email.HTML, email.Text)
	}
}
