package urls

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/laravel/go-framework/crypt"
)

func generator() *Generator {
	routes := map[string]Route{
		"home":        {URI: "/"},
		"users.show":  {URI: "/users/{user}"},
		"archive":     {URI: "/archive/{year?}/{month?}"},
		"files":       {URI: "/files/{path...}"},
		"tenant.home": {URI: "/dashboard", Domain: "{account}.example.com"},
		"invoices":    {URI: "/invoices/{invoice}"},
	}

	return &Generator{
		Root: "http://localhost",
		Key:  "base64:2fl+Ktvkfl+Fuz4Qp/A75G2RTiWVA/ZoKZvp6fiiM10=",
		Lookup: func(name string) (Route, bool) {
			route, ok := routes[name]
			return route, ok
		},
		now: func() time.Time { return time.Unix(1_900_000_000, 0) },
	}
}

func TestRoute(t *testing.T) {
	tests := []struct {
		name   string
		params Params
		want   string
	}{
		{"home", nil, "http://localhost"},
		{"home", Params{"page": 2}, "http://localhost?page=2"},
		{"users.show", Params{"user": 7}, "http://localhost/users/7"},
		{"users.show", Params{"user": "a b/c", "tab": "posts"}, "http://localhost/users/a%20b%2Fc?tab=posts"},
		{"home", Params{"ids": []int{1, 2}}, "http://localhost?ids%5B%5D=1&ids%5B%5D=2"},
		{"home", Params{"ip": net.ParseIP("10.0.0.1")}, "http://localhost?ip=10.0.0.1"},
		{"archive", nil, "http://localhost/archive"},
		{"archive", Params{"year": 2026}, "http://localhost/archive/2026"},
		{"archive", Params{"year": 2026, "month": 11}, "http://localhost/archive/2026/11"},
		{"files", Params{"path": "docs/read me.txt"}, "http://localhost/files/docs/read%20me.txt"},
		{"tenant.home", Params{"account": "Acme"}, "http://acme.example.com/dashboard"},
	}

	for _, test := range tests {
		got, err := generator().Route(test.name, test.params)
		if err != nil || got != test.want {
			t.Errorf("Route(%q, %v) = %q, %v, want %q", test.name, test.params, got, err, test.want)
		}
	}
}

func TestRouteReportsWhatIsMissing(t *testing.T) {
	for _, test := range []struct {
		name   string
		params Params
		want   string
	}{
		{"users.show", nil, `missing the "user" parameter`},
		{"users.show", Params{"user": ""}, `missing the "user" parameter`},
		{"files", nil, `missing the "path" parameter`},
		{"files", Params{"path": ""}, `missing the "path" parameter`},
		{"archive", Params{"month": 11}, `"month" is given, but "year" before it isn't`},
		{"tenant.home", Params{"account": "a.b"}, `the domain parameter "account" must be one host label`},
	} {
		if _, err := generator().Route(test.name, test.params); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Route(%q, %v): err = %v, want %q", test.name, test.params, err, test.want)
		}
	}
	if _, err := generator().Route("nope", nil); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("an unknown route: err = %v", err)
	}
}

func TestDomainRoutesKeepTheRootsSchemeAndPort(t *testing.T) {
	for root, want := range map[string]string{
		"https://localhost:8443": "https://acme.example.com:8443/dashboard",
		"http://[::1]:8000":      "http://acme.example.com:8000/dashboard",
		"http://[::1]":           "http://acme.example.com/dashboard",
		"HTTPS://Localhost:443/": "https://acme.example.com/dashboard",
	} {
		got, err := generator().WithRoot(root).Route("tenant.home", Params{"account": "acme"})
		if err != nil || got != want {
			t.Errorf("Route from %s = %q, %v, want %q", root, got, err, want)
		}
	}
}

func TestToKeepsFullURLs(t *testing.T) {
	g := generator().WithRoot("HTTPS://Example.com:443/")

	if got := g.To("posts/1"); got != "https://example.com/posts/1" {
		t.Errorf("To = %q", got)
	}
	if got := g.To("/login?next=https://example.com/billing"); got != "https://example.com/login?next=https://example.com/billing" {
		t.Errorf("To of a path with a URL in its query = %q", got)
	}
	for _, link := range []string{"https://laravel.com/docs", "mailto:taylor@laravel.com", "//cdn.example.com/app.js", "#comments"} {
		if got := g.To(link); got != link {
			t.Errorf("To(%q) = %q, want it unchanged", link, got)
		}
	}
}

// Laravel Classic signed this URL with this key, so both frameworks accept
// each other's links.
func TestSignedURLsMatchLaravelClassic(t *testing.T) {
	const signed = "http://localhost/invoices/1?expires=2000000000&signature=f3721b4dfac03380e99b29a5e9cf416e4d307bfcec9972cfbc5d55bb419cdb7f"

	g := generator()
	g.now = func() time.Time { return time.Unix(2_000_000_000-3600, 0) }

	got, err := g.TemporarySignedRoute("invoices", time.Hour, Params{"invoice": 1})
	if err != nil || got != signed {
		t.Fatalf("TemporarySignedRoute = %q, %v, want %q", got, err, signed)
	}

	_, query, _ := strings.Cut(signed, "?")
	if err := g.Verify("/invoices/1", query); err != nil {
		t.Errorf("Verify = %v", err)
	}
}

func TestVerify(t *testing.T) {
	g := generator()
	signed, _ := g.TemporarySignedRoute("invoices", time.Hour, Params{"invoice": 1, "plan": "pro"})
	_, query, _ := strings.Cut(signed, "?")

	tests := []struct {
		name  string
		path  string
		query string
		want  error
	}{
		{"intact", "/invoices/1", query, nil},
		{"trailing slash", "/invoices/1/", query, nil},
		{"another path", "/invoices/2", query, ErrInvalidSignature},
		{"changed value", "/invoices/1", strings.Replace(query, "plan=pro", "plan=max", 1), ErrInvalidSignature},
		{"added parameter", "/invoices/1", "admin=1&" + query, ErrInvalidSignature},
		{"no signature", "/invoices/1", "plan=pro", ErrInvalidSignature},
		{"two signatures", "/invoices/1", query + "&signature=00", ErrInvalidSignature},
		{"two expiries", "/invoices/1", "expires=9999999999&" + query, ErrInvalidSignature},
	}

	for _, test := range tests {
		if err := g.Verify(test.path, test.query); !errors.Is(err, test.want) {
			t.Errorf("%s: Verify = %v, want %v", test.name, err, test.want)
		}
	}

	g.now = func() time.Time { return time.Unix(1_900_000_000, 0).Add(time.Hour + time.Second) }
	if err := g.Verify("/invoices/1", query); !errors.Is(err, ErrExpired) {
		t.Errorf("past the expiry: Verify = %v, want ErrExpired", err)
	}
}

func TestVerifyIgnoresListedParametersButNeverTheExpiry(t *testing.T) {
	g := generator()
	g.Ignore = []string{"utm_source", "expires"}
	signed, _ := g.TemporarySignedRoute("invoices", time.Hour, Params{"invoice": 1})
	_, query, _ := strings.Cut(signed, "?")

	if err := g.Verify("/invoices/1", query+"&utm_source=mail"); err != nil {
		t.Errorf("an ignored parameter: Verify = %v", err)
	}

	if err := g.Verify("/invoices/1", query+"&ref=home"); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("an unlisted parameter: Verify = %v, want ErrInvalidSignature", err)
	}
	if err := g.Verify("/invoices/1", query+"&ref=home&utm_source=mail", "ref"); err != nil {
		t.Errorf("a parameter ignored for this call: Verify = %v", err)
	}

	later := strings.Replace(query, "expires=1900003600", "expires=9999999999", 1)
	if err := g.Verify("/invoices/1", later); !errors.Is(err, ErrInvalidSignature) {
		t.Errorf("a changed expiry: Verify = %v, want ErrInvalidSignature", err)
	}
}

func TestSignedURLsReserveTheirOwnParameters(t *testing.T) {
	g := generator()

	if _, err := g.SignedRoute("invoices", Params{"invoice": 1, "expires": "2026-12-01"}); err == nil || !strings.Contains(err.Error(), `"expires" is reserved`) {
		t.Errorf("SignedRoute with an expires parameter: err = %v", err)
	}
	if _, err := g.TemporarySignedRoute("invoices", time.Hour, Params{"invoice": 1, "expires": 0}); err == nil || !strings.Contains(err.Error(), `"expires" is reserved`) {
		t.Errorf("TemporarySignedRoute with an expires parameter: err = %v", err)
	}
	if _, err := g.SignedRoute("invoices", Params{"invoice": 1, "signature": "abc"}); err == nil || !strings.Contains(err.Error(), `"signature" is reserved`) {
		t.Errorf("SignedRoute with a signature parameter: err = %v", err)
	}
}

func TestSigningNeedsAKey(t *testing.T) {
	g := generator()
	g.Key = ""

	if _, err := g.SignedRoute("invoices", Params{"invoice": 1}); !errors.Is(err, crypt.ErrMissingKey) {
		t.Errorf("SignedRoute without a key: err = %v, want crypt.ErrMissingKey", err)
	}
}

func TestPreviousKeysVerifyButNeverSign(t *testing.T) {
	old := generator()
	signed, _ := old.SignedRoute("invoices", Params{"invoice": 1})
	_, query, _ := strings.Cut(signed, "?")

	rotated := generator()
	rotated.Key, rotated.PreviousKeys = "base64:bmV3", []string{old.Key}

	if err := rotated.Verify("/invoices/1", query); err != nil {
		t.Errorf("a URL signed by the previous key: Verify = %v", err)
	}
	if resigned, _ := rotated.SignedRoute("invoices", Params{"invoice": 1}); resigned == signed {
		t.Error("the rotated generator signed with the previous key")
	}
}

func TestSignedRoutesVerifyOnTheirOwnHost(t *testing.T) {
	g := generator().WithRoot("https://localhost:8443")

	for _, test := range []struct {
		name   string
		params Params
		root   string
		path   string
	}{
		{"home", nil, "https://localhost:8443", "/"},
		{"tenant.home", Params{"account": "Acme"}, "https://ACME.example.com:8443", "/dashboard/"},
	} {
		link, err := g.SignedRoute(test.name, test.params)
		if err != nil {
			t.Fatal(err)
		}

		_, query, _ := strings.Cut(link, "?")
		if err := g.WithRoot(test.root).Verify(test.path, query); err != nil {
			t.Errorf("Verify(%q) from %s = %v, want nil", link, test.root, err)
		}
	}
}
