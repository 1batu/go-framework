# Logging

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Log levels](#log-levels)
    - [Formats](#formats)
- [Writing log messages](#writing-log-messages)
    - [Structured fields](#structured-fields)
- [Request context](#request-context)
    - [Request IDs](#request-ids)
    - [Adding context](#adding-context)
- [Errors and panics](#errors-and-panics)
- [Framework log lines](#framework-log-lines)
- [Sending logs elsewhere](#sending-logs-elsewhere)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

When something goes wrong in production, your logs are how you find out what happened. Laravel logs with `log/slog`, Go's structured logger, so you write log messages with the standard library and every Go package that logs with `slog` writes to the same place.

A new application logs to standard error, which is where your terminal shows it in development and where a host such as Laravel Cloud collects it in production. Laravel writes one line for each request and one for each error, and adds the request's ID to every line that a request causes.

<a name="configuration"></a>
## Configuration

Two variables in your `.env` file configure the logger:

```ini
LOG_LEVEL=info
LOG_FORMAT=text
```

<a name="log-levels"></a>
### Log levels

`LOG_LEVEL` is the lowest level that is written. Messages below it are dropped:

| Level | Use it for |
| --- | --- |
| `debug` | Detail that helps while you develop, and that production doesn't need. |
| `info` | Things that happened as they should, such as a request or a placed order. This is the default. |
| `warning` | Something unexpected that the application handled. |
| `error` | A failure that someone should look at. |

`warn` means the same as `warning`. Laravel also accepts the other level names that syslog defines, and maps each to the nearest of these four: `notice` is `info`, and `critical`, `alert`, and `emergency` are `error`.

<a name="formats"></a>
### Formats

`LOG_FORMAT` is `text` or `json`. The `text` format, which is the default, writes each message as `key=value` pairs that are comfortable to read in a terminal:

```text
time=2026-11-10T03:53:15.478Z level=INFO msg="GET /api/version 200" status=200 duration_ms=0.309 request_id=ab42b08da41e7b2ddd21a1bf552b06d7
```

The `json` format writes each message as one JSON object, which log services parse into fields you can search. Use it in production:

```json
{"time":"2026-11-10T03:53:15.478Z","level":"INFO","msg":"GET /api/version 200","status":200,"duration_ms":0.309,"request_id":"ab42b08da41e7b2ddd21a1bf552b06d7"}
```

<a name="writing-log-messages"></a>
## Writing log messages

Log with the functions of `log/slog`. In a handler, use the ones that take a context, and pass the request's:

```go
package orders

import (
	"log/slog"

	"github.com/laravel/go-framework/web"

	"app/store"
)

func Store(r *web.Request) *web.Response {
	order, err := store.PlaceOrder(r.Context(), r.Int("product"))
	if err != nil {
		return web.Fail(err)
	}

	slog.InfoContext(r.Context(), "Order placed.", "order", order.ID, "total", order.Total)

	return web.Created(order)
}
```

There is a function for each level: `slog.DebugContext`, `slog.InfoContext`, `slog.WarnContext`, and `slog.ErrorContext`.

Code that runs below your handlers logs the same way, with the context it was given. That's one more reason to [pass the context](context.md) to every function that does work for a request.

<a name="structured-fields"></a>
### Structured fields

Put the values that vary in fields, not in the message. A message that stays the same is one you can search for and count, and the fields are what you filter by:

```go
// Every order makes a different message, so they can't be grouped.
slog.InfoContext(ctx, fmt.Sprintf("Order %d placed for %s.", order.ID, user.Email))

// One message, with the details in fields.
slog.InfoContext(ctx, "Order placed.", "order", order.ID, "email", user.Email)
```

Fields are pairs of a key and a value. For several fields that belong together, `slog.Group` nests them under one key:

```go
slog.InfoContext(ctx, "Order placed.",
	"order", order.ID,
	slog.Group("customer", "id", user.ID, "plan", user.Plan),
)
```

Don't log secrets or personal data that you wouldn't store, such as passwords, tokens, and card numbers. Logs often live longer and travel further than the database they describe.

<a name="request-context"></a>
## Request context

<a name="request-ids"></a>
### Request IDs

Laravel gives each request an ID and adds it, as `request_id`, to every message logged with that request's context. Searching your logs for one ID finds everything the request did, in order:

```text
level=INFO msg="Order placed." order=1042 request_id=ab42b08da41e7b2ddd21a1bf552b06d7
level=ERROR msg="sending the receipt for order 1042: connection refused" method=POST path=/orders request_id=ab42b08da41e7b2ddd21a1bf552b06d7
level=INFO msg="POST /orders 500" status=500 duration_ms=48.2 request_id=ab42b08da41e7b2ddd21a1bf552b06d7
```

A message logged without the request's context, as with `slog.Info`, has no ID. That is what the functions ending in `Context` are for.

When a request arrives with an `X-Request-Id` header, as it does behind most load balancers, Laravel keeps that ID, so one ID follows the request through every service that handles it. Otherwise it makes a new one. Either way, the response carries the ID in its `X-Request-Id` header, which is what to ask a customer for when they report a problem.

A handler reads the ID with `r.ID()`, and code that has only a context reads it with `web.RequestID(ctx)`.

<a name="adding-context"></a>
### Adding context

To add the same fields to several messages, make a logger that has them with `slog.With`, and log through it:

```go
log := slog.With("order", order.ID, "customer", user.ID)

log.InfoContext(ctx, "Payment authorized.")
log.InfoContext(ctx, "Receipt sent.")
```

<a name="errors-and-panics"></a>
## Errors and panics

You don't log an error that a handler passes to `web.Fail`. Laravel [reports](errors.md#reporting-errors) each server error at the `error` level, except a status you chose with `web.Abort`, with the error's message and the request's method and path. A panic is reported the same way, and its log line has a `stack` field that shows where it happened.

Log an error yourself only when you handle it and carry on. [`r.Report`](errors.md#reporting-and-carrying-on) does that and also passes the error to your error tracker.

Log an error or return it, and not both. An error that is logged at every level it passes through appears in your logs several times, and each copy looks like a separate failure.

<a name="framework-log-lines"></a>
## Framework log lines

Laravel writes one `info` line when each request finishes, with the method, the path, the status, and how long the response took in milliseconds:

```text
level=INFO msg="GET /users/7 200" status=200 duration_ms=1.482 request_id=3f9c2a6e5b1d4c7f8a0e9d2b6c4f1a3e
```

While you develop, with `APP_ENV=local` and the `text` format, the request lines are shorter, so the server's output is easy to follow:

```text
GET     /users/7  200  1.5ms
```

Other messages keep their `key=value` pairs, and every other environment logs the full request line.

A request whose visitor left before the response was ready shows the status `499`, which no client receives. It's the status nginx logs for the same event.

Requests to the [health route](routing.md#the-health-route) are logged at the `debug` level, so a load balancer that checks every few seconds doesn't fill your logs.

To quiet the request lines, raise `LOG_LEVEL` to `warning`. You'll still see every reported error.

<a name="sending-logs-elsewhere"></a>
## Sending logs elsewhere

Writing to standard error suits most hosts, which collect it for you. To send logs to a file, to a service, or through a handler from another package, give your application a logger of your own with the `Logger` option in `bootstrap/app.go`:

```go
package bootstrap

import (
	"log/slog"
	"os"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/web"
)

func Options() laravel.Options {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})

	return laravel.Options{
		Logger: slog.New(web.LogHandler(handler)),

		// ...
	}
}
```

`web.LogHandler` wraps any `slog.Handler` and adds the request's ID to each message, so keep it around the handler you choose. A logger you supply ignores `LOG_LEVEL` and `LOG_FORMAT`, because its handler carries its own settings.

When your application starts, Laravel makes its logger the default for `log/slog`, so the `slog` functions and the application write to the same place.

<a name="testing"></a>
## Testing

An application built with [`laraveltest.New`](testing.md#writing-tests) writes its request lines and its reported errors to the test. `go test` shows a test's log when the test fails, or always with `-v`, so a failing test comes with the requests it sent and the errors that led up to the failure.

The messages your own code logs go to the default logger of `log/slog`. Only [running the application](#sending-logs-elsewhere) points that logger at the application's, so in a test those messages go to standard error. To assert on what your code logged, make a logger that writes to a buffer the default one for the length of the test:

```go
package routes_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/web"

	"app/bootstrap"
)

func TestPlacingAnOrderIsLogged(t *testing.T) {
	var logs bytes.Buffer

	previous := slog.Default()
	slog.SetDefault(slog.New(web.LogHandler(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })

	laraveltest.New(t, bootstrap.Options()).Post("/orders", nil).AssertCreated()

	if !strings.Contains(logs.String(), `msg="Order placed."`) {
		t.Errorf("the order wasn't logged:\n%s", logs.String())
	}
}
```

The default logger belongs to the whole process, so don't call `t.Parallel()` in a test that replaces it.
