# Middleware

- [Introduction](#introduction)
- [Defining middleware](#defining-middleware)
    - [Middleware with settings](#middleware-with-settings)
    - [Middleware and responses](#middleware-and-responses)
- [Registering middleware](#registering-middleware)
    - [Global middleware](#global-middleware)
    - [Assigning middleware to routes](#assigning-middleware-to-routes)
    - [Middleware groups](#middleware-groups)
    - [Excluding middleware](#excluding-middleware)
    - [Ordering](#ordering)
- [Laravel's default middleware](#laravels-default-middleware)
    - [Customizing the defaults](#customizing-the-defaults)
    - [Trusting proxies](#trusting-proxies)
    - [Trusting hosts](#trusting-hosts)
- [Cache headers](#cache-headers)
- [Standard middleware](#standard-middleware)

<a name="introduction"></a>
## Introduction

Some work belongs to many routes at once: checking that the visitor has signed in, starting the session, adding a header to every response. Middleware is a function that runs around a handler, so you write that work once and choose the routes it applies to.

Laravel includes the middleware most applications need, such as sessions, encrypted cookies, and CSRF protection. This page shows how to write your own and how to change [the defaults](#laravels-default-middleware).

<a name="defining-middleware"></a>
## Defining middleware

A middleware receives the request and a `next` function that calls the rest of the application. This one redirects visitors who haven't signed in, and lets everyone else through:

```go
package auth

import "github.com/laravel/go-framework/web"

// Required redirects visitors who haven't signed in to the login page.
type Required struct{}

func (Required) Handle(r *web.Request, next web.Next) *web.Response {
	if !r.Session().Has("user_id") {
		return web.Redirect("/login")
	}

	return next(r)
}
```

Any type with this `Handle` method is a middleware. Put each one in the package of the feature it belongs to, such as `app/auth`, so a route reads `auth.Required{}`.

A middleware does one of three things with a request. It may answer without calling `next`, as `Required` does with its redirect. It may fail with `web.Fail(err)`, which Laravel turns into an [error response](errors.md) as it does for a handler. Or it may call `next`, with the request it was given or with a changed one.

To pass a value to the handler, put it in the request's context and call `next` with the new request. The request context guide shows the whole pattern in [adding values of your own](context.md#adding-values-of-your-own):

```go
ctx := context.WithValue(r.Context(), contextKey{}, account)

return next(r.WithContext(ctx))
```

When a middleware needs no type of its own, write it as a function and convert it with `web.MiddlewareFunc`:

```go
func noIndex(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("X-Robots-Tag", "noindex")
}

route.Middleware(web.MiddlewareFunc(noIndex)).Get("/preview", preview.Show)
```

<a name="middleware-with-settings"></a>
### Middleware with settings

A middleware that takes settings holds them in its fields. This one answers with a `403` unless the signed-in user has a role:

```go
package auth

import (
	"net/http"

	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

// Role forbids visitors whose role isn't Name.
type Role struct {
	Name string
}

func (m Role) Handle(r *web.Request, next web.Next) *web.Response {
	if role, _ := session.Value[string](r.Session(), "role"); role != m.Name {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}
```

The route sets the fields where it uses the middleware:

```go
route.Middleware(auth.Required{}, auth.Role{Name: "editor"}).Put("/posts/{post}", posts.Update)
```

Make the zero value the default behavior, as Laravel's own middleware does, so `auth.Role{}` and `middleware.TrimStrings{}` mean something without their fields.

<a name="middleware-and-responses"></a>
### Middleware and responses

Work that comes before `next` runs before the handler, and work that comes after runs once the handler has answered. A response is a plain value until Laravel sends it, so middleware may change its status, headers, and cookies on the way out:

```go
package metrics

import (
	"fmt"
	"time"

	"github.com/laravel/go-framework/web"
)

// Timing reports how long the application took in the Server-Timing header.
type Timing struct{}

func (Timing) Handle(r *web.Request, next web.Next) *web.Response {
	start := time.Now()

	res := next(r)
	res.Header.Set("Server-Timing", fmt.Sprintf("app;dur=%d", time.Since(start).Milliseconds()))

	return res
}
```

`next` always returns a response. When the handler fails, Laravel has already turned the error into its error page by the time `next` returns, so your middleware sees a `404` or a `500` in `res.Status` and has no error to check. The security headers that a middleware adds therefore reach error pages too.

The `Body` field of a response is `nil` for a [file](responses.md#files) and a [stream](responses.md#streamed-responses), which Laravel sends after the middleware has returned. To do something after the response has left, such as recording a metric, register a function with [`r.OnFinish`](context.md#when-a-request-ends).

<a name="registering-middleware"></a>
## Registering middleware

<a name="global-middleware"></a>
### Global middleware

Global middleware runs on every request. Add yours in the `Middleware` option of `bootstrap/app.go`, which receives Laravel's defaults:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"

	"app/security"
)

func Options() laravel.Options {
	return laravel.Options{
		// ...

		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Global.Append(security.Headers{})
		},
	}
}
```

`Append` adds the middleware after the defaults, closest to the handler. `Prepend` adds it before them.

Global middleware runs before Laravel chooses a route. It answers requests that no route matches, which is what you want for a security header, but it can't read the [current route](routing.md#accessing-the-current-route) or the session.

<a name="assigning-middleware-to-routes"></a>
### Assigning middleware to routes

To run middleware on one route, chain `Middleware` onto it:

```go
import (
	"github.com/laravel/go-framework/routing"

	"app/auth"
	"app/handlers/profile"
)

func Web(route *routing.Router) {
	route.Get("/profile", profile.Show).Middleware(auth.Required{})
}
```

To run it on several routes, ask the router for a [group](routing.md#route-groups) that has it:

```go
account := route.Middleware(auth.Required{})

account.Get("/profile", profile.Show)
account.Get("/invoices", invoices.Index)
```

<a name="middleware-groups"></a>
### Middleware groups

Laravel has two groups of middleware, one for each [route file](routing.md#the-default-route-files). The `web` group runs on the routes of `routes/web.go`, and the `api` group runs on the routes of `routes/api.go`. Add middleware to a group in the `Middleware` option, as you do for global middleware:

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Web.Append(locale.FromSession{})
	m.API.Append(apikeys.Required{})
},
```

A group of your own needs no registration. A router is a value, so keep the group in a variable, or write a function that returns the list:

```go
func admin() []web.Middleware {
	return []web.Middleware{auth.Required{}, auth.Role{Name: "admin"}}
}

route.Prefix("/admin").Middleware(admin()...).Group(func(route *routing.Router) {
	// ...
})
```

<a name="excluding-middleware"></a>
### Excluding middleware

When one route in a group must skip a middleware, chain `Without` onto the route:

```go
account := route.Middleware(auth.Required{})

account.Get("/invoices", invoices.Index)
account.Get("/pricing", pricing.Show).Without(auth.Required{})
```

`Without` on a router excludes the middleware from every route you register on the result. It removes middleware of the `web` and `api` groups too, so `route.Without(csrf.Protect{})` gives you routes with no CSRF protection. It can't remove global middleware, which has already run by the time Laravel knows the route.

A middleware's type is its identity. `auth.Role{}` excludes an `auth.Role` with any `Name`, so you don't repeat the settings to remove it.

<a name="ordering"></a>
### Ordering

Middleware runs in the order you'd read it. The global middleware runs first, then the route's group, then the middleware of the routers the route was registered through, from the outermost in, and last the middleware on the route itself. Within each list, the first middleware runs first.

Responses travel back in the reverse order, so the first middleware to see the request is the last to see the response.

When your middleware reads the session, it must run after `StartSession`. Middleware you add to a route or append to the `web` group always does.

<a name="laravels-default-middleware"></a>
## Laravel's default middleware

A new application runs these middleware without any setup. Each is a type in the `middleware` package, apart from `csrf.Protect`:

| Middleware | Runs | What it does |
| --- | --- | --- |
| `TrustHosts` | Globally | Rejects requests for a host the application doesn't serve. See [Trusting hosts](#trusting-hosts). |
| `HandleCORS` | Globally | Answers [CORS](routing.md#cors) preflight requests and adds the `Access-Control` headers. |
| `SpoofMethods` | Globally | Lets a form [send `PUT`, `PATCH`, and `DELETE`](routing.md#form-method-spoofing). |
| `TrimStrings` | Globally | Removes the white space around every string of input, apart from passwords. |
| `ConvertEmptyStrings` | Globally | Turns empty strings of input into `nil`, so a blank field reads as missing. |
| `EncryptCookies` | `web` | [Encrypts the cookies](cookies.md) the application sets, and decrypts the ones it receives. |
| `StartSession` | `web` | Loads the visitor's [session](session.md) and saves it after the handler. |
| `csrf.Protect` | `web` | Rejects [cross-site requests](csrf.md) that change state. |

The `api` group is empty.

<a name="customizing-the-defaults"></a>
### Customizing the defaults

The `Middleware` option changes the defaults before your application starts. `m.Replace` swaps a default for one with other settings and keeps its place, and `m.Remove` takes one out. Both find the middleware wherever it runs, so you don't name its group:

```go
import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/csrf"
	"github.com/laravel/go-framework/middleware"
)

Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.TrimStrings{Except: []string{"profile.bio"}})
	m.Replace(csrf.Protect{Except: []string{"webhooks/*"}})

	m.Remove(middleware.ConvertEmptyStrings{})
},
```

`TrimStrings` and `ConvertEmptyStrings` take the fields to leave alone in `Except`, as dot paths. The option also receives your application's [configuration](configuration.md), for settings that depend on the environment.

<a name="trusting-proxies"></a>
### Trusting proxies

Behind a load balancer, every request arrives from the balancer's address over plain HTTP, and the balancer reports the visitor's real address and scheme in the `X-Forwarded-*` headers. Anyone can send those headers, so Laravel ignores them unless the request comes from a proxy you trust. Until you name your proxies, `r.IP()` returns the balancer's address and the URLs your application generates start with `http://`.

Name your proxies' addresses or networks in the `Middleware` option:

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Proxies = []string{"10.0.0.0/8"}
},
```

When the proxy's address changes, as it does behind many cloud load balancers, and your application can't be reached except through it, trust every proxy with `"*"`. Laravel Cloud applications trust every proxy by default.

<a name="trusting-hosts"></a>
### Trusting hosts

A request names the host it wants in its `Host` header, and the sender chooses that header. Your application uses the host to build absolute URLs, so a forged host can end up in the link of a password reset email. `TrustHosts` answers with a `400` when a request names a host the application doesn't serve.

By default, the trusted hosts are the host of `APP_URL` and its subdomains. Replace the middleware to name others. A `*.` prefix trusts every subdomain:

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.TrustHosts{
		Hosts: []string{"example.com", "*.example.com", "example.org"},
	})
},
```

Laravel doesn't check hosts in the `local` and `testing` environments, so you may develop on any address.

<a name="cache-headers"></a>
## Cache headers

A page that's the same for every visitor, such as a pricing page, doesn't need your application to render it for each request. The `CacheHeaders` middleware sets the `Cache-Control` header on a route's successful answers to `GET` requests, which tells browsers and CDNs how long they may reuse the response:

```go
import (
	"time"

	"github.com/laravel/go-framework/middleware"
)

route.Get("/pricing", pricing.Show).Middleware(middleware.CacheHeaders{
	Public: true,
	MaxAge: time.Hour,
	ETag:   true,
})
```

`Public` lets shared caches such as a CDN store the response, and `Private` lets only the visitor's browser store it. Don't mark a page public when it shows anything about the signed-in visitor. `MaxAge` is how long the response stays fresh.

With `ETag`, Laravel adds a hash of the body to the response. When the browser already has that version, Laravel answers with an empty `304 Not Modified` in place of the body. The handler still runs, so an ETag saves bandwidth, not work. When your handler sets an `ETag` header itself, such as one made from a post's version, Laravel compares that one instead.

A `Cache-Control` header that your handler sets itself takes precedence over the middleware's.

<a name="standard-middleware"></a>
## Standard middleware

Much of Go's middleware is written for `net/http`, as a function that takes an `http.Handler` and returns one. `web.WrapMiddleware` makes such a function a Laravel middleware, so you may use it anywhere this page uses one:

```go
import (
	"github.com/unrolled/secure"

	"github.com/laravel/go-framework/web"
)

Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	headers := secure.New(secure.Options{
		FrameDeny:          true,
		ContentTypeNosniff: true,
	})

	m.Global.Append(web.WrapMiddleware(headers.Handler))
},
```

A wrapped middleware sees the request, and the status, headers, and body of the response. For a file or a stream it sees the headers only, because Laravel sends those bodies after the middleware has returned. A standard middleware that must read every byte of the body, such as one that compresses responses, therefore doesn't act on files and streams.

To go the other way and serve a standard `http.Handler` from a route, see [standard handlers](handlers.md#standard-handlers).
