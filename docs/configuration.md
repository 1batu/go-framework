# Configuration

- [Introduction](#introduction)
- [Environment configuration](#environment-configuration)
    - [Determining the current environment](#determining-the-current-environment)
- [Accessing configuration values](#accessing-configuration-values)
- [The built-in settings](#the-built-in-settings)
- [Changing Laravel's configuration](#changing-laravels-configuration)
- [Your own settings](#your-own-settings)
- [Debug mode](#debug-mode)
- [The base path](#the-base-path)
- [Configuration in tests](#configuration-in-tests)

<a name="introduction"></a>
## Introduction

An application runs in more than one place. On your machine it shows detailed errors and connects to a local database, and in production it hides them and connects to your production database. Laravel reads the settings that differ from environment variables, and gives your code a typed `config.Config` struct, so a setting is a field such as `cfg.App.Debug`, not a string you look up.

<a name="environment-configuration"></a>
## Environment configuration

Laravel reads environment variables from the process and from the `.env` file in your application's root directory. A new application has a `.env.example` file that lists the common variables, and `go run . key:generate` copies it to `.env` for you:

```ini
APP_NAME=Laravel
APP_ENV=local
APP_KEY=
APP_DEBUG=true
APP_URL=http://localhost:8000

DATABASE_URL=postgres://postgres@127.0.0.1/laravel
```

Change the values in `.env` for your machine. A variable that the process already has wins over the same variable in `.env`, so a server may set its settings in its own environment and need no `.env` file at all. When a command starts, Laravel also copies the `.env` file's variables into the process's environment, so a library that calls `os.Getenv`, such as a payment provider's SDK, sees them too.

Wrap a value that contains spaces in double quotes. A value may use another variable as `${NAME}`, so put a value that contains a `$`, such as a password, in single quotes to keep it as written:

```ini
APP_NAME="My Application"
MAIL_FROM_NAME="${APP_NAME} Support"
DATABASE_URL='postgres://app:s3cr$t@127.0.0.1/app'
```

A setting that is on or off, such as `APP_DEBUG`, reads `true`, `1`, `on`, and `yes` as on, and `false`, `0`, `off`, and `no` as off. An empty value, or `null`, counts as unset, so the setting keeps its default.

Keep `.env` out of source control, because it holds secrets such as `APP_KEY`. Commit `.env.example` instead, with placeholder values, so your teammates can see which variables the application needs.

When a variable holds a value Laravel can't use, such as `APP_DEBUG=maybe`, the application refuses to start. The error lists every invalid variable at once, so you may fix them in one pass:

```text
config: APP_DEBUG is set to "maybe", which isn't true or false
config: SERVER_PORT is set to "http", which isn't a port from 1 to 65535
```

<a name="determining-the-current-environment"></a>
### Determining the current environment

`APP_ENV` names where the application runs. The `config` package has constants for `local`, `testing`, `staging`, and `production`, and you may use any other name. When `APP_ENV` isn't set, the environment is `production`, so a server that forgets the variable gets the safe behavior.

Compare the environment with the `config` package's constants. This handler shows a preview of an email only on a developer's machine:

```go
package emails

import (
	"net/http"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/web"
)

func Preview(r *web.Request) *web.Response {
	if config.From(r).App.Env != config.Local {
		return web.Abort(http.StatusNotFound)
	}

	return web.HTML("<h1>Welcome aboard</h1>")
}
```

<a name="accessing-configuration-values"></a>
## Accessing configuration values

`config.From` returns the application's configuration from a [context](context.md), so it works in a handler, a middleware, a job, a listener, a command, and any function they pass their context to. In a handler, pass the request:

```go
name := config.From(r).App.Name
lifetime := config.From(r).Session.Lifetime
```

Code that registers your routes and middleware runs before any request, so it has no context. The functions that [register routes](routing.md) and [customize your middleware](middleware.md#customizing-the-defaults) receive the configuration as their second argument instead. Your [schedule](scheduling.md#defining-schedules) function receives a context that carries the application, so it reads the configuration with `config.From(ctx)`.

Treat the configuration as read-only once the application is built. Every request shares it, so a handler that changes a field changes it for all of them.

<a name="the-built-in-settings"></a>
## The built-in settings

`config.Config` has a section for each part of the framework. These are the settings most applications change:

| Field | Variable | Default | What it sets |
| --- | --- | --- | --- |
| `App.Name` | `APP_NAME` | `Laravel` | The application's name. |
| `App.Env` | `APP_ENV` | `production` | Where the application runs. |
| `App.Debug` | `APP_DEBUG` | `false` | Whether error pages show details. |
| `App.URL` | `APP_URL` | `http://localhost` | Where the application is served. |
| `App.Key` | `APP_KEY` | none | The [encryption key](encryption.md#configuration). |
| `Server.Host` | `SERVER_HOST` | `127.0.0.1` | The address to listen on. |
| `Server.Port` | `SERVER_PORT` | `8000` | The port to listen on. |
| `Server.ShutdownTimeout` | `SERVER_SHUTDOWN_TIMEOUT` | `20` seconds | How long requests in progress get when the server [stops](lifecycle.md#shutting-down). |
| `Database.URL` | `DATABASE_URL` | none | The [database](database.md#configuration) to connect to. |
| `Session.Driver` | `SESSION_DRIVER` | `cookie` | Where [session](session.md#configuration) data is kept. |
| `Session.Lifetime` | `SESSION_LIFETIME` | `120` minutes | How long an idle session lasts. |
| `Cache.Store` | `CACHE_STORE` | `memory` | Where the [cache](cache.md#configuration) keeps its values. |
| `Filesystems.Default` | `FILESYSTEM_DISK` | `local` | The default [storage disk](filesystem.md#configuration). |
| `Log.Level` | `LOG_LEVEL` | `info` | The lowest [log level](logging.md#log-levels) that is written. |
| `Log.Format` | `LOG_FORMAT` | `text` | Whether log lines are `text` or `json`. |
| `Log.Channels` | `LOG_CHANNEL` | `stderr` | Where [log lines](logging.md#channels) are written: `stderr`, `stdout`, `daily`, or a list of them. |
| `Inertia.SSR` | `INERTIA_SSR` | `false` | Whether Inertia pages [render on the server](inertia.md#server-side-rendering) first. |
| `Mail.Mailer` | `MAIL_MAILER` | `log` | The [mailer](mail.md#mailers) that email goes through. |
| `Mail.FromAddress` | `MAIL_FROM_ADDRESS` | `hello@example.com` | The sender of every email that doesn't name its own. |
| `Queue.Default` | `QUEUE_CONNECTION` | `database` when `DATABASE_URL` is set, otherwise `sync` | Where [jobs](queues.md#connections-and-queues) are pushed. |
| `Redis.Connections["default"]` | `REDIS_URL`, `REDIS_DB` | `redis://127.0.0.1:6379`, database 0 | The [Redis connection](redis.md#connections) that your code, [sessions](session.md#redis-sessions), and the [redis queue](queues.md#redis) use. |
| `Tracing.Endpoint` | `OTEL_EXPORTER_OTLP_ENDPOINT` | none | Where [traces](tracing.md#exporting-traces) are exported, with `/v1/traces` added. |

The `config` package's documentation lists every field with the variable it reads, and each feature's guide covers its own settings.

<a name="changing-laravels-configuration"></a>
## Changing Laravel's configuration

Most settings fit in an environment variable, but a few take values that a variable can't hold well, such as a second database or a storage disk of your own. For those, build Laravel's configuration yourself in `bootstrap/app.go`, change its fields, and pass it to `laravel.Options`. Put the changes in a function of their own, so your tests can make them too:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
)

func Options() laravel.Options {
	env := config.ReadEnv(config.Root())
	cfg := config.FromEnv(env)
	Configure(cfg, env)

	return laravel.Options{
		Config: cfg,
		// ...
	}
}

// Configure changes Laravel's configuration, for the application and its tests.
func Configure(cfg *config.Config, env *config.Env) {
	cfg.Database.Connections = map[string]config.Connection{
		"reporting": {URL: env.String("REPORTING_DATABASE_URL", "")},
	}
	cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: "storage/app/documents"}
}
```

`config.ReadEnv` reads the process's environment and the `.env` file in your application's root directory, which `config.Root` finds. `config.FromEnv` builds the configuration from it, as Laravel does when you leave `Config` unset. The guides show the fields each feature adds, such as [named database connections](database.md#using-more-than-one-database) and [storage disks](filesystem.md#configuration).

A configuration that the options set replaces the one that tests otherwise use, so a test would read your `.env` file and run against the database that `DATABASE_URL` names, not a test copy. In `tests/tests.go`, start from [the test configuration](#configuration-in-tests) and make the same changes:

```go
package tests

import (
	"testing"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	options := bootstrap.Options()
	options.Config = laraveltest.Config()
	bootstrap.Configure(options.Config, config.NewEnv(nil))

	return laraveltest.New(t, options, with...)
}
```

<a name="your-own-settings"></a>
## Your own settings

Your application has settings of its own, such as the API key of a payment provider. Read them from the same environment that Laravel reads, so they come from `.env` on your machine and from the process on your servers.

Laravel passes that environment to `services.New`, which builds your application's [services](structure.md#the-services-directory), so read a setting of your own where you build the service that uses it. Add a field to `Services` for the service, and set it from the environment:

```go
package services

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"

	"app/billing"
)

type Services struct {
	Billing *billing.Client
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Billing: billing.NewClient(env.String("STRIPE_KEY", ""), env.String("BILLING_CURRENCY", "usd")),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
```

Here `app/billing` stands for a package of your own, and `From` is the function the skeleton's `services` package starts with.

`String`, `Int`, and `Bool` return the fallback you give them when the variable isn't set, and `List` splits a comma-separated value into a slice. When a variable holds a value they can't read, such as `BILLING_RETRIES=many` for `Int`, they return the fallback too, and the application fails to start with an error that lists every invalid variable your services read. For a setting with a type of its own, `config.Value` takes a function that parses it:

```go
timeout := config.Value(env, "BILLING_TIMEOUT", 10*time.Second, time.ParseDuration)
```

Give a secret such as `STRIPE_KEY` an empty fallback, and have the code that uses it return an error that names the variable when it's empty. Don't make `services.New` fail when a secret is missing. Laravel builds the services for every command, so on a fresh clone with no `.env` yet, `key:generate` would fail before it could create one.

Your services carry your settings to the code that uses them. `services.From(ctx)` returns them from the context your code receives. A [handler](handlers.md#handlers-with-dependencies) passes `r`, and a [job](queues.md#services-in-jobs), command, or listener passes its `ctx`:

```go
package invoices

import (
	"github.com/laravel/go-framework/web"

	"app/services"
)

func Index(r *web.Request) *web.Response {
	invoices, err := services.From(r).Billing.Invoices(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(invoices)
}
```

<a name="debug-mode"></a>
## Debug mode

`APP_DEBUG` decides how much an [error page](errors.md#debug-mode) tells the visitor. With debug mode on, a server error's page shows the error's message and type, and a panic's stack. With debug mode off, the page says only "Server Error".

Turn debug mode on in `.env` on your machine, and keep it off in production. It's off unless you turn it on.

<a name="the-base-path"></a>
## The base path

Laravel finds the `public` and `storage` directories, and relative paths you give to [`web.File` and `web.Download`](responses.md#files), in your application's base path. While you develop, the base path is the directory that holds your `go.mod` file, wherever you run `go run` or `go test` from. A deployed binary has no `go.mod` file beside it, so the base path is the directory you start it from.

To keep those directories elsewhere, set `APP_BASE_PATH` to their parent directory:

```ini
APP_BASE_PATH=/var/www/app
```

Laravel still reads `.env` from the directory that holds `go.mod`, or the directory you start a deployed binary in, because `.env` is where `APP_BASE_PATH` itself may be set.

To build paths of your own beneath the base path, use the `App` section's `StoragePath` and `PublicPath` methods. Each joins its arguments onto the directory:

```go
invoice := config.From(ctx).App.StoragePath("app", "invoices", "1234.pdf")
logo := config.From(ctx).App.PublicPath("images", "logo.svg")
```

<a name="configuration-in-tests"></a>
## Configuration in tests

Tests shouldn't depend on the `.env` file of the machine they run on, so [`laraveltest.New`](testing.md#configuring-your-tests) ignores it and builds your application with a configuration made for tests: the environment is `testing`, debug mode is on, the encryption key is new for each test, and sessions are kept in memory. To test a behavior that depends on a setting, start from `laraveltest.Config` and change the field:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestTheWelcomePageShowsTheApplicationName(t *testing.T) {
	options := bootstrap.Options()
	options.Config = laraveltest.Config()
	options.Config.App.Name = "Bookings"

	client := laraveltest.New(t, options)

	client.Get("/").AssertOK().AssertProp("name", "Bookings")
}
```
