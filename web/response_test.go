package web_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/laravel/go-framework/internal/viewset"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/web"
	"github.com/laravel/go-framework/webtest"
)

func TestHeadersAndCookiesChainedOntoAnErrorAreSent(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		return web.Abort(http.StatusServiceUnavailable).
			WithHeader("Retry-After", "60").
			WithoutCookie("import")
	})

	c.Get("/").AssertStatus(http.StatusServiceUnavailable).AssertHeader("Retry-After", "60").AssertCookieExpired("import")
	c.GetJSON("/").AssertStatus(http.StatusServiceUnavailable).AssertHeader("Retry-After", "60").AssertJSON(map[string]any{"message": "Server Error"})
}

func TestStreamedDownloadsAndKeyedJSONStreams(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		switch r.URL.Path {
		case "/keyed":
			return web.JSONStream[int]{Key: "ids", Items: func(yield func(int, error) bool) {
				_ = yield(1, nil) && yield(2, nil)
			}}.Response()
		case "/keyed-empty":
			return web.JSONStream[int]{Key: "ids", Items: func(func(int, error) bool) {}}.Response()
		}

		return web.StreamDownload("users.csv", func(w io.Writer) error {
			_, err := io.WriteString(w, "name\nTaylor\n")

			return err
		})
	})

	c.Get("/").AssertOK().
		AssertHeader("Content-Type", "text/csv; charset=utf-8").
		AssertHeader("Content-Disposition", `attachment; filename="users.csv"`).
		AssertSee("name\nTaylor\n")
	c.Get("/keyed").AssertHeader("Content-Type", "application/json").AssertJSON(map[string][]int{"ids": {1, 2}})
	c.Get("/keyed-empty").AssertJSON(map[string][]int{"ids": {}})
}

func TestAnEventsViewRendersWithTheRequest(t *testing.T) {
	views, err := viewset.New(viewset.Options{App: fstest.MapFS{"tasks/row.html": {Data: []byte(`<li>{{.}}</li>`)}}})
	if err != nil {
		t.Fatal(err)
	}
	k, _ := kernel(func(r *web.Request) *web.Response {
		return web.EventStream{
			Events: func(yield func(web.Event) bool) {
				yield(web.Event{Name: "task-added", Data: web.Partial{View: "tasks.row", Data: "Ship <it>"}})
			},
			NoEnd: true,
		}.Response()
	})
	k.Views = views

	if diff := cmp.Diff("event: task-added\ndata: <li>Ship &lt;it&gt;</li>\n\n", webtest.New(t, k).Get("/").Body); diff != "" {
		t.Errorf("events differ (-want +got):\n%s", diff)
	}
}

func TestDontFlashKeepsFieldsOutOfOldInput(t *testing.T) {
	k, _ := kernel(func(r *web.Request) *web.Response {
		r.SetSession(session.New("", nil))
		if r.URL.Path == "/with-input" {
			return web.Back().WithInput(r.All())
		}

		return web.Fail(&web.InputError{Fields: validation.Errors{{Field: "name", Messages: []string{"Taken."}}}})
	})
	k.Errors.DontFlash = []string{"card.number"}
	c := webtest.New(t, k)
	c = c.WithoutRedirects()

	for _, path := range []string{"/invalid", "/with-input"} {
		res := c.Post(path, url.Values{"name": {"Taylor"}, "card[number]": {"4242"}, "card[name]": {"T. Otwell"}, "password": {"secret"}})
		old := res.Request.Session()
		if value, _ := old.OldInput("name"); value != "Taylor" {
			t.Errorf("%s: old input name is %v, want Taylor", path, value)
		}
		if value, _ := old.OldInput("card.name"); value != "T. Otwell" {
			t.Errorf("%s: old input card.name is %v, want it kept beside the forgotten card.number", path, value)
		}
		for _, field := range []string{"card.number", "password"} {
			if value, ok := old.OldInput(field); ok {
				t.Errorf("%s: old input %s is %v, want it left out", path, field, value)
			}
		}
	}
}

var errDeclined = errors.New("the card was declined")

func TestTestsSeeTheErrorAResponseWasRenderedFromAndWhatWasReported(t *testing.T) {
	recommendations := errors.New("the recommendation service is down")
	c := client(t, func(r *web.Request) *web.Response {
		switch r.URL.Path {
		case "/checkout":
			return web.Fail(&web.Error{Status: http.StatusPaymentRequired, Err: errDeclined})
		case "/missing":
			r.Report(&web.Error{Status: http.StatusNotFound})

			return web.Text("Reporting a 404 does nothing.")
		}

		r.Report(recommendations)

		return web.Text("Shown without recommendations.")
	})

	c.Post("/checkout", nil).AssertStatus(http.StatusPaymentRequired).AssertError(errDeclined).AssertNothingReported()
	c.Get("/").AssertOK().AssertReported(recommendations)
	c.Get("/missing").AssertOK().AssertNothingReported()
}
