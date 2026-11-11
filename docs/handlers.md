# Handlers

- [Introduction](#introduction)
- [Writing handlers](#writing-handlers)
    - [Basic handlers](#basic-handlers)
    - [Handlers and routes](#handlers-and-routes)
    - [Returning errors](#returning-errors)
- [Handlers with dependencies](#handlers-with-dependencies)
- [Standard handlers](#standard-handlers)

<a name="introduction"></a>
## Introduction

Instead of writing all of your request handling as function literals in your route files, you may organize it in handlers. A handler is a function that takes a request and returns a response, and related handlers live together in a package. For example, a `users` package might hold the handlers that list, show, and create users. The application skeleton keeps these packages in `handlers/`.

<a name="writing-handlers"></a>
## Writing handlers

<a name="basic-handlers"></a>
### Basic handlers

A handler reads what it needs from the [request](requests.md) and returns a [response](responses.md). When something fails, it returns `web.Fail(err)`. Here's a `posts` package that lists posts, shows one, and updates its title from a form, with the `Post` [model](models.md):

```go
// handlers/posts/posts.go
package posts

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	posts, err := model.Query[models.Post](r.DB()).Latest("created_at").Get(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}

func Show(r *web.Request) *web.Response {
	post, err := model.Find[models.Post](r.Context(), r.DB(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}

func Update(r *web.Request) *web.Response {
	post, err := model.Find[models.Post](r.Context(), r.DB(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	var input struct {
		Title string `json:"title"`
	}
	if err := r.Bind(&input); err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r.Context(), r.DB(), &post, db.Values{"title": input.Title}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

`Show` reads the post's ID from the [route's parameter](routing.md#route-parameters), and `model.Find` answers with a `404` when no post has it. `Update` [binds the request's input](requests.md#binding-input-to-a-struct) to a struct, saves the new title, and redirects to the post's page.

Every handler has the same signature, `func(r *web.Request) *web.Response`. The request embeds Go's `*http.Request`, so `r.Context()`, `r.Header`, `r.URL`, and `r.PathValue` are the standard ones. Pass `r.Context()` to anything that waits, such as a query, so the work stops [when the request ends](context.md#when-a-request-ends).

<a name="handlers-and-routes"></a>
### Handlers and routes

A route file imports the package and passes its functions to the router:

```go
// routes/web.go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"

	"app/handlers/posts"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/posts", posts.Index).Name("posts.index")
	route.Get("/posts/{post}", posts.Show).Name("posts.show")
	route.Put("/posts/{post}", posts.Update).Name("posts.update")
}
```

Name each package for what it handles, in the plural, and each function for its action, so a route reads `posts.Show` and `orders.Store`. When a package holds the conventional seven actions, [`route.Resource`](routing.md#resource-routes) registers them together.

<a name="returning-errors"></a>
### Returning errors

When something goes wrong, pass the error to `web.Fail` and return the response it makes. Laravel turns the error into a page or JSON, logs it when it's a server error, and shows the details only in [debug mode](errors.md#debug-mode). An error that Laravel doesn't recognize becomes a `500`.

To answer with another status, use `web.Abort` with a status code, or `web.Abortf` to add a message for the visitor. This `Show` hides posts that haven't been published yet:

```go
import (
	"net/http"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	post, err := model.Find[models.Post](r.Context(), r.DB(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	if post.PublishedAt == nil {
		return web.Abort(http.StatusNotFound)
	}

	return web.JSON(post)
}
```

Your own error types may choose their status too, which saves the same check in every handler. The [error handling guide](errors.md) shows how.

<a name="handlers-with-dependencies"></a>
## Handlers with dependencies

Many handlers need something that outlives a request, such as a payment provider's client or a search index. Laravel has no registry to fetch these from. Instead, the code that starts your application builds them and hands them to the handlers that use them.

Give the handlers a struct that holds their dependencies, and make each handler a method:

```go
// handlers/invoices/invoices.go
package invoices

import (
	"github.com/laravel/go-framework/web"

	"app/billing"
)

// Handlers answers the invoice routes.
type Handlers struct {
	Billing *billing.Client
}

func (h Handlers) Index(r *web.Request) *web.Response {
	invoices, err := h.Billing.Invoices(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(invoices)
}
```

A method of a value is a function with the handler's signature, so the route file takes the dependencies and registers `h.Index` as it would any handler. Change `Web` from the function that registers routes into a function that returns one:

```go
// routes/web.go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"

	"app/billing"
	"app/handlers/invoices"
)

func Web(client *billing.Client) func(route *routing.Router, cfg *config.Config) {
	return func(route *routing.Router, cfg *config.Config) {
		h := invoices.Handlers{Billing: client}

		route.Get("/invoices", h.Index).Name("invoices.index")
	}
}
```

`bootstrap.Options` passes the client through, and `main.go` builds it from [your application's settings](configuration.md#your-own-settings):

```go
// bootstrap/app.go
func Options(client *billing.Client) laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web(client),
			API:    routes.API,
			Health: "/up",
		},
	}
}
```

Your tests call the same function with a client made for the test, so nothing global has to be swapped and restored. The testing guide shows a test that [replaces a dependency](testing.md#replacing-dependencies) this way.

When an application has many dependencies, collect them in one struct, pass that struct to `Options`, and let each route file pick out what its handlers need.

A value that belongs to one request, such as the signed-in user, isn't a dependency. Middleware works those out and puts them in the [request's context](context.md#adding-values-of-your-own).

<a name="standard-handlers"></a>
## Standard handlers

Go's ecosystem is written for `net/http`, and much of it comes as an `http.Handler`: a metrics endpoint, the profiler, a reverse proxy. `route.Handle` mounts one on a path, for every method:

```go
import (
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Handle("/metrics", promhttp.Handler())
}
```

The route still runs its middleware, so you may put a standard handler behind a middleware that checks for a signed-in visitor. The handler reads the request's body itself, and Laravel leaves the body alone for it.

To mount a standard handler for one method, such as the `webhook` handler that a payment provider's library gives you, start the pattern with the method, as an `http.ServeMux` pattern does:

```go
route.Handle("POST /webhooks/stripe", webhook)
```

Use `route.Handle` rather than `route.Post` for a standard handler, because a `route.Post` route reads a form's body before its handler runs. To use standard middleware, see [standard middleware](middleware.md#standard-middleware).

Your application is itself an `http.Handler`, so you may serve the value that `laravel.New` returns with your own `http.Server`, or mount it inside a larger program.
