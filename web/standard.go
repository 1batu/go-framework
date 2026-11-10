package web

import (
	"bytes"
	"net/http"
	"slices"
)

// WrapHandler makes a standard handler a [Handler]. The handler writes
// straight to the connection once the middleware has returned, so middleware
// can add headers and cookies to its response but can't see its status or
// its body.
//
// Mount a standard handler with the router's Handle, which leaves the body
// for it to read, for every method or for one, as in "POST /webhooks". A
// route registered with Post reads a form's body first.
func WrapHandler(handler http.Handler) Handler {
	return func(r *Request) *Response {
		res := newResponse("", nil)
		res.stream = func(w http.ResponseWriter, r *Request) { handler.ServeHTTP(w, r.Request) }

		return res
	}
}

// WrapMiddleware makes a standard middleware a [Middleware], so the
// middleware written for net/http works here:
//
//	route.Middleware(web.WrapMiddleware(nosurf.NewPure))
//
// The middleware sees the status, headers, and body of the response from
// the handlers inside it, and what it writes becomes the response. A file
// or a stream has no body to show it, so the middleware can change only the
// headers of those.
func WrapMiddleware(middleware func(http.Handler) http.Handler) Middleware {
	return MiddlewareFunc(func(r *Request, next Next) *Response {
		var inner *Response
		handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
			inner = next(r.WithHTTP(hr))
			for key, values := range inner.Header {
				// The response varies by what each layer read, so the
				// middleware's Vary is kept with the handler's.
				if key == "Vary" {
					values = slices.Concat(w.Header()[key], values)
				}
				w.Header()[key] = values
			}
			if inner.stream == nil {
				w.WriteHeader(inner.status())
				w.Write(inner.Body)
			}
		}))

		recorded := &recorder{header: http.Header{}}
		handler.ServeHTTP(recorded, r.Request)

		res := &Response{Status: recorded.status, Header: recorded.header, Body: recorded.body.Bytes()}
		if inner != nil {
			res.cookies = inner.cookies
			if inner.stream != nil {
				res.Status, res.Body, res.stream = inner.Status, nil, inner.stream
			}
		}

		return res
	})
}

// A recorder is the response writer a standard middleware writes to.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header {
	return w.header
}

func (w *recorder) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
}

func (w *recorder) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)

	return w.body.Write(p)
}
