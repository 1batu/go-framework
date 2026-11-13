# Views

- [Introduction](#introduction)
- [Creating and rendering views](#creating-and-rendering-views)
    - [Generating views](#generating-views)
    - [Organizing views](#nested-view-directories)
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

Building a whole HTML page as a string in a handler isn't practical. Views put your HTML in its own files, under `resources/views`, so your handlers only gather the data a page needs. Views are components written with [templ](https://templ.guide), which compiles each view to a Go function. The compiler checks every value a view displays, and templ escapes each value for the place it appears, such as HTML text, an attribute, or a URL. Here's a view that greets a user by name:

```templ
// resources/views/greeting.templ

package views

templ Greeting(name string) {
	<html>
		<body>
			<h1>Hello, { name }</h1>
		</body>
	</html>
}
```

This page covers creating views and giving them data. To learn the template syntax itself, such as layouts, components, and Laravel's helpers, see [Templates](templates.md). To give each page its own title, description, and social tags, see [Head metadata](head.md).

Many applications write their pages in React, Vue, or Svelte instead, as the skeleton does. [Inertia](inertia.md) renders those pages from your handlers, and uses one view, `views.App`, as the HTML document around them.

<a name="creating-and-rendering-views"></a>
## Creating and rendering views

To create a view, place a file with the `.templ` extension in `resources/views`, which is the Go package `app/resources/views`. Each `templ` declaration in it is a view. Return one from a handler with `web.View`:

```go
package greetings

import (
	"github.com/laravel/go-framework/web"

	"app/resources/views"
)

func Show(r *web.Request) *web.Response {
	return web.View(views.Greeting("James"))
}
```

A view is a function call, so the compiler tells you when a view doesn't exist or you pass it the wrong data. The view renders after your handler returns. If it fails, such as when a link names a route that doesn't exist, the response is a `500`, and in [debug mode](errors.md#debug-mode) the error page names the `.templ` file and line.

For a page with no data of its own, you don't need a handler at all. In `routes/web.go`, `route.View` registers a route that renders a view:

```go
route.View("/about", views.About())
```

<a name="generating-views"></a>
### Generating views

templ turns each `resources/views/greeting.templ` into Go code beside it, in `greeting_templ.go`. While `npm run dev` runs, templ regenerates a view each time you save it. Otherwise, regenerate your views with `go generate`, which runs the templ version in your `go.mod`:

```shell
go generate ./...
```

Commit the generated `_templ.go` files with your views, so `go build` and `go test` work in a fresh checkout.

templ's [editor support](https://templ.guide/developer-tools/ide-support) adds highlighting, completion, and formatting for `.templ` files to VS Code, GoLand, Neovim, and other editors.

<a name="nested-view-directories"></a>
### Organizing views

Every `.templ` file in `resources/views` belongs to the `views` package, so a view in one file may use a view from another. As an application grows, you may give an area of it a package of its own in a subdirectory, such as `resources/views/admin`. A handler imports it like any other package:

```go
package admin

import (
	"github.com/laravel/go-framework/web"

	adminviews "app/resources/views/admin"
)

func Dashboard(r *web.Request) *web.Response {
	return web.View(adminviews.Dashboard())
}
```

A subdirectory is a separate Go package, so start each of its files with its own `package admin` line. A view in `admin` reaches the shared views, such as your layout, by importing `app/resources/views`, so start the names of views that other packages use with a capital letter.

<a name="rendering-a-view-to-a-string"></a>
### Rendering a view to a string

Sometimes you need a view's HTML rather than a response, such as to save a copy of a monthly report. In a handler, `r.RenderView` renders a view with the request's helpers and returns its HTML as bytes:

```go
html, err := r.RenderView(views.Summary("October", 42))
if err != nil {
	return web.Fail(err)
}
```

A job or a command has no request, so render the view with templ's own `Render` method and the `ctx` it received, as in `views.Summary("October", 42).Render(ctx, &buffer)`. The view may still build links with `urls.Route`, which roots them at `APP_URL`, and read `config.From(ctx)`. The `view` package's helpers, such as `view.CSRFField`, need a request and panic there.

<a name="passing-data-to-views"></a>
## Passing data to views

A view takes its data as parameters, as any Go function does. This handler's view takes the users and a title:

```go
package users

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/resources/views"
)

func Index(r *web.Request) *web.Response {
	users, err := model.Query[models.User]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.View(views.UsersIndex("Users", users))
}
```

```templ
// resources/views/users.templ

package views

import "app/models"

templ UsersIndex(title string, users []models.User) {
	<h1>{ title }</h1>

	<ul>
		for _, user := range users {
			<li>{ user.Name }</li>
		}
	</ul>
}
```

When a view needs many values, pass a struct, so each call names the fields it sets.

Laravel's [helpers](templates.md#laravels-helpers), such as `view.CSRFField` and `view.Old`, work in every view without parameters, so you don't pass the CSRF token or the old input yourself.

<a name="sharing-data-with-all-views"></a>
### Sharing data with all views

Some data belongs on every page, such as the team the user is working in, which your layout's navigation shows. Rather than pass it to each view, put it on the request's context in a [middleware](middleware.md), and read it from the context that templ gives every view as `ctx`. A small package of your own keeps the context key and the function that reads it together:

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

Add the middleware to the web group in `bootstrap/app.go`, with `m.Web.Append(web.MiddlewareFunc(shared.ShareTeam))`. Then any view may read the team:

```templ
if team := shared.Team(ctx); team != nil {
	<span>{ team.Name }</span>
}
```

You don't need a middleware for the logged-in user. `auth.User[models.User](ctx)` [returns it](authentication.md#retrieving-the-logged-in-user) in any view, or `nil` for a guest.

For your application's name, URL, and other settings, `config.From(ctx)` returns its [configuration](configuration.md), as in `{ config.From(ctx).App.Name }`.

<a name="passing-markup"></a>
### Passing markup

templ escapes every string it displays, so HTML your handler builds would show up as text. To display markup as it is, such as a post's body rendered from Markdown, pass it to the view as a `templ.Component` made with `templ.Raw`, and render it with `@`. Here, `renderMarkdown` is your own function that converts the post's body with the Markdown library you choose:

```go
body := templ.Raw(renderMarkdown(post))

return web.View(views.PostsShow(post, body))
```

```templ
templ PostsShow(post models.Post, body templ.Component) {
	<h1>{ post.Title }</h1>
	<article>
		@body
	</article>
}
```

> [!WARNING]
> Never pass text a user typed to `templ.Raw` without escaping or sanitizing it first. Its HTML would reach the page as it is and could run scripts in your users' browsers.

<a name="rendering-fragments"></a>
## Rendering fragments

A page that updates part of itself, such as with [htmx](https://htmx.org), asks the server for one piece of HTML rather than the whole page. Mark that piece with `@templ.Fragment` in the view:

```templ
templ PostsCreate(title string) {
	@Layout("New post") {
		@templ.Fragment("form") {
			<form method="POST" action="/posts" hx-post="/posts" hx-swap="outerHTML">
				@view.CSRFField()
				<input name="title" value={ view.Old(ctx, "title", title) }/>
				if message := view.Error(ctx, "title"); message != "" {
					<p class="error">{ message }</p>
				}
				...
			</form>
		}
	}
}
```

Then render only that piece with `Fragment`:

```go
return web.View(views.PostsCreate("")).Fragment("form")
```

The full page and the fragment come from the same view, so they always match. To decide per request, such as when htmx sends its `HX-Request` header, call `Fragment` in an `if`.

When a form that htmx swaps in place fails [validation](validation.md), send the form back with its errors instead of redirecting. Catch the validation error with `errors.AsType`, and give it to the view with `WithErrors`. `view.Error` and `view.Errors` then show these errors in place of the ones the session flashed:

```go
package posts

import (
	"errors"
	"net/http"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/resources/views"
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

		return web.View(views.PostsCreate(form.Title)).Fragment("form").WithErrors(invalid).
			WithStatus(http.StatusUnprocessableEntity)
	}

	// Store the post...

	return web.Redirect("/posts")
}
```

Nothing is flashed this time, so `view.Old` has no old input to show. Pass what the user typed to the view, as with `form.Title` here, and the view gives it to `view.Old` as the default. htmx swaps a `422` response only when you [configure it to](https://htmx.org/docs/#response-handling).

<a name="error-pages"></a>
## Error pages

To show your own page for an error, give the `Errors` option in `bootstrap/app.go` a `View` function. It receives a `web.ErrorPage` with the `Status`, its `Title`, such as "Not Found", and the `Message` for the visitor, and returns the view to show:

```go
Errors: web.Errors{View: views.Error},
```

```templ
// resources/views/errors.templ

package views

import "github.com/laravel/go-framework/web"

func Error(page web.ErrorPage) templ.Component {
	switch {
	case page.Status == 404:
		return notFound()
	case page.Status >= 500:
		return serverError(page)
	default:
		return clientError(page)
	}
}

templ notFound() {
	@Layout("Not Found") {
		<h1>Sorry, we couldn't find that page.</h1>
	}
}

templ clientError(page web.ErrorPage) {
	@Layout(page.Title) {
		<h1>{ page.Status }: { page.Message }</h1>
	}
}

templ serverError(page web.ErrorPage) {
	@Layout("Server Error") {
		<h1>Something went wrong on our end.</h1>
	}
}
```

A `switch` on the status gives one page to a single status and another to a whole class of them, as `default` does here for every other client error. Return `nil` to keep Laravel's built-in page for a status.

A request that expects JSON still receives JSON, and in debug mode a server error still shows Laravel's debug page, so you see what went wrong. When the [Inertia middleware](inertia.md#error-pages) names an error page, that page takes the place of these views on the routes it runs on.

<a name="reloading-and-deploying-views"></a>
## Reloading and deploying views

While `npm run dev` runs, saving a view regenerates it and reloads the page in your browser. An edit to a view's text and markup shows without a restart. An edit to a view's Go code, such as its parameters or a `{ }` expression, or to any other `.go` file or `.env`, restarts the application first.

Your views are Go code, so `go build` compiles them into your application's binary. A deploy needs no `resources/views` directory, and there's no view cache to warm or clear.

<a name="views-from-packages"></a>
## Views from packages

A [package](packages.md#views) ships its views as templ components, which it exports like any other Go function. The package renders them with `web.View`, and they may call every one of Laravel's helpers. To show a package's page in your application's own design, pass your own view to the package's options, as the package's documentation describes.

<a name="testing-views"></a>
## Testing views

Test a view by requesting the page and checking what it shows:

```go
package routes_test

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

To check that a handler rendered the right view with the right data, pass `AssertRenders` the view you expect, called as the handler should call it. Laravel renders it with the response's request and session and compares the HTML, so the test also imports `app/resources/views`:

```go
func TestTheGreetingGreetsJames(t *testing.T) {
	client := tests.New(t)

	client.Get("/greeting").AssertOK().AssertRenders(views.Greeting("James"))
}
```

When the two differ, the failure shows where. A response that rendered a [fragment](#rendering-fragments) is compared with the same fragment of the view you pass.
