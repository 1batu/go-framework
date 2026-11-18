# Views

- [Introduction](#introduction)
- [Creating and rendering views](#creating-and-rendering-views)
    - [Embedding views](#generating-views)
    - [Organizing views](#nested-view-directories)
    - [Determining if a view exists](#determining-if-a-view-exists)
    - [Rendering a view to a string](#rendering-a-view-to-a-string)
- [Passing data to views](#passing-data-to-views)
    - [Sharing data with all views](#sharing-data-with-all-views)
    - [Passing markup](#passing-markup)
- [Rendering fragments](#rendering-fragments)
- [Error pages](#error-pages)
- [Reloading and deploying views](#reloading-and-deploying-views)
- [Views from packages](#views-from-packages)
- [Testing views](#testing-views)

<a name="introduction"></a>
## Introduction

Building a whole HTML page as a string in a handler isn't practical. Views put your HTML in its own files, under `resources/views`, so your handlers only gather the data a page needs. Views are written with Go's [`html/template`](https://pkg.go.dev/html/template), which escapes each value for the place it appears, such as HTML text, an attribute, a URL, or a script. Here's a view that greets a user by name:

```html
<!-- resources/views/greeting.html -->

<html>
    <body>
        <h1>Hello, {{.}}</h1>
    </body>
</html>
```

This page covers creating views and giving them data. To learn the template syntax itself, such as layouts, components, and Laravel's helpers, see [Templates](templates.md). To give each page its own title, description, and social tags, see [Head metadata](head.md).

Many applications write their pages in React, Vue, or Svelte instead, as the skeleton does. [Inertia](inertia.md) renders those pages from your handlers, and uses one view, `resources/views/app.html`, as the HTML document around them.

<a name="creating-and-rendering-views"></a>
## Creating and rendering views

To create a view, place a file with the `.html` extension in `resources/views`. Its name is its path without the extension, so `resources/views/greeting.html` is `greeting`. Return it from a handler with `web.View`, and give it its data:

```go
package greetings

import "github.com/laravel/go-framework/web"

func Show(r *web.Request) *web.Response {
	return web.View("greeting", "James")
}
```

The view renders after your handler returns. If it fails, such as when a link names a route that doesn't exist or the view reads a field its data doesn't have, the response is a `500`, and in [debug mode](errors.md#debug-mode) the error page names the view and line. A view that doesn't exist fails the same way, so test each page, as [Testing views](#testing-views) shows.

For a page with no data of its own, you don't need a handler at all. In `routes/web.go`, `route.View` registers a route that renders a view:

```go
route.View("/about", "about", nil)
```

<a name="generating-views"></a>
### Embedding views

Your views compile into your application's binary. The skeleton's `resources/resources.go` embeds the `resources/views` directory, and `bootstrap/app.go` gives it to Laravel as the `Views` option:

```go
// resources/resources.go
package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

var Views, _ = fs.Sub(files, "views")
```

```go
// bootstrap/app.go
Views: resources.Views,
```

There's nothing to generate. Laravel parses every view when the application starts, so a view with a syntax error, or one that calls a function no one defined, stops the application with an error that names the file.

<a name="nested-view-directories"></a>
### Organizing views

As an application grows, group its views in subdirectories, such as `resources/views/admin`. A view in a subdirectory is named with dots for slashes, so `resources/views/admin/dashboard.html` is `admin.dashboard`. Return it as `web.View("admin.dashboard", stats)`, and include one from any view the same way, as in `{{template "admin.sidebar" .}}`. Since dots stand for directories, keep them out of file names. When two files get one name, such as `admin/v2.html` and `admin.v2.html`, the application fails to start.

<a name="determining-if-a-view-exists"></a>
### Determining if a view exists

Sometimes a page has a view of its own for some records and a shared one for the rest, such as a pricing page with a custom layout for a few plans. To check whether a view exists, call `view.Exists` with the view's name. It finds your own views and those of [packages](#views-from-packages):

```go
name := "plans." + plan.Slug
if !view.Exists(r, name) {
	name = "plans.default"
}

return web.View(name, plan)
```

<a name="rendering-a-view-to-a-string"></a>
### Rendering a view to a string

Sometimes you need a view's HTML rather than a response, such as to save a copy of a monthly report. `view.Render` renders a view and returns its HTML as bytes. In a handler, pass `r`, and the view's helpers read the request:

```go
html, err := view.Render(r, "reports.summary", report)
if err != nil {
	return web.Fail(err)
}
```

A job or a command passes the `ctx` it received. The view may still build links with `route`, which roots them at `APP_URL`, read `config`, and call `vite` and `vendorAsset`. The helpers that read the request, such as `csrfField`, `auth`, and `head`, fail the render there, and [Laravel's helpers](templates.md#laravels-helpers) lists them all. Your site's layout usually calls `head`, so a page that extends it fails there too. To save a copy of a page from a command, put the report in a view of its own, such as `reports.summary`, and include it in the page's `content` block and in a layout for the copy that calls none of those helpers:

```html
<!-- resources/views/reports/print.html -->

<!DOCTYPE html>
<html lang="en">
    <head><title>{{.Title}}</title></head>
    <body>{{template "reports.summary" .}}</body>
</html>
```

```go
html, err := view.Render(ctx, "reports.print", report)
```

<a name="passing-data-to-views"></a>
## Passing data to views

A view takes one value, which it calls `.`. For a page that shows more than one thing, pass a struct, so the view reads each by its field's name. This handler's view takes the users and a title:

```go
package users

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type IndexPage struct {
	Title string
	Users []models.User
}

func Index(r *web.Request) *web.Response {
	users, err := model.Query[models.User]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View("users.index", IndexPage{Title: "Users", Users: users})
}
```

```html
<!-- resources/views/users/index.html -->

<h1>{{.Title}}</h1>

<ul>
    {{range .Users}}
        <li>{{.Name}}</li>
    {{end}}
</ul>
```

The view reads only exported fields and methods, so name them with a capital letter. A field the struct doesn't have fails the render, while a key a map doesn't have renders nothing.

Laravel's [helpers](templates.md#laravels-helpers), such as `csrfField` and `old`, work in every view without data, so you don't pass the CSRF token or the old input yourself.

<a name="sharing-data-with-all-views"></a>
### Sharing data with all views

Some data belongs on every page, such as the team the user is working in, which your layout's navigation shows. Rather than pass it to each view, put it on the request's context in a [middleware](middleware.md), and give your views a function that reads it. A small package of your own keeps the context key and the function that reads it together:

```go
package shared

import (
	"context"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type teamKey struct{}

// Team returns the team that ShareTeam found, or nil.
func Team(ctx context.Context) *models.Team {
	team, _ := ctx.Value(teamKey{}).(*models.Team)

	return team
}

// ShareTeam makes the team whose ID the session holds available to every
// view.
func ShareTeam(r *web.Request, next web.Next) *web.Response {
	id, ok := session.Value[int64](r.Session(), "team_id")
	if !ok {
		return next(r)
	}

	team, err := model.Find[models.Team](r, id)
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(context.WithValue(r.Context(), teamKey{}, &team)))
}
```

Add the middleware to the web group in `bootstrap/app.go`, with `m.Web.Append(web.MiddlewareFunc(shared.ShareTeam))`. Then give your views a `team` function in `ViewFuncs`, which receives the context of each render:

```go
// bootstrap/app.go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{"team": func() *models.Team { return shared.Team(ctx) }}
},
```

Any view may then read the team:

```html
{{with team}}<span>{{.Name}}</span>{{end}}
```

You don't need a middleware for the logged-in user. `{{user}}` returns it in any view, or nothing for a guest. For your application's name, URL, and other settings, `config` returns its [configuration](configuration.md), as in `{{config.App.Name}}`.

<a name="passing-markup"></a>
### Passing markup

A view escapes every string it displays, so HTML your handler builds would show up as text. To display markup as it is, such as a post's body rendered from Markdown, pass it to the view as a `template.HTML`. Here, `renderMarkdown` is your own function that converts the post's body with the Markdown library you choose:

```go
return web.View("posts.show", ShowPage{Post: post, Body: template.HTML(renderMarkdown(post))})
```

```html
<h1>{{.Post.Title}}</h1>
<article>
    {{.Body}}
</article>
```

> [!WARNING]
> Never convert text a user typed to `template.HTML` without escaping or sanitizing it first. Its HTML would reach the page as it is and could run scripts in your users' browsers.

<a name="rendering-fragments"></a>
## Rendering fragments

A page that updates part of itself, such as with [htmx](https://htmx.org), asks the server for one piece of HTML rather than the whole page. Write that piece as a block of its own in the view:

```html
<!-- resources/views/posts/create.html -->

{{template "layout" .}}

{{define "content"}}{{template "form" .}}{{end}}

{{define "form"}}
<form method="POST" action="/posts" hx-post="/posts" hx-swap="outerHTML">
    {{csrfField}}
    <input name="title" value="{{old "title" .}}">
    {{with error "title"}}<p class="error">{{.}}</p>{{end}}
    ...
</form>
{{end}}
```

Then render only that block with `Fragment`:

```go
return web.View("posts.create", "").Fragment("form")
```

The full page and the fragment come from the same view, so they always match. To decide per request, such as when htmx sends its `HX-Request` header, call `Fragment` in an `if`.

When a form that htmx swaps in place fails [validation](validation.md), send the form back with its errors instead of redirecting. Catch the validation error with `errors.AsType`, and give it to the view with `WithErrors`. `error` and `errors` then show these errors in place of the ones the session flashed:

```go
package posts

import (
	"errors"
	"net/http"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type StorePost struct {
	Title string `json:"title"`
}

func (StorePost) Rules() validation.Rules {
	return validation.Rules{"title": {rule.Required, rule.Max(255)}}
}

func Store(r *web.Request) *web.Response {
	var form StorePost
	if err := r.Validate(&form); err != nil {
		invalid, ok := errors.AsType[*web.InputError](err)
		if !ok {
			return web.Fail(err)
		}

		return web.View("posts.create", form.Title).Fragment("form").WithErrors(invalid).
			WithStatus(http.StatusUnprocessableEntity)
	}

	// Store the post...

	return web.Redirect("/posts")
}
```

Nothing is flashed this time, so `old` has no old input to show. Pass what the user typed to the view, as with `form.Title` here, and the view gives it to `old` as the default. htmx swaps a `422` response only when you [configure it to](https://htmx.org/docs/#response-handling).

<a name="error-pages"></a>
## Error pages

To show your own page for an error, add a view for its status in `resources/views/errors`, such as `errors/404.html`. For every other status of a class, add `errors/4xx.html` or `errors/5xx.html`. The view receives a `web.ErrorPage` with the `Status`, its `Title`, such as "Not Found", and the `Message` for the visitor:

```html
<!-- resources/views/errors/404.html -->

{{template "layout" .}}

{{define "content"}}<h1>Sorry, we couldn't find that page.</h1>{{end}}
```

```html
<!-- resources/views/errors/4xx.html -->

{{template "layout" .}}

{{define "content"}}<h1>{{.Status}}: {{.Message}}</h1>{{end}}
```

A status without a view of its own or of its class keeps Laravel's built-in page, and so does a status whose view fails to render. A request that expects JSON still receives JSON, and in debug mode a server error still shows Laravel's debug page, so you see what went wrong. When the [Inertia middleware](inertia.md#error-pages) names an error page, that page takes the place of these views on the routes it runs on.

<a name="reloading-and-deploying-views"></a>
## Reloading and deploying views

In debug mode, Laravel reads your views from `resources/views` on disk, and reads them again when one changes. While `npm run dev` runs, saving a view reloads the page in your browser, without restarting the application. An edit to a `.go` file or `.env` restarts the application first.

Outside debug mode, Laravel uses the views embedded in your binary, so a deploy needs no `resources/views` directory, and there's no view cache to warm or clear.

<a name="views-from-packages"></a>
## Views from packages

A [package](packages.md#views) ships its views in a namespace of its own, and its handlers render them by the namespace and name, as in `web.View("inspire::quote", quote)`. Laravel's own views work the same way, such as its [mail components](mail.md#mail-components) in the `mail` namespace.

To change one of a package's views, put your own file with the same name in `resources/views/vendor/<namespace>`, such as `resources/views/vendor/inspire/quote.html`. Your file replaces that view everywhere, and the package's other views stay as they are. `vendor:publish` copies a namespace's views there for you to edit, as in `go run . vendor:publish inspire quote`. The application fails to start when a file in `vendor` doesn't replace one of the namespace's views.

<a name="testing-views"></a>
## Testing views

Test a view by requesting the page and checking what it shows:

```go
package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheGreetingShowsTheName(t *testing.T) {
	client := tests.New(t)

	client.Get("/greeting").AssertOK().AssertSee("Hello, James")
}
```

`AssertSee` finds text whether you write it as it is or as the view escapes it, so `AssertSee("Tom & Jerry")` matches `Tom &amp; Jerry` in the HTML.

To check that a handler rendered the right view with the right data, pass `AssertRenders` the view's name and the data you expect. Laravel renders it with the response's request and session and compares the HTML:

```go
func TestTheGreetingGreetsJames(t *testing.T) {
	client := tests.New(t)

	client.Get("/greeting").AssertOK().AssertRenders("greeting", "James")
}
```

When the two differ, the failure shows where. A response that rendered a [fragment](#rendering-fragments) is compared with the same fragment of the view you name.

To check the view's name and one value of its data, without the rest of the page, use `AssertViewIs` and `AssertViewHas`. The path reads the data as the view does, with a map's key, a struct's field, or a list's index:

```go
client.Get("/posts").AssertOK().
	AssertViewIs("posts.index").
	AssertViewHas("Posts.0.Title", "Hello").
	AssertViewWhere("Posts", func(posts []models.Post) bool { return len(posts) == 3 }).
	AssertViewMissing("Drafts")
```

A view's mistakes, such as a field it doesn't have, show up only when it renders, so request each page in a test, with data that takes each `if` and `range` the view has.
