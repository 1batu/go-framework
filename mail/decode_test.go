package mail_test

import (
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"strings"
)

func base64Reader(s string) io.Reader {
	return base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.NewReplacer("\r", "", "\n", "").Replace(s)))
}

func qpReader(s string) io.Reader {
	return quotedprintable.NewReader(strings.NewReader(s))
}
