package web

import (
	"io"
	"net/http"
	"slices"
	"strings"
)

// Proxy returns a response that passes another service's response on to
// the client as it arrives, with its status, headers, and body, such as a
// file that a storage API serves, read with httpclient's Stream:
//
//	res, err := httpclient.EnsureSuccessful().Stream(r, http.MethodGet, "https://files.example.com/reports/42.pdf")
//	if err != nil {
//		return web.Fail(err)
//	}
//
//	return web.Proxy(res)
//
// The body is sent as it's read, so it needn't fit in memory, and it is
// closed once it's sent or the client leaves. Proxy leaves out the headers
// that describe one connection, such as Connection and Transfer-Encoding,
// and Set-Cookie, which would set the other service's cookies on the
// application's domain. Change the response's status and headers as for
// any other, such as to name a download.
func Proxy(res *http.Response) *Response {
	out := Stream(func(w io.Writer) error {
		defer res.Body.Close()
		_, err := io.Copy(w, res.Body)

		return err
	})
	out.Status = res.StatusCode
	out.Header.Del("Content-Type")
	for key, values := range res.Header {
		out.Header[key] = slices.Clone(values)
	}
	for _, names := range res.Header.Values("Connection") {
		for name := range strings.SplitSeq(names, ",") {
			out.Header.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Set-Cookie"} {
		out.Header.Del(name)
	}

	return out
}
