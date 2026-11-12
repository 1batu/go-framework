# The request context

- [Introduction](#introduction)
- [Passing the context on](#passing-the-context-on)
- [When a request ends](#when-a-request-ends)
    - [Finding out why](#finding-out-why)
- [What the context carries](#what-the-context-carries)
    - [Adding values of your own](#adding-values-of-your-own)
- [Running work after the response](#running-work-after-the-response)
- [Background work](#background-work)

<a name="introduction"></a>
## Introduction

A handler rarely does all of its work itself. It queries the database, calls another service, and writes a log line, and each of those needs to know which request it works for and whether anyone is still waiting for the answer. In Go, both travel in a `context.Context`.

Every request has a context, which you read with `r.Context()`. It's the standard request's context, so every Go library that takes a context accepts it. Laravel keeps nothing in global state, and no function finds "the current request" for you. The code that needs the context receives it as an argument.

<a name="passing-the-context-on"></a>
## Passing the context on

Pass `r.Context()` as the first argument to anything that waits: a database query, an HTTP call, or a function of your own that makes one. For example, this handler passes it to the query that loads a user:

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

Write your own functions the same way. A function that waits on something takes a `ctx context.Context` first, and passes it to whatever it calls. Pass the context, not the request. A function deep in your application that takes a `*web.Request` can only run during a request, while one that takes a context also runs from a test or a command.

<a name="when-a-request-ends"></a>
## When a request ends

Laravel cancels a request's context when the work it was doing no longer matters:

- The visitor leaves, by closing the page or losing the connection.
- The route's [timeout](routing.md#timeouts) passes. The visitor gets a `503`.
- The server is [shutting down](lifecycle.md#shutting-down) and the request is still running at the deadline. The visitor gets a `503` here too.
- The response has been sent.

Go can't stop a running function from outside, so cancellation doesn't end your handler. It ends the work that watches the context. A query that received `r.Context()` returns an error within moments, your handler fails with that error, and Laravel answers without reporting it, because the handler did nothing wrong. A query that received `context.Background()` runs to the end instead, and holds its database connection for a response that nobody reads. So a handler that passes the context everywhere needs no other code to handle timeouts and shutdown.

A loop that computes without waiting on anything may check the context itself:

```go
for _, row := range rows {
	if err := r.Context().Err(); err != nil {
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

if errors.Is(context.Cause(r.Context()), web.ErrShutdown) {
	slog.WarnContext(r.Context(), "The export stopped because the server shut down.")
}
```

<a name="what-the-context-carries"></a>
## What the context carries

Along with cancellation, the context holds the [request's ID](logging.md#request-ids), which `web.RequestID(ctx)` returns. When you log with one of `slog`'s context functions, the line carries the ID without your code naming it:

```go
slog.InfoContext(ctx, "Order placed.", "order", order.ID)
```

Everything else about a request stays on the request: its input, its session, its cookies, and its route. When a function away from the handler needs one of these, read the value in the handler and pass it as an argument. The application's dependencies, such as its [encrypter](encryption.md#outside-a-handler), aren't in the context either. Code that needs one receives it as an argument or a field.

<a name="adding-values-of-your-own"></a>
### Adding values of your own

Sometimes [middleware](middleware.md) works something out that the rest of the request needs, such as the team that a subdomain names. The middleware may put the value in the context and pass the request on with `r.WithContext`.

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
	team, err := model.Query[models.Team](r.DB()).
		Where("slug", "=", r.PathValue("team")).
		First(r.Context())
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

A handler behind this middleware calls `teams.FromContext(r.Context())`, and so does any function the handler passes its context to.

Use the context for values that describe the request as a whole, such as the team, the signed-in user, or a trace. A value that one function needs is an argument. A function's signature can't show what it reads from the context, so each value you add there is one more thing a caller has to know about.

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
	path, err := build(r.Context(), r.PathValue("report"))
	if err != nil {
		return web.Fail(err)
	}

	r.OnFinish(func() { os.Remove(path) })

	return web.Download(path, "report.pdf")
}
```

The request's context has ended by the time these functions run, and the connection stays busy until they return, so a browser that reuses the connection waits for them before its next request starts. Keep `OnFinish` for quick cleanup like this, and run anything slower as [background work](#background-work).

<a name="background-work"></a>
<a name="goroutines-that-outlive-the-request"></a>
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
	order, err := store.ShipOrder(r.Context(), r.PathValue("order"))
	if err != nil {
		return web.Fail(err)
	}

	r.Background(func(ctx context.Context) error {
		return webhooks.OrderShipped(ctx, order.ID)
	})

	return web.Back()
}
```

Here `app/webhooks` stands for code of your own that calls another service. The work starts right away, in a goroutine of its own, and receives a context that keeps the request's values, so its log lines carry the request's ID, but not the request's cancellation, so it carries on once the response is sent. Pass that context to the work, not `r.Context()`. Read what the work needs from the request before you start it, as `order` is here, because Laravel closes the request's body and removes its uploaded files once the handler returns.

Laravel [reports](errors.md#reporting-errors) the error the work returns, as it reports a handler's, and recovers and reports a panic, which would otherwise end the whole process. When the server [shuts down](lifecycle.md#shutting-down), it waits for background work, up to `SERVER_SHUTDOWN_TIMEOUT`. Work still running at that deadline has its context canceled.

Code that has the application rather than a request, such as a [command](console.md#background-work) or a [scheduled task](scheduling.md), starts background work with `app.Background`, which takes the context to keep the values of. A command waits for the work it started before the process exits, up to the same timeout:

```go
app.Background(ctx, func(ctx context.Context) error {
	return webhooks.PostPublished(ctx, post.ID)
})
```

> [!WARNING]
> Background work isn't a [queue](queues.md). Nothing retries it, and a crash or a deploy that outlasts the shutdown timeout loses it. For work that must happen, such as charging a card or sending a receipt, dispatch a queued job instead.

In tests, `laraveltest` waits for the background work a request starts before the request returns, so your assertions see what the work did.
