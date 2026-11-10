package urls

import (
	"errors"
	"strings"
	"testing"
	"time"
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
		{"archive", nil, "http://localhost/archive"},
		{"archive", Params{"year": 2026}, "http://localhost/archive/2026"},
		{"archive", Params{"year": 2026, "month": 11}, "http://localhost/archive/2026/11"},
		{"files", Params{"path": "docs/read me.txt"}, "http://localhost/files/docs/read%20me.txt"},
		{"tenant.home", Params{"account": "acme"}, "http://acme.example.com/dashboard"},
	}

	for _, test := range tests {
		got, err := generator().Route(test.name, test.params)
		if err != nil || got != test.want {
			t.Errorf("Route(%q, %v) = %q, %v, want %q", test.name, test.params, got, err, test.want)
		}
	}
}

func TestRouteReportsWhatIsMissing(t *testing.T) {
	if _, err := generator().Route("users.show", nil); err == nil || !strings.Contains(err.Error(), `"user"`) {
		t.Errorf("a missing parameter: err = %v", err)
	}
	if _, err := generator().Route("nope", nil); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("an unknown route: err = %v", err)
	}
}

func TestToKeepsFullURLs(t *testing.T) {
	g := generator().WithRoot("HTTPS://Example.com:443/")

	if got := g.To("posts/1"); got != "https://example.com/posts/1" {
		t.Errorf("To = %q", got)
	}
	if got := g.To("https://laravel.com/docs"); got != "https://laravel.com/docs" {
		t.Errorf("To of a URL = %q", got)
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

func TestSignedHomeRouteVerifies(t *testing.T) {
	g := generator()

	link, err := g.SignedRoute("home", nil)
	if err != nil {
		t.Fatal(err)
	}

	_, query, _ := strings.Cut(link, "?")
	if err := g.Verify("/", query); err != nil {
		t.Errorf("Verify(%q) = %v, want nil", link, err)
	}
}
