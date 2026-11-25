package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"slices"
	"strings"
	"time"
)

// An Email is a rendered message, which a [Transport] sends. Laravel has
// checked its addresses, headers, and attachments.
type Email struct {
	// ID is a time-ordered UUID, which transports may send as an
	// idempotency key.
	ID string
	// Mailable is the mailable the email was rendered from. It's nil in an
	// email decoded from JSON, such as a queued one.
	Mailable Mailable
	// MailableName names the mailable's type, such as
	// "mails.OrderShipped", for logs. It survives JSON, so a queued email
	// keeps it.
	MailableName string

	From        Address
	ReplyTo     []Address
	To, CC, BCC []Address
	Subject     string
	// HTML is the rendered HTML body, or "" when the email has none.
	HTML string
	// Text is the plain text body, or "" when the email has none.
	Text string
	// Attachments are the attachments and inline images, whose ContentID
	// isn't empty.
	Attachments []Attachment
	Headers     map[string]string
	Tags        map[string]string
	// Options are the options that only some transports read, such as a
	// resend.Template. A transport reads one with [Option].
	Options []TransportOption
}

// A TransportOption is an option that only some transports read, such as
// a resend.Template. TransportOption returns its name, such as
// "resend.template", which an email decoded from JSON knows it by. Its
// value must encode to JSON.
type TransportOption interface {
	TransportOption() string
}

// Option returns the email's option of type T, and reports whether it has
// one. It decodes the option of an email that was decoded from JSON, and
// fails when that option doesn't decode as a T.
func (e *Email) Option[T TransportOption]() (T, bool, error) {
	var zero T
	for _, option := range e.Options {
		switch option := option.(type) {
		case T:
			return option, true, nil
		case encodedOption:
			if option.name != zero.TransportOption() {
				continue
			}
			var value T
			if err := json.Unmarshal(option.value, &value); err != nil {
				return zero, false, fmt.Errorf("mail: couldn't read the transport option %s: %w", option.name, err)
			}
			return value, true, nil
		}
	}

	return zero, false, nil
}

// encodedOption is an option of an email decoded from JSON, which
// [Option] decodes as the type a transport asks for.
type encodedOption struct {
	name  string
	value jsontext.Value
}

func (o encodedOption) TransportOption() string { return o.name }

// emailJSON is an email as JSON holds it.
type emailJSON struct {
	ID          string            `json:"id"`
	Mailable    string            `json:"mailable,omitzero"`
	From        Address           `json:"from"`
	ReplyTo     []Address         `json:"reply_to,omitzero"`
	To          []Address         `json:"to,omitzero"`
	CC          []Address         `json:"cc,omitzero"`
	BCC         []Address         `json:"bcc,omitzero"`
	Subject     string            `json:"subject,omitzero"`
	HTML        string            `json:"html,omitzero"`
	Text        string            `json:"text,omitzero"`
	Attachments []Attachment      `json:"attachments,omitzero"`
	Headers     map[string]string `json:"headers,omitzero"`
	Tags        map[string]string `json:"tags,omitzero"`
	Options     []optionJSON      `json:"options,omitzero"`
}

type optionJSON struct {
	Name  string         `json:"name"`
	Value jsontext.Value `json:"value"`
}

// MarshalJSON encodes the email, such as for a queue to hold, with each
// attachment's source rather than its contents. Mailable isn't encoded,
// so it's nil in the decoded email, which keeps only MailableName. It fails for an attachment made with
// AttachFS, and for an option that doesn't encode.
func (e *Email) MarshalJSON() ([]byte, error) {
	w := emailJSON{
		ID: e.ID, Mailable: e.MailableName, From: e.From, ReplyTo: e.ReplyTo, To: e.To, CC: e.CC, BCC: e.BCC,
		Subject: e.Subject, HTML: e.HTML, Text: e.Text, Attachments: e.Attachments,
		Headers: e.Headers, Tags: e.Tags,
	}
	for _, option := range e.Options {
		value, err := json.Marshal(option)
		if encoded, ok := option.(encodedOption); ok {
			value, err = encoded.value, nil
		}
		if err != nil {
			return nil, fmt.Errorf("mail: couldn't encode the transport option %s: %w", option.TransportOption(), err)
		}
		w.Options = append(w.Options, optionJSON{Name: option.TransportOption(), Value: value})
	}

	return json.Marshal(w)
}

// UnmarshalJSON decodes an email that MarshalJSON encoded. A mailer sends
// it with [Mailer.SendEmail], which opens its attachments' disks.
func (e *Email) UnmarshalJSON(data []byte) error {
	var w emailJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*e = Email{
		ID: w.ID, MailableName: w.Mailable, From: w.From, ReplyTo: w.ReplyTo, To: w.To, CC: w.CC, BCC: w.BCC,
		Subject: w.Subject, HTML: w.HTML, Text: w.Text, Attachments: w.Attachments,
		Headers: w.Headers, Tags: w.Tags,
	}
	for _, option := range w.Options {
		e.Options = append(e.Options, encodedOption{name: option.Name, value: option.Value})
	}

	return nil
}

// HasTo reports whether email is among the recipients, ignoring case. A
// domain such as bücher.de matches in either form, as xn--bcher-kva.de too.
func (e *Email) HasTo(email string) bool {
	return contains(e.To, email)
}

// HasCC reports whether email is among the carbon copy recipients,
// ignoring case.
func (e *Email) HasCC(email string) bool {
	return contains(e.CC, email)
}

// HasBCC reports whether email is among the blind carbon copy recipients,
// ignoring case.
func (e *Email) HasBCC(email string) bool {
	return contains(e.BCC, email)
}

func contains(addresses []Address, email string) bool {
	email = Address{Email: email}.ascii().Email
	return slices.ContainsFunc(addresses, func(a Address) bool { return strings.EqualFold(a.Email, email) })
}

// MIME returns the email as an RFC 5322 message, for transports that send
// raw messages, such as SMTP and Amazon SES. The message has no Bcc
// header, so give BCC to the transport's envelope.
//
// Inline images go in a multipart/related part with the HTML body, or are
// attached as files when the email has no HTML. MIME reads every
// attachment, downloading those made with AttachURL, and fails when they
// hold more than [AttachmentLimit] together. The Message-ID is the email's
// ID at the sender's domain.
func (e *Email) MIME(ctx context.Context) ([]byte, error) {
	contents := make([][]byte, len(e.Attachments))
	remaining := int64(AttachmentLimit)
	for i, attachment := range e.Attachments {
		data, err := attachment.readWithin(ctx, remaining)
		if err != nil {
			return nil, err
		}
		contents[i] = data
		remaining -= int64(len(data))
	}

	var out bytes.Buffer
	_, domain, _ := strings.Cut(e.From.Email, "@")
	header := func(name, value string) { fmt.Fprintf(&out, "%s: %s\r\n", name, value) }
	header("Message-ID", "<"+e.ID+"@"+domain+">")
	header("Date", time.Now().Format(time.RFC1123Z))
	header("From", e.From.String())
	if len(e.To) > 0 {
		header("To", addressList(e.To))
	}
	if len(e.CC) > 0 {
		header("Cc", addressList(e.CC))
	}
	if len(e.ReplyTo) > 0 {
		header("Reply-To", addressList(e.ReplyTo))
	}
	header("Subject", mime.QEncoding.Encode("utf-8", e.Subject))
	for _, name := range slices.Sorted(maps.Keys(e.Headers)) {
		header(name, mime.QEncoding.Encode("utf-8", e.Headers[name]))
	}
	header("MIME-Version", "1.0")

	var inline, attached []int
	for i, attachment := range e.Attachments {
		if attachment.contentID != "" && e.HTML != "" {
			inline = append(inline, i)
		} else {
			attached = append(attached, i)
		}
	}

	body := e.alternative()
	if len(inline) > 0 {
		parts := []part{body}
		for _, i := range inline {
			parts = append(parts, file(e.Attachments[i], contents[i], "inline"))
		}
		body = multipartOf("related", parts)
	}
	if len(attached) > 0 {
		parts := []part{body}
		for _, i := range attached {
			parts = append(parts, file(e.Attachments[i], contents[i], "attachment"))
		}
		body = multipartOf("mixed", parts)
	}
	for _, name := range slices.Sorted(maps.Keys(body.header)) {
		header(name, body.header.Get(name))
	}
	out.WriteString("\r\n")
	out.Write(body.body)

	return out.Bytes(), nil
}

// part is a MIME part: its headers and its encoded body.
type part struct {
	header textproto.MIMEHeader
	body   []byte
}

func (e *Email) alternative() part {
	text := textPart("text/plain", e.Text)
	html := textPart("text/html", e.HTML)
	switch {
	case e.HTML == "":
		return text
	case e.Text == "":
		return html
	}

	return multipartOf("alternative", []part{text, html})
}

func textPart(contentType, text string) part {
	var body bytes.Buffer
	w := quotedprintable.NewWriter(&body)
	_, _ = w.Write([]byte(text))
	_ = w.Close()

	return part{
		header: textproto.MIMEHeader{
			"Content-Type":              {contentType + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		},
		body: body.Bytes(),
	}
}

func file(attachment Attachment, data []byte, disposition string) part {
	// check has parsed the content type, which may carry parameters of
	// its own, such as text/csv; charset=utf-8.
	mediaType, params, _ := mime.ParseMediaType(attachment.ContentType())
	params["name"] = attachment.Name()
	header := textproto.MIMEHeader{
		"Content-Type":              {mime.FormatMediaType(mediaType, params)},
		"Content-Disposition":       {mime.FormatMediaType(disposition, map[string]string{"filename": attachment.Name()})},
		"Content-Transfer-Encoding": {"base64"},
	}
	if attachment.contentID != "" {
		header.Set("Content-ID", "<"+attachment.contentID+">")
	}

	encoded := base64.StdEncoding.EncodeToString(data)
	var body bytes.Buffer
	for len(encoded) > 76 {
		body.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	body.WriteString(encoded + "\r\n")

	return part{header: header, body: body.Bytes()}
}

func multipartOf(subtype string, parts []part) part {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, p := range parts {
		pw, _ := w.CreatePart(p.header)
		_, _ = pw.Write(p.body)
	}
	_ = w.Close()

	return part{
		header: textproto.MIMEHeader{"Content-Type": {"multipart/" + subtype + "; boundary=" + w.Boundary()}},
		body:   body.Bytes(),
	}
}

func addressList(addresses []Address) string {
	formatted := make([]string, len(addresses))
	for i, address := range addresses {
		formatted[i] = address.String()
	}

	return strings.Join(formatted, ", ")
}
