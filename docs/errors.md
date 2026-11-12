# Error handling

- [Introduction](#introduction)
- [Debug mode](#debug-mode)
- [Returning errors](#returning-errors)
    - [Adding context](#adding-context)
    - [Errors with their own status](#errors-with-their-own-status)
    - [Errors that build their own response](#errors-that-build-their-own-response)
- [HTTP errors](#http-errors)
    - [Headers](#headers)
- [Invalid input](#invalid-input)
- [Failures and expected outcomes](#failures-and-expected-outcomes)
    - [Reporting and carrying on](#reporting-and-carrying-on)
    - [Panics](#panics)
- [Error pages](#error-pages)
- [Customizing the error handler](#customizing-the-error-handler)
    - [Reporting errors](#reporting-errors)
    - [Ignoring errors](#ignoring-errors)
    - [Rendering errors](#rendering-errors)
    - [Adjusting every error response](#adjusting-every-error-response)
    - [Keeping input out of old input](#keeping-input-out-of-old-input)
- [Testing errors](#testing-errors)

<a name="introduction"></a>
## Introduction

Things go wrong in every application: a database goes away, a visitor asks for a post that doesn't exist, a form arrives half filled in. When something goes wrong in a handler or a middleware, return `web.Fail(err)`. Laravel turns the error into a response, a page for a browser and JSON for an API client. It logs the error when the fault is your application's, and it keeps the details away from visitors.

The code your handlers call returns errors as Go code always does. Only the handler, which answers the request, turns an error into a response. A new application handles errors this way with no setup. This guide covers how an error chooses its response, and how to change what Laravel reports and renders.

<a name="debug-mode"></a>
## Debug mode

`APP_DEBUG` in your `.env` file decides how much an error response tells the visitor. With debug mode on, a server error's response shows the error's message and its Go type, and a panic's stack. With debug mode off, it says only "Server Error":

```ini
APP_DEBUG=true
```

Turn debug mode on while you develop, and keep it off in production, where an error's message can reveal a query, a file path, or a credential. Debug mode is off unless you turn it on. Whatever the setting, the error is [logged](logging.md) in full.

<a name="returning-errors"></a>
## Returning errors

An error that says nothing about HTTP is a server error. Laravel answers with a `500` and reports the error:

```go
package users

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	users, err := model.Query[models.User](r.DB()).OrderBy("name").Get(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(users)
}
```

Failing with the error is better than building an error response yourself. The response suits what the client asked for, the error reaches your log and your error tracker, and your application's [error handler](#customizing-the-error-handler) sees every failure in one place.

<a name="adding-context"></a>
### Adding context

A bare error such as `connection refused` doesn't say what your application was doing. Wrap it with `fmt.Errorf` and `%w` as it travels up, so the log line tells the story:

```go
users, err := model.Query[models.User](r.DB()).OrderBy("name").Get(r.Context())
if err != nil {
	return web.Fail(fmt.Errorf("listing users for the directory: %w", err))
}
```

The wrapped error keeps its identity, so `errors.Is` and `errors.As` still find it, and it keeps the status it chose.

Context is for you, not your visitors. When Laravel reports an error, it logs the whole message, but a response shows only the message of the error that chose the status. So a wrapped `404` still tells the visitor "Not Found", and context may name IDs and tenants.

<a name="errors-with-their-own-status"></a>
### Errors with their own status

Some failures are the visitor's to fix or to see: the record doesn't exist, or they aren't allowed to change it. An error chooses its status with a `StatusCode` method. Give one to an error that your data layer returns, and no handler has to translate it:

```go
package store

import "net/http"

// ErrNotFound means no record matched.
var ErrNotFound = notFound{}

type notFound struct{}

func (notFound) Error() string   { return "Not Found" }
func (notFound) StatusCode() int { return http.StatusNotFound }
```

A handler passes whatever `store.FindUser` returned to `web.Fail`, and a missing user is a `404`:

```go
user, err := store.FindUser(r.Context(), id)
if err != nil {
	return web.Fail(err)
}
```

The [database](database.md#handling-errors) works this way: a query that finds no row returns a `*db.NotFoundError`, which responds with a `404`. Its message names the table, so outside debug mode the visitor sees only "Not Found".

A response with a status below `500` shows the message of the error that chose the status, so write that message for the visitor. Context you wrap around the error stays out of the response:

```go
user, err := store.FindUser(r.Context(), id)
if err != nil {
	return web.Fail(fmt.Errorf("loading user %d for the profile page: %w", id, err))
}
```

When `store.FindUser` returns `store.ErrNotFound`, the visitor sees "Not Found" and not the user's ID.

<a name="errors-that-build-their-own-response"></a>
### Errors that build their own response

An error may also build its whole response by implementing `web.Responder`. This suits a failure that always leads to the same place, such as a payment that is required before the visitor may continue:

```go
package billing

import (
	"net/http"

	"github.com/laravel/go-framework/web"
)

// ErrSubscriptionRequired sends the visitor to the plans page.
var ErrSubscriptionRequired = subscriptionRequired{}

type subscriptionRequired struct{}

func (subscriptionRequired) Error() string { return "a subscription is required" }

func (subscriptionRequired) Respond(r *web.Request) *web.Response {
	if r.ExpectsJSON() {
		return web.Abort(http.StatusPaymentRequired)
	}

	return web.RedirectRoute("billing.plans")
}
```

<a name="http-errors"></a>
## HTTP errors

When a handler knows the status it wants, `web.Abort` makes the error response for a status code:

```go
import "net/http"

if !user.IsAdmin {
	return web.Abort(http.StatusForbidden)
}
```

The visitor sees the status's standard text, such as "Forbidden". `web.Abortf` shows a message of your own, formatted as `fmt.Errorf` formats it:

```go
return web.Abortf(http.StatusForbidden, "Only the owner of %s may delete it.", project.Name)
```

An error passed with `%w` is kept as the cause, where `errors.Is` and your log find it.

An HTTP error is a status you chose, not a fault, so Laravel doesn't report it, even a `503`. When something went wrong behind it, give it the cause with `%w` or with a `web.Error`'s `Err` field, and Laravel reports the server error with its cause.

The same field gives a status to an error from a library, which has no `StatusCode` method of its own. This handler answers with a `503` when the search service is down:

```go
results, err := search.Query(r.Context(), r.String("q"))
if err != nil {
	return web.Fail(&web.Error{Status: http.StatusServiceUnavailable, Err: err})
}
```

<a name="headers"></a>
### Headers

Some statuses need a header, such as `Retry-After` on a `503`. Chain `WithHeader` onto the error's response, and Laravel sends the header with its page or JSON:

```go
return web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "60")
```

An error that code below the handler returns carries its headers with it. Build a `web.Error`, set its `Header`, and pass it to `web.Fail`:

```go
return web.Fail(&web.Error{
	Status:  http.StatusServiceUnavailable,
	Message: "We're importing your data. Check back in a minute.",
	Header:  http.Header{"Retry-After": {"60"}},
})
```

<a name="invalid-input"></a>
## Invalid input

When input fails [validation](validation.md), or is the wrong type for [`r.Bind`](requests.md#binding-input-to-a-struct), you get a `web.InputError` that names each field and what is wrong with it. To reject a field for your own reasons, return `web.Invalid` with the field and its message:

```go
if store.EmailTaken(r.Context(), input.Email) {
	return web.Invalid("email", "That email is already registered.")
}
```

For several fields at once, fail with a `web.InputError` of your own, as [Adding errors after validation](validation.md#adding-errors-after-validation) shows.

A client that expects JSON receives a `422` with the messages by field, in the shape that Laravel's frontend libraries read:

```json
{
    "message": "That email is already registered.",
    "errors": {
        "email": ["That email is already registered."]
    }
}
```

A browser form on a route with a session goes back to the page it came from, with the errors and its input in the session, so the form can [show them](validation.md#errors-and-old-input). A route without a session can't carry them, so a browser there gets the `422` error page.

<a name="failures-and-expected-outcomes"></a>
## Failures and expected outcomes

Fail when the request can't be answered. An outcome your application expects, such as a search with no results or a coupon that has expired, is a normal response, so build it and return it.

<a name="reporting-and-carrying-on"></a>
### Reporting and carrying on

Sometimes a failure shouldn't fail the request. If the search index can't be updated, the post is still saved. `r.Report` logs the error and passes it to your [report hook](#reporting-errors), as a server error passed to `web.Fail` is, and the handler carries on. It reports only what `web.Fail` would, so reporting a `404` does nothing:

```go
if err := store.IndexPost(r.Context(), post); err != nil {
	r.Report(fmt.Errorf("indexing post %d for search: %w", post.ID, err))
}

return web.Created(post)
```

<a name="panics"></a>
### Panics

Laravel recovers a panic in a handler or a middleware, and answers with a `500`. The error it reports is a `*web.PanicError`, which holds the panic's value and the stack of the goroutine that panicked. The server keeps serving other requests.

A panic in a goroutine that you start yourself isn't recovered, because Go gives a goroutine's panic to nobody else, and it ends the process. Recover in any goroutine whose work may panic.

Panic for a bug, such as an index that can't be out of range. For anything that can happen while your application runs correctly, return an error.

<a name="error-pages"></a>
## Error pages

Laravel renders an error for the client that sent the request. A request that [expects JSON](requests.md#content-negotiation) receives an object with a `message`:

```json
{
    "message": "Not Found"
}
```

Every other request receives a small HTML page with the status and the message. For a server error outside debug mode, both forms say "Server Error" and nothing more.

To show an error page in your application's own design, give the `Errors` option a `View` function that returns your view for a status, as [Views](views.md#error-pages) describes. An Inertia application renders errors with the page component that its middleware's `ErrorPage` field names, as [Inertia](inertia.md#error-pages) describes. For any other change, [render errors yourself](#rendering-errors).

<a name="customizing-the-error-handler"></a>
## Customizing the error handler

The `Errors` option in `bootstrap/app.go` changes how your application reports and renders errors. Each of its fields is a function, and each is optional. `View` returns your own [error page](views.md#error-pages), and this example sets the other four:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/web"

	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
		Errors: web.Errors{
			Ignore:  ignoreError,
			Report:  reportError,
			Render:  renderError,
			Respond: finishError,
		},
	}
}
```

The sections below define each function in the same package.

<a name="reporting-errors"></a>
### Reporting errors

Laravel reports server errors, which are those with a status of `500` or above, and leaves client errors such as a `404` alone. It also leaves alone an [HTTP error](#http-errors) without a cause, which the handler chose on purpose, and an error caused by the visitor leaving, such as a query that [stopped with the request](context.md#when-a-request-ends).

To report an error, Laravel logs it at the `error` level with the request's method and path, then calls your `Report` function with the request and the error. That's where you send the error to an error tracker:

```go
func reportError(r *web.Request, err error) {
	// Send err to your error tracker, tagged with r.Route().Name and r.ID()...
}
```

<a name="ignoring-errors"></a>
### Ignoring errors

Some server errors aren't worth a log line or an alert, such as a failure from a service you already monitor elsewhere. `Ignore` returns `true` for an error that shouldn't be reported. The visitor still receives the error response:

```go
func ignoreError(err error) bool {
	return errors.Is(err, billing.ErrProviderUnavailable)
}
```

<a name="rendering-errors"></a>
### Rendering errors

`Render` returns the response for an error, or `nil` to let Laravel render it. It runs for every error, including a `404` for a path that no route matches. Say your blog moved to its own domain. This function sends the old addresses there, and leaves every other error to Laravel:

```go
import (
	"net/http"
	"strings"
)

func renderError(r *web.Request, err error) *web.Response {
	if web.StatusOf(err) == http.StatusNotFound && strings.HasPrefix(r.URL.Path, "/blog/") {
		return web.Redirect("https://blog.example.com" + strings.TrimPrefix(r.URL.Path, "/blog"))
	}

	return nil
}
```

`web.StatusOf` returns the status an error responds with. When `Render` builds a page of its own, show `web.PublicMessage(r, err)` rather than `err.Error()`. It leaves out wrapped context and, outside debug mode, hides the details of a server error, as Laravel's own page does.

<a name="adjusting-every-error-response"></a>
### Adjusting every error response

`Respond` is called with every error response, whether `Render` made it or Laravel did, and returns the response to send. Use it for a change that applies to all of them, such as a header that keeps error pages out of caches:

```go
func finishError(r *web.Request, res *web.Response, err error) *web.Response {
	return res.WithHeader("Cache-Control", "no-store")
}
```

<a name="keeping-input-out-of-old-input"></a>
### Keeping input out of old input

When an invalid form goes back, Laravel flashes its input to the session as [old input](validation.md#errors-and-old-input). It never flashes `password`, `password_confirmation`, or `current_password`. To keep other sensitive fields out of the session, list them in the `Errors` option's `DontFlash` field. Use dots for nested fields:

```go
Errors: web.Errors{
	DontFlash: []string{"ssn", "card.number", "card.cvc"},
},
```

`WithInput` on a [redirect](responses.md#redirecting-with-flashed-session-data) leaves out the same fields.

<a name="testing-errors"></a>
## Testing errors

The [test client](testing.md) returns an error response like any other, so assert on its status and body. The application under test runs in debug mode and logs to the test, so when a request fails with a `500` you didn't expect, the test's output shows the error that caused it:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestAMissingUserIsNotFound(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Get("/users/999").AssertNotFound()

	client.GetJSON("/api/users/999").
		AssertNotFound().
		AssertJSON(map[string]any{"message": "Not Found"})
}

func TestARegisteredEmailIsRejected(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.PostJSON("/api/users", map[string]string{"email": "taylor@example.com"}).
		AssertInvalid("email")
}
```

A test response also keeps the error it was rendered from, and the errors its request reported. Say your `/checkout` handler fails with `billing.ErrCardDeclined` for a declined card. `AssertError` checks the error with `errors.Is`, `AssertReported` checks that the request reported a matching error, including one passed to `r.Report`, and `AssertNothingReported` checks that it reported none:

```go
func TestADeclinedCardIsAPaymentError(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Post("/checkout", url.Values{"card": {"4000000000000002"}}).
		AssertStatus(http.StatusPaymentRequired).
		AssertError(billing.ErrCardDeclined).
		AssertNothingReported()
}
```

To check an error's type, read the response's `Cause` field with `errors.AsType`. The `Reported` field holds every error the request reported.

To test what visitors see in production, turn debug mode off in the test's [configuration](configuration.md#configuration-in-tests):

```go
func TestServerErrorsHideTheirDetails(t *testing.T) {
	options := bootstrap.Options()
	options.Config = laraveltest.Config()
	options.Config.App.Debug = false

	client := laraveltest.New(t, options)

	client.Get("/reports/broken").
		AssertStatus(500).
		AssertSee("Server Error").
		AssertDontSee("connection refused")
}
```
