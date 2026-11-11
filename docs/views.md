# Views

- [Introduction](#introduction)
- [Creating and rendering views](#creating-and-rendering-views)
    - [Nested view directories](#nested-view-directories)
- [Passing data to views](#passing-data-to-views)
- [Rendering fragments](#rendering-fragments)
- [Error pages](#error-pages)
- [Reloading and deploying views](#reloading-and-deploying-views)
- [Other template engines](#other-template-engines)
- [Testing views](#testing-views)

<a name="introduction"></a>
## Introduction

Building a whole HTML page as a string in a handler isn't practical. Views put your HTML in its own files, under `resources/views`, so your handlers only gather the data a page needs. Views are written with Go's [`html/template`](https://pkg.go.dev/html/template) package, which escapes every value it displays for the place it appears, such as HTML text, an attribute, or a script. Here's a view that greets a user by name:

```html
<!-- resources/views/greeting.html -->

<html>
    <body>
        <h1>Hello, {{.name}}</h1>
    </body>
</html>
```

This page covers creating views and giving them data. To learn the template syntax itself, such as layouts, loops, and Laravel's helpers, see [Templates](templates.md).

Many applications write their pages in React, Vue, or Svelte instead, as the skeleton does. [Inertia](inertia.md) renders those pages from your handlers, and uses one view, `app.html`, as the HTML document around them.

<a name="creating-and-rendering-views"></a>
## Creating and rendering views

To create a view, place a file with the `.html` extension in `resources/views`. Then return it from a handler with `web.View`:

```go
package greetings

import "github.com/laravel/go-framework/web"

func Show(r *web.Request) *web.Response {
	return web.View("greeting", map[string]any{"name": "James"})
}
```

The first argument is the view's name, which is its path in `resources/views` without the extension. The second is the data the view displays, which [Passing data to views](#passing-data-to-views) describes. Pass `nil` for a view that needs no data.

The view renders right after your handler returns. If the view doesn't exist or fails to render, the response is a `500`, and in [debug mode](errors.md#debug-mode) the error page says why.

For a page with no data of its own, you don't need a handler at all. `route.View` registers a route that renders a view:

```go
route.View("/about", "about")
```

<a name="nested-view-directories"></a>
### Nested view directories

Views may live in subdirectories of `resources/views`. Use dots to name them, so `resources/views/admin/profile.html` is `admin.profile`:

```go
return web.View("admin.profile", map[string]any{"name": "Taylor"})
```

Views refer to each other by the same names, as in `{{template "layouts.app" .}}`.

A [package's](packages.md#views) view names start with its namespace and two colons, so `inspire::quote` is the package's `quote.html`. To customize one of a package's views, put your own version in `resources/views/vendor/inspire/quote.html`. Laravel checks that directory first.

<a name="passing-data-to-views"></a>
## Passing data to views

A view's data is any Go value. A map gives each key to the view as a field, so this handler's view may loop over `.users` and display `{{.title}}`:

```go
package users

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	users, err := model.Query[models.User](r.DB()).OrderBy("name").Get(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.View("users.index", map[string]any{"users": users, "title": "Users"})
}
```

A struct works too, and the view reads its exported fields, such as `{{.Title}}`. A struct catches a misspelled field when the view renders, while a map displays a missing key as nothing.

Laravel's [helpers](templates.md#laravels-helpers), such as `csrfField` and `old`, work in every view, so you don't pass the CSRF token or the old input yourself.

<a name="rendering-fragments"></a>
## Rendering fragments

A page that updates part of itself, such as with [htmx](https://htmx.org), asks the server for one piece of HTML rather than the whole page. Wrap that piece in a `{{block}}` in the view:

```html
<!-- resources/views/posts/create.html -->

{{template "layouts.app" .}}

{{define "content"}}
    {{block "form" .}}
        <form method="POST" action="/posts" hx-post="/posts" hx-swap="outerHTML">
            ...
        </form>
    {{end}}
{{end}}
```

Then render only that block with `Fragment`:

```go
return web.View("posts.create", data).Fragment("form")
```

The full page and the fragment come from the same file, so they can't drift apart.

<a name="error-pages"></a>
## Error pages

To show your own page for an error status, create a view named for the status in `resources/views/errors`, such as `errors/404.html` or `errors/500.html`. The view receives the `status`, its `title`, such as "Not Found", and the error's `message`:

```html
<!-- resources/views/errors/404.html -->

{{template "layouts.app" .}}

{{define "content"}}
    <h1>{{.status}}: {{.title}}</h1>
    <p>Sorry, we couldn't find that page.</p>
{{end}}
```

A request that expects JSON still receives JSON, and in debug mode a server error still shows Laravel's debug page, so you see what went wrong. If your error view fails to render, Laravel logs why and shows its built-in page. On routes that run the [Inertia middleware](inertia.md#error-pages), an Inertia error page takes the place of these views.

<a name="reloading-and-deploying-views"></a>
## Reloading and deploying views

In debug mode, Laravel reads a view again on every request, so an edit shows when you reload the page. Outside debug mode, it reads each view once, so restart your application after you deploy new views.

Laravel reads views from the `resources/views` directory in your application's [base path](configuration.md#the-base-path), which must be on disk where you deploy. To ship a single binary instead, embed the views and pass them to the `Views` option in `bootstrap/app.go`:

```go
package bootstrap

import (
	"embed"
	"io/fs"

	laravel "github.com/laravel/go-framework"

	"app/routes"
)

//go:embed all:views
var embedded embed.FS

func Options() laravel.Options {
	views, err := fs.Sub(embedded, "views")
	if err != nil {
		panic(err)
	}

	return laravel.Options{
		Routes: laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
		Views:  views,
	}
}
```

A `//go:embed` directive only reaches files in its own package's directory or below, so this example keeps the views in `bootstrap/views`.

<a name="other-template-engines"></a>
## Other template engines

A handler may return any component with a `Render(ctx context.Context, w io.Writer) error` method, such as one written with [templ](https://templ.guide), through `web.Component`. The component renders with the request's context right after your handler returns, as a view does:

```go
func Show(r *web.Request) *web.Response {
	return web.Component(components.Greeting("Taylor"))
}
```

<a name="testing-views"></a>
## Testing views

Test a view by requesting the page and checking what it shows:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestTheGreetingShowsTheName(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Get("/greeting").AssertOK().AssertSee("Hello, James")
}
```

`AssertSee` finds text whether you write it as it is or as the view escapes it, so `AssertSee("Tom & Jerry")` matches `Tom &amp; Jerry` in the HTML.
