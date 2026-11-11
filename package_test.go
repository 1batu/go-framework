package laravel_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

// quotes is a package as an author would write one: it reads its settings
// from the environment, lets the application change them, and adds routes,
// middleware, a view, and an asset.
type quotes struct {
	configure func(header *bool)
	quote     string
}

func (q *quotes) Register(app *laravel.Registrar) error {
	header := app.Env().Bool("INSPIRE_HEADER", true)
	if q.configure != nil {
		q.configure(&header)
	}
	q.quote = app.Env().String("INSPIRE_QUOTE", "Ship it.")
	if strings.ContainsRune(q.quote, '\n') {
		return errors.New("a quote can't be sent in a header")
	}

	app.Views("inspire", fstest.MapFS{
		"quote.html": {Data: []byte(`<link href="{{vendorAsset "inspire" "inspire.css"}}"><q>{{.quote}}</q> <a href="{{route "inspire.page"}}">again</a>`)},
	})
	app.Assets("inspire", fstest.MapFS{
		"inspire.css": {Data: []byte("q { color: red }")},
	})
	app.Web(func(route *routing.Router) {
		route.Get("/inspire", func(*web.Request) *web.Response { return web.Text(q.quote) }).Name("inspire")
		route.Get("/inspire/page", func(*web.Request) *web.Response {
			return web.View("inspire::quote", map[string]any{"quote": q.quote})
		}).Name("inspire.page")
	})
	app.API(func(route *routing.Router) {
		route.Get("/inspire", func(*web.Request) *web.Response { return web.JSON(map[string]string{"quote": q.quote}) })
	})
	if header {
		app.Middleware(func(m *laravel.Middleware) {
			m.Web.Append(addInspiration{quote: q.quote})
		})
	}

	return nil
}

type addInspiration struct{ quote string }

func (m addInspiration) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	res.Header.Set("X-Inspiration", m.quote)

	return res
}

func TestAPackageAddsItsRoutesAndMiddleware(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{&quotes{}}})

	client.Get("/inspire").AssertOK().AssertSee("Ship it.").AssertHeader("X-Inspiration", "Ship it.")
	client.Get("/api/inspire").AssertOK().AssertJSON(map[string]string{"quote": "Ship it."}).AssertHeaderMissing("X-Inspiration")
}

func TestAPackageReadsItsSettingsFromTheEnvironment(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{&quotes{}}},
		laraveltest.Env(map[string]string{"INSPIRE_HEADER": "off", "INSPIRE_QUOTE": "Well begun is half done."}))

	client.Get("/inspire").AssertSee("Well begun is half done.").AssertHeaderMissing("X-Inspiration")
}

func TestAnInvalidPackageSettingStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"INSPIRE_HEADER": "maybe"}),
		Packages: []laravel.Package{&quotes{}},
	})
	if err == nil || !strings.Contains(err.Error(), "INSPIRE_HEADER") {
		t.Errorf("New returned %v, want an error about INSPIRE_HEADER", err)
	}
}

func TestTheApplicationHasTheLastWord(t *testing.T) {
	q := &quotes{configure: func(header *bool) { *header = true }}
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{q},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(addInspiration{})
		},
		Routes: laravel.Routes{Web: func(route *routing.Router) {
			route.Get("/quote", func(*web.Request) *web.Response { return web.Text("The app says: " + q.quote) })
		}},
	}, laraveltest.Env(map[string]string{"INSPIRE_HEADER": "off"}))

	client.Get("/quote").AssertOK().AssertSee("The app says: Ship it.").AssertHeaderMissing("X-Inspiration")
}

func TestAPackageThatFailsToRegisterStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"INSPIRE_QUOTE": "two\nlines"}),
		Packages: []laravel.Package{&quotes{}},
	})
	if err == nil || !strings.Contains(err.Error(), "the package *laravel_test.quotes: a quote can't be sent in a header") {
		t.Errorf("New returned %v, want the package's error, naming the package", err)
	}
}

func TestPackagesCantShareANamespace(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(nil),
		Packages: []laravel.Package{&quotes{}, &quotes{}},
	})
	for _, want := range []string{"the views namespace inspire is already taken", "the assets namespace inspire is already taken"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error containing %q", err, want)
		}
	}
}

func TestAPackagesViewRendersWithTheApplicationsHelpers(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{&quotes{}}})

	client.Get("/inspire/page").AssertOK().
		AssertSee(`<link href="http://example.com/vendor/inspire/inspire.css?id=`).
		AssertSee("<q>Ship it.</q>").
		AssertSee(`<a href="http://example.com/inspire/page">again</a>`)
}

func TestTheApplicationOverridesAPackagesView(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{&quotes{}},
		Views: fstest.MapFS{
			"vendor/inspire/quote.html": {Data: []byte(`<blockquote>{{.quote}}</blockquote>`)},
		},
	})

	client.Get("/inspire/page").AssertOK().AssertSee("<blockquote>Ship it.</blockquote>").AssertDontSee("<q>")
}

func TestAViewFromAMissingNamespaceIsAServerError(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: laravel.Routes{Web: func(route *routing.Router) {
		route.Get("/", func(*web.Request) *web.Response { return web.View("billing::invoice", nil) })
	}}})

	client.Get("/").AssertStatus(500).AssertSee("no package registered views under billing")
}

func TestAPackagesAssetsAreServedWithAHash(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{&quotes{}}})

	page := client.Get("/inspire/page").AssertOK()
	_, rest, _ := strings.Cut(page.Body, `/vendor/inspire/inspire.css?id=`)
	hash, _, _ := strings.Cut(rest, `"`)
	if len(hash) != 16 {
		t.Fatalf("the page links to the stylesheet with id %q, want a 16-character hash", hash)
	}

	client.Get("/vendor/inspire/inspire.css?id="+hash).AssertOK().
		AssertSee("q { color: red }").
		AssertHeader("Cache-Control", "public, max-age=31536000, immutable").
		AssertHeader("ETag", `"`+hash+`"`)
	client.Get("/vendor/inspire/inspire.css").AssertOK().AssertHeader("Cache-Control", "no-cache")
	client.Get("/vendor/inspire/missing.css").AssertNotFound()
	client.Get("/vendor/inspire/../inspire/inspire.css").AssertNotFound()
	client.Get("/vendor/other/inspire.css").AssertNotFound()
}

func TestTheApplicationOverridesAPackagesAsset(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	own := filepath.Join(cfg.App.BasePath, "public", "vendor", "inspire")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "inspire.css"), []byte("q { color: blue }"), 0o644); err != nil {
		t.Fatal(err)
	}

	client := laraveltest.New(t, laravel.Options{Config: cfg, Packages: []laravel.Package{&quotes{}}})

	client.Get("/vendor/inspire/inspire.css").AssertOK().AssertSee("q { color: blue }")
	page := client.Get("/inspire/page").AssertOK()
	packaged := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{&quotes{}}}).Get("/inspire/page")
	if link := stylesheet(page.Body); link == stylesheet(packaged.Body) {
		t.Errorf("the overridden stylesheet's URL is %s, the same as the package's", link)
	}
}

func stylesheet(page string) string {
	_, rest, _ := strings.Cut(page, `<link href="`)
	link, _, _ := strings.Cut(rest, `"`)

	return link
}

type funcs struct{ name string }

func (f funcs) Register(app *laravel.Registrar) error {
	app.ViewFuncs(map[string]any{f.name: strings.ToUpper})

	return nil
}

func TestViewFunctionsMustHaveOneOwner(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:    laraveltest.Config(),
		Env:       config.NewEnv(nil),
		Packages:  []laravel.Package{funcs{"shout"}, funcs{"shout"}, funcs{"whisper"}},
		ViewFuncs: map[string]any{"whisper": strings.ToLower},
	})
	for _, want := range []string{"the view function shout is already defined by another package", "the view function whisper is defined by both a package and Options.ViewFuncs"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error containing %q", err, want)
		}
	}
}
