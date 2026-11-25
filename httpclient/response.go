package httpclient

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
)

// A Response is a response to a request, with its body already read.
type Response struct {
	// Status is the response's status code, such as 200.
	Status int
	// Header is the response's headers.
	Header http.Header
	// Body is the whole body.
	Body []byte
	// URL is the URL that responded, after any redirects.
	URL *url.URL
}

// Successful reports whether the status is 2xx.
func (r *Response) Successful() bool {
	return r.Status >= 200 && r.Status < 300
}

// Redirect reports whether the status is 3xx. The client follows up to 10
// redirects, so this is rare.
func (r *Response) Redirect() bool {
	return r.Status >= 300 && r.Status < 400
}

// Failed reports whether the status is 4xx or 5xx.
func (r *Response) Failed() bool {
	return r.ClientError() || r.ServerError()
}

// ClientError reports whether the status is 4xx.
func (r *Response) ClientError() bool {
	return r.Status >= 400 && r.Status < 500
}

// ServerError reports whether the status is 5xx.
func (r *Response) ServerError() bool {
	return r.Status >= 500 && r.Status < 600
}

// Text returns the body as text.
func (r *Response) Text() string {
	return string(r.Body)
}

// JSON decodes the body as JSON into dst, whatever the status. It fails
// with a [*DecodeError] when the body isn't JSON that fits dst.
func (r *Response) JSON(dst any) error {
	if err := json.Unmarshal(r.Body, dst); err != nil {
		return &DecodeError{URL: redact(r.URL.String()), Status: r.Status, Type: reflect.TypeOf(dst).String(), Body: summarize(r.Body), Err: err}
	}

	return nil
}

// EnsureSuccessful returns a [*StatusError] that holds the response when
// its status is outside 2xx, and nil otherwise.
func (r *Response) EnsureSuccessful() error {
	if !r.Successful() {
		return &StatusError{Response: r}
	}

	return nil
}

// A ConnectionError is the error of a request that got no response: the
// host couldn't be found or reached, TLS failed, the request timed out,
// or a fake failed the connection.
type ConnectionError struct {
	// URL is the request's URL, without credentials or a query string.
	URL string
	// Err is why the request failed.
	Err error

	timeout bool
}

func (e *ConnectionError) Error() string {
	reason := e.Err.Error()
	if e.timeout {
		reason = "it timed out"
	}

	return fmt.Sprintf("httpclient: the request to %s failed: %s", e.URL, reason)
}

func (e *ConnectionError) Unwrap() error {
	return e.Err
}

// Timeout reports whether the request timed out.
func (e *ConnectionError) Timeout() bool {
	return e.timeout
}

// A StatusError is the error of a response whose status is outside 2xx,
// when the client was set to [Client.EnsureSuccessful] or [Client.Retry].
// Its message names the URL, the status, and the start of the body.
type StatusError struct {
	Response *Response
}

func (e *StatusError) Error() string {
	message := fmt.Sprintf("httpclient: the request to %s returned %d %s", redact(e.Response.URL.String()), e.Response.Status, http.StatusText(e.Response.Status))
	if summary := summarize(e.Response.Body); summary != "" {
		message += ": " + summary
	}

	return message
}

// Permanent reports whether sending the request again can't succeed, as
// [PermanentStatus] decides from the response's status. A queued email,
// text message, or notification whose sending fails with it isn't tried
// again, such as a custom channel's post to a webhook that no longer
// exists.
func (e *StatusError) Permanent() bool {
	return PermanentStatus(e.Response.Status)
}

// PermanentStatus reports whether a request that got this status can't
// succeed when it's sent again: a 4xx status other than 408, 409, and 429,
// which mean a timeout, a conflict, and a rate limit.
func PermanentStatus(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusConflict && status != http.StatusTooManyRequests
}

// A DecodeError is the error of a response whose body isn't JSON that fits
// the value it was decoded into.
type DecodeError struct {
	// URL is the response's URL, without credentials or a query string.
	URL string
	// Status is the response's status code.
	Status int
	// Type is the type of the value the body was decoded into.
	Type string
	// Body is the start of the body.
	Body string
	// Err is the JSON error.
	Err error
}

func (e *DecodeError) Error() string {
	body := "its body is empty"
	if e.Body != "" {
		body = "its body starts: " + e.Body
	}

	return fmt.Sprintf("httpclient: the response from %s (%d) can't be decoded as %s (%s): %v", e.URL, e.Status, e.Type, body, e.Err)
}

func (e *DecodeError) Unwrap() error {
	return e.Err
}

// summarize returns the start of a body, for error messages.
func summarize(body []byte) string {
	const length = 120

	text := []rune(strings.TrimSpace(string(body)))
	if len(text) > length {
		return string(text[:length]) + " (truncated...)"
	}

	return string(text)
}
