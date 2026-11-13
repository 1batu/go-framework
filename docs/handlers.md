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
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type UpdatePost struct {
	Title string `json:"title"`
}

func (UpdatePost) Rules() validation.Rules {
	return validation.Rules{
		"title": {rule.Required, rule.Max(255)},
	}
}

func Index(r *web.Request) *web.Response {
	posts, err := model.Query[models.Post]().Latest("created_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}

func Update(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	var form UpdatePost
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r, &post, db.Values{"title": form.Title}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

`Show` reads the post's ID from the [route's parameter](routing.md#route-parameters), and `model.FromRoute` answers with a `404` when no post has it. `Update` [validates](validation.md) the request's input into an `UpdatePost`, saves the new title, and redirects to the post's page. When the title is missing or too long, `web.Fail` sends the visitor back to the form with the errors.

Every handler has the same signature, `func(r *web.Request) *web.Response`. The request embeds Go's `*http.Request`, so `r.Header`, `r.URL`, and `r.PathValue` are the standard ones. The request is also a [context](context.md), so pass `r` to anything that waits, such as a query, and the work stops [when the request ends](context.md#when-a-request-ends).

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

A handler doesn't choose its own middleware. To require a signed-in user for some of a package's handlers, add [`auth.Authenticate`](middleware.md#assigning-middleware-to-routes) where the route file registers them.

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
	post, err := model.FromRoute[models.Post](r, "post")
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

Many handlers need something that outlives a request, such as a payment provider's client or a search index. These are your application's [services](structure.md#the-services-directory). Laravel builds them from [your settings](configuration.md#your-own-settings) when the application starts, and a handler reaches them with `services.From(r)`:

```go
// handlers/invoices/invoices.go
package invoices

import (
	"github.com/laravel/go-framework/web"

	"app/services"
)

func Index(r *web.Request) *web.Response {
	invoices, err := services.From(r).Billing.Invoices(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(invoices)
}
```

The route file registers `invoices.Index` as it would any handler. Middleware reaches the services the same way, from the request it receives.

The services belong to the application that the request's context carries, so each application your tests build has its own. A function your handler calls takes a `ctx context.Context` and reaches them with `services.From(ctx)`, so it works from a job or a command too. A test builds the same services and replaces only the client it needs to, with nothing to swap back afterwards. The testing guide shows a test that [replaces a dependency](testing.md#replacing-dependencies) this way.

A package's services come from the package instead, such as `inspire.From(r)`, as [Package services](packages.md#services) describes.

A value that belongs to one request isn't a dependency. The request's context carries the signed-in user, which [`auth.User`](authentication.md#retrieving-the-logged-in-user) returns, and middleware may add values of your own, such as the team that a subdomain names, as [Adding values of your own](context.md#adding-values-of-your-own) shows.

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
