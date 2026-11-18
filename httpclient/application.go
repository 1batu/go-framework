package httpclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// application returns a client that sends with the client of the
// application that each request's ctx carries.
func application() *Client {
	return &Client{app: true}
}

// Get sends a GET request with the client of the application that ctx
// carries:
//
//	res, err := httpclient.Get(r, "https://api.github.com/users/taylorotwell")
//
// It panics when ctx doesn't carry the application.
func Get(ctx context.Context, url string) (*Response, error) {
	return application().Get(ctx, url)
}

// Head sends a HEAD request with the client of the application that ctx
// carries.
func Head(ctx context.Context, url string) (*Response, error) {
	return application().Head(ctx, url)
}

// Post sends a POST request with the client of the application that ctx
// carries. Start with [JSON], [Form], or [Body] to give it a body.
func Post(ctx context.Context, url string) (*Response, error) {
	return application().Post(ctx, url)
}

// Put sends a PUT request with the client of the application that ctx
// carries.
func Put(ctx context.Context, url string) (*Response, error) {
	return application().Put(ctx, url)
}

// Patch sends a PATCH request with the client of the application that ctx
// carries.
func Patch(ctx context.Context, url string) (*Response, error) {
	return application().Patch(ctx, url)
}

// Delete sends a DELETE request with the client of the application that
// ctx carries.
func Delete(ctx context.Context, url string) (*Response, error) {
	return application().Delete(ctx, url)
}

// Send sends a request with any method with the client of the application
// that ctx carries, as [Client.Send] does.
func Send(ctx context.Context, method, url string) (*Response, error) {
	return application().Send(ctx, method, url)
}

// Stream sends a request with the client of the application that ctx
// carries, and returns its response as soon as the headers arrive, as
// [Client.Stream] does.
func Stream(ctx context.Context, method, url string) (*http.Response, error) {
	return application().Stream(ctx, method, url)
}

// BaseURL starts a client of the application's with [Client.BaseURL].
func BaseURL(base string) *Client {
	return application().BaseURL(base)
}

// Header starts a client of the application's with [Client.Header].
func Header(name, value string) *Client {
	return application().Header(name, value)
}

// Headers starts a client of the application's with [Client.Headers].
func Headers(headers map[string]string) *Client {
	return application().Headers(headers)
}

// Accept starts a client of the application's with [Client.Accept].
func Accept(contentType string) *Client {
	return application().Accept(contentType)
}

// AcceptJSON starts a client of the application's with [Client.AcceptJSON].
func AcceptJSON() *Client {
	return application().AcceptJSON()
}

// Token starts a client of the application's with [Client.Token].
func Token(token string) *Client {
	return application().Token(token)
}

// BasicAuth starts a client of the application's with [Client.BasicAuth].
func BasicAuth(username, password string) *Client {
	return application().BasicAuth(username, password)
}

// UserAgent starts a client of the application's with [Client.UserAgent].
func UserAgent(userAgent string) *Client {
	return application().UserAgent(userAgent)
}

// Query starts a client of the application's with [Client.Query].
func Query(values url.Values) *Client {
	return application().Query(values)
}

// URLParameters starts a client of the application's with
// [Client.URLParameters].
func URLParameters(pairs ...any) *Client {
	return application().URLParameters(pairs...)
}

// JSON starts a client of the application's with [Client.JSON].
func JSON(body any) *Client {
	return application().JSON(body)
}

// Form starts a client of the application's with [Client.Form].
func Form(values url.Values) *Client {
	return application().Form(values)
}

// Body starts a client of the application's with [Client.Body].
func Body(body []byte, contentType string) *Client {
	return application().Body(body, contentType)
}

// BodyFile starts a client of the application's with [Client.BodyFile].
func BodyFile(path, contentType string) *Client {
	return application().BodyFile(path, contentType)
}

// Attach starts a client of the application's with [Client.Attach].
func Attach(field string, file Attachment) *Client {
	return application().Attach(field, file)
}

// Timeout starts a client of the application's with [Client.Timeout].
func Timeout(timeout time.Duration) *Client {
	return application().Timeout(timeout)
}

// TotalTimeout starts a client of the application's with
// [Client.TotalTimeout].
func TotalTimeout(timeout time.Duration) *Client {
	return application().TotalTimeout(timeout)
}

// ConnectTimeout starts a client of the application's with
// [Client.ConnectTimeout].
func ConnectTimeout(timeout time.Duration) *Client {
	return application().ConnectTimeout(timeout)
}

// Transport starts a client of the application's with [Client.Transport].
func Transport(transport http.RoundTripper) *Client {
	return application().Transport(transport)
}

// CheckRedirect starts a client of the application's with
// [Client.CheckRedirect].
func CheckRedirect(policy func(req *http.Request, via []*http.Request) error) *Client {
	return application().CheckRedirect(policy)
}

// Retry starts a client of the application's with [Client.Retry].
func Retry(times int, waits ...time.Duration) *Client {
	return application().Retry(times, waits...)
}

// RetryWhen starts a client of the application's with [Client.RetryWhen].
func RetryWhen(retry func(err error, attempt int) bool) *Client {
	return application().RetryWhen(retry)
}

// EnsureSuccessful starts a client of the application's with
// [Client.EnsureSuccessful].
func EnsureSuccessful() *Client {
	return application().EnsureSuccessful()
}

// BeforeSending starts a client of the application's with
// [Client.BeforeSending].
func BeforeSending(hook func(req *http.Request) error) *Client {
	return application().BeforeSending(hook)
}

// AfterResponse starts a client of the application's with
// [Client.AfterResponse].
func AfterResponse(hook func(res *Response)) *Client {
	return application().AfterResponse(hook)
}
