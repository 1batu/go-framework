package webtest_test

import (
	"fmt"
	"html/template"
	"io"
	"net/http"
	"testing"

	"github.com/laravel/go-framework/webtest"
)

// recorder is a testing.TB that counts the failures reported to it, to
// test assertions that should fail.
type recorder struct {
	testing.TB
	failures int
}

func (r *recorder) Errorf(string, ...any) { r.failures++ }

func redirectTo(location string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, location, http.StatusFound)
	})
}

func TestAssertRedirectMatchesThePathOnAnyHost(t *testing.T) {
	webtest.New(t, redirectTo("http://example.com/dashboard?tab=posts")).Get("/").AssertRedirect("/dashboard?tab=posts")
	webtest.New(t, redirectTo("http://example.com/dashboard")).Get("/").AssertRedirect("http://example.com/dashboard")
}

func TestAssertRedirectMatchesTheHomePage(t *testing.T) {
	webtest.New(t, redirectTo("http://example.com")).Get("/").AssertRedirect("/")
	webtest.New(t, redirectTo("http://example.com?page=2")).Get("/").AssertRedirect("/?page=2")
}

func TestAssertSeeFindsTextATemplateEscaped(t *testing.T) {
	page := template.Must(template.New("page").Parse(`<h1>{{.}}</h1>`))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page.Execute(w, "O'Brien & Sons <taylor+orders@laravel.com>")
	})

	webtest.New(t, handler).Get("/").AssertSee("O'Brien & Sons <taylor+orders@laravel.com>").AssertSee("<h1>")

	failing := &recorder{TB: t}
	webtest.New(failing, handler).Get("/").AssertDontSee("O'Brien")

	if failing.failures != 1 {
		t.Errorf("%d assertions failed, want 1", failing.failures)
	}
}

func TestAssertJSONPathReadsAListBody(t *testing.T) {
	client := webtest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"name": "Taylor", "roles": ["admin"]}, {"name": "Abigail"}]`)
	}))

	client.Get("/").AssertJSONPath("1.name", "Abigail").AssertJSONPath("0.roles.0", "admin")
}

func TestAClientWithACookieKeepsTheCookiesItsResponsesSet(t *testing.T) {
	client := webtest.New(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("session"); err != nil {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
		}
		for _, sent := range r.Cookies() {
			fmt.Fprintf(w, "%s=%s;", sent.Name, sent.Value)
		}
	}))

	client.WithCookie("theme", "dark").Get("/").AssertSee("theme=dark;")

	client.Get("/").AssertSee("session=abc;").AssertDontSee("theme")
}

func TestAssertRedirectFailsForAnotherPath(t *testing.T) {
	failing := &recorder{TB: t}

	webtest.New(failing, redirectTo("http://example.com")).Get("/").AssertRedirect("/dashboard")
	webtest.New(failing, redirectTo("http://example.com/dashboard")).Get("/").AssertRedirect("/")

	if failing.failures != 2 {
		t.Errorf("%d assertions failed, want 2", failing.failures)
	}
}
