package webtest

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"strings"
)

// FakeFile returns a file of kilobytes kilobytes, of 1,024 bytes each, to
// upload in the form field, for testing a size rule such as max:
//
//	client.Upload("/documents", nil, webtest.FakeFile("document", "report.pdf", 6000)).
//		AssertInvalid("document")
//
// Its bytes are zeros, so the application detects no content type. To test
// a rule that reads what a file holds, upload a real file or a
// [FakeImage]. To send it with package httpclient, pass its Content and
// Name to httpclient.AttachData.
func FakeFile(field, name string, kilobytes int) File {
	return File{Field: field, Name: name, Content: make([]byte, kilobytes*1024)}
}

// FakeImage returns a PNG image of width by height pixels to upload in the
// form field, for testing an image rule such as dimensions, or code that
// reads an image's size:
//
//	client.Upload("/avatar", nil, webtest.FakeImage("avatar", "taylor.png", 640, 480)).AssertRedirect("/profile")
//
// It panics when name doesn't end in .png, since the image is a PNG.
func FakeImage(field, name string, width, height int) File {
	if !strings.EqualFold(filepath.Ext(name), ".png") {
		panic(fmt.Sprintf("webtest: a fake image is a PNG, so its name ends in .png, not %q: upload a file of your own for other formats", name))
	}

	var content bytes.Buffer
	if err := png.Encode(&content, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		panic(fmt.Sprintf("webtest: encoding a %dx%d image: %v", width, height, err))
	}

	return File{Field: field, Name: name, Content: content.Bytes()}
}
