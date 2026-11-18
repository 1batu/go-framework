# The context

- [Introduction](#introduction)
- [What the context carries](#what-the-context-carries)
    - [The application](#the-application)
    - [The context of each entry point](#the-context-of-each-entry-point)
    - [The request's ID](#the-requests-id)
    - [Values for log lines and jobs](#values-for-log-lines-and-jobs)
    - [Hidden values](#hidden-values)
    - [Adding values of your own](#adding-values-of-your-own)
- [Passing the context on](#passing-the-context-on)
- [When a request ends](#when-a-request-ends)
    - [Finding out why](#finding-out-why)
- [Running work after the response](#running-work-after-the-response)
- [Background work](#background-work)

<a name="introduction"></a>
## Introduction

A handler rarely does all of its work itself. It loads a model, calls another service, and writes a log line, and each of those needs to know which application it belongs to, which request it works for, and whether anyone is still waiting for the answer. In Go, a `context.Context` carries all three, so Laravel gives every piece of code it runs a context that carries your application.

The request is itself a context. A handler passes `r` to whatever asks for one, and the code it calls reaches your database, your configuration, and your services through it:

```go
package users

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

`r` is the standard request's context, which `r.Context()` also returns, so every Go library that takes a context accepts it as well.

<a name="what-the-context-carries"></a>
## What the context carries

<a name="the-application"></a>
### The application

The context carries your application. Each of Laravel's packages reads what it needs from the `ctx` you pass it, so no function needs your application as an argument of its own:

- `config.From(ctx)` returns the [configuration](configuration.md#accessing-configuration-values).
- `services.From(ctx)` returns your application's own [services](structure.md#the-services-directory).
- `model.Find[models.Post](ctx, id)` and the other [model](models.md) and [query](queries.md) functions run on the application's database. Inside [`db.Transaction`](database.md#transactions), they run in the transaction.
- `auth.User[models.User](ctx)` returns the [logged-in user](authentication.md#retrieving-the-logged-in-user), during a request.
- `laravel.Report(ctx, err)` [reports an error](errors.md#reporting-and-carrying-on) to your report hook and carries on, as `r.Report` does in a handler.
- `queue.Dispatch(ctx, job)`, `cache.Remember(ctx, ...)`, and `mail.To(user).Send(ctx, message)` use the application's queue, cache, and mailer. Every other part of the framework works the same way.

Write your own functions the same way, with a `ctx context.Context` first. This function builds the path where an invoice is stored, under the application's `storage` directory:

```go
package invoices

import (
	"context"

	"github.com/laravel/go-framework/config"
)

func Path(ctx context.Context, number string) string {
	return config.From(ctx).App.StoragePath("app", "invoices", number+".pdf")
}
```

A handler calls `invoices.Path(r, "1234")`, and a job or a command calls it with the `ctx` it received. The function works the same in each, and a function that runs a query inside a transaction joins the transaction without a parameter for it.

<a name="the-context-of-each-entry-point"></a>
### The context of each entry point

Every place Laravel runs your code gives it a context that carries the application:

| Your code | Its context |
| --- | --- |
| A handler or a middleware | The request, `r`. |
| [Background work](#background-work) | A copy of the request's context that outlives the response. |
| A [listener](events.md) | The context the event was dispatched with. |
| A [queued job](queues.md), its middleware, and its `Failed` method | The worker's, for one attempt of the job. |
| A [command](console.md) | The command's, which ends when the process is told to stop. |
| Your [schedule](scheduling.md#defining-schedules), its tasks, and a [tick](scheduling.md#ticks) | The scheduler's, or the server's for a tick. |
| A [seeder](seeding.md) | The `db:seed` run's, inside the run's transaction. |
| A model's [hook](models.md#hooks) | The context of the write that runs it. |
| A test | [`client.Context()`](testing.md#calling-your-code-directly). |

A queued job, a command, a scheduled task, and a seeder have no logged-in user. Give a job the user in a [model field](queues.md#models-in-jobs), and log them in with [`auth.WithUser`](authentication.md#retrieving-the-logged-in-user) for code that reads the user or checks an ability.

A context that doesn't carry the application, such as `context.Background()` or `t.Context()`, makes Laravel's functions panic with a message that says which context to pass instead. In code that holds the application but runs outside all of these, such as a `main` of your own, `app.Context(ctx)` returns a context that carries it.

<a name="the-requests-id"></a>
### The request's ID

During a request, the context also holds the [request's ID](logging.md#request-ids), which `web.RequestID(ctx)` returns. When you log with one of `slog`'s context functions, the line carries the ID without your code naming it:

```go
slog.InfoContext(ctx, "Order placed.", "order", order.ID)
```

Everything else about a request stays on the request: its input, its session, its cookies, and its route. When a function away from the handler needs one of these, read the value in the handler and pass it as an argument.

<a name="values-for-log-lines-and-jobs"></a>
### Values for log lines and jobs

When you're reading logs, you often want to know which tenant or user a line came from. The `log` package adds values like these to the context, and every line logged with that context carries them, so you can find every line a tenant's request wrote. A [middleware](middleware.md) is a good place to add them:

```go
package tenants

import (
	"strings"

	"github.com/laravel/go-framework/log"
	"github.com/laravel/go-framework/web"
)

// Identify adds the tenant that the request's subdomain names to its log lines.
func Identify(r *web.Request, next web.Next) *web.Response {
	// acme.example.com is the acme tenant...
	tenant, _, _ := strings.Cut(r.Host, ".")

	return next(r.WithContext(log.With(r, "tenant", tenant)))
}
```

`log.With` takes keys and values, or `slog.Attr` values, as `slog.With` does. Adding a key again replaces its value. Like `context.WithValue`, it returns a new context, so pass that context on, as the middleware passes the request on with `r.WithContext`. Code that runs later in the request reads a value back with `log.Value`, and `log.Without` returns a context without it:

```go
if tenant, ok := log.Value(ctx, "tenant"); ok {
	slog.InfoContext(ctx, "Tenant found.", "slug", tenant.String())
}
```

A [queued job](queues.md) starts with the values of the context that dispatched it, so its log lines carry the same tenant as the request. The job's payload holds them as JSON: strings, numbers, booleans, lists, and structs arrive as they left, with a struct as a group of its fields. A value that JSON can't hold, such as a `time.Duration` or an error, arrives as its text, as the log line shows it. A server error the request reports carries the values too, and your [report hook](errors.md#reporting-errors) may read them all with `log.Attrs(r)`, such as to tag the error in your error tracker. To see how the values look in your log lines, check out the logging guide's section on [adding context](logging.md#adding-context).

<a name="hidden-values"></a>
### Hidden values

Some values belong with the work but not in your logs, such as the ID of an admin who is acting as another user. `log.WithHidden` adds a value that the context's queued jobs carry but its log lines don't show. Read it back with `log.Hidden`, which returns it as the type you name:

```go
ctx = log.WithHidden(ctx, "impersonator", admin.ID)

impersonator, ok := log.Hidden[int64](ctx, "impersonator")
```

A job reads the value from its JSON, so `log.Hidden` converts a value through JSON when it isn't already that type, in the request as in the job: an `int` you added reads as an `int64`, and a struct reads as a struct with the same JSON fields. Unlike a logged value, a hidden value that JSON can't hold fails the dispatch, since the job would have no way to read it. `log.WithoutHidden` removes it. Use a hidden value only when a job needs it. For a value that only the code in this process reads, add it with a key of your own, as the next section shows.

<a name="adding-values-of-your-own"></a>
### Adding values of your own

Sometimes [middleware](middleware.md) works out something that the rest of the request needs, such as the team that a subdomain names. The middleware may put the value in the context and pass the request on with `r.WithContext`.

Keep the context key private to one package, and give that package a function to store the value and a function to read it. Go packages follow this convention so that no other package can overwrite the value or read it as the wrong type:

```go
package teams

import (
	"context"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type contextKey struct{}

// Resolve loads the team that the request's subdomain names.
func Resolve(r *web.Request, next web.Next) *web.Response {
	team, err := model.Query[models.Team]().
		Where("slug", "=", r.PathValue("team")).
		First(r)
	if err != nil {
		return web.Fail(err)
	}

	ctx := context.WithValue(r.Context(), contextKey{}, team)

	return next(r.WithContext(ctx))
}

// FromContext returns the team the request is for.
func FromContext(ctx context.Context) (models.Team, bool) {
	team, ok := ctx.Value(contextKey{}).(models.Team)

	return team, ok
}
```

A handler behind this middleware calls `teams.FromContext(r)`, and so does any function the handler passes its context to.

Use the context only for values that describe the whole request, such as the team. A value that one function needs is an argument. A function's signature can't show what it reads from the context, so each value you add there is one more thing a caller has to know about.

<a name="passing-the-context-on"></a>
## Passing the context on

Pass the context as the first argument to anything that waits or uses your application: a query, an HTTP call, or a function of your own that makes one. A function of your own takes a `ctx context.Context` first, and passes it to whatever it calls.

Declare the parameter as a `context.Context`, not a `*web.Request`. A function that takes a `*web.Request` can only run during a request, while one that takes a context also runs from a job, a command, or a test. Read what you need from the request in the handler, and pass it on as an argument.

<a name="when-a-request-ends"></a>
## When a request ends

Laravel cancels a request's context when the work it was doing no longer matters:

- The visitor leaves, by closing the page or losing the connection.
- The route's [timeout](routing.md#timeouts) passes. The visitor gets a `503`.
- The server is [shutting down](lifecycle.md#shutting-down) and the request is still running at the deadline. The visitor gets a `503` here too.
- The response has been sent.

Go can't stop a running function from outside, so cancellation doesn't end your handler. It ends the work that watches the context. A query that received `r` returns an error within moments, your handler fails with that error, and Laravel answers without reporting it, because the handler did nothing wrong. So a handler that passes `r` everywhere needs no other code to handle timeouts and shutdown.

A loop that computes without waiting on anything may check the context itself:

```go
for _, row := range rows {
	if err := r.Err(); err != nil {
		return web.Fail(err)
	}

	total += score(row)
}
```

<a name="finding-out-why"></a>
### Finding out why

You rarely need to know why a context ended, since the right response to every reason is to stop. When you do, such as to log an export that the server cut off, `context.Cause` returns the reason. It's `web.ErrShutdown` at the shutdown deadline, an error that names the route at a route's timeout, and `context.Canceled` when the visitor left:

```go
import (
	"context"
	"errors"
	"log/slog"

	"github.com/laravel/go-framework/web"
)

if errors.Is(context.Cause(r), web.ErrShutdown) {
	slog.WarnContext(r, "The export stopped because the server shut down.")
}
```

<a name="running-work-after-the-response"></a>
## Running work after the response

Some work belongs to a request but shouldn't make the visitor wait, such as removing a temporary file. Register the work with `r.OnFinish`, and Laravel runs it once the response has been sent, whether the request succeeded or failed:

```go
package reports

import (
	"os"

	"github.com/laravel/go-framework/web"
)

func Download(r *web.Request) *web.Response {
	path, err := build(r, r.PathValue("report"))
	if err != nil {
		return web.Fail(err)
	}

	r.OnFinish(func() { os.Remove(path) })

	return web.Download(path, "report.pdf")
}
```

Here `build` stands for a function of your own that writes the report and returns its path. The request's context has ended by the time `OnFinish` functions run, and the connection stays busy until they return, so a browser that reuses the connection waits for them before its next request starts. Keep `OnFinish` for quick cleanup like this, and run anything slower as [background work](#background-work).

<a name="background-work"></a>
## Background work

Some work doesn't need to hold up the response at all, such as telling a webhook that an order shipped. Start it with `r.Background`, and the handler returns without waiting for it:

```go
package orders

import (
	"context"

	"github.com/laravel/go-framework/web"

	"app/store"
	"app/webhooks"
)

func Ship(r *web.Request) *web.Response {
	order, err := store.ShipOrder(r, r.PathValue("order"))
	if err != nil {
		return web.Fail(err)
	}

	r.Background(func(ctx context.Context) error {
		return webhooks.OrderShipped(ctx, order.ID)
	})

	return web.Back()
}
```

Here `app/webhooks` stands for code of your own that calls another service. The work starts right away, in a goroutine of its own. Its context carries the application and the request's ID, but not the request's cancellation or an open transaction, so the work carries on once the response is sent. Pass that context to the work, not `r`. Read what the work needs from the request before you start it, as `order` is here, because Laravel closes the request's body and removes its uploaded files once the handler returns.

Laravel [reports](errors.md#reporting-errors) the error the work returns, as it reports a handler's, and recovers and reports a panic, which would otherwise end the whole process. When the server [shuts down](lifecycle.md#shutting-down), it waits for background work, up to `SERVER_SHUTDOWN_TIMEOUT`. Work still running at that deadline has its context canceled.

Code that has a `ctx` rather than a request, such as a [command](console.md#background-work), a job, or a [scheduled task](scheduling.md), starts background work with `laravel.Background`. A command waits for the work it started before the process exits, up to the same timeout:

```go
laravel.Background(ctx, func(ctx context.Context) error {
	return webhooks.PostPublished(ctx, post.ID)
})
```

> [!WARNING]
> Background work isn't a [queue](queues.md). Nothing retries it, and a crash or a deploy that outlasts the shutdown timeout loses it. For work that must happen, such as charging a card or sending a receipt, dispatch a queued job instead.

In tests, a request returns once the background work it started has finished, so your assertions see what the work did.
