package webtest

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/internal/dot"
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

	cookies []*http.Cookie
	client  *Client
	t       testing.TB
}

// Cookie returns the cookie the response set under name, or nil. Its value
// is the one the application gave it: decrypted when the route encrypts
// cookies.
func (res *Response) Cookie(name string) *http.Cookie {
	for _, set := range res.cookies {
		if set.Name != name {
			continue
		}

		plain := *set
		plain.Value = cookie.Unescape(set.Value)
		if res.Request != nil {
			if encrypter, err := res.Request.Encrypter(); err == nil {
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
		res.t.Fatalf("the response isn't the expected JSON: %v\nbody: %s", err, res.Body)
	}
}

// AssertStatus checks the status code.
func (res *Response) AssertStatus(status int) *Response {
	res.t.Helper()

	if res.Status != status {
		res.t.Errorf("want status %d %s\n%s", status, http.StatusText(status), res.summary())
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

	if res.Body != "" {
		res.t.Errorf("body is %q, want it empty", excerpt(res.Body))
	}

	return res.AssertStatus(http.StatusNoContent)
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

// AssertRedirect checks that the response redirects to location: a path
// such as /dashboard, or a whole URL. A path matches a redirect to that
// path on any host.
func (res *Response) AssertRedirect(location string) *Response {
	res.t.Helper()

	got := res.Header.Get("Location")
	if !res.isRedirect() || (got != location && pathOf(got) != location) {
		res.t.Errorf("want a redirect to %s\n%s", location, res.summary())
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
// session's default bag, as a form gets.
func (res *Response) AssertInvalid(fields ...string) *Response {
	res.t.Helper()

	errors := res.validationErrors()
	if len(errors) == 0 {
		res.t.Errorf("validation didn't fail\n%s", res.summary())
		return res
	}
	for _, field := range fields {
		if len(errors[field]) == 0 {
			res.t.Errorf("no error for %q; the errors are %v", field, errors)
		}
	}

	return res
}

// AssertInvalidMessage checks that validation failed with an error for the
// field whose message contains text, from a 422's JSON or a form's session
// as [Response.AssertInvalid] reads them.
func (res *Response) AssertInvalidMessage(field, text string) *Response {
	res.t.Helper()

	messages := res.validationErrors()[field]
	if !slices.ContainsFunc(messages, func(message string) bool { return strings.Contains(message, text) }) {
		res.t.Errorf("no error for %q contains %q\n%s", field, text, res.summary())
	}

	return res
}

// AssertValid checks that validation passed: with no fields, that there are
// no errors at all, and with fields, that none of them has an error.
func (res *Response) AssertValid(fields ...string) *Response {
	res.t.Helper()

	errors := res.validationErrors()
	if res.Status == http.StatusUnprocessableEntity && len(errors) == 0 {
		res.t.Errorf("validation failed with a 422 that has no JSON errors\nbody: %s", excerpt(res.Body))
		return res
	}
	if len(fields) == 0 && len(errors) > 0 {
		res.t.Errorf("validation failed with %v", errors)
	}
	for _, field := range fields {
		if len(errors[field]) > 0 {
			res.t.Errorf("%q has errors: %v", field, errors[field])
		}
	}

	return res
}

// validationErrors returns the errors of a failed validation, from a 422's
// JSON or from the session after a redirect.
func (res *Response) validationErrors() map[string][]string {
	if res.Status == http.StatusUnprocessableEntity {
		var body struct {
			Errors map[string][]string `json:"errors"`
		}
		json.Unmarshal([]byte(res.Body), &body)
		return body.Errors
	}
	if res.isRedirect() && res.Request != nil && res.Request.HasSession() {
		return res.Request.Session().Errors("")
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
		res.t.Errorf("header %s is %q, want %q", key, got, value)
	}

	return res
}

// AssertHeaderMissing checks that the response doesn't have the header.
func (res *Response) AssertHeaderMissing(key string) *Response {
	res.t.Helper()

	if values := res.Header.Values(key); len(values) > 0 {
		res.t.Errorf("header %s is %q, want it missing", key, values)
	}

	return res
}

// AssertSee checks that the body contains text, as written or as
// html/template escapes it, so O'Brien matches a page that shows the name.
func (res *Response) AssertSee(text string) *Response {
	res.t.Helper()

	if !res.contains(text) {
		res.t.Errorf("body doesn't contain %q\n%s", text, res.summary())
	}

	return res
}

// AssertDontSee checks that the body doesn't contain text, as written or as
// html/template escapes it.
func (res *Response) AssertDontSee(text string) *Response {
	res.t.Helper()

	if res.contains(text) {
		res.t.Errorf("body contains %q\n%s", text, res.summary())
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
		res.t.Errorf("JSON body differs (-want +got):\n%s", diff)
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

	fields, _ := body.(map[string]any)
	lookup := path
	if list, ok := body.([]any); ok {
		// A dot path starts at an object, so a list goes under a key of its own.
		fields, lookup = map[string]any{"list": list}, "list."+path
	}
	got, found := dot.Get(fields, lookup)
	if !found {
		res.t.Errorf("the JSON body has nothing at %q\n%s", path, res.summary())
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), got); diff != "" {
		res.t.Errorf("JSON at %q differs (-want +got):\n%s", path, diff)
	}

	return res
}

func (res *Response) decoded() (any, bool) {
	res.t.Helper()

	var body any
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		res.t.Errorf("body isn't JSON: %v\n%s", err, res.summary())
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
		res.t.Errorf("the response doesn't set the cookie %q", name)
	case set.MaxAge < 0:
		res.t.Errorf("the response removes the cookie %q, want it set to %q", name, value)
	case set.Value != value:
		res.t.Errorf("the cookie %q is %q, want %q", name, set.Value, value)
	}

	return res
}

// AssertCookieExpired checks that the response removes the cookie from the
// browser.
func (res *Response) AssertCookieExpired(name string) *Response {
	res.t.Helper()

	switch set := res.Cookie(name); {
	case set == nil:
		res.t.Errorf("the response doesn't mention the cookie %q, want it removed", name)
	case set.MaxAge >= 0:
		res.t.Errorf("the response sets the cookie %q, want it removed", name)
	}

	return res
}

// AssertCookieMissing checks that the response neither sets nor removes the
// cookie.
func (res *Response) AssertCookieMissing(name string) *Response {
	res.t.Helper()

	if res.Cookie(name) != nil {
		res.t.Errorf("the response sets the cookie %q, want it missing", name)
	}

	return res
}

// AssertSessionHas checks the value at key in the session once the request
// has finished. Flash data for the next request is there too.
func (res *Response) AssertSessionHas(key string, want any) *Response {
	res.t.Helper()

	if !res.hasSession() {
		return res
	}

	session := res.Request.Session()
	if !session.Exists(key) {
		res.t.Errorf("the session has nothing at %q; it holds %v", key, session.All())
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), normalize(res.t, session.Get(key))); diff != "" {
		res.t.Errorf("session value at %q differs (-want +got):\n%s", key, diff)
	}

	return res
}

// AssertSessionMissing checks that the session has nothing at key.
func (res *Response) AssertSessionMissing(key string) *Response {
	res.t.Helper()

	if res.hasSession() && res.Request.Session().Exists(key) {
		res.t.Errorf("the session has %v at %q, want nothing", res.Request.Session().Get(key), key)
	}

	return res
}

func (res *Response) hasSession() bool {
	res.t.Helper()

	if res.Request == nil || !res.Request.HasSession() {
		res.t.Errorf("the request had no session: its route needs the StartSession middleware")
		return false
	}

	return true
}

// summary describes the response for a failure message: its status, where
// it redirects, its body, and the validation errors it carries.
func (res *Response) summary() string {
	summary := fmt.Sprintf("the response is %d %s", res.Status, http.StatusText(res.Status))
	if location := res.Header.Get("Location"); location != "" {
		summary += ", redirecting to " + location
	}
	if res.Body != "" {
		summary += "\nbody: " + excerpt(res.Body)
	}
	if errors := res.validationErrors(); len(errors) > 0 {
		summary += fmt.Sprintf("\nvalidation errors: %v", errors)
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
