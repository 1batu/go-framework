# The request context

- [Introduction](#introduction)
- [Passing the context on](#passing-the-context-on)
- [When a request ends](#when-a-request-ends)
    - [Finding out why](#finding-out-why)
- [What the context carries](#what-the-context-carries)
    - [Adding values of your own](#adding-values-of-your-own)
- [Running work after the response](#running-work-after-the-response)
- [Goroutines that outlive the request](#goroutines-that-outlive-the-request)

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
	user, err := model.Find[models.User](r.Context(), r.DB(), r.PathValue("user"))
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

The request's context has ended by the time these functions run. Work that takes a context needs one that is still live, which `context.WithoutCancel` returns. It keeps the context's values, so log lines still carry the request's ID:

```go
ctx := context.WithoutCancel(r.Context())

r.OnFinish(func() {
	if err := recordDownload(ctx, path); err != nil {
		slog.ErrorContext(ctx, "Could not record the download.", "error", err)
	}
})
```

Keep this work short. The connection stays busy until the functions return, so a browser that reuses the connection waits for them before its next request starts.

<a name="goroutines-that-outlive-the-request"></a>
## Goroutines that outlive the request

For work that takes longer, such as sending a welcome email, you may start a goroutine and return the response without waiting for it. Three rules keep that safe:

- Give the goroutine `context.WithoutCancel(r.Context())`. The request's own context ends when the response is sent, which would stop the goroutine's work partway through.
- Read what you need from the request before you start the goroutine, and pass the values in. Once the handler returns, Laravel closes the request's body and removes its uploaded files.
- Recover panics in the goroutine. Laravel recovers a panic in a handler and answers with a `500`, but a panic in a goroutine that you started ends the whole process.

```go
func Store(r *web.Request) *web.Response {
	email := r.String("email")
	ctx := context.WithoutCancel(r.Context())

	go func() {
		defer func() {
			if value := recover(); value != nil {
				slog.ErrorContext(ctx, "Sending the welcome email panicked.", "panic", value)
			}
		}()

		if err := mail.SendWelcome(ctx, email); err != nil {
			slog.ErrorContext(ctx, "Could not send the welcome email.", "error", err)
		}
	}()

	return web.NoContent()
}
```

The server waits for requests during shutdown, but not for the goroutines they started, so a goroutine like this is lost when the process stops. Use it only for work you can afford to lose.
