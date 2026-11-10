# Laravel for Go documentation

Welcome to Laravel for Go! It's a web framework built on Go's `net/http` package, with routing, middleware, sessions, encrypted cookies, and a test client.

If you're new here, start with [Installation](installation.md), then read [Routing](routing.md).

<a name="imports"></a>
### Imports

The framework's module is `github.com/laravel/go-framework`. Its root package is named `laravel`, and each part of the HTTP layer has a package of its own:

```go
import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)
```

| Package | What it holds |
| --- | --- |
| `laravel` | The application, its options, and its commands. |
| `web` | Requests, responses, handlers, middleware, and errors. |
| `routing` | The router. |
| `middleware` | The middleware that applications run by default. |
| `session`, `cookie`, `csrf` | Sessions, cookies, and CSRF protection. |
| `urls` | URL generation and signed URLs. |
| `crypt` | Encryption. |
| `config` | Configuration and environment variables. |
| `webtest`, `laraveltest` | The test client. |

Each section's first example shows its imports, and the shorter examples after it assume them.

Examples also assume your own application's packages. The skeleton's module is named `app`, so its handlers are in packages such as `app/handlers/users`, and a route file refers to them as `users.Show`. Laravel has no database layer yet, so an example that loads data calls an `app/store` package, which stands for however your application reads its data.

## Getting started

- [Installation](installation.md)
- [Configuration](configuration.md)
- [Directory structure](structure.md)

## Architecture concepts

- [Request lifecycle](lifecycle.md)
- [The request context](context.md)

## The basics

- [Routing](routing.md)
- [Middleware](middleware.md)
- [CSRF protection](csrf.md)
- [Handlers](handlers.md)
- [Requests](requests.md)
- [Responses](responses.md)
- [URL generation](urls.md)
- [Session](session.md)
- [Cookies](cookies.md)
- [Error handling](errors.md)
- [Logging](logging.md)

## Security

- [Encryption](encryption.md)

## Testing

- [Testing](testing.md)

<a name="whats-next"></a>
## What's next

Laravel for Go is new, and these guides cover everything it has today, which is the HTTP layer. Some features aren't built yet:

- Validation. For now, [`Bind`](requests.md#binding-input-to-a-struct) checks the types of a request's input, and your handler checks the rest.
- Views, Inertia, and Vite. For now, a handler renders HTML with Go's `html/template` package, as the skeleton's welcome page does.
- A database layer, models, and model binding in routes.
- Authentication, authorization, and rate limiting.
- Database and Redis session stores. For now, sessions use cookies, files, or [a store of your own](session.md#session-stores-of-your-own).
- Route parameter constraints, nested resources, and maintenance mode.
- Queues, the cache, mail, and commands of your own.
