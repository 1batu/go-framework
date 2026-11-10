# Configuration

- [Introduction](#introduction)
- [Environment configuration](#environment-configuration)
    - [Determining the current environment](#determining-the-current-environment)
- [Accessing configuration values](#accessing-configuration-values)
- [The built-in settings](#the-built-in-settings)
- [Your own settings](#your-own-settings)
- [Debug mode](#debug-mode)
- [The base path](#the-base-path)
- [Configuration in tests](#configuration-in-tests)

<a name="introduction"></a>
## Introduction

An application runs in more than one place. On your machine it shows detailed errors and serves `http://localhost:8000`, and in production it hides them and serves your domain. Laravel reads the settings that differ from environment variables, and gives your code a typed `config.Config` struct, so a setting is a field such as `cfg.App.Debug`, not a string you look up.

<a name="environment-configuration"></a>
## Environment configuration

Laravel reads environment variables from the process and from the `.env` file in your application's root directory. A new application has a `.env.example` file that lists the common variables:

```ini
APP_NAME=Laravel
APP_ENV=local
APP_KEY=
APP_DEBUG=true
APP_URL=http://localhost:8000
```

Copy it to `.env` and change the values for your machine. A variable that the process already has wins over the same variable in `.env`, so a server can set its settings in its own environment and needs no `.env` file at all.

Keep `.env` out of source control, because it holds secrets such as `APP_KEY`. Commit `.env.example` instead, with placeholder values, so your teammates can see which variables the application needs.

A variable that's empty, or set to `null` or `empty`, counts as unset, and Laravel uses the setting's default.

When a variable holds a value Laravel can't use, such as `APP_DEBUG=maybe`, the application refuses to start. The error lists every invalid variable at once, so you fix them in one pass:

```text
config: APP_DEBUG is set to "maybe", which isn't true or false
config: SERVER_PORT is set to "http", which isn't a port from 1 to 65535
```

<a name="determining-the-current-environment"></a>
### Determining the current environment

`APP_ENV` names where the application runs. Laravel knows four environments, `local`, `testing`, `staging`, and `production`, and you may use any other name. When `APP_ENV` isn't set, the environment is `production`, so a server that forgets the variable gets the safe behavior.

Compare the environment with the `config` package's constants. This handler shows a preview of an email only on a developer's machine:

```go
package mail

import (
	"net/http"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/web"
)

func Preview(r *web.Request) *web.Response {
	if r.Config().App.Env != config.Local {
		return web.Abort(http.StatusNotFound)
	}

	return web.HTML("<h1>Welcome aboard</h1>")
}
```

<a name="accessing-configuration-values"></a>
## Accessing configuration values

In a handler or a middleware, the request's `Config` method returns the application's configuration:

```go
name := r.Config().App.Name
lifetime := r.Config().Session.Lifetime
```

Outside a request, the application has the same method. The function that [customizes your middleware](middleware.md#customizing-the-defaults) receives the configuration as its second argument.

```go
app, err := laravel.New(bootstrap.Options())
if err != nil {
	return err
}

fmt.Println(app.Config().App.URL)
```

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
| `Server.ShutdownTimeout` | `SERVER_SHUTDOWN_TIMEOUT` | `20` seconds | How long requests in progress get when the server stops. |
| `Session.Driver` | `SESSION_DRIVER` | `cookie` | Where [session](session.md#configuration) data is kept. |
| `Session.Lifetime` | `SESSION_LIFETIME` | `120` minutes | How long an idle session lasts. |
| `Database.URL` | `DATABASE_URL` | none | The [database](database.md#configuration) to connect to. |
| `Log.Level` | `LOG_LEVEL` | `info` | The lowest [log level](logging.md#log-levels) that is written. |
| `Log.Format` | `LOG_FORMAT` | `text` | Whether log lines are `text` or `json`. |
| `Inertia.SSR` | `INERTIA_SSR` | `false` | Whether Inertia pages [render on the server](inertia.md#server-side-rendering) first. |

The `config` package's documentation lists every field with the variable it reads. The guides for [encryption](encryption.md#configuration), [the session](session.md#configuration), [the database](database.md#configuration), [logging](logging.md#configuration), and [request limits](routing.md#request-limits) cover the rest.

<a name="your-own-settings"></a>
## Your own settings

Your application has settings of its own, such as an API key for a payment provider. Read them from the same environment that Laravel reads, so they come from `.env` on your machine and from the process on your servers.

`config.ReadEnv` returns the environment, and `config.FromEnv` builds Laravel's configuration from it. Pass `ReadEnv` the directory that `config.Root` returns, which is where Laravel reads `.env`, so your settings come from the same file even when you start the application from a subdirectory. Read your own variables after `FromEnv`, then pass the configuration to your application's options. In the skeleton, this code replaces `main` in `main.go`:

```go
package main

import (
	"fmt"
	"os"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"

	"app/billing"
	"app/bootstrap"
)

func main() {
	env := config.ReadEnv(config.Root())
	cfg := config.FromEnv(env)
	stripeKey := env.String("STRIPE_KEY", "")
	currency := env.String("BILLING_CURRENCY", "usd")
	if err := env.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	options := bootstrap.Options(billing.NewClient(stripeKey, currency))
	options.Config = cfg

	laravel.Run(options)
}
```

`String`, `Int`, `Bool`, and `List` return a fallback when the variable isn't set. None of them fails where you call it. When a variable holds a value they can't read, the environment records the problem, and `Err` returns every problem at once, so the application reports your invalid settings together with Laravel's.

Give a secret such as `STRIPE_KEY` an empty fallback, and have the code that uses it return an error that names the variable when it's empty, as Laravel does for a missing `APP_KEY`. Don't make `main` exit when a secret is missing. `main` runs for every command, so on a fresh clone with no `.env` yet, `key:generate` would fail before it could create one.

For a setting with a type of its own, `config.Value` takes a function that parses it:

```go
timeout := config.Value(env, "BILLING_TIMEOUT", 10*time.Second, time.ParseDuration)
```

Laravel has no global registry to put your settings in. Give them to the code that uses them. In the example, `main.go` builds a billing client from the two settings and passes it to `bootstrap.Options`, which hands it to the handlers that charge customers. [Handlers with dependencies](handlers.md#handlers-with-dependencies) shows the rest of that path.

<a name="debug-mode"></a>
## Debug mode

`APP_DEBUG` decides how much an [error page](errors.md#debug-mode) tells the visitor. With debug mode on, a server error's page shows the error's message and type, and a panic's stack. With debug mode off, the page says only "Server Error".

Turn debug mode on in `.env` on your machine, and keep it off in production. It's off unless you turn it on.

<a name="the-base-path"></a>
## The base path

Laravel resolves the `public`, `resources/views`, and `storage` directories, and relative paths you give to [`web.File` and `web.Download`](responses.md#files), against your application's base path. While you develop, the base path is the directory that holds your `go.mod` file, wherever you run `go run` or `go test` from. A deployed binary has no `go.mod` file beside it, so the base path is the directory you start it from.

To keep those directories elsewhere, set `APP_BASE_PATH` to their parent directory:

```ini
APP_BASE_PATH=/var/www/app
```

The `.env` file is the exception. Laravel always reads and writes it in the directory that holds `go.mod`, or in the directory you start a deployed binary in, because `.env` is where `APP_BASE_PATH` itself may be set.

<a name="configuration-in-tests"></a>
## Configuration in tests

Tests shouldn't depend on the `.env` file of the machine they run on. [`laraveltest.New`](testing.md#writing-tests) builds your application with a configuration made for tests. The environment is `testing`, debug mode is on, the key is a new one, and sessions are kept in memory.

To test a behavior that depends on a setting, start from `laraveltest.Config` and change the field:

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

	client.Get("/").AssertOK().AssertSee("Bookings")
}
```
