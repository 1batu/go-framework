# Routing

- [Basic routing](#basic-routing)
    - [The default route files](#the-default-route-files)
    - [Available router methods](#available-router-methods)
    - [CSRF protection](#csrf-protection)
    - [Redirect routes](#redirect-routes)
    - [View and Inertia routes](#view-and-inertia-routes)
    - [Listing your routes](#listing-your-routes)
- [Route parameters](#route-parameters)
    - [Optional parameters](#optional-parameters)
    - [Wildcard parameters](#wildcard-parameters)
    - [Restricting parameter values](#restricting-parameter-values)
    - [Models in route parameters](#models-in-route-parameters)
    - [How routes are matched](#how-routes-are-matched)
- [Named routes](#named-routes)
- [Route groups](#route-groups)
    - [Prefixes](#prefixes)
    - [Middleware](#middleware)
    - [Route name prefixes](#route-name-prefixes)
    - [Head metadata](#head-metadata)
    - [Domain routing](#domain-routing)
- [Resource routes](#resource-routes)
    - [Nested resources](#nested-resources)
    - [Singleton resources](#singleton-resources)
    - [Middleware on some actions](#resource-middleware)
- [Fallback routes](#fallback-routes)
- [Form method spoofing](#form-method-spoofing)
- [Accessing the current route](#accessing-the-current-route)
- [Request limits](#request-limits)
- [Timeouts](#timeouts)
- [CORS](#cors)
- [The health route](#the-health-route)

<a name="basic-routing"></a>
## Basic routing

Every request your application answers starts with a route, which connects a method and a path to the function that answers it. The most basic route takes a path and a [handler](handlers.md):

```go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/greeting", func(r *web.Request) *web.Response {
		return web.Text("Hello World")
	})
}
```

Most handlers are named functions in a package under `handlers/`, and the route file refers to them by name:

```go
import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"

	"app/handlers/users"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/users", users.Index)
	route.Post("/users", users.Store)
}
```

<a name="the-default-route-files"></a>
### The default route files

Your routes live in two functions in the `routes` package, which `bootstrap/app.go` passes to Laravel:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"

	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
	}
}
```

The routes in `routes/web.go` are the pages that browsers visit. They run the `web` [middleware group](middleware.md#middleware-groups), which gives them encrypted cookies, a [session](session.md), and [CSRF protection](csrf.md). Most applications start here.

The routes in `routes/api.go` are stateless. Laravel puts them under the `/api` prefix, so `route.Get("/version", ...)` in that file answers at `/api/version`. They run the `api` middleware group, which is empty by default, and their [errors](errors.md) are always JSON. Leave `API` out of the options when your application has no API.

To put them under another prefix, such as one with a version, set `APIPrefix` beside them in `bootstrap/app.go`:

```go
Routes: laravel.Routes{
	Web:       routes.Web,
	API:       routes.API,
	APIPrefix: "/api/v1",
},
```

The [CORS](#cors) middleware opens `/api/*` either way, so a prefix that starts elsewhere needs its paths listed there too.

Each route function receives your application's [configuration](configuration.md), so you may register some routes only in some environments, such as a page that previews your emails while you work on them:

```go
// routes/web.go
func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)

	if cfg.App.Env == config.Local {
		route.Get("/previews/welcome-email", previews.WelcomeEmail)
	}
}
```

<a name="available-router-methods"></a>
### Available router methods

The router has a method for each HTTP method:

```go
route.Get(uri, handler)
route.Post(uri, handler)
route.Put(uri, handler)
route.Patch(uri, handler)
route.Delete(uri, handler)
route.Options(uri, handler)
```

A `Get` route also answers `HEAD` requests. When a route must answer several methods, use `Match`, and use `Any` to answer all of them:

```go
import "net/http"

route.Match([]string{http.MethodGet, http.MethodPost}, "/search", search.Show)

route.Any("/webhook", webhooks.Receive)
```

When a path has routes but none for the request's method, Laravel answers with a `405 Method Not Allowed`. To mount a standard `http.Handler`, such as a metrics endpoint, use `route.Handle`, which the [handlers guide](handlers.md#standard-handlers) covers.

<a name="csrf-protection"></a>
### CSRF protection

Any HTML form that posts to a route in `routes/web.go` should include a CSRF token field, so Laravel can tell a request from your own pages apart from one that another site forged. In a [view](views.md), `csrfField` writes the field:

```html
<form method="POST" action="/profile">
    {{csrfField}}

    ...
</form>
```

The [CSRF protection guide](csrf.md) explains the check, and covers JavaScript requests and webhooks.

<a name="redirect-routes"></a>
### Redirect routes

When a route only redirects to another URI, you may use `Redirect` in place of a handler. It answers with a `302`, and `PermanentRedirect` answers with a `301`:

```go
route.Redirect("/here", "/there")

route.PermanentRedirect("/docs", "https://docs.example.com")
```

The destination may reuse the route's parameters:

```go
route.Redirect("/u/{user}", "/users/{user}/profile")
```

<a name="view-and-inertia-routes"></a>
### View and Inertia routes

When a route only shows a page, you don't need a handler. `View` renders a [view](views.md), and `Inertia` renders an [Inertia page component](inertia.md), each with no data of its own:

```go
route.View("/about", "about", nil)

route.Inertia("/pricing", "Pricing")
```

<a name="listing-your-routes"></a>
### Listing your routes

The `route:list` command prints every route your application has registered, with its handler and, once it has one, its [name](#named-routes):

```shell
go run . route:list
```

To narrow the list, pass `--path` for the routes whose URI contains some text, `--name` or `--handler` for the routes whose name or handler contains it, or `--method` for the routes that answer a method. Add `--middleware` to see the middleware each route runs, under its handler, and `--json` to print the routes as JSON for another program:

```shell
go run . route:list --path=api

go run . route:list --name=users --method=POST

go run . route:list --handler=photos --middleware
```

<a name="checking-your-routes"></a>
Laravel checks your routes when the application starts. If two routes answer the same requests, two routes share a name, or a path doesn't parse, the application refuses to start and lists every problem with the file and line that registered the route:

```text
routing: 2 of the routes can't be registered:
routes/web.go:14: GET /users/{id}: pattern "GET /users/{id}" conflicts with pattern "GET /users/{user}": GET /users/{id} matches the same requests as GET /users/{user}
routes/web.go:21: GET /people: the name "users.index" already belongs to GET /users
```

Your tests build the application too, so a mistake in your routes fails them.

<a name="route-parameters"></a>
## Route parameters

Sometimes a segment of the path is a value, such as a user's ID. Name the segment in braces, and read it in the handler with `r.PathValue`:

```go
import "github.com/laravel/go-framework/web"

route.Get("/users/{user}", func(r *web.Request) *web.Response {
	return web.Text("User " + r.PathValue("user"))
})
```

A route may have as many parameters as it needs:

```go
route.Get("/posts/{post}/comments/{comment}", comments.Show)
```

A parameter fills a whole segment, so `/users/user-{id}` isn't a valid path. Its name may hold letters, digits, and underscores.

`PathValue` returns a string. When you need the parameter as a number, `r.PathInt("user")` converts it, and returns an error that answers with a `404` when the value isn't an integer:

```go
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	// ...
}
```

<a name="optional-parameters"></a>
### Optional parameters

A parameter that the URI may leave out has a `?` after its name. `PathValue` returns `""` when the parameter is missing:

```go
route.Get("/posts/{year?}/{month?}", posts.Archive)
```

This route answers `/posts`, `/posts/2026`, and `/posts/2026/11`. Only the last parameters of a path may be optional.

<a name="wildcard-parameters"></a>
### Wildcard parameters

A parameter whose name ends in `...` matches the rest of the path, slashes included. It must be the path's last segment:

```go
route.Get("/files/{path...}", files.Show)
```

A request for `/files/reports/2026/summary.pdf` reaches this route with a `path` of `reports/2026/summary.pdf`.

> [!WARNING]
> A wildcard may hold `..`. Before you open a file that a wildcard names, open it with `os.OpenInRoot`, which refuses a path that climbs out of its directory.

<a name="restricting-parameter-values"></a>
### Restricting parameter values

A parameter matches any text in its segment, so the handler decides which values it accepts. Answer the others with a `404`, as a missing page would. Here, `/categories/songs` reaches the store's songs, and `/categories/podcasts` is a `404`:

```go
package categories

import (
	"net/http"
	"slices"

	"github.com/laravel/go-framework/web"
)

var known = []string{"movies", "songs", "paintings"}

func Show(r *web.Request) *web.Response {
	category := r.PathValue("category")
	if !slices.Contains(known, category) {
		return web.Abort(http.StatusNotFound)
	}

	// ...
}
```

`r.PathInt` does the same for numbers, and `model.FromRoute` for a model's ID, so most handlers don't need a check of their own.

<a name="models-in-route-parameters"></a>
### Models in route parameters

When a parameter holds a [model](models.md)'s ID, such as the post in `/posts/{post}`, `model.FromRoute` finds the model. When no row has that ID, or the value isn't an ID at all, the error answers with a `404`:

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

A parameter's braces hold only its name, so a route can't say which column to look in, as `{post:slug}` would. Find the model in the handler instead. [Finding a model from a route](models.md#finding-a-model-from-a-route) shows how to find a post by another column, such as its slug, or with a scope, such as only a published post. It also shows how to find a model through its parent in a nested route, such as `/users/{user}/posts/{post}`, so one user's post doesn't show under another user's URL.

<a name="how-routes-are-matched"></a>
### How routes are matched

Laravel chooses the most specific route, not the first one you registered. A literal segment is more specific than a parameter, so these two routes work in either order, and `/users/create` always reaches the first:

```go
route.Get("/users/create", users.Create)
route.Get("/users/{user}", users.Show)
```

When two routes could answer the same request and neither is more specific, such as `/teams/{team}/new` and `/teams/all/{view}`, Laravel refuses to start and names both routes.

<a name="named-routes"></a>
## Named routes

A name lets the rest of your application link to a route without repeating its path. Chain `Name` onto the route:

```go
route.Get("/users/{user}", users.Show).Name("users.show")
```

A handler then generates the route's URL, or redirects to it, by name:

```go
import (
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

link, err := urls.Route(r, "users.show", "user", 7)

return web.RedirectRoute("users.show", "user", 7)
```

When you change the route's path later, every link follows. The [URL generation guide](urls.md) covers parameters, query strings, and signed URLs.

<a name="route-groups"></a>
## Route groups

Routes often share a prefix, middleware, or a domain, such as an admin area where every route needs a signed-in user. Rather than repeat the setting on each route, ask the router for another router that has it. `Prefix`, `Name`, `Middleware`, and `Domain` each return a new router that registers into the same application, so a group of routes is a variable. Here, [`auth.Authenticate`](authentication.md#protecting-routes) sends visitors who haven't signed in to the login page:

```go
import "github.com/laravel/go-framework/auth"

admin := route.Prefix("/admin").Middleware(auth.Authenticate{})

admin.Get("/", dashboard.Show)
admin.Get("/users", adminusers.Index)
```

The original router is unchanged, so routes you register on `route` afterward have neither the prefix nor the middleware.

When you'd like the group's routes indented under their settings, `Group` calls a function with the router. Both forms register the same routes:

```go
route.Prefix("/admin").Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
	route.Get("/", dashboard.Show)
	route.Get("/users", adminusers.Index)
})
```

Groups nest, and a nested group adds its settings to its parent's.

<a name="prefixes"></a>
### Prefixes

`Prefix` puts a path in front of every route in the group:

```go
admin := route.Prefix("/admin")

admin.Get("/users", adminusers.Index) // Answers /admin/users.
```

<a name="middleware"></a>
### Middleware

`Middleware` runs [middleware](middleware.md) on every route in the group, in the order you list them. Here, `billing.Subscribed{}` is a [middleware of your own](middleware.md#defining-middleware) that runs after Laravel's `auth.Authenticate`:

```go
account := route.Middleware(auth.Authenticate{}, billing.Subscribed{})

account.Get("/invoices", invoices.Index)
```

`Without` returns a router whose routes skip a middleware, wherever it was added. You most often need it to leave a route out of [CSRF protection](csrf.md#excluding-uris-from-protection):

```go
import "github.com/laravel/go-framework/middleware"

route.Without(middleware.ValidateCSRFToken{}).Post("/webhooks/stripe", webhooks.Stripe)
```

<a name="route-name-prefixes"></a>
### Route name prefixes

An admin area often has routes that mirror the public ones, such as a list of users in each, and their names would collide. `Name` puts a prefix in front of the name of every route in the group. Laravel adds the prefix exactly as you write it, so end it with a `.`:

```go
admin := route.Prefix("/admin").Name("admin.")

admin.Get("/users", adminusers.Index).Name("users.index") // Named admin.users.index.
```

<a name="head-metadata"></a>
### Head metadata

`WithHead` gives every page in the group [head metadata](head.md#metadata-for-routes), such as a robots rule for an admin area. A route takes its own with `WithHead` too, and its metadata wins over its group's:

```go
import "github.com/laravel/go-framework/head"

admin := route.Prefix("/admin").WithHead(head.Head{Robots: "noindex, nofollow"})

admin.Get("/dashboard", dashboard.Show).WithHead(head.Head{Title: "Dashboard"})
```

<a name="domain-routing"></a>
### Domain routing

A group may answer on one host only. A label of the host in braces is a parameter, which you read with `r.PathValue` as you read a path's:

```go
import (
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

route.Domain("{account}.example.com").Group(func(route *routing.Router) {
	route.Get("/users/{user}", func(r *web.Request) *web.Response {
		account, user := r.PathValue("account"), r.PathValue("user")

		// ...
	})
})
```

A domain parameter matches one label, so `{account}.example.com` matches `acme.example.com` and not `eu.acme.example.com`. A route without a domain answers on every host.

In production, Laravel only answers the hosts it trusts, which by default are the host of `APP_URL` and its subdomains. If your domain routes use other hosts, [add them](middleware.md#trusting-hosts).

<a name="resource-routes"></a>
## Resource routes

Many parts of an application have the same handful of actions: list the photos, show one, show the form for a new one, store it, and so on. `Resource` registers the conventional route for each action you provide:

```go
import (
	"github.com/laravel/go-framework/routing"

	"app/handlers/photos"
)

route.Resource("photos", routing.Resource{
	Index:   photos.Index,
	Create:  photos.Create,
	Store:   photos.Store,
	Show:    photos.Show,
	Edit:    photos.Edit,
	Update:  photos.Update,
	Destroy: photos.Destroy,
})
```

| Field | Method | URI | Route name |
| --- | --- | --- | --- |
| `Index` | `GET` | `/photos` | `photos.index` |
| `Create` | `GET` | `/photos/create` | `photos.create` |
| `Store` | `POST` | `/photos` | `photos.store` |
| `Show` | `GET` | `/photos/{photo}` | `photos.show` |
| `Edit` | `GET` | `/photos/{photo}/edit` | `photos.edit` |
| `Update` | `PUT` or `PATCH` | `/photos/{photo}` | `photos.update` |
| `Destroy` | `DELETE` | `/photos/{photo}` | `photos.destroy` |

An action that you leave out has no route, so an API that only lists and shows photos sets `Index` and `Show`.

The parameter is named after the singular of the resource, with dashes as underscores, so `blog-posts` reads `r.PathValue("blog_post")`. Set the `Parameter` field to choose another name:

```go
route.Resource("categories", routing.Resource{
	Show:      categories.Show,
	Parameter: "slug",
})
```

To give a resource middleware or a prefix, register it on a [group](#route-groups).

<a name="nested-resources"></a>
### Nested resources

A resource that belongs to another one, such as a photo's comments, goes under its parent's path. Register it on a group with the parent's prefix and a [name prefix](#route-name-prefixes), and its handlers read both parameters:

```go
route.Prefix("/photos/{photo}").Name("photos.").Resource("comments", routing.Resource{
	Index: comments.Index, // GET /photos/{photo}/comments, named photos.comments.index.
	Store: comments.Store,
	Show:  comments.Show, // GET /photos/{photo}/comments/{comment}, named photos.comments.show.
})
```

When a comment's ID is enough to find the comment, the actions on one comment don't need the photo in their path. Register them as a resource of their own, and keep listing and storing under the photo:

```go
route.Prefix("/photos/{photo}").Name("photos.").Resource("comments", routing.Resource{
	Index: comments.Index, // GET /photos/{photo}/comments
	Store: comments.Store, // POST /photos/{photo}/comments
})

route.Resource("comments", routing.Resource{
	Show:    comments.Show,    // GET /comments/{comment}
	Update:  comments.Update,  // PUT /comments/{comment}
	Destroy: comments.Destroy, // DELETE /comments/{comment}
})
```

<a name="singleton-resources"></a>
### Singleton resources

Some resources exist only once, such as the signed-in user's profile, so their paths don't name one. Register them with `Singleton`, which has every action but `Index`:

```go
route.Singleton("profile", routing.Singleton{
	Show:   profile.Show,   // GET /profile, named profile.show.
	Edit:   profile.Edit,   // GET /profile/edit
	Update: profile.Update, // PUT or PATCH /profile
})
```

A singleton may belong to another resource, such as each user's avatar at `/users/{user}/avatar`:

```go
route.Prefix("/users/{user}").Name("users.").Singleton("avatar", routing.Singleton{
	Show:   avatars.Show, // GET /users/{user}/avatar, named users.avatar.show.
	Update: avatars.Update,
})
```

<a name="resource-middleware"></a>
### Middleware on some actions

The actions of a resource are independent routes, so you may register them through different routers. Here, anyone signed in may list and show photos, and only users who [verified their email address](verification.md#requiring-a-verified-email) may store, change, or delete one:

```go
signedIn := route.Middleware(auth.Authenticate{})

signedIn.Resource("photos", routing.Resource{
	Index: photos.Index,
	Show:  photos.Show,
})

signedIn.Middleware(auth.EnsureEmailIsVerified{}).Resource("photos", routing.Resource{
	Store:   photos.Store,
	Update:  photos.Update,
	Destroy: photos.Destroy,
})
```

Every route keeps its conventional path and name, such as `photos.store`. To skip a middleware on some actions, register them on a router from `Without`.

<a name="fallback-routes"></a>
## Fallback routes

When no route matches a request, Laravel answers with a `404`. A fallback route answers those requests in its place, which suits a single-page application whose client-side router owns every other path:

```go
route.Fallback(spa.Show)
```

A fallback in `routes/web.go` runs the `web` middleware, so it has the session. A fallback registered on a group with a prefix, such as `route.Prefix("/v2").Fallback(...)`, answers only the unknown paths under that prefix, and the rest of the application keeps the default `404` page.

Before the fallback, Laravel looks in your application's `public` directory, so a request for `/robots.txt` that matches no route gets `public/robots.txt` when that file exists.

<a name="form-method-spoofing"></a>
## Form method spoofing

HTML forms can only send `GET` and `POST`. To reach a `PUT`, `PATCH`, or `DELETE` route from a form, send a `POST` with a hidden `_method` field that names the method:

```html
<form action="/photos/7" method="POST">
    {{methodField "DELETE"}}
    {{csrfField}}

    <button>Delete photo</button>
</form>
```

Laravel routes the request as a `DELETE`. Put the `_method` field before any file inputs, because Laravel looks for it only at the start of the body.

<a name="accessing-the-current-route"></a>
## Accessing the current route

A handler or middleware may ask which route matched. `r.Route()` returns the route's name, URI, domain, methods, and handler, and `r.RouteIs` tests the name against patterns, where `*` stands for any text:

```go
if r.RouteIs("admin.*") {
	// ...
}

name := r.Route().Name
```

[Global middleware](middleware.md#global-middleware) runs before routing, so it sees an empty route.

<a name="request-limits"></a>
## Request limits

A server that accepts request bodies of any size lets one client exhaust its memory or disk. Laravel limits every request body, and answers with a `413 Content Too Large` when a request exceeds a limit:

| Limit | Default | What it bounds |
| --- | --- | --- |
| `Body` | 2 MiB | A JSON or form body. |
| `Uploads` | 16 MiB | A multipart body, with its files. |
| `Fields` | 1000 | The number of fields in a body. |
| `Files` | 20 | The number of files in a body. |

The defaults fit most routes. A route that accepts large uploads raises its own limit, and the rest of the application keeps the defaults:

```go
import "github.com/laravel/go-framework/web"

route.Post("/videos", videos.Store).Limits(web.Limits{Uploads: 512 << 20})
```

A group takes limits the same way, with `route.Limits(...)`. A field that you leave at zero keeps the limit it had. To change the default number of fields and files for the whole application, set `SERVER_MAX_INPUT_VARS` and `SERVER_MAX_FILE_UPLOADS` in your `.env` file.

<a name="timeouts"></a>
## Timeouts

A handler that waits forever on a slow query holds a connection, and enough of them leave no room for other visitors. Each route has 30 seconds to answer. When it takes longer, the visitor gets a `503 Service Unavailable`, and Laravel reports an error that names the route.

Change the timeout for a route or a group with `Timeout`. A timeout of zero lets the route take as long as it likes:

```go
import "time"

route.Post("/reports", reports.Store).Timeout(2 * time.Minute)

exports := route.Prefix("/exports").Timeout(5 * time.Minute)
```

The timeout covers the route's middleware and its handler, not sending the response, so a [streamed response](responses.md#streamed-responses) or a large download may run longer.

> [!WARNING]
> At the deadline, Laravel answers the visitor and cancels the [request's context](context.md#when-a-request-ends), but it can't stop your handler. Pass `r` to every query and HTTP call, so the work stops too.

<a name="cors"></a>
## CORS

A browser won't let a page on one origin read your application's responses from another unless your application allows it. Laravel's `HandleCORS` middleware answers the browser's preflight requests and adds the `Access-Control` headers. By default, it lets every origin call the paths under `/api` and nothing else.

To restrict the origins or open other paths, replace the middleware in the `Middleware` option of `bootstrap/app.go`:

```go
import (
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
)

Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.HandleCORS{
		Paths:            []string{"api/*"},
		AllowedOrigins:   []string{"https://app.example.com"},
		AllowCredentials: true,
		MaxAge:           time.Hour,
	})
},
```

A setting that you leave empty allows everything: every origin, every method, and every header. Set `AllowCredentials` when the other origin's requests must carry the visitor's cookies, and name the origins you trust when you do, because otherwise any site may call your application as the visitor.

<a name="the-health-route"></a>
## The health route

Load balancers and container platforms ask an application whether it's up before they send it traffic. The `Health` option names the path that answers them, and the skeleton sets it to `/up`:

```go
Routes: laravel.Routes{
	Web:    routes.Web,
	Health: "/up",
},
```

The health route answers `GET` requests with a `200` before any middleware runs, so a check needs no session. Leave `Health` empty to have no health route.
