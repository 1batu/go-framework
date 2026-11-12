# Laravel for Go documentation

Welcome to Laravel for Go! It's a web framework built on Go's `net/http` package, with routing, middleware, validation, sessions, encrypted cookies, a database layer with models and migrations, a cache, authentication and authorization, file storage, mail, notifications, events, broadcasting, feature flags, queues, and a test client.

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
| `laravel` | The application, its options, its commands, and packages. |
| `web` | Requests, responses, handlers, middleware, and errors. |
| `routing` | The router. |
| `middleware` | The middleware that applications run by default. |
| `session`, `cookie`, `csrf` | Sessions, cookies, and CSRF protection. |
| `urls` | URL generation and signed URLs. |
| `validation`, `validation/rule` | Validation and its rules. |
| `cache` | The cache and its locks. |
| `storage` | File storage on local and S3-compatible disks. |
| `mail`, `mailtest` | Mail, its transports in `mail/resend`, `mail/ses`, and `mail/smtp`, and the test fake. |
| `rate` | Rate limits. |
| `feature` | Feature flags. |
| `view` | Laravel's helpers for views, which are templ components. |
| `head` | Head metadata: titles, descriptions, and social tags. |
| `vite` | The tags that load your Vite build. |
| `inertia` | Inertia pages. |
| `crypt` | Encryption. |
| `auth`, `auth/social`, `hash` | Authentication, authorization, password resets, email verification, social login, and password hashing. |
| `db` | Database connections, raw queries, transactions, the query builder, the schema builder, and migrations. |
| `db/postgres`, `db/mysql`, `db/sqlite` | The database drivers. |
| `model` | Models, which read and write a table's rows as structs. |
| `event`, `eventtest` | Events, their listeners, and the event fake. |
| `config` | Configuration and environment variables. |
| `webtest`, `laraveltest` | The test client. |
| `broadcast`, `broadcasttest` | Broadcasting events to browsers, and a fake that records broadcasts in tests. |
| `queue`, `queue/queuetest` | Jobs, workers, chains, batches, and the queue fake. |
| `notification`, `notificationtest` | Notifications, their channels, and their test fake. |

Each section's first example shows its imports, and the shorter examples after it assume them.

Examples also assume your own application's packages. The skeleton's module is named `app`, so its handlers are in packages such as `app/handlers/users`, and a route file refers to them as `users.Show`. Examples that load data use the skeleton's [models](models.md) in `app/models`, such as `models.User`. A few call an `app/store` package, which stands for code of your own that the example doesn't need to show, such as signing a user in or placing an order.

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
- [Validation](validation.md)
- [Responses](responses.md)
- [URL generation](urls.md)
- [Session](session.md)
- [Cookies](cookies.md)
- [Error handling](errors.md)
- [Logging](logging.md)

## Digging deeper

- [Broadcasting](broadcasting.md)
- [Cache](cache.md)
- [Console](console.md)
- [Events](events.md)
- [Feature flags](feature-flags.md)
- [File storage](filesystem.md)
- [Mail](mail.md)
- [Notifications](notifications.md)
- [Package development](packages.md)
- [Rate limiting](rate-limiting.md)
- [Queues](queues.md)

## Frontend

- [Views](views.md)
- [Templates](templates.md)
- [Inertia](inertia.md)
- [Head metadata](head.md)

## Database

- [Getting started](database.md)
- [Query builder](queries.md)
- [Pagination](pagination.md)
- [Schema builder](schema.md)
- [Migrations](migrations.md)
- [Seeding](seeding.md)
- [Models](models.md)
- [Model relationships](relationships.md)

## Security

- [Authentication](authentication.md)
- [Authorization](authorization.md)
- [Email verification](verification.md)
- [Encryption](encryption.md)
- [Hashing](hashing.md)
- [Password reset](passwords.md)
- [Social login](social-login.md)

## Testing

- [Testing](testing.md)

<a name="whats-next"></a>
## What's next

Laravel for Go is new, and these guides cover everything it has today. Some features aren't built yet:

- Inertia's live props.
- Model binding in routes.
- Redis for sessions and the cache. For now, write [a session store](session.md#session-stores-of-your-own) or [a cache store](cache.md#cache-stores-of-your-own) of your own.
- Redis, SQS, and Laravel Cloud queues. For now, write [a queue driver](queues.md#writing-a-driver) of your own.
- AWS credentials from instance roles, profiles, and SSO. For now, S3 disks and SES take an access key.
- Text message and Slack notifications. For now, write [a notification channel](notifications.md#channels-of-your-own) of your own.
- Route parameter constraints, nested resources, and maintenance mode.
