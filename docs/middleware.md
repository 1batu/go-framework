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
- [Rate limiting](#rate-limiting)
- [Cache headers](#cache-headers)
- [Standard middleware](#standard-middleware)

<a name="introduction"></a>
## Introduction

Some work belongs to many routes at once, such as checking that the visitor has signed in, or adding a header to every response. Middleware runs around a handler, so you write that work once and choose the routes it applies to. For example, Laravel's `auth.Authenticate` middleware sends visitors who haven't signed in to the login page, and lets the request through when the visitor has signed in.

Laravel includes the middleware most applications need, such as sessions, encrypted cookies, CSRF protection, and [authentication](authentication.md#protecting-routes). This page shows how to write your own and how to change [the defaults](#laravels-default-middleware). The limits on a request's body and the time a route may take are settings of the route rather than middleware, as [request limits](routing.md#request-limits) and [timeouts](routing.md#timeouts) show.

<a name="defining-middleware"></a>
## Defining middleware

A middleware receives the request and a `next` function that calls the rest of the application. Put each one in the package of the feature it belongs to, such as `app/billing`, so a route reads `billing.Subscribed{}`. This one sends users without a subscription to the pricing page, and lets everyone else through. It reads the signed-in user, so it runs on routes behind `auth.Authenticate`:

```go
package billing

import (
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/store"
)

// Subscribed sends users without an active subscription to the pricing page.
type Subscribed struct{}

func (Subscribed) Handle(r *web.Request, next web.Next) *web.Response {
	user := r.User[models.User]()

	subscribed, err := store.HasSubscription(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if !subscribed {
		return web.Redirect("/pricing")
	}

	return next(r)
}
```

Any type with this `Handle` method is a middleware. It may answer without calling `next`, as `Subscribed` does with its redirect, or fail with `web.Fail(err)`, which Laravel turns into an [error response](errors.md) as it does for a handler. Otherwise it calls `next` to pass the request on. To hand the handler a value, such as the account a subdomain names, put it in the request's context, as [adding values of your own](context.md#adding-values-of-your-own) shows.

When a middleware needs no type of its own, write it as a function and convert it with `web.MiddlewareFunc`:

```go
func noIndex(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("X-Robots-Tag", "noindex")
}

route.Middleware(web.MiddlewareFunc(noIndex)).Get("/preview", preview.Show)
```

<a name="middleware-with-settings"></a>
### Middleware with settings

A middleware that takes settings holds them in its fields. This one answers with a `403` unless the signed-in user's plan is the one it names:

```go
package billing

import (
	"net/http"

	"github.com/laravel/go-framework/web"

	"app/models"
	"app/store"
)

// Plan forbids users whose plan isn't Name.
type Plan struct {
	Name string
}

func (m Plan) Handle(r *web.Request, next web.Next) *web.Response {
	user := r.User[models.User]()

	plan, err := store.PlanOf(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if plan != m.Name {
		return web.Abort(http.StatusForbidden)
	}

	return next(r)
}
```

The route sets the fields where it uses the middleware. Both of these middleware read the signed-in user, so they run after `auth.Authenticate`:

```go
import "github.com/laravel/go-framework/auth"

route.Middleware(auth.Authenticate{}, billing.Plan{Name: "team"}).Get("/team/members", members.Index)
```

<a name="middleware-and-responses"></a>
### Middleware and responses

Work that comes before `next` runs before the handler, and work that comes after runs once the handler has answered. Middleware may change the response's status, headers, and cookies on the way out:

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

`next` always returns a response. When the handler fails, Laravel has already turned the error into its error page, so your middleware sees a `404` or a `500` in `res.Status`, and the headers it adds reach error pages too.

To do something after the response has been sent, such as removing a temporary file, register a function with [`r.OnFinish`](context.md#running-work-after-the-response).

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

Global middleware runs before Laravel chooses a route, so it also answers requests that no route matches. That's what you want for a security header, but it means global middleware can't read the [current route](routing.md#accessing-the-current-route) or the session.

<a name="assigning-middleware-to-routes"></a>
### Assigning middleware to routes

To run middleware on one route, chain `Middleware` onto it:

```go
import (
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"

	"app/handlers/profile"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/profile", profile.Show).Middleware(auth.Authenticate{})
}
```

To run it on several routes, ask the router for a [group](routing.md#route-groups) that has it:

```go
account := route.Middleware(auth.Authenticate{})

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

A group of your own needs no registration. Write a function that returns the list, and pass it to `Middleware`:

```go
func subscribers() []web.Middleware {
	return []web.Middleware{auth.Authenticate{}, auth.EnsureEmailIsVerified{}, billing.Subscribed{}}
}

route.Prefix("/reports").Middleware(subscribers()...).Group(func(route *routing.Router) {
	// ...
})
```

<a name="excluding-middleware"></a>
### Excluding middleware

When one route in a group must skip a middleware, chain `Without` onto the route:

```go
account := route.Middleware(auth.Authenticate{}, billing.Subscribed{})

account.Get("/invoices", invoices.Index)
account.Get("/billing", subscriptions.Edit).Without(billing.Subscribed{})
```

`Without` on a router excludes the middleware from every route you register on the result. It removes middleware of the `web` and `api` groups too, so `route.Without(middleware.ValidateCSRFToken{})` gives you routes with no CSRF protection. It can't remove global middleware, which has already run by the time Laravel knows the route.

A middleware's type is what `Without` matches, so `billing.Plan{}` excludes a `billing.Plan` with any `Name`.

<a name="ordering"></a>
### Ordering

Middleware runs in the order you'd read it: the global middleware, then the route's group, then the middleware of the routers the route was registered through, and last the middleware on the route itself. Responses travel back in the reverse order.

When your middleware reads the session or the signed-in user, it must run after `StartSession` and `auth.Session`. Middleware you add to a route, or append to the `web` group below the skeleton's own lines, always does.

To check the order on a route, list the routes with their middleware. Each route's middleware appears under its handler, in the order it runs, without the global middleware:

```shell
go run . route:list --middleware
```

<a name="laravels-default-middleware"></a>
## Laravel's default middleware

A new application runs these middleware without any setup. Each is a type in the `middleware` package:

| Middleware | Runs | What it does |
| --- | --- | --- |
| `TrustHosts` | Globally | Rejects requests for a host the application doesn't serve. See [Trusting hosts](#trusting-hosts). |
| `HandleCORS` | Globally | Answers [CORS](routing.md#cors) preflight requests and adds the `Access-Control` headers. |
| `SpoofMethods` | Globally | Lets a form [send `PUT`, `PATCH`, and `DELETE`](routing.md#form-method-spoofing). |
| `TrimStrings` | Globally | Removes the white space around every string of input, apart from passwords. |
| `ConvertEmptyStrings` | Globally | Turns empty strings of input into `nil`, so a blank field reads as missing. |
| `EncryptCookies` | `web` | [Encrypts the cookies](cookies.md) the application sets, and decrypts the ones it receives. |
| `StartSession` | `web` | Loads the visitor's [session](session.md) and saves it after the handler. |
| `ValidateCSRFToken` | `web` | Rejects [cross-site requests](csrf.md) that change state. |

The `api` group is empty. The skeleton's `bootstrap/app.go` appends two more to the `web` group: [`auth.Session`](authentication.md#the-session-middleware), which finds the signed-in user, and [`inertia.Middleware`](inertia.md#the-inertia-middleware). Before any of these run, Laravel removes the `X-Forwarded-*` headers of a request that didn't come through a [trusted proxy](#trusting-proxies).

<a name="customizing-the-defaults"></a>
### Customizing the defaults

The `Middleware` option changes the defaults before your application starts. `m.Replace` swaps a default for one with other settings and keeps its place, and `m.Remove` takes one out. Both find the middleware wherever it runs, so you don't name its group:

```go
import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
)

Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.TrimStrings{Except: []string{"profile.bio"}})
	m.Replace(middleware.ValidateCSRFToken{Except: []string{"webhooks/*"}})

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

When the proxy's address changes, as it does behind many cloud load balancers, and your application can't be reached except through it, trust every proxy with `"*"`. The visitor's address is then the first one in `X-Forwarded-For`. Laravel Cloud applications trust every proxy by default.

> [!WARNING]
> Trust `"*"` only when your load balancer replaces any `X-Forwarded-For` header the visitor sent. A balancer that adds to the visitor's header instead lets the visitor choose the first address, and with it the address that [rate limits](rate-limiting.md) count.

<a name="trusting-hosts"></a>
### Trusting hosts

A request names the host it wants in its `Host` header, and the sender chooses that header. Your application uses the host to build absolute URLs, so a forged host could end up in the link of a password reset email. `TrustHosts` answers with a `400` when a request names a host the application doesn't serve.

By default, the trusted hosts are the host of `APP_URL` and its subdomains. Replace the middleware to name others. A `*.` prefix trusts every subdomain:

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.TrustHosts{
		Hosts: []string{"example.com", "*.example.com", "example.org"},
	})
},
```

Laravel doesn't check hosts in the `local` and `testing` environments, so you may develop on any address.

<a name="rate-limiting"></a>
## Rate limiting

To limit how many requests each visitor may make to a route, add a `Throttle`. A visitor over the limit gets a `429 Too Many Requests`:

```go
import (
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/rate"
)

route.Post("/messages", messages.Store).Middleware(middleware.Throttle{Limit: rate.PerMinute(60)})
```

[Rate limiting](rate-limiting.md) covers whom a throttle counts, several limits on one route, and limits that depend on the request.

<a name="cache-headers"></a>
## Cache headers

A response that's the same for every visitor, such as the list of plans your pricing page shows, doesn't need your application to build it for each request. The `CacheHeaders` middleware sets the `Cache-Control` header on a route's successful answers to `GET` requests, which tells browsers and CDNs how long they may reuse the response. This route is in `routes/api.go`:

```go
import (
	"time"

	"github.com/laravel/go-framework/middleware"
)

route.Get("/plans", plans.Index).Middleware(middleware.CacheHeaders{
	Public: true,
	MaxAge: time.Hour,
	ETag:   true,
})
```

`Public` lets shared caches such as a CDN store the response, and `Private` lets only the visitor's browser store it. Don't mark a response public when it shows anything about the signed-in visitor. `MaxAge` is how long the response stays fresh. The other fields, such as `NoStore` and `SharedMaxAge`, are the rest of the `Cache-Control` directives.

> [!WARNING]
> The `web` group sets cookies on its responses, such as the session cookie, and a shared cache shouldn't keep a response that sets cookies. Use `Public` only on routes outside the `web` group, such as your API's.

With `ETag`, Laravel answers a browser that already has the current version with an empty `304 Not Modified`. The handler still runs, so an ETag saves bandwidth, not work.

<a name="standard-middleware"></a>
## Standard middleware

Much of Go's middleware is written for `net/http`, as a function that takes an `http.Handler` and returns one. `web.WrapMiddleware` makes such a function a Laravel middleware, so you may use it anywhere this page uses one:

```go
import (
	"github.com/unrolled/secure"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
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

The function you wrap is the middleware's identity, as a type is for other middleware. To [exclude](#excluding-middleware) or [remove](#customizing-the-defaults) a wrapped middleware, wrap the same function again, as in `Without(web.WrapMiddleware(headers.Handler))`.

To go the other way and serve a standard `http.Handler` from a route, see [standard handlers](handlers.md#standard-handlers).
