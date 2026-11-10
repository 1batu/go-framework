# URL generation

- [Introduction](#introduction)
- [Configuration](#configuration)
- [URLs for routes](#urls-for-routes)
    - [Route parameters](#route-parameters)
    - [Domain parameters](#domain-parameters)
    - [Your own types](#your-own-types)
- [URLs for paths](#urls-for-paths)
- [URLs outside a request](#urls-outside-a-request)
- [The current URL](#the-current-url)
- [Signed URLs](#signed-urls)
    - [Validating signed route requests](#validating-signed-route-requests)
    - [Responding to invalid signed routes](#responding-to-invalid-signed-routes)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Your application links to itself all the time: a "View post" link in a page, a `Location` header in an API response, an unsubscribe link in an email, a redirect after a form submission. A handler builds these links as absolute URLs with the generator that `r.URLs()` returns.

<a name="configuration"></a>
## Configuration

URLs start with the scheme and host the request arrived with, so a link made while serving `https://example.com` points to `https://example.com`.

When your application runs behind a load balancer or a proxy, the request arrives from the proxy over plain HTTP, and the links would say `http`. [Trust the proxy](middleware.md#trusting-proxies) and Laravel reads the scheme and host that the visitor used.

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
	link, err := r.URLs().Route("users.show", urls.Params{"user": 1})
	if err != nil {
		return web.Fail(err)
	}

	// link is "http://example.com/users/1"

	return web.Created(map[string]string{"url": link})
}
```

`Route` returns an error when no route has the name or a parameter is missing or empty. Pass the error to `web.Fail`, and Laravel answers with a `500` and [reports it](errors.md).

To redirect to a route, return [`web.RedirectRoute`](responses.md#redirecting-to-routes), which takes the same name and parameters.

<a name="route-parameters"></a>
### Route parameters

`urls.Params` is a map from each parameter's name to its value. Pass `nil` when the route has no parameters. A value whose name matches no parameter goes into the query string, and a `nil` value is left out, as if you hadn't passed it:

```go
r.URLs().Route("home", nil)                                             // "http://example.com"
r.URLs().Route("users.show", urls.Params{"user": 1})                    // "http://example.com/users/1"
r.URLs().Route("comments.show", urls.Params{"post": 1, "comment": 2})   // "http://example.com/posts/1/comments/2"
r.URLs().Route("users.index", urls.Params{"page": 2})                   // "http://example.com/users?page=2"
r.URLs().Route("users.show", urls.Params{"user": 1, "tab": "posts"})    // "http://example.com/users/1?tab=posts"
```

A slice becomes a repeated query parameter, so `urls.Params{"tags": []string{"go", "web"}}` adds `tags[]=go&tags[]=web` to the query string, percent-encoded.

To leave out an [optional parameter](routing.md#optional-parameters), don't pass it. For a route at `/archive/{year?}`:

```go
r.URLs().Route("archive", nil)                         // "http://example.com/archive"
r.URLs().Route("archive", urls.Params{"year": 2026})   // "http://example.com/archive/2026"
```

An empty or `nil` value leaves an optional parameter out too. When a route has several, as `/archive/{year?}/{month?}` does, a value for `month` without one for `year` is an error, since the month would land where the year goes.

A [wildcard parameter](routing.md#wildcard-parameters) keeps the slashes in its value. For a route at `/files/{path...}`:

```go
r.URLs().Route("files.show", urls.Params{"path": "reports/2026/q3.pdf"})   // "http://example.com/files/reports/2026/q3.pdf"
```

Laravel escapes each value, so a value with a space or a slash in it can't change the shape of the URL.

<a name="domain-parameters"></a>
### Domain parameters

When a route has a [domain](routing.md#domain-routing), its URL uses that domain in place of the request's host, and keeps the request's scheme and port. Parameters in the domain take their values from the same map. For a route named `users.show` at `/users/{user}` on `{account}.example.com`:

```go
r.URLs().Route("users.show", urls.Params{"account": "acme", "user": 1})   // "http://acme.example.com/users/1"
```

A domain parameter's value must be one host label, such as `acme`, and appears in lowercase. A value with a dot or a space is an error.

<a name="your-own-types"></a>
### Your own types

Laravel formats each value as `fmt.Sprint` does, so numbers, strings, and UUIDs need no conversion. A type of your own decides how it appears in a URL with a `String` method:

```go
package store

// A Slug identifies a post in its URL.
type Slug struct {
	Year int
	Name string
}

func (s Slug) String() string {
	return fmt.Sprintf("%d-%s", s.Year, s.Name)
}
```

```go
r.URLs().Route("posts.show", urls.Params{"post": post.Slug})   // "http://example.com/posts/2026-hello-world"
```

<a name="urls-for-paths"></a>
## URLs for paths

When you have a path and no route name, such as a file in your `public` directory, `To` turns the path into a URL:

```go
r.URLs().To("/images/logo.png")   // "http://example.com/images/logo.png"
```

`To` returns a value that is already a URL, such as `https://laravel.com/docs` or `mailto:taylor@laravel.com`, unchanged, so you may pass it a link that came from your data without checking which kind it is.

To build URLs for another host, such as a link from your application to your marketing site, take a copy of the generator with another root:

```go
marketing := r.URLs().WithRoot("https://laravel.com")

marketing.To("/pricing")   // "https://laravel.com/pricing"
```

<a name="urls-outside-a-request"></a>
## URLs outside a request

Some links are made where there is no request to take a host from, such as a program in your module that prints a link to this month's report for your support team. For those, `app.URLs()` returns a generator rooted at `APP_URL`, with the same methods as `r.URLs()`:

```go
// cmd/reports/main.go
package main

import (
	"fmt"
	"log"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/urls"

	"app/bootstrap"
)

func main() {
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		log.Fatal(err)
	}

	link, err := app.URLs().SignedRoute("reports.show", urls.Params{"month": "2026-10"})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(link)
}
```

Set `APP_URL` to the address your visitors use, such as `https://example.com`, so these links work outside your own machine.

<a name="the-current-url"></a>
## The current URL

The request describes the URL it arrived at. These methods suit links that change one thing about the current page, such as a pagination link or a filter:

```go
// For a request to http://example.com/posts?page=2&sort=new

r.Root()      // "http://example.com"
r.FullURL()   // "http://example.com/posts?page=2&sort=new"

r.FullURLWithQuery(url.Values{"page": {"3"}})   // "http://example.com/posts?page=3&sort=new"
r.FullURLWithoutQuery("page")                   // "http://example.com/posts?sort=new"
```

The [requests guide](requests.md#request-path-host-and-method) lists the methods that read the path, the host, and the scheme on their own.

<a name="signed-urls"></a>
## Signed URLs

Some links have to work for a visitor who hasn't signed in: an unsubscribe link in an email, an invitation, a link that downloads one invoice. A signed URL carries a signature made with your [application key](encryption.md#configuration), so your application can tell that nobody has changed the URL since it made it.

`SignedRoute` takes the same arguments as `Route`:

```go
link, err := r.URLs().SignedRoute("unsubscribe", urls.Params{"user": 1})

// "http://example.com/unsubscribe/1?signature=6f1e..."
```

A link that should stop working takes a lifetime. `TemporarySignedRoute` adds the time it expires to the URL and signs that too:

```go
import "time"

link, err := r.URLs().TemporarySignedRoute("invoices.download", 30*time.Minute, urls.Params{"invoice": 7})

// "http://example.com/invoices/7/download?expires=1794268800&signature=9b3c..."
```

A signed URL keeps the `signature` and `expires` query parameters for itself, so both methods return an error when `urls.Params` has a value with either name.

The signature covers the scheme, the host, the path, and the query string. A signed URL proves that your application made the link. It doesn't hide what's in it, so don't put a secret in a parameter.

> [!NOTE]
> Because the scheme is signed, an application behind a proxy must [trust the proxy](middleware.md#trusting-proxies). Otherwise it signs `http` links, or checks an `https` link as if it were `http`, and every signed URL fails.

<a name="validating-signed-route-requests"></a>
### Validating signed route requests

Add the `ValidateSignature` middleware to the route. It answers with a `403` when the signature is missing, doesn't match the URL, or has expired, so the handler only runs for a link your application made:

```go
package routes

import (
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/routing"

	"app/handlers/newsletter"
)

func Web(route *routing.Router) {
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
		return web.RedirectRoute("links.expired", nil)
	}

	return nil
}
```

Set the function as `Render` in the `web.Errors` that your `bootstrap.Options` returns. Returning `nil` leaves every other error to Laravel.

<a name="testing"></a>
## Testing

A test has no request to take a generator from, so let a route make the signed URL and follow it with the [test client](testing.md). Say `POST /newsletter/subscribe` answers with the subscriber's unsubscribe link, as JSON under the key `url`. This test asks for a link, then checks that the link works and that a changed one doesn't:

```go
package routes_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestUnsubscribeLinksAreSigned(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	var body struct {
		URL string `json:"url"`
	}
	client.Post("/newsletter/subscribe", nil).AssertCreated().JSON(&body)

	client.Get(body.URL).AssertOK()
	client.Get(strings.Replace(body.URL, "/unsubscribe/1", "/unsubscribe/2", 1)).AssertForbidden()
}
```
