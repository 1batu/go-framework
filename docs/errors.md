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
- [Testing errors](#testing-errors)

<a name="introduction"></a>
## Introduction

When something goes wrong in a handler or a middleware, return `web.Fail(err)`. Laravel turns the error into a response: a page for a browser, JSON for an API client. It logs the error when the fault is your application's, and it keeps the details away from visitors.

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
	"github.com/laravel/go-framework/web"

	"app/store"
)

func Index(r *web.Request) *web.Response {
	users, err := store.AllUsers(r.Context())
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
users, err := store.AllUsers(r.Context())
if err != nil {
	return web.Fail(fmt.Errorf("listing users for the directory: %w", err))
}
```

The wrapped error keeps its identity, so `errors.Is` and `errors.As` still find it, and it keeps the status it chose.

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

`web.StatusOf(err)` returns the status that an error responds with, which is `500` for an error without the method.

> [!WARNING]
> A response with a status below `500` shows the error's message to the visitor, and that includes any context you wrapped around it. Write those messages for the visitor, and wrap a client error only with words you'd show them.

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

	return web.RedirectRoute("billing.plans", nil)
}
```

When `Respond` returns `nil` or a `web.Fail` response, Laravel renders the original error as it renders any other.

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

<a name="headers"></a>
### Headers

Some statuses need a header, such as `Retry-After` on a `503`. Build a `web.Error` yourself, set its `Header`, and pass it to `web.Fail`:

```go
return web.Fail(&web.Error{
	Status:  http.StatusServiceUnavailable,
	Message: "We're importing your data. Check back in a minute.",
	Header:  http.Header{"Retry-After": {"60"}},
})
```

<a name="invalid-input"></a>
## Invalid input

When input fails [validation](validation.md), or is the wrong type for [`r.Bind`](requests.md#binding-input-to-a-struct), you get a `web.InputError` that names each field and what is wrong with it. Fail with one yourself to reject input for your own reasons:

```go
if store.EmailTaken(r.Context(), input.Email) {
	return web.Fail(&web.InputError{Fields: validation.Errors{
		{Field: "email", Messages: []string{"That email is already registered."}},
	}})
}
```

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

Sometimes a failure shouldn't fail the request. If the welcome email can't be sent, the account still exists. `r.Report` logs the error and passes it to your [report hook](#reporting-errors), as a server error passed to `web.Fail` is, and the handler carries on:

```go
if err := mailer.SendWelcome(r.Context(), user); err != nil {
	r.Report(fmt.Errorf("sending the welcome email to user %d: %w", user.ID, err))
}

return web.Created(user)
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

In debug mode, a server error's JSON also has an `exception` key with the error's Go type, and a panic's has its `trace`.

Every other request receives a small HTML page with the status and the message. For a server error outside debug mode, both forms say "Server Error" and nothing more.

To show pages in your application's own design, [render errors yourself](#rendering-errors).

<a name="customizing-the-error-handler"></a>
## Customizing the error handler

The `Errors` option in `bootstrap/app.go` changes how your application reports and renders errors. Each of its four fields is a function, and each is optional:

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

Laravel reports server errors, which are those with a status of `500` or above, and leaves client errors such as a `404` alone. It also leaves alone an [HTTP error](#http-errors) without a cause, such as `web.Abort(http.StatusServiceUnavailable)`, since the handler chose that status on purpose. It also leaves alone an error that the [end of the request's context](context.md#when-a-request-ends) caused, such as a query that stopped when the visitor left. A route's timeout is reported once, as a `503`. To report is to log the error at the `ERROR` level with the request's method and path. `Report` is called after that, with the request and the error, so it's where you send the error to an error tracker:

```go
func reportError(r *web.Request, err error) {
	tracker.Capture(r.Context(), err, tracker.Tags{
		"route":      r.Route().Name,
		"request_id": r.ID(),
	})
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

`Render` returns the response for an error, or `nil` to let Laravel render it. Use it to show error pages in your own design, or to send one kind of error somewhere else:

```go
func renderError(r *web.Request, err error) *web.Response {
	if r.ExpectsJSON() {
		return nil
	}

	switch status := web.StatusOf(err); status {
	case http.StatusNotFound:
		return web.HTML(pages.NotFound()).WithStatus(status)
	case http.StatusInternalServerError:
		return web.HTML(pages.ServerError()).WithStatus(status)
	}

	return nil
}
```

`Render` runs for every error, including a `404` for a path that no route matches. Don't show `err.Error()` on a server error's page. Outside debug mode it's the detail that Laravel's own page leaves out.

If the response that `Render` returns can't be built, such as JSON that fails to encode, Laravel falls back to its own error page, so a broken error page never hides the error behind it.

<a name="adjusting-every-error-response"></a>
### Adjusting every error response

`Respond` is called with every error response, whether `Render` made it or Laravel did, and returns the response to send. Use it for a change that applies to all of them, such as a header that keeps error pages out of caches:

```go
func finishError(r *web.Request, res *web.Response, err error) *web.Response {
	return res.WithHeader("Cache-Control", "no-store")
}
```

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
