package mail

import (
	"cmp"
	"context"
	"encoding/json/v2"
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
// shows inline. Make one with [AttachData], [AttachUpload], [AttachFile],
// [AttachDisk], [AttachFS], or [AttachURL]. AttachData holds its bytes,
// AttachUpload reads its file when the email renders, and the others read
// theirs when the email sends.
//
// An attachment encodes to JSON with its source, such as a file's path or
// a disk's name, rather than its contents, so a queued email holds only
// the path of a file on a disk. One made with AttachFS doesn't encode,
// since an fs.FS has no name to keep.
type Attachment struct {
	data []byte
	file string
	// upload reports that file is an upload's temporary file, which the
	// email reads when it renders, before the request deletes it.
	upload bool
	disk   string
	fsys   fs.FS
	url    string
	// base is the application's base path, which a relative file is
	// relative to, set when a mailer renders or sends the email.
	base string

	name        string
	contentType string
	contentID   string
}

// AttachData attaches bytes you already have, such as a PDF your
// application rendered, under the given file name.
func AttachData(data []byte, name string) Attachment {
	return Attachment{data: data, name: name}
}

// An Upload is a file that a visitor uploaded, such as the *web.Upload that
// r.File returns.
type Upload interface {
	// Path returns the upload's temporary file.
	Path() string
	// ContentType returns the content type of what the file holds.
	ContentType() string
}

// AttachUpload attaches a file that a visitor uploaded, under the given
// file name, with the content type of what the file holds:
//
//	mail.AttachUpload(r.File("contract"), "Contract.pdf")
//
// The application deletes an upload once the response is sent, so the
// email reads the file when it renders, and a queued email holds its
// bytes.
func AttachUpload(upload Upload, name string) Attachment {
	return Attachment{file: upload.Path(), upload: true, name: name, contentType: upload.ContentType()}
}

// AttachFile attaches a file on disk, such as one that ships with your
// application. A relative path is relative to the application's base path.
func AttachFile(name string) Attachment {
	return Attachment{file: name}
}

// AttachDisk attaches the file at name on the application's storage disk
// named disk. Unlike AttachFS, an email that attaches it can be queued.
func AttachDisk(disk, name string) Attachment {
	return Attachment{disk: disk, file: name}
}

// AttachFS attaches the file at name in fsys, such as files you embed.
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
	case a.fsys != nil || a.disk != "":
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
	case a.disk != "":
		err = fmt.Errorf("the disk %s isn't open: send the email with a mailer that has disks", a.disk)
	case a.file != "":
		name := a.file
		if !filepath.IsAbs(name) {
			name = filepath.Join(a.base, name)
		}
		data, err = readFile(func(name string) (fs.File, error) { return os.Open(name) }, name, limit)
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

// bind returns the attachment ready to read: an upload read, a relative
// file made relative to base, and a disk opened with disks.
func (a Attachment) bind(base string, disks func(name string) (fs.FS, error)) (Attachment, error) {
	a.base = base
	if a.upload {
		data, err := a.Read(context.Background())
		if err != nil {
			return a, err
		}
		a.data, a.file, a.upload = data, "", false

		return a, nil
	}
	if a.disk == "" || a.fsys != nil {
		return a, nil
	}
	if disks == nil {
		return a, fmt.Errorf("mail: the attachment %s is on the disk %s, but the mailer has no disks", a.Name(), a.disk)
	}
	fsys, err := disks(a.disk)
	if err != nil {
		return a, fmt.Errorf("mail: the attachment %s is on the disk %s: %w", a.Name(), a.disk, err)
	}
	a.fsys = fsys

	return a, nil
}

// attachmentJSON is an attachment as JSON holds it.
type attachmentJSON struct {
	Data        []byte `json:"data,omitzero"`
	File        string `json:"file,omitzero"`
	Disk        string `json:"disk,omitzero"`
	URL         string `json:"url,omitzero"`
	Name        string `json:"name,omitzero"`
	ContentType string `json:"content_type,omitzero"`
	ContentID   string `json:"content_id,omitzero"`
}

// MarshalJSON encodes the attachment's source and names. It fails for an
// attachment made with [AttachFS].
func (a Attachment) MarshalJSON() ([]byte, error) {
	if a.fsys != nil && a.disk == "" {
		return nil, fmt.Errorf("mail: the attachment %s reads from an fs.FS, which can't be encoded: attach it with AttachDisk, AttachFile, or AttachData", a.Name())
	}

	return json.Marshal(attachmentJSON{
		Data: a.data, File: a.file, Disk: a.disk, URL: a.url,
		Name: a.name, ContentType: a.contentType, ContentID: a.contentID,
	})
}

// UnmarshalJSON decodes an attachment that MarshalJSON encoded.
func (a *Attachment) UnmarshalJSON(data []byte) error {
	var w attachmentJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*a = Attachment{
		data: w.Data, file: w.File, disk: w.Disk, url: w.URL,
		name: w.Name, contentType: w.ContentType, contentID: w.ContentID,
	}

	return nil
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
