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

A handler reads what it needs from the [request](requests.md) and returns a [response](responses.md). When something fails, it returns `web.Fail(err)`. Here's a `users` package that lists users, shows one user, and creates a user from a form, with the [query builder](queries.md):

```go
// handlers/users/users.go
package users

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func Index(r *web.Request) *web.Response {
	var users []User
	if err := r.DB().Table("users").OrderBy("name").Get(r.Context(), &users); err != nil {
		return web.Fail(err)
	}

	return web.JSON(users)
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	var user User
	if err := r.DB().Table("users").Find(r.Context(), &user, id); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}

func Store(r *web.Request) *web.Response {
	var input struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := r.Bind(&input); err != nil {
		return web.Fail(err)
	}

	id, err := r.DB().Table("users").InsertGetID(r.Context(), db.Values{"name": input.Name, "email": input.Email})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("users.show", urls.Params{"user": id})
}
```

`Show` reads the user's ID from the [route's parameter](routing.md#route-parameters), and answers with a `404` when no user has it. `Store` [binds the request's input](requests.md#binding-input-to-a-struct) to a struct, creates the user, and redirects to the new user's page.

Every handler has the same signature, `func(r *web.Request) *web.Response`. The request embeds Go's `*http.Request`, so `r.Context()`, `r.Header`, `r.URL`, and `r.PathValue` are the standard ones. Pass `r.Context()` to anything that waits, such as a query, so the work stops [when the request ends](context.md#when-a-request-ends).

<a name="handlers-and-routes"></a>
### Handlers and routes

A route file imports the package and passes its functions to the router:

```go
// routes/web.go
package routes

import (
	"github.com/laravel/go-framework/routing"

	"app/handlers/users"
)

func Web(route *routing.Router) {
	route.Get("/users", users.Index).Name("users.index")
	route.Post("/users", users.Store).Name("users.store")
	route.Get("/users/{user}", users.Show).Name("users.show")
}
```

Name each package for what it handles, in the plural, and each function for its action, so a route reads `users.Show` and `orders.Store`. When a package holds the conventional seven actions, [`route.Resource`](routing.md#resource-routes) registers them together.

<a name="returning-errors"></a>
### Returning errors

When something goes wrong, pass the error to `web.Fail` and return the response it makes. Laravel turns the error into a page or JSON, logs it when it's a server error, and shows the details only in [debug mode](errors.md#debug-mode). An error you don't recognize becomes a `500`.

To answer with another status, use `web.Abort` with a status code, or `web.Abortf` to add a message for the visitor:

```go
import (
	"errors"
	"net/http"

	"github.com/laravel/go-framework/web"

	"app/store"
)

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	user, err := store.FindUser(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

Your own error types may choose their status too, which saves the `errors.Is` check in every handler. The [error handling guide](errors.md) shows how.

<a name="handlers-with-dependencies"></a>
## Handlers with dependencies

Many handlers need something that outlives a request, such as a payment provider's client or a search index. Laravel has no registry to fetch these from. The code that starts your application builds them and hands them to the handlers that use them, so you can see what each handler depends on by reading its package.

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
	"github.com/laravel/go-framework/routing"

	"app/billing"
	"app/handlers/invoices"
)

func Web(client *billing.Client) func(route *routing.Router) {
	return func(route *routing.Router) {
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

Your tests call the same function, so a test passes a client made for the test, and nothing global has to be swapped and restored. The testing guide shows a test that [replaces a dependency](testing.md#replacing-dependencies) this way:

```go
client := laraveltest.New(t, bootstrap.Options(billing.NewClient("sk_test_key", "usd")))
```

When an application has many dependencies, collect them in one struct, pass that struct to `Options`, and let each route file pick out what its handlers need.

A value that belongs to one request, such as the signed-in user, isn't a dependency. Middleware works those out and puts them in the [request's context](context.md#adding-values-of-your-own).

<a name="standard-handlers"></a>
## Standard handlers

Go's ecosystem is written for `net/http`, and much of it comes as an `http.Handler`: a metrics endpoint, the profiler, a reverse proxy. `route.Handle` mounts one on a path, for every method:

```go
import (
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/laravel/go-framework/routing"
)

func Web(route *routing.Router) {
	route.Handle("/metrics", promhttp.Handler())
}
```

The route still runs its middleware, so you may put a standard handler behind `auth.Required{}`. The handler writes straight to the connection and reads the request's body itself, so Laravel doesn't parse the body for it, and middleware can add headers and cookies to its response but can't see its status or body.

To mount a standard handler for one method, such as a webhook, start the pattern with the method, as an `http.ServeMux` pattern does:

```go
route.Handle("POST /webhooks/stripe", webhook)
```

Don't mount one with `route.Post` and `web.WrapHandler`. A route registered with `route.Post` reads a form's body before its handler runs, so a standard handler there finds a multipart body already read. To use standard middleware, see [standard middleware](middleware.md#standard-middleware).

Your application is itself an `http.Handler`. The value that `laravel.New` returns has a `ServeHTTP` method, so you may serve it with your own `http.Server` or mount it inside a larger program.
