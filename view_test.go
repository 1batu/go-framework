package laravel_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ/runtime"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/testviews"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/pagination"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/view"
	"github.com/laravel/go-framework/web"
)

type titled struct {
	Title string `json:"title"`
}

func (titled) Rules() validation.Rules {
	return validation.Rules{"title": {rule.Required, rule.Min(5)}}
}

// book's fields fail in the order it declares them, which isn't the
// alphabetical order of their names.
type book struct {
	Title  string `json:"title"`
	Pages  int    `json:"pages"`
	Author string `json:"author"`
	Blurb  string `json:"blurb"`
}

func (book) Rules() validation.Rules {
	return validation.Rules{
		"title":  {rule.Required},
		"pages":  {rule.Required},
		"author": {rule.Required},
		"blurb":  {rule.Required},
	}
}

func shareUser(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(context.WithValue(r.Context(), testviews.UserKey{}, "Taylor")))
}

func viewApp(debug bool) laravel.Options {
	cfg := laraveltest.Config()
	cfg.App.Debug = debug
	cfg.App.Name = "Laravel"

	return laravel.Options{
		Config: cfg,
		Errors: web.Errors{View: testviews.Error},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Get("/posts/create", func(*web.Request) *web.Response {
				return web.View(testviews.CreatePost(7))
			})
			route.Get("/posts/create/form", func(*web.Request) *web.Response {
				return web.View(testviews.CreatePost(7)).Fragment("form")
			})
			route.Post("/posts", func(r *web.Request) *web.Response {
				var form titled
				if err := r.Validate(&form); err != nil {
					return web.Fail(err)
				}
				return web.NoContent()
			})
			route.Post("/posts/form", func(r *web.Request) *web.Response {
				var form titled
				if err := r.Validate(&form); err != nil {
					var invalid *web.InputError
					if !errors.As(err, &invalid) {
						return web.Fail(err)
					}
					return web.View(testviews.CreatePost(7)).Fragment("form").WithErrors(invalid).
						WithStatus(http.StatusUnprocessableEntity)
				}
				return web.NoContent()
			})
			route.Post("/books", func(r *web.Request) *web.Response {
				var form book
				if err := r.Validate(&form); err != nil {
					return web.Fail(err)
				}
				return web.NoContent()
			})
			route.View("/books/create", testviews.ErrorList())
			notes := "Long"
			route.View("/books/edit", testviews.BookForm(412, &notes, 2, true, []string{"go"}))
			route.View("/books/new", testviews.BookForm(0, nil, 0, false, nil))
			route.Get("/posts/{post}", func(*web.Request) *web.Response { return web.Text("post") }).Name("posts.show")
			route.View("/about", testviews.About()).Middleware(web.MiddlewareFunc(shareUser))
			route.View("/greeting", testviews.Greeting()).Middleware(auth.Session[testviews.Member]{})
			route.View("/toolbar", testviews.Toolbar(1)).Middleware(auth.Session[testviews.Member]{})
			route.Get("/pages", func(r *web.Request) *web.Response {
				total := r.Int("total")
				return web.View(testviews.PostPages(pagination.New([]string{"Hello"}, total, r.Page(10))))
			})
			route.Post("/status", func(r *web.Request) *web.Response {
				return web.Redirect("/about").With("status", "Saved!")
			})
			route.View("/broken", testviews.Broken())
			route.View("/assets", testviews.Assets())
			route.Get("/forbidden", func(*web.Request) *web.Response { return web.Abort(http.StatusForbidden) })
			route.Get("/teapot", func(*web.Request) *web.Response { return web.Abort(http.StatusTeapot) })
			route.Get("/fails", func(*web.Request) *web.Response { return web.Fail(os.ErrPermission) })
		}},
	}
}

func TestAPageFillsItsLayout(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))
	client = client.WithoutRedirects()

	client.Get("/posts/create").AssertOK().
		AssertHeader("Content-Type", "text/html; charset=utf-8").
		AssertSee(`<title>New post</title>`).
		AssertSee(`<aside><nav>Posts</nav><p>Filter posts</p></aside>`).
		AssertSee(`<section><h2>Drafts</h2><p>2 drafts</p></section><section><h2>Published</h2><p>5 posts</p></section>`).
		AssertSee(`action="http://example.com/posts/7"`).
		AssertSee(`<input type="hidden" name="_token" value="`).
		AssertSee(`<input type="hidden" name="_method" value="PUT">`).
		AssertSee(`value="Untitled"`).
		AssertSee(`<button class="btn primary" type="submit">Save</button>`)

	client.Get("/about").AssertOK().
		AssertSee(`<title>Laravel</title><aside><nav>Posts</nav></aside>`).
		AssertSee(`About us, at http://example.com/about`).
		AssertSee(`Signed in as Taylor`)
	client.Post("/status", nil).AssertRedirect("/about")
	client.Get("/about").AssertSee(`<div class="alert">Saved!</div>`)
}

func TestViewsGreetTheLoggedInUser(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))

	client.Get("/greeting").AssertOK().AssertSee(`<a href="/login">Log in</a>`).AssertDontSee("Signed in")
	client.ActingAs(&testviews.Member{ID: 1, Name: "Taylor"}).Get("/greeting").
		AssertOK().
		AssertSee(`<p>Signed in as Taylor</p>`).
		AssertDontSee("Log in")
}

func TestViewsShowWhatTheUserMayDo(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))

	client.Get("/toolbar").AssertOK().
		AssertSee(`<a href="/login">Log in</a>`).
		AssertSee(`<span>Read only</span>`).
		AssertDontSee("Signed in").
		AssertDontSee("Edit")
	client.ActingAs(&testviews.Member{ID: 1, Name: "Taylor"}).Get("/toolbar").AssertOK().
		AssertSee(`<p>Signed in as Taylor</p><a href="/edit">Edit</a>`).
		AssertDontSee("Log in").
		AssertDontSee("Read only")
	client.ActingAs(&testviews.Member{ID: 2, Name: "Jess"}).Get("/toolbar").AssertOK().
		AssertSee(`<p>Signed in as Jess</p><span>Read only</span>`).
		AssertDontSee("Edit")
}

func TestViewsLinkToTheOtherPages(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))

	page := client.Get("/pages?total=30&page=2").AssertOK()
	for _, want := range []string{
		`<a href="http://example.com/pages?page=1" rel="prev"`,
		`<span aria-current="page" class="`,
		`>2</span>`,
		`<a href="http://example.com/pages?page=3" rel="next"`,
		`>Next »</a>`,
	} {
		page.AssertSee(want)
	}

	client.Get("/pages?total=30").AssertOK().
		AssertSee(`<span aria-disabled="true" class="rounded-md border border-gray-200 px-3 py-1.5 text-sm text-gray-400">« Previous</span>`)
	client.Get("/pages?total=5").AssertOK().AssertSee("<p>Hello</p>").AssertDontSee("<nav")
}

func TestAFormShowsItsErrorsAndOldInput(t *testing.T) {
	client := laraveltest.New(t, viewApp(false)).WithHeader("Referer", "http://localhost/posts/create")

	client.Post("/posts", url.Values{"title": {"<b>"}}).AssertRedirect("/posts/create")

	client.Get("/posts/create").AssertOK().
		AssertSee(`value="&lt;b&gt;"`).
		AssertSee(`<p>The title field must be at least 5 characters.</p>`)

	// Flash data lasts one request.
	client.Get("/posts/create").AssertDontSee(`<p>The title`)

	// A field the user emptied stays empty, rather than showing its default.
	client.Post("/posts", url.Values{"title": {""}}).AssertRedirect("/posts/create")
	client.Get("/posts/create").AssertSee(`<input name="title" value="">`)
}

func TestAFormMayShowItsErrorsInPlace(t *testing.T) {
	client := laraveltest.New(t, viewApp(false)).WithHeader("Referer", "http://localhost/posts/create")

	// The session flashes one error, and the response gives the view another.
	client.Post("/posts", url.Values{"title": {"<b>"}}).AssertRedirect("/posts/create")
	res := client.Post("/posts/form", url.Values{"title": {""}}).AssertStatus(http.StatusUnprocessableEntity).
		AssertSee(`<p>The title field is required.</p>`).
		AssertDontSee(`at least 5 characters`)
	if !strings.HasPrefix(res.Body, "<form") {
		t.Errorf("the response is %q, want the form alone", res.Body)
	}
}

func TestErrorsListInTheOrderTheFormDeclaresItsFields(t *testing.T) {
	client := laraveltest.New(t, viewApp(false)).WithHeader("Referer", "http://localhost/books/create")

	client.Post("/books", nil).AssertRedirect("/books/create")

	client.Get("/books/create").AssertSee("<ul>" +
		"<li>The title field is required.</li>" +
		"<li>The pages field is required.</li>" +
		"<li>The author field is required.</li>" +
		"<li>The blurb field is required.</li>" +
		"</ul>")
}

func TestAFragmentRendersOnlyItself(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))

	res := client.Get("/posts/create/form").AssertOK()
	if !strings.HasPrefix(res.Body, "<form") || !strings.HasSuffix(res.Body, "</form>") {
		t.Errorf("the fragment rendered %q", res.Body)
	}
}

func TestAViewThatFailsIsAServerError(t *testing.T) {
	client := laraveltest.New(t, viewApp(true))

	client.Get("/broken").AssertStatus(http.StatusInternalServerError).AssertSee(`no route is named &#34;nope&#34;`)
}

func TestErrorViewsReplaceTheBuiltInPage(t *testing.T) {
	client := laraveltest.New(t, viewApp(false))

	client.Get("/nothing-here").AssertNotFound().AssertSee("<h1>404: we lost that page</h1>")
	// A page for every client error, as errors/4xx.html is in Laravel.
	client.Get("/forbidden").AssertForbidden().AssertSee("<h1>Client error 403: Forbidden</h1>")
	client.Get("/fails").AssertStatus(http.StatusInternalServerError).
		AssertSee("<h1>Something broke 500: Server Error</h1><p>Server Error</p>")
	// A status the view returns nil for keeps the built-in page.
	client.Post("/about", nil).AssertStatus(http.StatusMethodNotAllowed).AssertSee("<title>Method Not Allowed</title>")
	// The 418 view fails, so the built-in page shows instead.
	client.Get("/teapot").AssertStatus(http.StatusTeapot).AssertDontSee("broken")
	// JSON clients keep JSON.
	client.GetJSON("/nothing-here").AssertNotFound().AssertJSON(map[string]any{"message": "Not Found"})
}

func TestViewsLoadTheViteBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "public", "build", ".vite"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	options := viewApp(false)

	client := laraveltest.New(t, options)
	client.Get("/assets").AssertOK().AssertSee("<!-- Vite manifest not found -->")
	if url, err := view.ViteAsset(client.Context(), "resources/images/logo.png"); url != "" || err != nil {
		t.Errorf("without a build, ViteAsset returned %q, %v, want no URL and no error", url, err)
	}

	manifest := `{"resources/js/app.tsx": {"file": "assets/app-4f2a.js"}, "resources/images/logo.png": {"file": "assets/logo-9c1b.png"}}`
	if err := os.WriteFile(filepath.Join(dir, "public", "build", ".vite", "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	// A new application, since outside debug mode the first answer is kept.
	client = laraveltest.New(t, options)
	client.Get("/assets").AssertOK().
		AssertSee(`<script type="module" src="/build/assets/app-4f2a.js"></script>`).
		AssertDontSee("EventSource")
	if url, err := view.ViteAsset(client.Context(), "resources/images/logo.png"); url != "/build/assets/logo-9c1b.png" || err != nil {
		t.Errorf("ViteAsset returned %q, %v, want the build's copy", url, err)
	}
	if _, err := view.ViteAsset(client.Context(), "resources/images/missing.png"); err == nil {
		t.Error("for a file the build doesn't have, ViteAsset returned no error")
	}
}

func TestPagesReloadWhenTheApplicationOrATemplTextChanges(t *testing.T) {
	base := t.TempDir()
	t.Setenv("TEMPL_DEV_MODE", "true")
	t.Setenv("TEMPL_DEV_MODE_ROOT", t.TempDir())
	if err := os.MkdirAll(filepath.Join(base, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "public", "hot"), []byte("http://localhost:5173"), 0o644); err != nil {
		t.Fatal(err)
	}
	views := filepath.Join(base, "resources", "views")
	if err := os.MkdirAll(views, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(views, "about.templ"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	text := runtime.GetDevModeTextFileName(filepath.Join(views, "about.templ"))
	t.Chdir(base)

	options := viewApp(true)
	options.Config.App.BasePath = base
	page := laraveltest.New(t, options).Get("/assets").AssertOK().AssertSee(`new EventSource("/_laravel/reload")`).Body
	_, rest, _ := strings.Cut(page, `let version = "`)
	rendered, _, _ := strings.Cut(rest, `"`)

	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(app)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/_laravel/reload", nil)
	res, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	events := bufio.NewReader(res.Body)
	next := func() string {
		for {
			line, err := events.ReadString('\n')
			if err != nil {
				t.Fatalf("reading the stream: %v", err)
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				return strings.TrimSpace(data)
			}
		}
	}

	if first := next(); first != rendered {
		t.Errorf("the stream's version is %q, want the page's %q", first, rendered)
	}
	if err := os.WriteFile(text, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed := next(); changed == rendered {
		t.Errorf("after templ changed a text, the stream sent the page's own version %q", changed)
	}

	// Outside debug mode there is no stream.
	laraveltest.New(t, viewApp(false)).Get("/_laravel/reload").AssertNotFound()
}

func TestAFormShowsAModelsValuesUntilItsSubmitted(t *testing.T) {
	client := laraveltest.New(t, viewApp(false)).WithHeader("Referer", "http://localhost/books/edit")

	client.Get("/books/edit").AssertOK().
		AssertSee(`<input name="pages" value="412">`).
		AssertSee(`<input name="notes" value="Long">`).
		AssertSee(`<option value="1">1</option><option value="2" selected>2</option><option value="3">3</option>`).
		AssertSee(`<input type="checkbox" name="published" value="1" checked>`).
		AssertSee(`value="go" checked><input type="checkbox" name="tags[]" value="php"><input type="checkbox" name="tags[]" value="rust">`)
	client.Get("/books/new").AssertOK().
		AssertSee(`<input name="notes" value="">`).
		AssertSee(`<option value="0" selected>0</option>`).
		AssertSee(`<input type="checkbox" name="published" value="1">`)

	client.Post("/books", url.Values{
		"pages":     {"9"},
		"notes":     {""},
		"rating":    {"3"},
		"published": {"0"},
		"tags[]":    {"php", "rust"},
	}).AssertRedirect("/books/edit")

	client.Get("/books/edit").AssertOK().
		AssertSee(`<input name="pages" value="9">`).
		AssertSee(`<input name="notes" value="">`).
		AssertSee(`<option value="2">2</option><option value="3" selected>3</option>`).
		AssertSee(`<input type="checkbox" name="published" value="1">`).
		AssertSee(`value="go"><input type="checkbox" name="tags[]" value="php" checked><input type="checkbox" name="tags[]" value="rust" checked>`)
}

// failures is a testing.TB that keeps the failures reported to it, to test
// assertions that should fail.
type failures struct {
	testing.TB
	reported []string
}

func (f *failures) Errorf(format string, args ...any) {
	f.reported = append(f.reported, fmt.Sprintf(format, args...))
}

func TestAssertRendersComparesTheViewAndItsData(t *testing.T) {
	client := laraveltest.New(t, viewApp(false)).WithHeader("Referer", "http://localhost/posts/create")

	// The view reads a user that middleware put on the context.
	client.Get("/about").AssertRenders(testviews.About())

	// The view reads the errors and input that the failed form flashed.
	client.Post("/posts", url.Values{"title": {"<b>"}})
	client.Get("/posts/create").AssertSee("at least 5 characters").AssertRenders(testviews.CreatePost(7))

	// A fragment is compared with the same fragment.
	client.Get("/posts/create/form").AssertRenders(testviews.CreatePost(7))

	failing := &failures{TB: t}
	other := laraveltest.New(failing, viewApp(false))
	other.Get("/posts/create").AssertRenders(testviews.CreatePost(8))
	other.Get("/about").AssertRenders(testviews.CreatePost(7))
	other.Get("/posts/7").AssertRenders(testviews.About())
	want := []string{"they differ at byte", "they differ at byte", "the response rendered no view"}
	if len(failing.reported) != len(want) {
		t.Fatalf("%d assertions failed, want %d: %q", len(failing.reported), len(want), failing.reported)
	}
	for i, text := range want {
		if !strings.Contains(failing.reported[i], text) {
			t.Errorf("failure %d is %q, want it to contain %q", i, failing.reported[i], text)
		}
	}
	if !strings.Contains(failing.reported[0], `want: ...`) || !strings.Contains(failing.reported[0], `posts/8`) {
		t.Errorf("the failure doesn't show where the views differ: %s", failing.reported[0])
	}
}
