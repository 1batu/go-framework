package mail

import (
	"fmt"
	"maps"
	"net/mail"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// An Address is an email address, with the name its owner goes by.
type Address struct {
	Name  string
	Email string
}

// MailAddress returns a, so an Address is a [Recipient].
func (a Address) MailAddress() Address {
	return a
}

// String returns the address as an email header shows it, such as
// "Taylor Otwell" <taylor@laravel.com>, or the bare address without a name.
func (a Address) String() string {
	if a.Name == "" {
		return a.Email
	}

	return (&mail.Address{Name: a.Name, Address: a.Email}).String()
}

// ascii returns the address with an international domain in its ASCII
// form, as in user@xn--bcher-kva.de, which providers and MIME headers
// accept.
func (a Address) ascii() Address {
	local, domain, ok := strings.Cut(a.Email, "@")
	if ascii, err := idna.Lookup.ToASCII(domain); ok && err == nil {
		a.Email = local + "@" + ascii
	}

	return a
}

func (a Address) check(role string) error {
	parsed, err := mail.ParseAddress(a.Email)
	if err != nil || parsed.Address != a.Email {
		return fmt.Errorf("mail: the %s address %q isn't a valid email address", role, a.Email)
	}

	return checkLine(a.Name, "the "+role+" name")
}

// A Recipient is someone to send email to, such as a user. Give your user
// model a MailAddress method, and pass the user to To:
//
//	func (u User) MailAddress() mail.Address {
//		return mail.Address{Name: u.Name, Email: u.Email}
//	}
type Recipient interface {
	MailAddress() Address
}

// A Message describes an email: its subject, its body, and its
// attachments. A mailable's Build method returns one, and a Message is a
// [Mailable] too, for an email that needs no type of its own:
//
//	err := mail.To(mail.Address{Email: "ops@example.com"}).Send(ctx, mail.Message{
//		Subject: "Import finished",
//		Text:    "The nightly import finished.",
//	})
type Message struct {
	// From is the sender. Empty means MAIL_FROM_ADDRESS and MAIL_FROM_NAME.
	From Address
	// ReplyTo are the addresses that replies go to.
	ReplyTo []Address
	// To, CC, and BCC are recipients, added to those the mailer names.
	To, CC, BCC []Address
	// Subject is the email's subject.
	Subject string
	// View names the view that renders the HTML body, such as
	// mails/order-shipped for resources/views/mails/order-shipped.html.
	// Unless Text or TextView is set, the email's plain text body is
	// generated from it.
	View string
	// Data is what View and TextView render.
	Data any
	// HTML is an HTML body that the application built itself, such as
	// with a Markdown renderer, sent as it is when there's no View. Unless
	// Text or TextView is set, the plain text body is generated from it.
	HTML string
	// TextView names a text view that renders the plain text body, a .txt
	// file that text/template renders, such as mails/order-shipped for
	// resources/views/mails/order-shipped.txt.
	TextView string
	// Text is the plain text body. Empty means the text that TextView
	// renders, or else the text generated from View. With Text and no
	// View, the email has only a text body.
	Text string
	// Attachments are the files attached to the email.
	Attachments []Attachment
	// Inline are images that the HTML body shows, by content ID, as in
	// <img src="cid:logo">.
	Inline map[string]Attachment
	// Headers are custom headers, such as List-Unsubscribe.
	Headers map[string]string
	// Tags are names and values that the provider stores with the email,
	// for filtering and webhooks.
	Tags map[string]string
	// Options are options that only one transport reads, such as a
	// resend.Template. Other transports ignore them.
	Options []TransportOption
}

// Build returns m, so a Message is a [Mailable].
func (m Message) Build() Message {
	return m
}

// reservedHeaders are the headers that rendering or the transport sets from
// the email's own fields.
var reservedHeaders = []string{
	"bcc", "cc", "content-transfer-encoding", "content-type", "date", "from",
	"message-id", "mime-version", "reply-to", "sender", "subject", "to",
}

// check rejects an email that a transport couldn't send safely: an invalid
// address, a header broken onto another line, or attachments over the limit.
func (e *Email) check() error {
	if err := e.From.check("sender"); err != nil {
		return err
	}
	for _, address := range e.ReplyTo {
		if err := address.check("reply-to"); err != nil {
			return err
		}
	}
	for _, address := range slices.Concat(e.To, e.CC, e.BCC) {
		if err := address.check("recipient"); err != nil {
			return err
		}
	}
	if err := checkLine(e.Subject, "the subject"); err != nil {
		return err
	}

	for _, name := range slices.Sorted(maps.Keys(e.Headers)) {
		if name == "" || strings.ContainsFunc(name, func(r rune) bool { return r <= ' ' || r > '~' || r == ':' }) {
			return fmt.Errorf("mail: the header name %q must be printable ASCII without spaces or colons", name)
		}
		if slices.Contains(reservedHeaders, strings.ToLower(name)) {
			return fmt.Errorf("mail: the %s header comes from the message's own fields, so it can't be set as a header", name)
		}
		if err := checkLine(e.Headers[name], "the "+name+" header"); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(e.Tags)) {
		if err := checkToken(name, "a tag name"); err != nil {
			return err
		}
		if err := checkToken(e.Tags[name], "the "+name+" tag's value"); err != nil {
			return err
		}
	}

	var held int64
	for _, attachment := range e.Attachments {
		if err := attachment.check(); err != nil {
			return err
		}
		held += int64(len(attachment.data))
		if held > AttachmentLimit {
			return tooLarge(attachment.Name())
		}
	}

	return nil
}

// checkLine rejects text that would break a header onto another line.
func checkLine(value, what string) error {
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) {
		return fmt.Errorf("mail: %s %q can't contain line breaks or control characters", what, value)
	}

	return nil
}

// checkToken accepts only the characters that both Resend and SES allow in
// tag names and values.
func checkToken(value, what string) error {
	valid := value != "" && len(value) <= 256 && !strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
	if !valid {
		return fmt.Errorf("mail: %s %q must be 1 to 256 ASCII letters, digits, _, or -", what, value)
	}

	return nil
}
