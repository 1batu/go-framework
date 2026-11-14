package webtest

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/internal/dot"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/web"
)

// A Response is what the handler sent back.
type Response struct {
	// Status is the status code.
	Status int
	// Header holds the response's headers.
	Header http.Header
	// Body is the response's whole body.
	Body string
	// Request is the request as the application saw it, with its route and
	// session. It is nil when the handler isn't an application.
	Request *web.Request
	// Cause is the error the response was rendered from, such as the error
	// a handler passed to web.Fail, or nil.
	Cause error
	// Reported holds the errors the request reported, in order: the server
	// errors it failed with, and those it passed to Request.Report.
	Reported []error
	// Redirects are the redirects the client followed to reach this
	// response, in order, starting with the response to the request the
	// test sent.
	Redirects []*Response

	cookies []*http.Cookie
	client  *Client
	t       testing.TB
}

// sent returns the response to the request the test sent: the first
// redirect the client followed, or this response.
func (res *Response) sent() *Response {
	if len(res.Redirects) > 0 {
		return res.Redirects[0]
	}

	return res
}

// chain returns the redirects the client followed and this response, in
// order.
func (res *Response) chain() []*Response {
	return append(slices.Clip(res.Redirects), res)
}

// followWith returns the method a browser follows the response to request
// with, and false when it doesn't follow it: when the response isn't a
// redirect to a path on the request's host, or is a 307 or 308 that would
// send the request's body again.
func (res *Response) followWith(request *http.Request) (string, bool) {
	location, err := url.Parse(res.Header.Get("Location"))
	if err != nil || location.String() == "" || location.Host != "" && location.Host != request.Host {
		return "", false
	}
	bodiless := request.Method == http.MethodGet || request.Method == http.MethodHead
	switch res.Status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther:
		if request.Method == http.MethodHead {
			return http.MethodHead, true
		}
		return http.MethodGet, true
	case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return request.Method, bodiless
	}

	return "", false
}

// Cookie returns the cookie that the response, or a redirect the client
// followed to reach it, last set under name, or nil. Its value is the one
// the application gave it: decrypted when the route encrypts cookies.
func (res *Response) Cookie(name string) *http.Cookie {
	chain := res.chain()
	for i := len(chain) - 1; i >= 0; i-- {
		if set := chain[i].cookie(name); set != nil {
			return set
		}
	}

	return nil
}

// encrypting is what a response's cookies read from the application that
// its request carries.
type encrypting interface {
	Encrypter() (*crypt.Encrypter, error)
}

func (res *Response) cookie(name string) *http.Cookie {
	for _, set := range res.cookies {
		if set.Name != name {
			continue
		}

		plain := *set
		plain.Value = cookie.Unescape(set.Value)
		if res.Request != nil {
			if encrypter, err := scope.Get[encrypting](res.Request, "webtest.Response.Cookie").Encrypter(); err == nil {
				if value, ok := cookie.Decrypt(encrypter, name, plain.Value); ok {
					plain.Value = value
				}
			}
		}

		return &plain
	}

	return nil
}

// JSON decodes the body into dst, and fails the test when it can't.
func (res *Response) JSON(dst any) {
	res.t.Helper()

	if err := json.Unmarshal([]byte(res.Body), dst); err != nil {
		res.fail("the body doesn't decode into %T: %v", dst, err)
		res.t.FailNow()
	}
}

// AssertStatus checks the status code of the response, which is the page
// that any redirects led to. To check a redirect, use
// [Response.AssertRedirect] or [Client.WithoutRedirects].
func (res *Response) AssertStatus(status int) *Response {
	res.t.Helper()

	switch {
	case res.Status == status:
	case status >= 300 && status < 400 && len(res.Redirects) > 0:
		res.fail("want status %d %s, but the client followed the redirect: check it with AssertRedirect, or send the request with client.WithoutRedirects()", status, http.StatusText(status))
	default:
		res.fail("want status %d %s", status, http.StatusText(status))
	}

	return res
}

// AssertOK checks for a 200.
func (res *Response) AssertOK() *Response {
	res.t.Helper()

	return res.AssertStatus(http.StatusOK)
}

// AssertCreated checks for a 201.
func (res *Response) AssertCreated() *Response {
	res.t.Helper()

	return res.AssertStatus(http.StatusCreated)
}

// AssertNoContent checks for a 204 with an empty body.
func (res *Response) AssertNoContent() *Response {
	res.t.Helper()

	if res.Status != http.StatusNoContent || res.Body != "" {
		res.fail("want status 204 No Content with an empty body")
	}

	return res
}

// AssertUnauthorized checks for a 401.
func (res *Response) AssertUnauthorized() *Response {
	res.t.Helper()

	return res.AssertStatus(http.StatusUnauthorized)
}

// AssertForbidden checks for a 403.
func (res *Response) AssertForbidden() *Response {
	res.t.Helper()

	return res.AssertStatus(http.StatusForbidden)
}

// AssertNotFound checks for a 404.
func (res *Response) AssertNotFound() *Response {
	res.t.Helper()

	return res.AssertStatus(http.StatusNotFound)
}

// AssertRedirect checks that the request the test sent redirected to
// location: a path such as /dashboard, or a whole URL. A path matches a
// redirect to that path on any host. The response is the page the redirect
// led to, so later assertions check that page.
func (res *Response) AssertRedirect(location string) *Response {
	res.t.Helper()

	sent := res.sent()
	got := sent.Header.Get("Location")
	if !sent.isRedirect() || (got != location && pathOf(got) != location) {
		res.fail("want a redirect to %s", location)
	}

	return res
}

func pathOf(location string) string {
	parsed, err := url.Parse(location)
	if err != nil {
		return location
	}
	if parsed.Host != "" && parsed.Path == "" {
		parsed.Path = "/"
	}
	parsed.Scheme, parsed.Host = "", ""

	return parsed.String()
}

// AssertInvalid checks that validation failed with an error for each of the
// fields: a 422 whose JSON lists them, or a redirect that flashed them to the
// session's default bag, as a form gets. After a redirect, it reads the
// errors that the request the test sent flashed.
func (res *Response) AssertInvalid(fields ...string) *Response {
	res.t.Helper()

	return res.assertInvalid(res.validationErrors(""), fields)
}

// AssertInvalidIn is [Response.AssertInvalid] for a form that puts its
// errors in a named bag with r.ValidateIn. A 422's JSON doesn't name the
// bag, so for one it checks the JSON's errors.
func (res *Response) AssertInvalidIn(bag string, fields ...string) *Response {
	res.t.Helper()

	return res.assertInvalid(res.validationErrors(bag), fields)
}

func (res *Response) assertInvalid(errors map[string][]string, fields []string) *Response {
	res.t.Helper()

	var missing []string
	for _, field := range fields {
		if len(errors[field]) == 0 {
			missing = append(missing, field)
		}
	}
	switch {
	case len(errors) == 0:
		res.fail("validation didn't fail")
	case len(missing) > 0:
		res.fail("validation has no error for %q", missing)
	}

	return res
}

// AssertInvalidMessage checks that validation failed with an error for the
// field whose message contains text, from a 422's JSON or a form's session
// as [Response.AssertInvalid] reads them.
func (res *Response) AssertInvalidMessage(field, text string) *Response {
	res.t.Helper()

	return res.assertInvalidMessage(res.validationErrors(""), field, text)
}

// AssertInvalidMessageIn is [Response.AssertInvalidMessage] for a form that
// puts its errors in a named bag with r.ValidateIn.
func (res *Response) AssertInvalidMessageIn(bag, field, text string) *Response {
	res.t.Helper()

	return res.assertInvalidMessage(res.validationErrors(bag), field, text)
}

func (res *Response) assertInvalidMessage(errors map[string][]string, field, text string) *Response {
	res.t.Helper()

	if !slices.ContainsFunc(errors[field], func(message string) bool { return strings.Contains(message, text) }) {
		res.fail("no error for %q contains %q", field, text)
	}

	return res
}

// AssertValid checks that validation passed for a form that uses the
// session's default bag: with no fields, that it has no errors at all, and
// with fields, that none of them has an error. A form that validates with
// r.ValidateIn puts its errors in a bag of its own, which
// [Response.AssertValidIn] checks.
func (res *Response) AssertValid(fields ...string) *Response {
	res.t.Helper()

	return res.assertValid(res.validationErrors(""), fields)
}

// AssertValidIn is [Response.AssertValid] for a form that puts its errors in
// a named bag with r.ValidateIn.
func (res *Response) AssertValidIn(bag string, fields ...string) *Response {
	res.t.Helper()

	return res.assertValid(res.validationErrors(bag), fields)
}

func (res *Response) assertValid(errors map[string][]string, fields []string) *Response {
	res.t.Helper()

	var invalid []string
	for _, field := range fields {
		if len(errors[field]) > 0 {
			invalid = append(invalid, field)
		}
	}
	switch {
	case res.Status == http.StatusUnprocessableEntity && len(errors) == 0:
		res.fail("validation failed with a 422 that has no JSON errors")
	case len(fields) == 0 && len(errors) > 0:
		res.fail("want validation to pass")
	case len(invalid) > 0:
		res.fail("validation has errors for %q", invalid)
	}

	return res
}

// validationErrors returns the errors of a failed validation, from a 422's
// JSON or from the bag's errors in the session after a redirect.
func (res *Response) validationErrors(bag string) map[string][]string {
	if res.Status == http.StatusUnprocessableEntity {
		var body struct {
			Errors map[string][]string `json:"errors"`
		}
		json.Unmarshal([]byte(res.Body), &body)
		return body.Errors
	}
	if sent := res.sent(); sent.isRedirect() && sent.Request != nil && sent.Request.HasSession() {
		return maps.Collect(sent.Request.Session().Errors(bag).All())
	}

	return nil
}

func (res *Response) isRedirect() bool {
	return res.Status >= 300 && res.Status < 400
}

// AssertHeader checks a header's value.
func (res *Response) AssertHeader(key, value string) *Response {
	res.t.Helper()

	if got := res.Header.Get(key); got != value {
		res.fail("header %s is %q, want %q", key, got, value)
	}

	return res
}

// AssertHeaderMissing checks that the response doesn't have the header.
func (res *Response) AssertHeaderMissing(key string) *Response {
	res.t.Helper()

	if values := res.Header.Values(key); len(values) > 0 {
		res.fail("header %s is %q, want it missing", key, values)
	}

	return res
}

// AssertError checks that the response, or a redirect the client followed
// to reach it, was rendered from an error that matches target, as
// [errors.Is] matches it:
//
//	client.Post("/checkout", form).AssertStatus(402).AssertError(billing.ErrCardDeclined)
//
// To check an error's type, use [errors.AsType] on Cause.
func (res *Response) AssertError(target error) *Response {
	res.t.Helper()

	if !slices.ContainsFunc(res.chain(), func(hop *Response) bool { return errors.Is(hop.Cause, target) }) {
		res.fail("the response was rendered from %s, want %v", describeError(res.sent().Cause), target)
	}

	return res
}

// AssertReported checks that the request, or a redirect the client
// followed, reported an error that matches target, as [errors.Is] matches
// it, including one passed to Request.Report.
func (res *Response) AssertReported(target error) *Response {
	res.t.Helper()

	reported := res.reported()
	if !slices.ContainsFunc(reported, func(err error) bool { return errors.Is(err, target) }) {
		res.fail("the request reported %s, want %v among them", describeErrors(reported), target)
	}

	return res
}

// AssertNothingReported checks that neither the request nor a redirect the
// client followed reported an error.
func (res *Response) AssertNothingReported() *Response {
	res.t.Helper()

	if reported := res.reported(); len(reported) > 0 {
		res.fail("the request reported %s, want none", describeErrors(reported))
	}

	return res
}

// reported returns the errors that the request and the redirects the client
// followed reported, in order.
func (res *Response) reported() []error {
	var reported []error
	for _, hop := range res.chain() {
		reported = append(reported, hop.Reported...)
	}

	return reported
}

func describeError(err error) string {
	if err == nil {
		return "no error"
	}

	return fmt.Sprintf("%T %q", err, err.Error())
}

func describeErrors(errs []error) string {
	if len(errs) == 0 {
		return "no errors"
	}
	described := make([]string, len(errs))
	for i, err := range errs {
		described[i] = describeError(err)
	}

	return strings.Join(described, ", ")
}

// AssertRenders checks that the body is the view named name, rendered with
// data the way the response's view rendered: with the request's helpers,
// the context its middleware gave it, and the same fragments. It checks the
// view and the data the handler gave it in one assertion:
//
//	client.Get("/posts/1").AssertRenders("posts.show", post)
func (res *Response) AssertRenders(name string, data any) *Response {
	res.t.Helper()

	if res.Request == nil {
		res.fail("the handler isn't an application, so its view can't be rendered again")
		return res
	}
	want, err := res.Request.Rerender(name, data)
	if errors.Is(err, web.ErrNoView) {
		res.fail("the response rendered no view")
		return res
	}
	if err != nil {
		res.fail("the expected view failed to render: %v", err)
		return res
	}
	if got := res.Body; got != string(want) {
		res.t.Errorf("the response rendered another view, or the same view with other data\n%s\nthe response is %d %s",
			firstDifference(string(want), got), res.Status, http.StatusText(res.Status))
	}

	return res
}

// firstDifference shows where want and got first differ, with some of
// what comes before.
func firstDifference(want, got string) string {
	at := 0
	for at < len(want) && at < len(got) && want[at] == got[at] {
		at++
	}
	start := max(at-40, 0)
	window := func(s string) string {
		end := min(at+80, len(s))
		if start >= len(s) {
			return "(ends here)"
		}
		prefix := ""
		if start > 0 {
			prefix = "..."
		}

		return prefix + s[start:end]
	}

	return fmt.Sprintf("they differ at byte %d:\nwant: %s\ngot:  %s", at, window(want), window(got))
}

// AssertSee checks that the body contains text, as written or as
// html/template escapes it, so O'Brien matches a page that shows the name.
func (res *Response) AssertSee(text string) *Response {
	res.t.Helper()

	if !res.contains(text) {
		res.fail("body doesn't contain %q", text)
	}

	return res
}

// AssertDontSee checks that the body doesn't contain text, as written or as
// html/template escapes it.
func (res *Response) AssertDontSee(text string) *Response {
	res.t.Helper()

	if res.contains(text) {
		res.fail("body contains %q", text)
	}

	return res
}

// escaper escapes text as html/template does in a page's text and quoted
// attributes.
var escaper = strings.NewReplacer(`"`, "&#34;", "&", "&amp;", "'", "&#39;", "+", "&#43;", "<", "&lt;", ">", "&gt;")

func (res *Response) contains(text string) bool {
	return strings.Contains(res.Body, text) || strings.Contains(res.Body, escaper.Replace(text))
}

// AssertJSON checks that the body is JSON equal to want, which may be any
// value that encodes to JSON, such as a struct or a map. Key order and
// number formatting don't matter.
func (res *Response) AssertJSON(want any) *Response {
	res.t.Helper()

	got, ok := res.decoded()
	if !ok {
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), got); diff != "" {
		res.fail("JSON body differs (-want +got):\n%s", diff)
	}

	return res
}

// AssertJSONPath checks the value at a dot path in the JSON body, such as
// data.0.name.
func (res *Response) AssertJSONPath(path string, want any) *Response {
	res.t.Helper()

	body, ok := res.decoded()
	if !ok {
		return res
	}

	got, found := dot.Get(body, path)
	if !found {
		res.fail("the JSON body has nothing at %q", path)
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), got); diff != "" {
		res.fail("JSON at %q differs (-want +got):\n%s", path, diff)
	}

	return res
}

func (res *Response) decoded() (any, bool) {
	res.t.Helper()

	var body any
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		res.fail("body isn't JSON: %v", err)
		return nil, false
	}

	return body, true
}

// normalize turns a value into what decoding its JSON gives, so a struct
// compares equal to the body it encodes to.
func normalize(t testing.TB, value any) any {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("webtest: the expected value doesn't encode to JSON: %v", err)
	}

	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		t.Fatalf("webtest: %v", err)
	}

	return normalized
}

// AssertCookie checks the value of a cookie the response sets, as the
// application gave it.
func (res *Response) AssertCookie(name, value string) *Response {
	res.t.Helper()

	switch set := res.Cookie(name); {
	case set == nil:
		res.fail("the response doesn't set the cookie %q", name)
	case removes(set):
		res.fail("the response removes the cookie %q, want it set to %q", name, value)
	case set.Value != value:
		res.fail("the cookie %q is %q, want %q", name, set.Value, value)
	}

	return res
}

// AssertCookieExpired checks that the response removes the cookie from the
// browser.
func (res *Response) AssertCookieExpired(name string) *Response {
	res.t.Helper()

	switch set := res.Cookie(name); {
	case set == nil:
		res.fail("the response doesn't mention the cookie %q, want it removed", name)
	case !removes(set):
		res.fail("the response sets the cookie %q, want it removed", name)
	}

	return res
}

// AssertCookieMissing checks that the response neither sets nor removes the
// cookie.
func (res *Response) AssertCookieMissing(name string) *Response {
	res.t.Helper()

	if res.Cookie(name) != nil {
		res.fail("the response sets the cookie %q, want it missing", name)
	}

	return res
}

// AssertSessionHas checks the value at key in the session once the request
// the test sent has finished, before the client followed its redirect.
// Flash data for the next request is there too.
func (res *Response) AssertSessionHas(key string, want any) *Response {
	res.t.Helper()

	if !res.hasSession() {
		return res
	}

	session := res.sent().Request.Session()
	if !session.Exists(key) {
		res.fail("the session has nothing at %q; it holds %v", key, session.All())
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), normalize(res.t, session.Get(key))); diff != "" {
		res.fail("session value at %q differs (-want +got):\n%s", key, diff)
	}

	return res
}

// AssertSessionMissing checks that the session has nothing at key.
func (res *Response) AssertSessionMissing(key string) *Response {
	res.t.Helper()

	if session := res.sent().Request; res.hasSession() && session.Session().Exists(key) {
		res.fail("the session has %v at %q, want nothing", session.Session().Get(key), key)
	}

	return res
}

func (res *Response) hasSession() bool {
	res.t.Helper()

	if sent := res.sent(); sent.Request == nil || !sent.Request.HasSession() {
		res.fail("the request had no session: its route needs the StartSession middleware")
		return false
	}

	return true
}

// fail reports a failed assertion, followed by the response's summary so the
// failure explains itself.
func (res *Response) fail(format string, args ...any) {
	res.t.Helper()

	res.t.Errorf(format+"\n%s", append(args, res.summary())...)
}

// summary describes the response for a failure message: its status, where
// it redirects, its body, and the validation errors it carries.
func (res *Response) summary() string {
	var summary string
	for _, hop := range res.Redirects {
		summary += fmt.Sprintf("the client followed %d %s to %s\n", hop.Status, http.StatusText(hop.Status), hop.Header.Get("Location"))
	}
	summary += fmt.Sprintf("the response is %d %s", res.Status, http.StatusText(res.Status))
	if location := res.Header.Get("Location"); location != "" {
		summary += ", redirecting to " + location
	}
	if res.Body != "" {
		summary += "\nbody: " + excerpt(res.Body)
	}
	if errors := res.validationErrors(""); len(errors) > 0 {
		summary += fmt.Sprintf("\nvalidation errors: %v", errors)
	}
	if cause := res.sent().Cause; cause != nil {
		summary += "\nrendered from the error: " + describeError(cause)
	}

	return summary
}

// excerpt shortens a body so a failure stays readable. A page starts at its
// <body>, past the styles in its head.
func excerpt(body string) string {
	if start := strings.Index(body, "<body"); start >= 0 {
		body = body[start:]
	}

	const limit = 600
	if len(body) <= limit {
		return body
	}

	return body[:limit] + "…"
}
