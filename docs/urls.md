# URL generation

- [Introduction](#introduction)
- [Configuration](#configuration)
- [URLs for routes](#urls-for-routes)
    - [Route parameters](#route-parameters)
    - [Domain parameters](#domain-parameters)
    - [Parameter values](#parameter-values)
- [URLs for paths](#urls-for-paths)
    - [Package assets](#package-assets)
- [URLs outside a request](#urls-outside-a-request)
- [The current URL](#the-current-url)
- [Signed URLs](#signed-urls)
    - [Validating signed route requests](#validating-signed-route-requests)
    - [Responding to invalid signed routes](#responding-to-invalid-signed-routes)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Your application links to itself all the time, such as a "View post" link in a page, a `Location` header in an API response, or an unsubscribe link in an email. The `urls` package builds these links as absolute URLs. Its functions take a `ctx`, so a handler passes `r`, and a job or a command passes the `ctx` it received.

<a name="configuration"></a>
## Configuration

URLs start with the scheme and host the request arrived with, so a link made while serving `https://example.com` points to `https://example.com`. When your application runs behind a load balancer, the request arrives from the balancer over plain HTTP, and the links would say `http`. [Trust the proxy](middleware.md#trusting-proxies), and Laravel uses the scheme and host that the visitor used.

<a name="urls-for-routes"></a>
## URLs for routes

Give a route a [name](routing.md#named-routes), and the rest of your application links to it without repeating its path. When you change the path later, every link follows. For a route registered as `route.Get("/users/{user}", users.Show).Name("users.show")`, a handler links to user `1` like this:

```go
package users

import (
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

func Store(r *web.Request) *web.Response {
	link, err := urls.Route(r, "users.show", "user", 1)
	if err != nil {
		return web.Fail(err)
	}

	// link is "http://example.com/users/1"

	return web.Created(map[string]string{"url": link})
}
```

`Route` returns an error when no route has the name or a parameter is missing. Pass the error to `web.Fail`, and Laravel answers with a `500` and [reports it](errors.md).

To redirect to a route, return [`web.RedirectRoute`](responses.md#redirecting-to-routes), which takes the same name and parameters.

<a name="route-parameters"></a>
### Route parameters

Give a route's parameters after its name, as names and values in pairs. A route without parameters takes only its name. A value whose name matches no parameter goes into the query string, and a `nil` value is left out, as if you hadn't passed it:

```go
urls.Route(r, "home")                                   // "http://example.com"
urls.Route(r, "users.show", "user", 1)                  // "http://example.com/users/1"
urls.Route(r, "comments.show", "post", 1, "comment", 2) // "http://example.com/posts/1/comments/2"
urls.Route(r, "users.index", "page", 2)                 // "http://example.com/users?page=2"
urls.Route(r, "users.show", "user", 1, "tab", "posts")  // "http://example.com/users/1?tab=posts"
```

When your code builds the parameters as it runs, such as a filter form's chosen values, pass one `urls.Params`, a map from each name to its value, in place of the pairs:

```go
params := urls.Params{"page": 2}
if search != "" {
	params["search"] = search
}

link, err := urls.Route(r, "users.index", params)
```

To leave out an [optional parameter](routing.md#optional-parameters), don't pass it. For a route at `/archive/{year?}`:

```go
urls.Route(r, "archive")               // "http://example.com/archive"
urls.Route(r, "archive", "year", 2026) // "http://example.com/archive/2026"
```

A [wildcard parameter](routing.md#wildcard-parameters) keeps the slashes in its value. For a route at `/files/{path...}`:

```go
urls.Route(r, "files.show", "path", "reports/2026/q3.pdf") // "http://example.com/files/reports/2026/q3.pdf"
```

<a name="domain-parameters"></a>
### Domain parameters

When a route has a [domain](routing.md#domain-routing), its URL uses that domain in place of the request's host, and keeps the request's scheme and port. Parameters in the domain take their values from the same pairs. For a route named `users.show` at `/users/{user}` on `{account}.example.com`:

```go
urls.Route(r, "users.show", "account", "acme", "user", 1) // "http://acme.example.com/users/1"
```

<a name="parameter-values"></a>
### Parameter values

Laravel formats each value as `fmt.Sprint` does, so numbers, strings, and UUIDs need no conversion, and a type of your own decides how it appears with a `String` method. Pass the value the route reads, such as `post.ID`, and not the model itself, which would print all of its fields:

```go
urls.Route(r, "posts.show", "post", post.ID) // "http://example.com/posts/7"
```

<a name="urls-for-paths"></a>
## URLs for paths

When you have a path and no route name, such as a file in your `public` directory, `To` turns the path into a URL:

```go
urls.To(r, "/images/logo.png") // "http://example.com/images/logo.png"
```

`To` returns a value that is already a URL, such as `https://laravel.com/docs`, unchanged, so you may pass it a link from your data without checking which kind it is.

To build URLs for another host, such as a link from your application to your marketing site, make a generator with that root:

```go
marketing := &urls.Generator{Root: "https://laravel.com"}

marketing.To("/pricing") // "https://laravel.com/pricing"
```

<a name="package-assets"></a>
### Package assets

A [package](packages.md#assets) may serve its own CSS, JavaScript, and images. `view.VendorAsset` generates the URL of one of those files, with a hash of the file in the query string. The URL changes whenever the file does, so browsers never use a stale copy:

```go
view.VendorAsset(r, "inspire", "inspire.css") // "http://example.com/vendor/inspire/inspire.css?id=34b6aba934cd2bfe"
```

In a view, pass its `ctx`. Outside a request, such as in a mail view, the URL starts at `APP_URL`.

<a name="urls-outside-a-request"></a>
## URLs outside a request

Some links are made where there is no request to take a host from, such as a [console command](console.md) that prints a link to this month's report for your support team, or a [queued job](queues.md) that emails one. Pass the `ctx` that the command or job received, and the URL starts at `APP_URL`:

```go
package commands

import (
	"context"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/urls"
)

// ReportLink prints a signed link to this month's report.
type ReportLink struct{}

func (ReportLink) Name() string        { return "reports:link" }
func (ReportLink) Description() string { return "Print a link to this month's report" }

func (ReportLink) Run(ctx context.Context, c *console.Console) error {
	link, err := urls.SignedRoute(ctx, "reports.show", "month", date.Now(ctx).Format("2006-01"))
	if err != nil {
		return err
	}

	c.Line(link)

	return nil
}
```

Set `APP_URL` to the address your visitors use, such as `https://example.com`, so these links work outside your own machine.

<a name="the-current-url"></a>
## The current URL

The request describes the URL it arrived at. These methods suit links that change one thing about the current page, such as a pagination link or a filter:

```go
// For a request to http://example.com/posts?page=2&sort=new

r.Root()    // "http://example.com"
r.FullURL() // "http://example.com/posts?page=2&sort=new"

r.FullURLWithQuery(url.Values{"page": {"3"}}) // "http://example.com/posts?page=3&sort=new"
r.FullURLWithoutQuery("page")                 // "http://example.com/posts?sort=new"
```

The [requests guide](requests.md#request-path-host-and-method) lists the methods that read the path, the host, and the scheme on their own.

<a name="signed-urls"></a>
## Signed URLs

Some links have to work for a visitor who hasn't signed in: an unsubscribe link in an email, an invitation, a link that downloads one invoice. A signed URL carries a signature made with your [application key](encryption.md#configuration), so your application can tell that nobody has changed the URL since it made it.

`SignedRoute` takes the same arguments as `Route`:

```go
link, err := urls.SignedRoute(r, "unsubscribe", "user", 1)

// "http://example.com/unsubscribe/1?signature=6f1e..."
```

A link that should stop working takes a lifetime. `TemporarySignedRoute` adds the time it expires to the URL and signs that too:

```go
import "time"

link, err := urls.TemporarySignedRoute(r, "invoices.download", 30*time.Minute, "invoice", 7)

// "http://example.com/invoices/7/download?expires=1794268800&signature=9b3c..."
```

When the link should stop working at a known time rather than after a lifetime, such as a payment link that expires when the invoice falls due, use `TemporarySignedRouteUntil` with that time:

```go
link, err := urls.TemporarySignedRouteUntil(r, "invoices.pay", invoice.DueAt, "invoice", invoice.ID)
```

For a path that no named route has, `TemporarySignedURL` signs the path itself, with any query parameters you give it, and `TemporarySignedURLUntil` signs it until a time. [Storage disks](filesystem.md#temporary-urls) use `TemporarySignedURL` for their temporary URLs.

The signature covers the whole URL. It proves that your application made the link, but it doesn't hide what's in it, so don't put a secret in a parameter.

> [!NOTE]
> Because the scheme is signed, an application behind a proxy must [trust the proxy](middleware.md#trusting-proxies). Otherwise it signs `http` links, or checks an `https` link as if it were `http`, and every signed URL fails.

<a name="validating-signed-route-requests"></a>
### Validating signed route requests

Add the `ValidateSignature` middleware to the route. It answers with a `403` when the signature is missing, doesn't match the URL, or has expired, so the handler only runs for a link your application made:

```go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/routing"

	"app/handlers/newsletter"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Middleware(middleware.ValidateSignature{}).
		Get("/unsubscribe/{user}", newsletter.Unsubscribe).
		Name("unsubscribe")
}
```

Some services add parameters to the links people click, such as `utm_source` from an email provider, and those would break the signature. Name the parameters that may change:

```go
route.Middleware(middleware.ValidateSignature{Ignore: []string{"utm_source", "utm_medium"}}).
	Get("/unsubscribe/{user}", newsletter.Unsubscribe).
	Name("unsubscribe")
```

To ignore the same parameters on every signed route, list them in your `.env` file:

```ini
APP_SIGNED_URL_IGNORE=utm_source,utm_medium,fbclid
```

Anyone may change an ignored parameter, so don't trust its value.

> [!WARNING]
> The signature covers the URL, not the request body. A form or JSON field with the same name as a query parameter replaces it in `r.Input` and `r.String`, so read signed values from route parameters with `r.PathValue`, or from the query string with `r.Query`.

When a handler needs to decide for itself, such as a page that shows more to a visitor with a signed link, it may ask the request:

```go
if !r.HasValidSignature() {
	return web.Abort(http.StatusForbidden)
}
```

When you [rotate your application key](encryption.md#rotating-your-encryption-key), links signed with a previous key keep working for as long as that key stays in `APP_PREVIOUS_KEYS`.

<a name="responding-to-invalid-signed-routes"></a>
### Responding to invalid signed routes

A visitor who follows an expired link sees the `403` page, which says "This link has expired." To show a page of your own, such as one that offers to send a new link, [render the error yourself](errors.md#customizing-the-error-handler). The middleware's error wraps `urls.ErrExpired` or `urls.ErrInvalidSignature`, so `errors.Is` tells the two apart:

```go
package bootstrap

import (
	"errors"

	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

func renderError(r *web.Request, err error) *web.Response {
	if errors.Is(err, urls.ErrExpired) {
		return web.RedirectRoute("links.expired")
	}

	return nil
}
```

Set the function as `Render` in the `web.Errors` that your `bootstrap.Options` returns. Returning `nil` leaves every other error to Laravel.

<a name="testing"></a>
## Testing

A test makes a signed URL with `client.Context()`, which carries the test's application, so the URL starts at `APP_URL`. Follow the link with the [test client](testing.md), then check that a changed one fails:

```go
package feature_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/urls"

	"app/tests"
)

func TestUnsubscribeLinksAreSigned(t *testing.T) {
	client := tests.New(t)

	link, err := urls.SignedRoute(client.Context(), "unsubscribe", "user", 1)
	if err != nil {
		t.Fatal(err)
	}

	client.Get(link).AssertOK()
	client.Get(strings.Replace(link, "/unsubscribe/1", "/unsubscribe/2", 1)).AssertForbidden()
}
```

To test that a link from `TemporarySignedRoute` expires, [travel](testing.md#time-travel) past its lifetime, and the next request with the link gets the `403`:

```go
link, err := urls.TemporarySignedRoute(client.Context(), "invitations.accept", 24*time.Hour, "event", 7)
if err != nil {
	t.Fatal(err)
}

client.Get(link).AssertOK()
client.Travel(25 * time.Hour).Get(link).AssertForbidden()
```
