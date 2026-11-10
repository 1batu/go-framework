package middleware

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/web"
)

// EncryptCookies encrypts the cookies a response sets and decrypts the
// cookies a request sends, so a visitor can neither read nor change them.
// A cookie that doesn't decrypt is dropped, as though it was never sent.
type EncryptCookies struct {
	// Except names the cookies that are sent and read as plain text, such
	// as one that JavaScript or another application reads.
	Except []string
}

type encryptedCookiesKey struct{}

func (m EncryptCookies) Handle(r *web.Request, next web.Next) *web.Response {
	encrypter, err := r.Encrypter()
	if err != nil {
		return web.Fail(err)
	}

	received := []*http.Cookie{}
	for _, c := range r.Cookies() {
		if m.encrypts(c.Name) && !r.SentPlainCookie(c.Name) {
			value, ok := cookie.Decrypt(encrypter, c.Name, c.Value)
			if !ok {
				continue
			}

			c.Value = value
		}

		received = append(received, c)
	}
	r.SetCookies(received)

	res := next(r.WithContext(context.WithValue(r.Context(), encryptedCookiesKey{}, m)))

	cookies := res.Cookies()
	for i, c := range cookies {
		if !m.encrypts(c.Name) {
			continue
		}

		encrypted := *c
		if encrypted.Value, err = cookie.Encrypt(encrypter, c.Name, c.Value); err != nil {
			return web.Fail(err)
		}
		if err := ensureBrowsersKeep(r, &encrypted); err != nil {
			return web.Fail(err)
		}
		cookies[i] = &encrypted
	}

	return res
}

// browserCookieLimit is the largest cookie browsers keep, in bytes.
const browserCookieLimit = 4096

// ensureBrowsersKeep fails when an encrypted cookie is too large for a
// browser to keep, which would silently lose it, such as a session the
// cookie driver keeps. In production the failure is only reported, so one
// large cookie doesn't take a page down.
func ensureBrowsersKeep(r *web.Request, c *http.Cookie) error {
	size := len(c.Name) + len("=") + len(cookie.Escape(c.Value))
	if size <= browserCookieLimit {
		return nil
	}

	err := fmt.Errorf(
		"middleware: the encrypted %s cookie is %d bytes, and browsers ignore cookies over %d bytes, so they won't keep it: store less in it, or, for the session cookie, choose another session driver",
		c.Name, size, browserCookieLimit)
	if cfg := r.Config(); cfg.App.Debug || cfg.App.Env == config.Testing {
		return err
	}
	r.Report(err)

	return nil
}

func (m EncryptCookies) encrypts(name string) bool {
	return !slices.Contains(m.Except, name)
}

// encryptsCookie reports whether an EncryptCookies middleware around the
// current one encrypts the cookie called name.
func encryptsCookie(r *web.Request, name string) (encrypts, runs bool) {
	m, runs := r.Context().Value(encryptedCookiesKey{}).(EncryptCookies)

	return runs && m.encrypts(name), runs
}
