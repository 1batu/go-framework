package mail

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// AttachmentLimit is the most bytes an email's attachments may hold
// together: 25 MiB, which most providers accept.
const AttachmentLimit = 25 << 20

// An Attachment is a file attached to an email, or an image its HTML body
// shows inline. Make one with [AttachData], [AttachFile], [AttachFS], or
// [AttachURL]. Each but AttachData reads the file when the email sends.
type Attachment struct {
	data []byte
	file string
	fsys fs.FS
	url  string

	name        string
	contentType string
	contentID   string
}

// AttachData attaches bytes you already have, such as a PDF your
// application rendered, under the given file name.
func AttachData(data []byte, name string) Attachment {
	return Attachment{data: data, name: name}
}

// AttachFile attaches a file on disk, such as one that ships with your
// application. A relative path is relative to the application's base path.
func AttachFile(name string) Attachment {
	return Attachment{file: name}
}

// AttachFS attaches the file at name in fsys, such as a storage disk.
func AttachFS(fsys fs.FS, name string) Attachment {
	return Attachment{fsys: fsys, file: name}
}

// AttachURL attaches the file at an HTTPS URL. Transports that can fetch it
// themselves, such as Resend's, pass the URL on, and others download it.
func AttachURL(link string) Attachment {
	return Attachment{url: link}
}

// As returns the attachment with the file name the recipient sees, in
// place of the last part of its path or URL.
func (a Attachment) As(name string) Attachment {
	a.name = name

	return a
}

// WithMime returns the attachment with a content type, such as
// application/pdf, in place of the one its file name suggests.
func (a Attachment) WithMime(contentType string) Attachment {
	a.contentType = contentType

	return a
}

// Name returns the file name the recipient sees.
func (a Attachment) Name() string {
	if a.name != "" {
		return a.name
	}

	var name string
	switch {
	case a.url != "":
		link, _, _ := strings.Cut(a.url, "?")
		link, _, _ = strings.Cut(link, "#")
		name = path.Base(link)
	case a.fsys != nil:
		name = path.Base(a.file)
	case a.file != "":
		name = filepath.Base(a.file)
	}
	if name == "" || name == "." || name == "/" {
		return "attachment"
	}

	return name
}

// ContentType returns the attachment's content type: the one WithMime set,
// or else the one its file name suggests, or else
// application/octet-stream.
func (a Attachment) ContentType() string {
	if a.contentType != "" {
		return a.contentType
	}

	return cmp.Or(mime.TypeByExtension(path.Ext(a.Name())), "application/octet-stream")
}

// ContentID returns the content ID of an inline image, which the HTML body
// shows as cid:<id>, or "" for an attachment.
func (a Attachment) ContentID() string {
	return a.contentID
}

// URL returns the URL of an attachment made with [AttachURL], or "".
func (a Attachment) URL() string {
	return a.url
}

// Read returns the attachment's contents, reading or downloading the file.
// It fails when the file is larger than [AttachmentLimit].
func (a Attachment) Read(ctx context.Context) ([]byte, error) {
	return a.readWithin(ctx, AttachmentLimit)
}

func (a Attachment) readWithin(ctx context.Context, limit int64) ([]byte, error) {
	var data []byte
	var err error
	switch {
	case a.url != "":
		data, err = download(ctx, a.url, limit)
	case a.fsys != nil:
		data, err = readFile(a.fsys.Open, a.file, limit)
	case a.file != "":
		data, err = readFile(func(name string) (fs.File, error) { return os.Open(name) }, a.file, limit)
	default:
		data = a.data
	}
	if err != nil {
		return nil, fmt.Errorf("mail: couldn't read the attachment %s: %w", a.Name(), err)
	}
	if int64(len(data)) > limit {
		return nil, tooLarge(a.Name())
	}

	return data, nil
}

func readFile(open func(string) (fs.File, error), name string, limit int64) ([]byte, error) {
	f, err := open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return io.ReadAll(io.LimitReader(f, limit+1))
}

func download(ctx context.Context, link string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return nil, fmt.Errorf("%s answered %s", link, res.Status)
	}

	return io.ReadAll(io.LimitReader(res.Body, limit+1))
}

// resolve returns the attachment with a relative file path made relative
// to the application's base path.
func (a Attachment) resolve(base string) Attachment {
	if a.fsys == nil && a.file != "" && !filepath.IsAbs(a.file) {
		a.file = filepath.Join(base, a.file)
	}

	return a
}

func (a Attachment) check() error {
	if err := checkLine(a.Name(), "an attachment's file name"); err != nil {
		return err
	}
	if _, _, err := mime.ParseMediaType(a.ContentType()); err != nil {
		return fmt.Errorf("mail: the attachment %s has the content type %q, which isn't valid: %w", a.Name(), a.ContentType(), err)
	}
	if a.contentID != "" {
		if err := checkToken(a.contentID, "an inline image's content ID"); err != nil {
			return err
		}
	}
	if a.url != "" {
		parsed, err := url.Parse(a.url)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			return fmt.Errorf("mail: the attachment %s must use HTTPS and can't include credentials in its URL", a.Name())
		}
	}

	return nil
}

func tooLarge(name string) error {
	return fmt.Errorf("mail: the attachment %s takes the email's attachments over %d MiB", name, AttachmentLimit>>20)
}
