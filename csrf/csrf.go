// Package csrf protects an application from cross-site request forgery: a
// request that another site makes a visitor's browser send.
package csrf

import (
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/web"
)

const (
	// Field is the form field that carries the session's token.
	Field = "_token"
	// Header is the header that carries the session's token.
	Header = "X-CSRF-TOKEN"
	// Cookie is the cookie that gives JavaScript the session's token.
	// HTTP clients such as Axios send its value back in [CookieHeader].
	Cookie = "XSRF-TOKEN"
	// CookieHeader is the header that carries the value of [Cookie].
	CookieHeader = "X-XSRF-TOKEN"
)

// Protect rejects a request that changes state unless it comes from the
// application's own pages. GET, HEAD, and OPTIONS requests always pass.
// Any other request passes when the browser says it came from the same
// origin, or when it carries the session's token in the [Field] form field,
// the [Header] header, or the [CookieHeader] header. Anything else is a 419.
//
// Protect reads the session, so it runs inside the StartSession
// middleware. It doesn't read the body of a route that a standard
// [http.Handler] answers, so a form posted to one needs the token in a
// header or the origin check.
type Protect struct {
	// Except lists paths that skip the check, such as "webhooks/*" for
	// requests that another service signs.
	Except []string
	// OriginOnly trusts only the browser's Sec-Fetch-Site header and
	// ignores tokens. A request without the header is a 403, which rules
	// out clients that aren't browsers.
	OriginOnly bool
	// AllowSameSite also passes requests from the application's other
	// subdomains.
	AllowSameSite bool
}

func (m Protect) Handle(r *web.Request, next web.Next) *web.Response {
	if !r.HasSession() {
		return web.Abortf(http.StatusInternalServerError, "csrf: Protect needs a session: it must run inside the StartSession middleware")
	}

	if err := m.check(r); err != nil {
		return web.Fail(err)
	}

	res := next(r)
	if m.OriginOnly {
		return res
	}

	// The token read here is the one after the handler ran, which may have
	// signed the visitor in and replaced it.
	session := r.Config().Session
	token := &http.Cookie{Name: Cookie, Value: r.Session().Token()}
	if !session.ExpireOnClose {
		token.MaxAge = int(session.Lifetime / time.Second)
	}

	return res.WithCookie(token)
}

func (m Protect) check(r *web.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	if r.Is(m.Except...) {
		return nil
	}

	switch site := r.Header.Get("Sec-Fetch-Site"); {
	case site == "same-origin", site == "same-site" && m.AllowSameSite:
		return nil
	case m.OriginOnly:
		return &web.Error{Status: http.StatusForbidden, Message: "Origin mismatch."}
	}

	sent, err := token(r)
	if err != nil {
		return err
	}
	if sent == "" || subtle.ConstantTimeCompare([]byte(sent), []byte(r.Session().Token())) != 1 {
		return &web.Error{Status: 419, Message: "CSRF token mismatch."}
	}

	return nil
}

// token returns the token the request carries, or "".
func token(r *web.Request) (string, error) {
	if err := r.ParseInput(); err != nil {
		return "", err
	}
	if field := r.String(Field); field != "" {
		return field, nil
	}
	if header := r.Header.Get(Header); header != "" {
		return header, nil
	}

	encrypted := r.Header.Get(CookieHeader)
	if encrypted == "" {
		return "", nil
	}

	encrypter, err := r.Encrypter()
	if err != nil {
		return "", err
	}

	// Decrypting as the cookie's value accepts only what was encrypted for
	// that cookie, not any value the application has encrypted.
	value, _ := cookie.Decrypt(encrypter, Cookie, encrypted)

	return value, nil
}
