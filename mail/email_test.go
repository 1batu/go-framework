package mail_test

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/a-h/templ"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/mail"
)

// part is a MIME part as a mail client reads it.
type part struct {
	contentType, disposition, contentID, body string
	parts                                     []part
}

func readPart(t *testing.T, header map[string][]string, body io.Reader) part {
	t.Helper()
	get := func(name string) string {
		if values := header[name]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	mediaType, params, err := mime.ParseMediaType(get("Content-Type"))
	if err != nil {
		t.Fatalf("%v: %v", err, header)
	}
	p := part{contentType: mediaType, disposition: get("Content-Disposition"), contentID: get("Content-Id")}
	if strings.HasPrefix(mediaType, "multipart/") {
		r := multipart.NewReader(body, params["boundary"])
		for {
			child, err := r.NextRawPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := io.ReadAll(child)
			p.parts = append(p.parts, decodePart(t, child.Header, raw))
		}
		return p
	}
	raw, _ := io.ReadAll(body)
	p.body = string(raw)
	return p
}

func decodePart(t *testing.T, header map[string][]string, raw []byte) part {
	t.Helper()
	p := readPart(t, header, strings.NewReader(string(raw)))
	if p.parts != nil {
		return p
	}
	switch strings.Join(header["Content-Transfer-Encoding"], "") {
	case "base64":
		decoded, err := io.ReadAll(base64Reader(p.body))
		if err != nil {
			t.Fatal(err)
		}
		p.body = string(decoded)
	case "quoted-printable":
		decoded, err := io.ReadAll(qpReader(p.body))
		if err != nil {
			t.Fatal(err)
		}
		p.body = string(decoded)
	}
	return p
}

func TestMIMEHoldsTheBodiesAttachmentsAndInlineImages(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "terms.pdf"), []byte("%PDF terms"), 0o644); err != nil {
		t.Fatal(err)
	}
	disk := fstest.MapFS{"invoices/1234.pdf": {Data: []byte("%PDF invoice")}, "logo.png": {Data: []byte("PNG")}}
	mailer := newMailer(t, func(o *laravel.Options) { o.Config.App.BasePath = base })

	email, err := mailer.To(mail.Address{Name: "Taylor Otwell", Email: "taylor@laravel.com"}).
		BCC(mail.Address{Email: "audit@acme.test"}).
		Render(context.Background(), mail.Message{
			Subject: "Invoice ✓",
			View:    templ.Raw(`<p>Thanks</p><img src="cid:logo" alt="Acme">`),
			Headers: map[string]string{"List-Unsubscribe": "<https://acme.test/unsubscribe>"},
			Attachments: []mail.Attachment{
				mail.AttachData([]byte("a,b"), "report.csv"),
				mail.AttachFile("terms.pdf"),
				mail.AttachFS(disk, "invoices/1234.pdf").As("Invoice.pdf"),
			},
			Inline: map[string]mail.Attachment{"logo": mail.AttachFS(disk, "logo.png")},
		})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := email.MIME(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	message, err := netmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if subject != "Invoice ✓" || message.Header.Get("To") != `"Taylor Otwell" <taylor@laravel.com>` {
		t.Errorf("subject %q, to %q", subject, message.Header.Get("To"))
	}
	if message.Header.Get("Bcc") != "" || strings.Contains(string(raw), "audit@acme.test") {
		t.Error("the message shows its blind carbon copy recipient")
	}
	if message.Header.Get("List-Unsubscribe") != "<https://acme.test/unsubscribe>" {
		t.Errorf("List-Unsubscribe is %q", message.Header.Get("List-Unsubscribe"))
	}
	if id := message.Header.Get("Message-Id"); id != "<"+email.ID+"@example.com>" {
		t.Errorf("Message-ID is %q", id)
	}

	mixed := readPart(t, message.Header, message.Body)
	if mixed.contentType != "multipart/mixed" || len(mixed.parts) != 4 {
		t.Fatalf("got %s with %d parts", mixed.contentType, len(mixed.parts))
	}
	related := mixed.parts[0]
	if related.contentType != "multipart/related" || len(related.parts) != 2 {
		t.Fatalf("got %s with %d parts", related.contentType, len(related.parts))
	}
	alternative, logo := related.parts[0], related.parts[1]
	if alternative.contentType != "multipart/alternative" || alternative.parts[0].body != "Thanks\r\n\r\nAcme" || alternative.parts[1].body != `<p>Thanks</p><img src="cid:logo" alt="Acme">` {
		t.Errorf("bodies %+v", alternative.parts)
	}
	if logo.contentID != "<logo>" || logo.body != "PNG" || !strings.HasPrefix(logo.disposition, "inline") {
		t.Errorf("inline image %+v", logo)
	}

	want := []struct{ name, contentType, body string }{
		{"report.csv", "text/csv", "a,b"},
		{"terms.pdf", "application/pdf", "%PDF terms"},
		{"Invoice.pdf", "application/pdf", "%PDF invoice"},
	}
	for i, file := range mixed.parts[1:] {
		_, params, _ := mime.ParseMediaType(file.disposition)
		if params["filename"] != want[i].name || file.contentType != want[i].contentType || file.body != want[i].body {
			t.Errorf("attachment %d is %s %s %q, want %+v", i, params["filename"], file.contentType, file.body, want[i])
		}
	}
}

func TestAMissingAttachmentFailsTheSend(t *testing.T) {
	mailer := newMailer(t, nil).To(mail.Address{Email: "taylor@laravel.com"})
	email, err := mailer.Render(context.Background(), mail.Message{Text: "Hi", Attachments: []mail.Attachment{mail.AttachFS(fstest.MapFS{}, "gone.pdf")}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := email.MIME(context.Background()); err == nil || !strings.Contains(err.Error(), "couldn't read the attachment gone.pdf") {
		t.Errorf("got %v", err)
	}
}
