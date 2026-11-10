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

A handler rarely does all of its work itself. It queries a database, calls another service, and writes a log line, and each of those needs to know which request it works for and whether anyone is still waiting for the answer. In Go, both travel in a `context.Context`.

Every request has a context, which you read with `r.Context()`. It's the standard request's context, so every Go library that takes a context accepts it. Laravel keeps nothing in global state, and no function finds "the current request" for you. The code that needs the context receives it as an argument.

<a name="passing-the-context-on"></a>
## Passing the context on

Pass `r.Context()` as the first argument to anything that waits: a database query, an HTTP call, or a function of your own that makes one. For example, this handler passes it to the function that loads a user:

```go
package users

import (
	"github.com/laravel/go-framework/web"

	"app/store"
)

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	user, err := store.FindUser(r.Context(), id)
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
- The server is shutting down and the request is still running at the shutdown deadline. The visitor gets a `503` here too.
- The response has been sent.

Go can't stop a running function from outside, so cancellation doesn't end your handler. It ends the work that watches the context. A query that received `r.Context()` returns an error within moments of the visitor leaving, and your handler fails with that error. Laravel doesn't report an error that the context's end caused, since the handler did nothing wrong. When the visitor left, nobody reads the answer, and the request's log line shows the status `499`. When the timeout or the shutdown ended the context, the visitor gets the `503`. A query that received `context.Background()` runs to the end, and holds its database connection for a response that nobody reads. For this reason, a handler that passes the context everywhere needs no other code to handle timeouts and shutdown.

A loop that computes without waiting on anything can check the context itself:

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

You rarely need to know why a context ended, since the right response to all of the reasons is to stop. When you do, such as to log an export that the server cut off, `context.Cause` returns the reason:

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

| Why the context ended | What `context.Cause` returns |
| --- | --- |
| The shutdown deadline passed | `web.ErrShutdown` |
| The route's timeout passed | An error that names the route and its timeout |
| The visitor left, or the response was sent | `context.Canceled` |

<a name="what-the-context-carries"></a>
## What the context carries

Along with cancellation, the context holds the two values that code far from the handler needs most:

| Function | What it returns |
| --- | --- |
| `web.RequestID(ctx)` | The [request's ID](logging.md#request-ids), or `""` when the context doesn't belong to a request. |
| `crypt.FromContext(ctx)` | The application's [encrypter](encryption.md), or an error when the application has no valid `APP_KEY`. |

The logger reads the request's ID from the context too. When you log with one of `slog`'s context functions, the line carries the ID without your code naming it:

```go
slog.InfoContext(ctx, "Order placed.", "order", order.ID)
```

Everything else about a request stays on the request: its input, its session, its cookies, and its route. When a function away from the handler needs one of these, read the value in the handler and pass it as an argument.

<a name="adding-values-of-your-own"></a>
### Adding values of your own

Sometimes [middleware](middleware.md) works something out that the rest of the request needs, such as the account that a subdomain names. The middleware may put the value in the context and pass the request on with `r.WithContext`.

Keep the context key private to one package, and give that package a function to store the value and a function to read it. Go packages follow this convention so that no other package can overwrite the value or read it as the wrong type:

```go
package accounts

import (
	"context"

	"github.com/laravel/go-framework/web"

	"app/store"
)

type contextKey struct{}

// Resolve loads the account that the request's subdomain names.
func Resolve(r *web.Request, next web.Next) *web.Response {
	account, err := store.FindAccount(r.Context(), r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}

	ctx := context.WithValue(r.Context(), contextKey{}, account)

	return next(r.WithContext(ctx))
}

// FromContext returns the account the request is for.
func FromContext(ctx context.Context) (*store.Account, bool) {
	account, ok := ctx.Value(contextKey{}).(*store.Account)

	return account, ok
}
```

A handler behind this middleware calls `accounts.FromContext(r.Context())`, and so does any function the handler passes its context to.

Use the context for values that describe the request as a whole, such as the account, the signed-in user, or a trace. A value that one function needs is an argument. A function's signature can't show what it reads from the context, so each value you add there is one more thing a caller has to know about.

<a name="running-work-after-the-response"></a>
## Running work after the response

Some work belongs to a request but shouldn't make the visitor wait, such as removing a temporary file or recording that a report was downloaded. Register the work with `r.OnFinish`, and Laravel runs it once the response has been sent:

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

The functions run in the order you registered them, whether the request succeeded or failed, and their time doesn't count toward the duration in the request's log line.

The request's context has ended by the time they run. Work that takes a context needs one that is still live, which `context.WithoutCancel` returns. It keeps the context's values, so log lines still carry the request's ID:

```go
ctx := context.WithoutCancel(r.Context())

r.OnFinish(func() {
	if err := store.RecordDownload(ctx, report.ID); err != nil {
		slog.ErrorContext(ctx, "Could not record the download.", "error", err)
	}
})
```

Keep this work short. The connection stays busy until the functions return, so a browser that reuses the connection waits for them before its next request starts.

<a name="goroutines-that-outlive-the-request"></a>
## Goroutines that outlive the request

For work that takes longer, you may start a goroutine and return the response without waiting for it. Three rules keep that safe:

- Give the goroutine `context.WithoutCancel(r.Context())`. The request's own context ends when the response is sent, which would stop the goroutine's queries partway through.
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

A goroutine like this is lost when the process stops, because the server waits for requests during shutdown and not for goroutines they started. Use it for work you can afford to lose.
