package web

import (
	"os"
	"strings"

	"github.com/gabriel-vasile/mimetype"
)

// An Upload is an uploaded file. The framework keeps it in a temporary file
// until the response has been sent, so copy it somewhere to keep it.
type Upload struct {
	// Name is the name the client gave the file, without any directory.
	// The client chooses it, so don't use it as a path.
	Name string
	// Size is the file's length in bytes.
	Size int64

	path string
}

// Open opens the file for reading.
func (u *Upload) Open() (*os.File, error) {
	return os.Open(u.path)
}

// Path returns where the file is kept until the request ends.
func (u *Upload) Path() string {
	return u.path
}

// ContentType returns the file's content type, such as image/png, worked out
// from its bytes. The type the client claims is not trusted.
func (u *Upload) ContentType() string {
	contentType, _, _ := strings.Cut(u.detect().String(), ";")

	return contentType
}

// Extension returns the extension that fits the file's bytes, such as png,
// or "" when the type is unknown.
func (u *Upload) Extension() string {
	return strings.TrimPrefix(u.detect().Extension(), ".")
}

func (u *Upload) detect() *mimetype.MIME {
	detected, err := mimetype.DetectFile(u.path)
	if err != nil {
		return mimetype.Lookup("application/octet-stream")
	}

	return detected
}
