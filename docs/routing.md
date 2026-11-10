# Routing

- [Basic routing](#basic-routing)
    - [The default route files](#the-default-route-files)
    - [Available router methods](#available-router-methods)
    - [Redirect routes](#redirect-routes)
    - [View and Inertia routes](#view-and-inertia-routes)
    - [Listing your routes](#listing-your-routes)
- [Route parameters](#route-parameters)
    - [Optional parameters](#optional-parameters)
    - [Wildcard parameters](#wildcard-parameters)
    - [How routes are matched](#how-routes-are-matched)
- [Named routes](#named-routes)
- [Route groups](#route-groups)
    - [Prefixes](#prefixes)
    - [Middleware](#middleware)
    - [Route name prefixes](#route-name-prefixes)
    - [Domain routing](#domain-routing)
- [Resource routes](#resource-routes)
- [Fallback routes](#fallback-routes)
- [Form method spoofing](#form-method-spoofing)
- [Accessing the current route](#accessing-the-current-route)
- [Request limits](#request-limits)
- [Timeouts](#timeouts)
- [CORS](#cors)
- [The health route](#the-health-route)

<a name="basic-routing"></a>
## Basic routing

A route connects a method and a path to the function that answers it. The most basic route takes a path and a [handler](handlers.md):

```go
package routes

import (
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func Web(route *routing.Router) {
	route.Get("/greeting", func(r *web.Request) *web.Response {
		return web.Text("Hello World")
	})
}
```

Most handlers are named functions in a package under `handlers/`, and the route file refers to them by name:

```go
import (
	"github.com/laravel/go-framework/routing"

	"app/handlers/users"
)

func Web(route *routing.Router) {
	route.Get("/users", users.Index)
	route.Post("/users", users.Store)
}
```

<a name="the-default-route-files"></a>
### The default route files

Your routes are registered by two functions in the `routes` package, which `bootstrap/app.go` passes to Laravel:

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

The routes in `routes/web.go` are the pages that browsers visit. They run the `web` middleware group, which gives them encrypted cookies, a [session](session.md), and [CSRF protection](csrf.md).

The routes in `routes/api.go` are stateless. Laravel puts them under the `/api` prefix, so `route.Get("/version", ...)` in that file answers at `/api/version`. They run the `api` middleware group, which is empty by default, and their [errors](errors.md) are always JSON. A path under `/api` that matches no route is a JSON `404` too.

Most applications start in `routes/web.go`. Leave `API` out of the options when your application has no API.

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

When a path has routes but none for the request's method, Laravel answers with a `405 Method Not Allowed` and lists the methods that work in the `Allow` header. An `OPTIONS` request to such a path gets the same `Allow` header with a `200`, unless you register an `Options` route for it.

To mount a standard `http.Handler`, such as a metrics endpoint, use `route.Handle`. The [handlers guide](handlers.md#standard-handlers) covers it.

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

When the destination uses an [optional parameter](#optional-parameters) that the request left out, the redirect drops that segment with its slash, so this route sends `/archive` to `/posts`:

```go
route.Redirect("/archive/{page?}", "/posts/{page?}")
```

<a name="view-and-inertia-routes"></a>
### View and Inertia routes

When a route only shows a page, you don't need a handler. `View` renders a [view](views.md), and `Inertia` renders an [Inertia page component](inertia.md), each with no data of its own:

```go
route.View("/about", "about")

route.Inertia("/pricing", "Pricing")
```

<a name="listing-your-routes"></a>
### Listing your routes

The `route:list` command prints every route your application has registered:

```shell
go run . route:list
```

```text
Method    URI                 Handler
GET|HEAD  /up                 health check
GET|HEAD  /                   welcome.Show
GET|HEAD  /api/version        routes.version
ANY       /{fallback...}      Closure
ANY       /api/{fallback...}  go-framework.notFound
```

The health route comes first, because it answers before any other route, and the [fallback routes](#fallback-routes) come last, because they answer only when nothing else does. Each handler appears as its package and function, with more of the package's path when two handlers would otherwise look the same. Once a route has a [name](#named-routes), the list shows a Name column too.

To narrow the list, pass `--path` for the routes whose URI contains some text, `--name` for the routes whose name contains it, or `--method` for the routes that answer a method. Pass `--json` to print the routes as JSON for another program:

```shell
go run . route:list --path=api

go run . route:list --name=users --method=POST

go run . route:list --json
```

<a name="route-parameters"></a>
## Route parameters

Sometimes a segment of the path is a value, such as a user's ID. Name the segment in braces, and read it in the handler with `r.PathValue`:

```go
route.Get("/users/{user}", func(r *web.Request) *web.Response {
	return web.Text("User " + r.PathValue("user"))
})
```

A route may have as many parameters as it needs:

```go
route.Get("/posts/{post}/comments/{comment}", comments.Show)
```

A parameter fills a whole segment, so `/users/user-{id}` isn't a valid path. Its name is a Go identifier: letters, digits, and underscores.

`PathValue` is the standard request's method and returns a string. Most IDs are integers, so the request also has `PathInt`, which converts the parameter for you. A value that isn't an integer becomes a `404` when you pass the error to `web.Fail`:

```go
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	user, err := store.FindUser(r.Context(), id)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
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

The value comes from the visitor, and an encoded `%2e%2e` reaches your handler as `..`. Before you open a file named by a wildcard, open it with `os.OpenInRoot` or an `os.Root`, which refuse a path that climbs out of the directory.

<a name="how-routes-are-matched"></a>
### How routes are matched

Go's `http.ServeMux` matches Laravel's routes, and it chooses the most specific route, not the first one you registered. A literal segment is more specific than a parameter, so these two routes work in either order, and `/users/create` always reaches the first:

```go
route.Get("/users/create", users.Create)
route.Get("/users/{user}", users.Show)
```

Because no route depends on its position, two routes must not be able to answer the same request with neither being more specific. `/teams/{team}/new` and `/teams/all/{view}` both match `/teams/all/new`, so Laravel refuses to start with them and names both routes in the error. The same check catches a path that you registered twice.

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

link, err := r.URLs().Route("users.show", urls.Params{"user": 7})

return web.RedirectRoute("users.show", urls.Params{"user": 7})
```

When you change the route's path later, every link follows. Route names must be unique, and Laravel refuses to start when two routes share one. The [URL generation guide](urls.md) covers parameters, query strings, and signed URLs.

<a name="route-groups"></a>
## Route groups

Routes often share a prefix, middleware, or a domain. Rather than repeat the setting on each route, ask the router for another router that has the setting. `Prefix`, `Name`, `Middleware`, `Domain`, and the other settings each return a new router that registers into the same application, so a group of routes is a variable:

```go
admin := route.Prefix("/admin").Middleware(auth.Required{})

admin.Get("/", dashboard.Show)
admin.Get("/users", adminusers.Index)
```

The original router is unchanged, so routes you register on `route` afterward have neither the prefix nor the middleware.

When you'd like the group's routes indented under their settings, `Group` calls a function with the router:

```go
route.Prefix("/admin").Middleware(auth.Required{}).Group(func(route *routing.Router) {
	route.Get("/", dashboard.Show)
	route.Get("/users", adminusers.Index)
})
```

Both forms register the same routes. Groups nest, and a nested group adds its settings to its parent's.

<a name="prefixes"></a>
### Prefixes

`Prefix` puts a path in front of every route in the group:

```go
admin := route.Prefix("/admin")

admin.Get("/users", adminusers.Index) // Answers /admin/users.
```

<a name="middleware"></a>
### Middleware

`Middleware` runs [middleware](middleware.md) on every route in the group. They run in the order you list them, and a nested group's middleware runs after its parent's:

```go
account := route.Middleware(auth.Required{}, billing.Subscribed{})

account.Get("/invoices", invoices.Index)
```

`Without` returns a router whose routes skip a middleware, wherever it was added. You most often need it to leave one route out of a group's middleware, or out of [CSRF protection](csrf.md#excluding-uris-from-protection):

```go
route.Without(csrf.Protect{}).Post("/webhooks/stripe", webhooks.Stripe)
```

<a name="route-name-prefixes"></a>
### Route name prefixes

An admin area often has routes that mirror the public ones, such as a list of users in each. Their names would collide, so `Name` puts a prefix in front of the name of every route in the group. Laravel adds the prefix exactly as you write it, so end it with a `.`:

```go
admin := route.Prefix("/admin").Name("admin.")

admin.Get("/users", adminusers.Index).Name("users.index") // Named admin.users.index.
```

A nested group adds its prefix to its parent's.

<a name="domain-routing"></a>
### Domain routing

A group may answer on one host only. A label of the host in braces is a parameter, which you read with `r.PathValue` as you read a path's:

```go
route.Domain("{account}.example.com").Group(func(route *routing.Router) {
	route.Get("/users/{user}", func(r *web.Request) *web.Response {
		account, user := r.PathValue("account"), r.PathValue("user")

		// ...
	})
})
```

A domain parameter matches one label, so `{account}.example.com` matches `acme.example.com` and not `eu.acme.example.com`.

Laravel tries routes with a domain before routes without one, and a domain with fewer parameters before one with more, so `admin.example.com` reaches its own routes even when you register `{account}.example.com` first. A route without a domain answers on every host.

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

To give a resource middleware or a prefix, register it on a [group](#route-groups). A [name prefix](#route-name-prefixes) keeps its route names apart from another resource of the same name, and nests one resource under another:

```go
route.Prefix("/admin").Name("admin.").Resource("photos", routing.Resource{
	Index: adminphotos.Index, // GET /admin/photos, named admin.photos.index.
})

route.Prefix("/photos/{photo}").Name("photos.").Resource("comments", routing.Resource{
	Show: comments.Show, // GET /photos/{photo}/comments/{comment}, named photos.comments.show.
})
```

<a name="fallback-routes"></a>
## Fallback routes

When no route matches a request, Laravel answers with a `404`. A fallback route answers those requests in its place, which suits a single-page application whose client-side router owns every other path:

```go
route.Fallback(spa.Show)
```

A fallback in a group with a prefix or a domain only answers requests under that prefix or on that domain. An API may answer its unknown paths this way while the rest of the application keeps the default `404` page:

```go
api := route.Prefix("/v2")

api.Fallback(func(r *web.Request) *web.Response {
	return web.Abortf(http.StatusNotFound, "No such endpoint. See https://example.com/docs/api.")
})
```

A fallback runs its group's middleware, so a fallback in `routes/web.go` has the session. It reads the parameters of its group's prefix and domain with `r.PathValue`, as a route does, so an account's fallback may show that account's own page:

```go
route.Domain("{account}.example.com").Fallback(func(r *web.Request) *web.Response {
	return web.View("accounts/missing", map[string]any{"Account": r.PathValue("account")})
})
```

The rest of the path is the fallback's `fallback` parameter, so a fallback under `/v2` reads `users/7` from `r.PathValue("fallback")` for a request to `/v2/users/7`. `route:list` lists the fallback as `/v2/{fallback...}`.

When several fallbacks could answer, the one with the longest prefix wins, and a fallback with a domain wins over one without.

Before the fallback, Laravel looks in your application's `public` directory. A `GET` request for `/robots.txt` that matches no route is answered with `public/robots.txt` when that file exists.

<a name="form-method-spoofing"></a>
## Form method spoofing

HTML forms can only send `GET` and `POST`. To reach a `PUT`, `PATCH`, or `DELETE` route from a form, send a `POST` with a hidden `_method` field that names the method:

```html
<form action="/photos/7" method="POST">
	<input type="hidden" name="_method" value="DELETE">
	<input type="hidden" name="_token" value="{{ .Token }}">

	<button>Delete photo</button>
</form>
```

Laravel routes the request as a `DELETE`. Put the `_method` field before any file inputs, because Laravel looks for it at the start of the body. A `_method` parameter in the form's query string works too, as in `action="/photos/7?_method=DELETE"`, and a script may send the `X-HTTP-Method-Override` header in place of the field.

<a name="accessing-the-current-route"></a>
## Accessing the current route

A handler or middleware may ask which route matched. `r.Route()` returns the route's name, URI, domain, methods, and handler, and `r.RouteIs` tests the name against patterns, where `*` stands for any text:

```go
if r.RouteIs("admin.*") {
	// ...
}

name := r.Route().Name
```

Global middleware runs before routing, so it sees an empty route.

<a name="request-limits"></a>
## Request limits

A server that accepts request bodies of any size is open to a client that sends one large enough to exhaust its memory or disk. Laravel limits every request body, and answers with a `413 Content Too Large` when a request exceeds a limit:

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

A group takes limits the same way, with `route.Limits(...)`. A field that you leave at zero keeps the limit it had, and a negative value removes the limit.

The `SERVER_MAX_INPUT_VARS` and `SERVER_MAX_FILE_UPLOADS` environment variables change the default number of fields and files for the whole application.

<a name="timeouts"></a>
## Timeouts

A handler that waits forever on a slow query holds a connection, and enough of them leave no room for other visitors. Each route has 30 seconds to answer. When it takes longer, the visitor gets a `503 Service Unavailable`, and Laravel reports an error that names the route's methods and path, such as `routing: POST /reports took longer than 30s to answer`.

Change the timeout for a route or a group with `Timeout`:

```go
import "time"

route.Post("/reports", reports.Store).Timeout(2 * time.Minute)

exports := route.Prefix("/exports").Timeout(5 * time.Minute)
```

A timeout of zero lets the route take as long as it likes.

The timeout covers the route's middleware and its handler. It doesn't cover sending the response, so a [streamed response](responses.md#streamed-responses), an [event stream](responses.md#event-streams), or a large download may run longer than the timeout once the handler has returned.

> [!WARNING]
> At the deadline, Laravel answers the visitor and cancels the [request's context](context.md#when-a-request-ends). It can't stop your handler. The handler stops when the work it waits on receives `r.Context()`, so pass the context to every query and HTTP call.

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

A setting that you leave empty allows everything: every origin, every method, and every header. Set `AllowCredentials` when the other origin's requests must carry the visitor's cookies. Name the origins you trust when you do, because otherwise any site may call your application as the visitor.

<a name="the-health-route"></a>
## The health route

Load balancers and container platforms ask an application whether it's up before they send it traffic. The `Health` option names the path that answers them, and the skeleton sets it to `/up`:

```go
Routes: laravel.Routes{
	Web:    routes.Web,
	Health: "/up",
},
```

The health route answers `GET` requests with a `200` before any middleware runs, so a check needs no session and works whatever host it asks for. Its requests are logged at the `debug` level, which keeps a check every few seconds out of your production logs. Leave `Health` empty to have no health route.

Because the health route answers first, a `GET` route of your own at the same path could never run, so Laravel refuses to start when one exists.
