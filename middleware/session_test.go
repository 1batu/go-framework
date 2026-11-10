package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

// carts registers routes that keep a cart in the session, behind the given
// middleware.
func carts(stack ...web.Middleware) func(route *routing.Router) {
	return func(route *routing.Router) {
		route = route.Middleware(stack...)

		route.Post("/cart", func(r *web.Request) *web.Response {
			r.Session().Put("cart.items", r.String("items"))

			return web.Redirect("/cart").With("status", "Saved.")
		})
		route.Get("/cart", func(r *web.Request) *web.Response {
			items, _ := session.Value[string](r.Session(), "cart.items")
			status, _ := session.Value[string](r.Session(), "status")
			if r.Query("keep") != "" {
				r.Session().Reflash()
			}

			return web.Text("items=" + items + " status=" + status)
		})
		route.Post("/login", func(r *web.Request) *web.Response {
			r.Session().Regenerate()

			return web.NoContent()
		})
		route.Get("/previous", func(r *web.Request) *web.Response {
			return web.Text(r.Session().PreviousURL())
		})
	}
}

func TestSessionsLastAcrossRequestsOnEveryDriver(t *testing.T) {
	drivers := map[string]session.Store{
		"cookie": nil,
		"memory": session.NewMemoryStore(time.Hour),
		"file":   session.NewFileStore(t.TempDir(), time.Hour),
	}

	for name, store := range drivers {
		t.Run(name, func(t *testing.T) {
			client := serve(t, settings(), carts(middleware.EncryptCookies{}, middleware.StartSession{Store: store}))

			first := client.Post("/cart", url.Values{"items": {"3"}}).AssertRedirect("/cart")
			client.Get("/cart?keep=1").AssertSee("items=3 status=Saved.")
			client.Get("/cart").AssertSee("items=3 status=Saved.")
			client.Get("/cart").AssertSee("items=3 status=").AssertDontSee("Saved.")
			last := client.Get("/previous").AssertSee("http://example.com/cart")

			if first.Request.Session().Token() != last.Request.Session().Token() {
				t.Error("the session's CSRF token changed between requests")
			}
		})
	}
}

func TestTheSessionCookieFollowsTheSessionConfig(t *testing.T) {
	cfg := settings()
	cfg.Session.Cookie = "shop_session"
	cfg.Session.Lifetime = 30 * time.Minute
	cfg.Session.Domain = "example.com"
	cfg.Session.SameSite = http.SameSiteStrictMode
	client := serve(t, cfg, carts(middleware.EncryptCookies{}, middleware.StartSession{}))

	sent := client.Get("/cart").Cookie("shop_session")
	if sent == nil {
		t.Fatal("the response doesn't set shop_session")
	}
	if sent.MaxAge != 1800 || sent.Path != "/" || sent.Domain != "example.com" || !sent.HttpOnly || sent.SameSite != http.SameSiteStrictMode || sent.Secure {
		t.Errorf("the session cookie is %v", sent)
	}

	cfg.Session.ExpireOnClose = true
	if sent := client.Get("/cart").Cookie("shop_session"); sent.MaxAge != 0 {
		t.Errorf("a session that expires on close has Max-Age %d, want none", sent.MaxAge)
	}
}

func TestACookieSessionNeedsEncryptedCookies(t *testing.T) {
	cfg := settings()
	cfg.App.Debug = true

	serve(t, cfg, carts(middleware.StartSession{})).Get("/cart").
		AssertStatus(http.StatusInternalServerError).
		AssertSee("requires the EncryptCookies middleware")

	excepted := middleware.EncryptCookies{Except: []string{cfg.Session.Cookie}}
	serve(t, cfg, carts(excepted, middleware.StartSession{})).Get("/cart").
		AssertStatus(http.StatusInternalServerError).
		AssertSee("remove it from EncryptCookies.Except")

	serve(t, cfg, carts(middleware.StartSession{Store: session.NewMemoryStore(time.Hour)})).Get("/cart").AssertOK()
}

func TestAStartSessionWithoutAStoreNeedsTheCookieDriver(t *testing.T) {
	cfg := settings()
	cfg.App.Debug = true
	cfg.Session.Driver = "file"

	serve(t, cfg, carts(middleware.EncryptCookies{}, middleware.StartSession{})).Get("/cart").
		AssertStatus(http.StatusInternalServerError).
		AssertSee("SESSION_DRIVER is &#34;file&#34;, but this StartSession has no Store")
}

func TestAnExpiredCookieSessionStartsEmpty(t *testing.T) {
	cfg := settings()
	client := serve(t, cfg, carts(middleware.EncryptCookies{}, middleware.StartSession{}))

	client.Post("/cart", url.Values{"items": {"3"}})
	cfg.Session.Lifetime = 0
	client.Get("/cart").AssertSee("items=3")
	client.Get("/cart").AssertSee("items= ")
}

func TestRegeneratingRemovesTheOldSessionFromTheStore(t *testing.T) {
	store := session.NewMemoryStore(time.Hour)
	client := serve(t, settings(), carts(middleware.StartSession{Store: store}))

	before := client.Post("/cart", url.Values{"items": {"3"}}).Cookie("laravel_session").Value
	after := client.Post("/login", nil).Cookie("laravel_session").Value

	if before == after {
		t.Fatal("the session kept its ID")
	}
	if old, _ := store.Read(t.Context(), before); old != nil {
		t.Errorf("the old session is still stored: %s", old)
	}
	client.Get("/cart").AssertSee("items=3")
}

func TestAStoredSessionCanBeEncrypted(t *testing.T) {
	cfg := settings()
	cfg.Session.Encrypt = true
	store := session.NewMemoryStore(time.Hour)
	client := serve(t, cfg, carts(middleware.StartSession{Store: store}))

	id := client.Post("/cart", url.Values{"items": {"secret"}}).Cookie("laravel_session").Value
	if stored, _ := store.Read(t.Context(), id); stored == nil || strings.Contains(string(stored), "secret") {
		t.Errorf("the stored session is %q, want it encrypted", stored)
	}
	client.Get("/cart").AssertSee("items=secret")
}

func TestAStoredSessionThatDoesNotDecodeStartsEmpty(t *testing.T) {
	cfg := settings()
	cfg.Session.Encrypt = true
	store := session.NewMemoryStore(time.Hour)
	client := serve(t, cfg, carts(middleware.StartSession{Store: store}))

	id := client.Post("/cart", url.Values{"items": {"3"}}).Cookie("laravel_session").Value
	store.Write(t.Context(), id, []byte("encrypted with a key the application no longer has"))

	client.Get("/cart").AssertOK().AssertSee("items= ")
}

func TestAVisitorCannotChooseTheirSessionID(t *testing.T) {
	store := session.NewMemoryStore(time.Hour)
	client := serve(t, settings(), carts(middleware.StartSession{Store: store}))

	id := client.WithCookie("laravel_session", "../../etc/passwd").Get("/cart").Cookie("laravel_session").Value
	if !session.ValidID(id) {
		t.Errorf("the session's ID is %q", id)
	}
}

func TestThePreviousURLIsTheLastPageLoaded(t *testing.T) {
	client := serve(t, settings(), carts(middleware.EncryptCookies{}, middleware.StartSession{}))

	client.Get("/cart?page=2")
	client.WithHeader("X-Requested-With", "XMLHttpRequest").Get("/cart?page=3")
	client.Post("/login", nil)
	client.Get("/previous").AssertSee("http://example.com/cart?page=2")
}

func TestASessionTooLargeForACookieFails(t *testing.T) {
	cfg := settings()
	client := serve(t, cfg, carts(middleware.EncryptCookies{}, middleware.StartSession{}))
	large := url.Values{"items": {strings.Repeat("x", 4000)}}

	client.Post("/cart", large).AssertStatus(http.StatusInternalServerError)

	cfg.App.Env = config.Production
	client.Post("/cart", large).AssertRedirect("/cart")
}

func TestOldInputNeverKeepsPasswords(t *testing.T) {
	forms := func(route *routing.Router) {
		route = route.Middleware(middleware.EncryptCookies{}, middleware.StartSession{})

		route.Post("/register", func(r *web.Request) *web.Response {
			return web.Redirect("/register").WithInput(r.All())
		})
		route.Get("/register", func(r *web.Request) *web.Response {
			return web.JSON(map[string]any{
				"email":                 r.Session().OldInput("email"),
				"password":              r.Session().OldInput("password"),
				"password_confirmation": r.Session().OldInput("password_confirmation"),
				"current_password":      r.Session().OldInput("current_password"),
			})
		})
	}
	client := serve(t, settings(), forms)

	client.Post("/register", url.Values{
		"email":                 {"taylor@example.com"},
		"password":              {"secret"},
		"password_confirmation": {"secret"},
		"current_password":      {"older"},
	}).AssertRedirect("/register")

	client.Get("/register").AssertJSON(map[string]any{
		"email":                 "taylor@example.com",
		"password":              nil,
		"password_confirmation": nil,
		"current_password":      nil,
	})
}

func TestTextThatIsNotUTF8StillSaves(t *testing.T) {
	forms := func(route *routing.Router) {
		route = route.Middleware(middleware.EncryptCookies{}, middleware.StartSession{})

		route.Post("/register", func(r *web.Request) *web.Response {
			return web.Redirect("/register").WithInput(r.All())
		})
		route.Get("/register", func(r *web.Request) *web.Response {
			return web.JSON(map[string]any{"email": r.Session().OldInput("email")})
		})
	}
	client := serve(t, settings(), forms)

	client.Post("/register", url.Values{"email": {"taylor\xff@example.com"}}).AssertRedirect("/register")
	client.Get("/register").AssertJSON(map[string]any{"email": "taylor\uFFFD@example.com"})

	client.Do(httptest.NewRequest(http.MethodGet, "/register?q=\xff", nil)).AssertOK()
}
