package csrf_test

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/csrf"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
	"github.com/laravel/go-framework/webtest"
)

// serve returns a client for an application with a form at /profile, behind
// the session and protect. Its requests come from another site, so only a
// token lets them through.
func serve(t *testing.T, protect csrf.Protect) *webtest.Client {
	t.Helper()

	cfg := config.Default()
	cfg.App.Key = "base64:" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x01", 32)))
	cfg.App.Env = config.Testing

	saved := func(*web.Request) (*web.Response, error) { return web.Text("saved"), nil }

	router := routing.New()
	route := router.Middleware(middleware.EncryptCookies{}, middleware.StartSession{}, protect)
	route.Get("/profile", saved)
	route.Post("/profile", saved)
	route.Post("/webhooks/stripe", saved)

	handler, err := router.Handler()
	if err != nil {
		t.Fatal(err)
	}

	client := webtest.New(t, &web.Kernel{Config: cfg, Handler: handler, Logger: slog.New(slog.DiscardHandler)})

	return client.WithHeader("Sec-Fetch-Site", "cross-site")
}

// token returns the token of the session that the client holds.
func token(client *webtest.Client) string {
	return client.Get("/profile").AssertOK().Request.Session().Token()
}

func TestRequestsThatChangeStateNeedTheSessionsToken(t *testing.T) {
	client := serve(t, csrf.Protect{})
	token := token(client)

	client.Post("/profile", nil).AssertStatus(419).AssertSee("CSRF token mismatch.")
	client.Post("/profile", url.Values{"_token": {"wrong"}}).AssertStatus(419)
	client.WithHeader("X-CSRF-TOKEN", token+"x").Post("/profile", nil).AssertStatus(419)

	client.Post("/profile", url.Values{"_token": {token}}).AssertOK().AssertSee("saved")
	client.PostJSON("/profile", map[string]string{"_token": token}).AssertOK()
	client.WithHeader("X-CSRF-TOKEN", token).Post("/profile", nil).AssertOK()
}

func TestTheTokenCookieIsReadableByJavaScriptAndAcceptedBackEncrypted(t *testing.T) {
	client := serve(t, csrf.Protect{})
	res := client.Get("/profile")
	token := res.Request.Session().Token()

	sent := res.AssertCookie("XSRF-TOKEN", token).Cookie("XSRF-TOKEN")
	if sent.HttpOnly || sent.MaxAge != 120*60 {
		t.Errorf("XSRF-TOKEN was sent with HttpOnly %t and Max-Age %d, want false and the session's two hours", sent.HttpOnly, sent.MaxAge)
	}

	var encrypted string
	for _, header := range res.Header.Values("Set-Cookie") {
		if c, err := http.ParseSetCookie(header); err == nil && c.Name == "XSRF-TOKEN" {
			encrypted = cookie.Unescape(c.Value)
		}
	}

	client.WithHeader("X-XSRF-TOKEN", encrypted).Post("/profile", nil).AssertOK()
	client.WithHeader("X-XSRF-TOKEN", token).Post("/profile", nil).AssertStatus(419)
}

func TestRequestsTheBrowserCallsSameOriginPass(t *testing.T) {
	for _, test := range []struct {
		site    string
		protect csrf.Protect
		status  int
	}{
		{"same-origin", csrf.Protect{}, http.StatusOK},
		{"same-site", csrf.Protect{}, 419},
		{"same-site", csrf.Protect{AllowSameSite: true}, http.StatusOK},
		{"cross-site", csrf.Protect{AllowSameSite: true}, 419},
		{"none", csrf.Protect{}, 419},
	} {
		client := serve(t, test.protect).WithHeader("Sec-Fetch-Site", test.site)

		if res := client.Post("/profile", nil); res.Status != test.status {
			t.Errorf("Sec-Fetch-Site: %s with %+v was a %d, want %d", test.site, test.protect, res.Status, test.status)
		}
	}
}

func TestOriginOnlyIgnoresTokens(t *testing.T) {
	client := serve(t, csrf.Protect{OriginOnly: true})
	res := client.Get("/profile").AssertCookieMissing("XSRF-TOKEN")

	client.WithHeader("X-CSRF-TOKEN", res.Request.Session().Token()).Post("/profile", nil).
		AssertForbidden().
		AssertSee("Origin mismatch.")
	client.WithHeader("Sec-Fetch-Site", "same-origin").Post("/profile", nil).AssertOK()
}

func TestExceptedPathsSkipTheCheck(t *testing.T) {
	client := serve(t, csrf.Protect{Except: []string{"webhooks/*"}})

	client.Post("/webhooks/stripe", nil).AssertOK()
	client.Post("/profile", nil).AssertStatus(419)
}

func TestProtectNeedsASession(t *testing.T) {
	router := routing.New()
	router.Middleware(csrf.Protect{}).Get("/", func(*web.Request) (*web.Response, error) { return web.Text("home"), nil })
	handler, err := router.Handler()
	if err != nil {
		t.Fatal(err)
	}

	client := webtest.New(t, &web.Kernel{Handler: handler, Logger: slog.New(slog.DiscardHandler)})
	client.Get("/").AssertStatus(http.StatusInternalServerError)
}
