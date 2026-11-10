package laravel_test

import (
	"context"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

func views() fstest.MapFS {
	return fstest.MapFS{
		"layouts/app.html": {Data: []byte(`<title>{{block "title" .}}App{{end}}</title><main>{{block "content" .}}{{end}}</main>`)},
		"posts/create.html": {Data: []byte(`{{template "layouts.app" .}}
{{define "title"}}New post{{end}}
{{define "content"}}{{block "form" .}}<form action="{{route "posts.show" "post" 7}}">{{csrfField}}{{methodField "PUT"}}<input name="title" value="{{old "title" "Untitled"}}">{{with error "title"}}<p>{{.}}</p>{{end}}</form>{{end}}{{end}}`)},
		"about.html":      {Data: []byte(`{{template "layouts.app" .}}{{define "content"}}About {{.name}} {{shout "us"}}{{end}}`)},
		"errors/404.html": {Data: []byte(`<h1>{{.status}}: we lost that page</h1>`)},
		"errors/403.html": {Data: []byte(`{{template "missing.partial" .}}`)},
	}
}

type titled struct {
	Title string `json:"title"`
}

func (titled) Rules() validation.Rules {
	return validation.Rules{"title": {rule.Required, rule.Min(5)}}
}

func viewApp(t *testing.T, fsys fstest.MapFS, debug bool) laravel.Options {
	cfg := laraveltest.Config()
	cfg.App.Debug = debug

	return laravel.Options{
		Config:    cfg,
		Views:     fsys,
		ViewFuncs: template.FuncMap{"shout": strings.ToUpper},
		Routes: laravel.Routes{Web: func(route *routing.Router) {
			route.Get("/posts/create", func(*web.Request) (*web.Response, error) {
				return web.View("posts.create", nil), nil
			})
			route.Get("/posts/create/form", func(*web.Request) (*web.Response, error) {
				return web.View("posts.create", nil).Fragment("form"), nil
			})
			route.Post("/posts", func(r *web.Request) (*web.Response, error) {
				var form titled
				if err := r.Validate(&form); err != nil {
					return nil, err
				}
				return web.NoContent(), nil
			})
			route.Get("/posts/{post}", func(*web.Request) (*web.Response, error) { return web.Text("post"), nil }).Name("posts.show")
			route.Get("/about", func(*web.Request) (*web.Response, error) {
				return web.View("about", map[string]any{"name": "Laravel"}), nil
			})
			route.View("/about-us", "about")
			route.Get("/missing", func(*web.Request) (*web.Response, error) { return web.View("nowhere", nil), nil })
			route.Get("/forbidden", func(*web.Request) (*web.Response, error) { return nil, web.Abort(http.StatusForbidden) })
			route.Get("/component", func(*web.Request) (*web.Response, error) { return web.Component(greeting("Taylor")), nil })
		}},
	}
}

type greeting string

func (g greeting) Render(_ context.Context, w io.Writer) error {
	_, err := io.WriteString(w, "<p>Hello, "+template.HTMLEscapeString(string(g))+"</p>")
	return err
}

func TestAPageFillsItsLayoutsBlocks(t *testing.T) {
	client := laraveltest.New(t, viewApp(t, views(), false))

	client.Get("/posts/create").AssertOK().
		AssertHeader("Content-Type", "text/html; charset=utf-8").
		AssertSee(`<title>New post</title>`).
		AssertSee(`action="http://example.com/posts/7"`).
		AssertSee(`<input type="hidden" name="_token" value="`).
		AssertSee(`<input type="hidden" name="_method" value="PUT">`).
		AssertSee(`value="Untitled"`)

	// Another page's blocks don't leak into this one.
	client.Get("/about").AssertOK().AssertSee(`<title>App</title><main>About Laravel US</main>`)
	client.Get("/about-us").AssertOK().AssertSee(`About  US`)
}

func TestAFormShowsItsErrorsAndOldInput(t *testing.T) {
	client := laraveltest.New(t, viewApp(t, views(), false)).WithHeader("Referer", "http://localhost/posts/create")

	client.Post("/posts", url.Values{"title": {"<b>"}}).AssertRedirect("/posts/create")

	client.Get("/posts/create").AssertOK().
		AssertSee(`value="&lt;b&gt;"`).
		AssertSee(`<p>The title field must be at least 5 characters.</p>`)

	// Flash data lasts one request.
	client.Get("/posts/create").AssertDontSee(`<p>The title`)
}

func TestAFragmentRendersOneBlock(t *testing.T) {
	client := laraveltest.New(t, viewApp(t, views(), false))

	res := client.Get("/posts/create/form").AssertOK()
	if !strings.HasPrefix(res.Body, "<form") || strings.Contains(res.Body, "<title>") {
		t.Errorf("the fragment rendered %q", res.Body)
	}
}

func TestAMissingViewIsAServerError(t *testing.T) {
	client := laraveltest.New(t, viewApp(t, views(), true))

	client.Get("/missing").AssertStatus(http.StatusInternalServerError).AssertSee("nowhere.html")
}

func TestErrorViewsReplaceTheBuiltInPage(t *testing.T) {
	client := laraveltest.New(t, viewApp(t, views(), false))

	client.Get("/nothing-here").AssertNotFound().AssertSee("404: we lost that page")
	// The 403 view fails, so the built-in page shows instead.
	client.Get("/forbidden").AssertForbidden().AssertSee("Forbidden").AssertDontSee("missing.partial")
	// JSON clients keep JSON.
	client.GetJSON("/nothing-here").AssertNotFound().AssertJSON(map[string]any{"message": "Not Found"})
}

func TestViewsReloadOnlyInDebugMode(t *testing.T) {
	for _, debug := range []bool{false, true} {
		fsys := views()
		client := laraveltest.New(t, viewApp(t, fsys, debug))
		client.Get("/about").AssertSee("About Laravel")

		fsys["about.html"] = &fstest.MapFile{Data: []byte(`Changed`)}
		res := client.Get("/about")
		if changed := res.Body == "Changed"; changed != debug {
			t.Errorf("with debug %v, the edited view rendered %q", debug, res.Body)
		}
	}
}

func TestViewsLoadTheViteBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "public", "build", ".vite"), 0o755); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"app.html": {Data: []byte(`{{viteReactRefresh}}{{vite "resources/js/app.tsx"}}`)}}
	options := laravel.Options{
		BasePath: dir,
		Config:   laraveltest.Config(),
		Views:    fsys,
		Routes: laravel.Routes{Web: func(route *routing.Router) {
			route.View("/", "app")
		}},
	}
	client := laraveltest.New(t, options)

	client.Get("/").AssertOK().AssertSee("<!-- Vite manifest not found -->")

	manifest := `{"resources/js/app.tsx": {"file": "assets/app-4f2a.js"}}`
	if err := os.WriteFile(filepath.Join(dir, "public", "build", ".vite", "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	// A new application, since outside debug mode the first answer is kept.
	laraveltest.New(t, options).Get("/").AssertOK().AssertSee(`<script type="module" src="/build/assets/app-4f2a.js"></script>`)
}

func TestAComponentRenders(t *testing.T) {
	laraveltest.New(t, viewApp(t, views(), false)).Get("/component").AssertOK().AssertSee("<p>Hello, Taylor</p>")
}
