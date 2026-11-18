# Logging

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Log levels](#log-levels)
    - [Formats](#formats)
    - [Channels](#channels)
    - [Channel levels and formats](#channel-levels-and-formats)
- [Writing log messages](#writing-log-messages)
    - [Structured fields](#structured-fields)
    - [Adding context](#adding-context)
- [Request IDs](#request-ids)
    - [Commands, jobs, and scheduled tasks](#command-context)
- [Errors and panics](#errors-and-panics)
- [The request log](#the-request-log)
- [Sending logs elsewhere](#sending-logs-elsewhere)
    - [Sentry](#sentry)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

When something goes wrong in production, your logs are how you find out what happened. Laravel logs with `log/slog`, Go's structured logger, so you write log messages with the standard library and every Go package that logs with `slog` writes to the same place.

Laravel writes your logs to standard error, to a file for each day, or to both. Standard error is where your terminal shows them in development and where a host such as Laravel Cloud collects them in production. Laravel writes one line for each request and one for each error. It tags every line with the request, command, job, or scheduled task that wrote it, so you can follow one request through logs that many requests write at once.

<a name="configuration"></a>
## Configuration

Variables in your `.env` file configure the logger. A new application's `.env` writes `info` messages and above to your terminal, and keeps only warnings and errors in its daily files:

```ini
LOG_CHANNEL=stderr,daily
LOG_LEVEL=info
LOG_DAILY_LEVEL=warning
```

The logger reads these variables:

| Variable | What it sets | Default |
| --- | --- | --- |
| `LOG_LEVEL` | The lowest [level](#log-levels) that is written | `info` |
| `LOG_FORMAT` | The [format](#formats): `text` or `json` | `text` |
| `LOG_CHANNEL` | The [channels](#channels) to write to, such as `stderr,daily` | `stderr` |
| `LOG_DAILY_LEVEL`, `LOG_STDERR_LEVEL`, `LOG_STDOUT_LEVEL` | A [channel's own level](#channel-levels-and-formats) | `LOG_LEVEL` |
| `LOG_DAILY_FORMAT`, `LOG_STDERR_FORMAT`, `LOG_STDOUT_FORMAT` | A [channel's own format](#channel-levels-and-formats) | `LOG_FORMAT` |
| `LOG_DAILY_DAYS` | How many days of files the `daily` channel keeps, or `0` to keep them all | `14` |

<a name="log-levels"></a>
### Log levels

`LOG_LEVEL` is the lowest level that is written. Messages below it are dropped:

| Level | Use it for |
| --- | --- |
| `debug` | Detail that helps while you develop, and that production doesn't need. Laravel also [logs each query](database.md#logging-queries) at this level. |
| `info` | Things that happened as they should, such as a request or a placed order. This is the default. |
| `warning` | Something unexpected that the application handled. |
| `error` | A failure that someone should look at. |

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

<a name="channels"></a>
### Channels

Channels decide where the logger writes:

| Channel | Where |
| --- | --- |
| `stderr` | Standard error, where process managers and containers collect logs. The default. |
| `stdout` | Standard output. |
| `daily` | A file for each day in `storage/logs`, such as `laravel-2026-11-12.log`. |

To write to more than one channel, list them with commas, as a new application's `LOG_CHANNEL=stderr,daily` does. Every channel receives every message at or above its level.

The `daily` channel keeps `LOG_DAILY_DAYS` days of files and deletes older ones. On a host that collects standard error, such as Laravel Cloud, you may leave `daily` out, since the host already keeps your logs.

<a name="channel-levels-and-formats"></a>
### Channel levels and formats

`LOG_LEVEL` and `LOG_FORMAT` apply to every channel, unless the channel has its own. Name the channel in the variable to give it a level or format of its own. This `.env` shows `debug` messages in your terminal, and writes only errors to the daily files, as JSON:

```ini
LOG_CHANNEL=stderr,daily
LOG_LEVEL=debug
LOG_DAILY_LEVEL=error
LOG_DAILY_FORMAT=json
```

The variables fill [`cfg.Log`](configuration.md#the-built-in-settings), where each channel is a `config.LogChannel`.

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
	order, err := store.PlaceOrder(r, r.Int("product"))
	if err != nil {
		return web.Fail(err)
	}

	slog.InfoContext(r, "Order placed.", "order", order.ID, "total", order.Total)

	return web.Created(order)
}
```

There is a function for each level: `slog.DebugContext`, `slog.InfoContext`, `slog.WarnContext`, and `slog.ErrorContext`.

Code that runs below your handlers logs the same way, with the context it was given. That's one more reason to [pass the context](context.md) to every function that does work for a request.

<a name="structured-fields"></a>
### Structured fields

Put the values that vary in fields, not in the message. A message that stays the same is one you can search for and count, and the fields are what you filter by. These lines would go in the handler above, with `ctx` set to `r`:

```go
// Every order makes a different message, so they can't be grouped.
slog.InfoContext(ctx, fmt.Sprintf("Order %d placed for %s.", order.ID, order.Email))

// One message, with the details in fields.
slog.InfoContext(ctx, "Order placed.", "order", order.ID, "email", order.Email)
```

Fields are pairs of a key and a value. For several fields that belong together, `slog.Group` nests them under one key:

```go
slog.InfoContext(ctx, "Order placed.",
	"order", order.ID,
	slog.Group("customer", "id", order.UserID, "email", order.Email),
)
```

Don't log secrets or personal data that you wouldn't store, such as passwords, tokens, and card numbers. Logs often live longer and travel further than the database they describe.

<a name="adding-context"></a>
### Adding context

To add the same fields to several messages in one function, make a logger that has them with `slog.With`, and log through it:

```go
log := slog.With("order", order.ID, "customer", order.UserID)

log.InfoContext(ctx, "Payment authorized.")
log.InfoContext(ctx, "Receipt sent.")
```

Sometimes every message a request writes should say who it was for, such as the tenant in a multi-tenant application. A logger made with `slog.With` only reaches the code you hand it to. Add the value to the request's context with [`log.With`](context.md#values-for-log-lines-and-jobs) from Laravel's `log` package instead, and every message logged with that context carries it. The value reaches the code the request calls, the error the request reports, and the [queued jobs](queues.md) it dispatches. The values follow the message's own fields:

```text
level=INFO msg="Order placed." order=1042 request_id=ab42b08da41e7b2ddd21a1bf552b06d7 tenant=acme
```

The line Laravel writes as the request finishes is logged with the context the request started with, so it carries the request's ID but not the values that a middleware adds. To keep a value out of the logs but still pass it to queued jobs, add it with [`log.WithHidden`](context.md#hidden-values).

<a name="request-ids"></a>
## Request IDs

Laravel gives each request an ID and adds it, as `request_id`, to every message logged with that request's context. Searching your logs for one ID finds everything the request did, in order:

```text
level=INFO msg="Order placed." order=1042 request_id=ab42b08da41e7b2ddd21a1bf552b06d7
level=ERROR msg="sending the receipt for order 1042: connection refused" method=POST path=/orders request_id=ab42b08da41e7b2ddd21a1bf552b06d7
level=INFO msg="POST /orders 500" status=500 duration_ms=48.2 request_id=ab42b08da41e7b2ddd21a1bf552b06d7
```

A message logged without the request's context, as with `slog.Info`, has no ID. That is what the functions ending in `Context` are for.

When a request arrives with an `X-Request-Id` header, as it does behind most load balancers, Laravel keeps that ID, so one ID follows the request through every service that handles it. Otherwise it makes a new one. Either way, the response carries the ID in its `X-Request-Id` header, which is what to ask a customer for when they report a problem.

A handler reads the ID with `r.ID()`, and code that has only a context reads it with `web.RequestID(ctx)`.

<a name="command-context"></a>
### Commands, jobs, and scheduled tasks

Work outside a request is tagged too. Every line logged with a [command's](console.md) context names the command, and every line a [queued job](queues.md) logs names the job and its ID:

```text
level=INFO msg="Generating the monthly report." command=reports:generate
level=ERROR msg="the invoice couldn't be sent" attempt=3 job=app/jobs.SendInvoice job_id=019a7c41-6f0e-7b2a-9d1e-3c5b8f2a4e60 tenant=acme
```

A [scheduled task's](scheduling.md) lines carry `task`, its name, and a [tick's](scheduling.md#ticks) lines carry `tick`. [Long-running commands](console.md#long-running-commands), such as `serve`, `queue:work`, and `schedule:work`, don't name themselves, so the lines of the requests, jobs, and tasks they run name only those.

<a name="errors-and-panics"></a>
## Errors and panics

You don't log an error that a handler passes to `web.Fail`. Laravel [reports](errors.md#reporting-errors) each server error at the `error` level, except a status you chose with `web.Abort`, with the error's message and the request's method and path. A panic is reported the same way, and its log line has a `stack` field that shows where it happened.

Log an error yourself only when you handle it and carry on. [`r.Report`](errors.md#reporting-and-carrying-on) in a handler, and `laravel.Report(ctx, err)` everywhere else, do that and also pass the error to your error tracker.

Log an error or return it, and not both. An error that is logged at every level it passes through appears in your logs several times, and each copy looks like a separate failure.

<a name="the-request-log"></a>
## The request log

Laravel writes one `info` line when each request finishes, with the method, the path, the status, and how long the response took in milliseconds:

```text
level=INFO msg="GET /users/7 200" status=200 duration_ms=1.482 request_id=3f9c2a6e5b1d4c7f8a0e9d2b6c4f1a3e
```

While you develop, with `APP_ENV=local` and the `text` format, the request lines on standard error and standard output show only the method, path, status, and duration. The daily files keep every field:

```text
GET     /users/7  200  1.5ms
```

To quiet the request lines, raise `LOG_LEVEL` to `warning`. You'll still see every reported error. Requests to the [health route](routing.md#the-health-route) are logged at the `debug` level, so a load balancer that checks every few seconds doesn't fill your logs.

<a name="sending-logs-elsewhere"></a>
## Sending logs elsewhere

The channels suit most applications. To send some of your logs to a service as well, such as your errors to an error tracker, add a handler beside the channels with the `LogHandler` option, as the [Sentry](#sentry) example below does. To replace the channels with a handler from another package, give your application a logger of your own with the `Logger` option in `bootstrap/app.go`:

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

`web.LogHandler` wraps any `slog.Handler` and adds the request's ID, the command, job, or task, and the [context's values](#adding-context) to each message, so keep it around the handler you choose. A logger you supply replaces the channels, and ignores the `LOG_` variables, because its handler carries its own settings.

When your application starts, Laravel makes its logger the default for `log/slog`, so the `slog` functions and the application write to the same place.

<a name="sentry"></a>
### Sentry

Your logs show you a failure once you go looking for it. An error tracker such as [Sentry](https://sentry.io) tells your team when one happens. To send your errors to Sentry, add Sentry's Go SDK and its `slog` handler to your application:

```shell
go get github.com/getsentry/sentry-go github.com/getsentry/sentry-go/slog
```

Then start Sentry with the `LogHandler` option in `bootstrap/app.go`, with the DSN from your `.env`. An empty `SENTRY_DSN`, as in development and tests, sends nothing. The handler it returns adds Sentry's `slog` handler beside your channels, which sends your error lines to Sentry as Sentry logs, with each line's attributes:

```go
package bootstrap

import (
	"context"
	"log/slog"
	"time"

	"github.com/getsentry/sentry-go"
	sentryslog "github.com/getsentry/sentry-go/slog"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/web"
)

func Options() laravel.Options {
	return laravel.Options{
		LogHandler: errorTracking,

		// ...
	}
}

// errorTracking starts Sentry, and sends the application's errors to it.
func errorTracking(next slog.Handler, env *config.Env) (slog.Handler, error) {
	transport := sentry.NewHTTPSyncTransport()
	transport.Timeout = 3 * time.Second

	err := sentry.Init(sentry.ClientOptions{
		Dsn:         env.String("SENTRY_DSN", ""),
		Environment: env.String("APP_ENV", "production"),
		Transport:   transport,
	})
	if err != nil {
		return nil, err
	}

	errors := sentryslog.Option{LogLevel: []slog.Level{slog.LevelError}}.NewSentryHandler(context.Background())

	return slog.NewMultiHandler(next, web.LogHandler(errors)), nil
}
```

A `SENTRY_DSN` that isn't valid stops your application from starting. The sync transport sends each error before the report returns, so an error isn't lost when a deploy stops the server right after it.

A job or a scheduled task that fails doesn't call the report hook below, so its failure reaches Sentry through this handler. `next` is your application's own handler, which keeps writing every line to your channels. Wrapping Sentry's handler with `web.LogHandler` gives each of its lines the job, its ID, and the [values you added](#adding-context), such as `tenant`. Start Sentry in `LogHandler`, as here, rather than in `services.New`: Sentry's handler sends through the client that exists when the handler is made, and Laravel makes your logger before it builds your services.

Laravel calls your [report hook](errors.md#reporting-errors) with each server error that a request, `r.Report`, or `laravel.Report` reports. Send the error to Sentry there, tagged with the request's ID and the [values you added](#adding-context) to its context:

```go
package bootstrap

import (
	"context"

	"github.com/getsentry/sentry-go"

	"github.com/laravel/go-framework/log"
	"github.com/laravel/go-framework/web"
)

func reportError(ctx context.Context, err error) {
	sentry.WithScope(func(scope *sentry.Scope) {
		if id := web.RequestID(ctx); id != "" {
			scope.SetTag("request_id", id)
		}
		for _, attr := range log.Attrs(ctx) {
			scope.SetTag(attr.Key, attr.Value.String())
		}

		sentry.CaptureException(err)
	})
}
```

Name it in `bootstrap/app.go` with `Errors: web.Errors{Report: reportError}`. Each reported error then reaches Sentry twice: as an issue from the report hook, with its stack, and as a log line from the handler. To export traces to Sentry too, see [Tracing](tracing.md#sentry).

<a name="testing"></a>
## Testing

An application built with [`laraveltest.New`](testing.md#writing-tests) writes its request lines and its reported errors to the test. `go test` shows a test's log when the test fails, or always with `-v`, so a failing test comes with the requests it sent and the errors that led up to the failure.

The messages your own code logs go to the default logger of `log/slog`. Only [running the application](#sending-logs-elsewhere) points that logger at the application's, so in a test those messages go to standard error. To assert on what your code logged, make a logger that writes to a buffer the default one for the length of the test:

```go
package feature_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/laravel/go-framework/web"

	"app/tests"
)

func TestPlacingAnOrderIsLogged(t *testing.T) {
	var logs bytes.Buffer

	previous := slog.Default()
	slog.SetDefault(slog.New(web.LogHandler(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(func() { slog.SetDefault(previous) })

	tests.New(t).Post("/orders", nil).AssertCreated()

	if !strings.Contains(logs.String(), `msg="Order placed."`) {
		t.Errorf("the order wasn't logged:\n%s", logs.String())
	}
}
```

The default logger belongs to the whole process, so don't call `t.Parallel()` in a test that replaces it.
