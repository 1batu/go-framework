# Directory structure

- [Introduction](#introduction)
- [The root directory](#the-root-directory)
    - [The `bootstrap` directory](#the-bootstrap-directory)
    - [The `commands` directory](#the-commands-directory)
    - [The `database` directory](#the-database-directory)
    - [The `features` directory](#the-features-directory)
    - [The `handlers` directory](#the-handlers-directory)
    - [The `jobs` directory](#the-jobs-directory)
    - [The `listeners` directory](#the-listeners-directory)
    - [The `models` directory](#the-models-directory)
    - [The `public` directory](#the-public-directory)
    - [The `resources` directory](#the-resources-directory)
    - [The `routes` directory](#the-routes-directory)
    - [The `services` directory](#the-services-directory)
    - [The `storage` directory](#the-storage-directory)
    - [The `tests` directory](#the-tests-directory)
- [Adding your own packages](#adding-your-own-packages)
    - [Business logic](#business-logic)

<a name="introduction"></a>
## Introduction

A new application has a small layout that gives every file an obvious home, so you and your teammates find a route or a handler where you expect it. The layout is a starting point. Laravel doesn't look for your code by its location, so you may move a package wherever your application reads best.

<a name="the-root-directory"></a>
## The root directory

The root of a new application holds these files and directories:

| Path | What it holds |
| --- | --- |
| `main.go` | The program's entry point. It builds the application and runs it. |
| `bootstrap/` | The application's options: its routes, middleware, database drivers, migrations, and commands. |
| `commands/` | Your [console commands](console.md#writing-commands) and your [schedule](scheduling.md). |
| `database/` | The migrations that create and change your tables, and the seeders that fill them. |
| `features/` | Your [feature flags](feature-flags.md). |
| `handlers/` | The functions that answer requests, in a package for each part of your application. |
| `jobs/` | Your [queued jobs](queues.md#creating-jobs), and `jobs.All`, which lists them. |
| `listeners/` | Your [event listeners](events.md#defining-listeners). |
| `models/` | The structs that stand for your tables. |
| `public/` | Files that browsers load directly, such as the favicon and your built assets. |
| `resources/` | Your frontend: page components, CSS, and images, and the views. |
| `routes/` | The route files. |
| `services/` | Your application's own [services](#the-services-directory), such as API clients, built from your settings. |
| `storage/` | Files the application writes while it runs. |
| `tests/` | Your [tests](testing.md#writing-tests), and `tests.New`, which builds your application for them. |
| `.env.example` | The environment variables the application reads, with placeholder values. |
| `go.mod`, `go.sum` | The module's name and its dependencies. |
| `package.json`, `vite.config.ts`, `tsconfig.json` | The frontend's npm packages, its Vite build, and its TypeScript settings. |

`main.go` is short, and most applications never change it. It builds the application from the options in `bootstrap` and runs the command you named on the command line, which starts the server unless you name another:

```go
package main

import (
	laravel "github.com/laravel/go-framework"

	"app/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
```

<a name="the-bootstrap-directory"></a>
### The `bootstrap` directory

`bootstrap/app.go` has one function, `Options`, which describes your application. It names your route files and the path of the [health route](routing.md#the-health-route), lists the [database drivers](database.md#drivers) and the lists your other directories keep, such as your [migrations](migrations.md#registering-migrations), and adds the [session authentication](authentication.md) and [Inertia](inertia.md#the-inertia-middleware) middleware to your web routes:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/postgres"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/web"

	"app/commands"
	"app/database/migrations"
	"app/database/seeders"
	"app/features"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources/views"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Services: laravel.BuildServices(services.New),
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Seeders:    seeders.All,
		Commands:   commands.All,
		Schedule:   commands.Schedule,
		Listeners:  listeners.All,
		Features:   features.All,
		Jobs:       jobs.All,
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
	}
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":      config.From(r).App.Name,
		"auth.user": models.CurrentUser(r),
	}, nil
}
```

This is also where you [change the default middleware](middleware.md#customizing-the-defaults) and [customize error handling](errors.md#customizing-the-error-handler). The options are in a package of their own so that `main.go` and your tests build the same application. A test calls `laraveltest.New(t, bootstrap.Options())`, as the [testing guide](testing.md) describes.

<a name="the-commands-directory"></a>
### The `commands` directory

`commands` holds your [console commands](console.md), one file each, and `commands.go`, which lists them in `All`. The skeleton starts with an empty list. `go run . make:command posts:prune` writes a new command and adds it to the list.

`schedule.go` holds the `Schedule` function, which defines your [scheduled tasks](scheduling.md), such as a command that runs every night. The skeleton's schedule starts empty.

<a name="the-database-directory"></a>
### The `database` directory

`database/migrations` holds your [migrations](migrations.md), one file each, and `migrations.go`, which lists them in `All`. The skeleton starts with migrations that create the `users` table, the `features` table for [feature flags](feature-flags.md), and the `jobs` table for the [database queue](queues.md#the-jobs-table). `go run . make:migration` writes a new migration and adds it to the list.

`database/seeders` holds your [seeders](seeding.md), which fill your tables with data for development, and `seeders.go`, which lists them in `All` in the order `db:seed` runs them. The skeleton starts with an empty list.

`database/factories` holds your [model factories](factories.md), which make models with fake values for tests and seeders. The skeleton starts with a factory for `User`. `go run . make:factory Post` writes a factory for a model.

<a name="the-features-directory"></a>
### The `features` directory

`features` holds your [feature flags](feature-flags.md) and `features.go`, which lists them in `All`. The skeleton starts with an empty list.

<a name="the-handlers-directory"></a>
### The `handlers` directory

[Handlers](handlers.md) are the functions your routes call. Give each part of your application a package, named for what it handles, so a route file reads as `users.Show` and `orders.Store`:

```text
handlers/
    orders/
        orders.go
    users/
        users.go
    welcome/
        welcome.go
```

The skeleton's `welcome` package renders the `Welcome` page component with `inertia.Render`.

<a name="the-jobs-directory"></a>
### The `jobs` directory

`jobs` holds your [queued jobs](queues.md#creating-jobs) and `jobs.go`, which lists a value of each job type in `All`. A worker runs only the job types the list names. The skeleton starts with an empty list. `go run . make:job ProcessPodcast` writes a new job and adds it to the list.

A job that a package of your own dispatches may live in that package instead, and `All` lists it from there. [Business logic](#business-logic) shows why.

<a name="the-listeners-directory"></a>
### The `listeners` directory

`listeners` holds your [event listeners](events.md), one file each, and `listeners.go`, which lists them in `All`. The skeleton starts with an empty list.

<a name="the-models-directory"></a>
### The `models` directory

`models` holds your [models](models.md), one file per table, such as `models/user.go` for the `User` model that the skeleton starts with. A model is a plain struct, so handlers and tests import it as `app/models` and use `models.User`.

<a name="the-public-directory"></a>
### The `public` directory

Laravel serves the files in `public` to requests that match no route, so `public/favicon.ico` answers `/favicon.ico`. `npm run build` writes your compiled assets to `public/build`.

Anyone may download the files in this directory, so keep templates, uploads you haven't checked, and configuration out of it.

<a name="the-resources-directory"></a>
### The `resources` directory

`resources/js/pages` holds your [Inertia](inertia.md) page components, such as `Welcome.tsx` and `Error.tsx`, and `resources/js/app.tsx` starts Inertia in the browser. `resources/css` holds your Tailwind CSS, and `resources/images` the images your components import. `resources/views` holds your [views](views.md), including `app.html`, the root view that every Inertia page renders into, and `resources/resources.go` embeds them in your binary.

<a name="the-routes-directory"></a>
### The `routes` directory

`routes/web.go` registers the routes that browsers visit, which have sessions, encrypted cookies, and CSRF protection. `routes/api.go` registers stateless routes, which answer under `/api` and report errors as JSON. The [routing guide](routing.md#the-default-route-files) covers both. `routes/channels.go` decides who may subscribe to your [broadcast channels](broadcasting.md#authorizing-subscriptions).

<a name="the-services-directory"></a>
### The `services` directory

`services/services.go` holds your application's own services, such as the client of a payment provider, which your handlers and jobs share. It has three parts: the `Services` struct, the `New` function that builds it from your [settings](configuration.md#your-own-settings), and the `From` function that returns it from a context. The skeleton's struct starts empty. Add a field for each service, and set it in `New`:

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

Here `app/billing` stands for a package of your own. `bootstrap.Options` names `New` in `laravel.Options.Services`, through `laravel.BuildServices`, and Laravel calls it once, while it builds the application. Every request shares the services it built, so a service must be safe to use from several goroutines at once.

`From` returns the services of the application that a [context carries](context.md#the-application). A [handler](handlers.md#handlers-with-dependencies) or a middleware passes the request, and a [job](queues.md#services-in-jobs), a command, a listener, or a scheduled task passes the `ctx` it received:

```go
invoices, err := services.From(r).Billing.Invoices(r)
```

A test builds the same services, and [replaces](testing.md#replacing-dependencies) only the ones it needs. When a service calls an API, start its client with a function of Laravel's [HTTP client](http-client.md#base-urls-and-reusable-clients) package, such as `httpclient.BaseURL("https://api.stripe.com")`, so a test can fake its requests.

`services` is a package of its own because `bootstrap` imports your handlers and jobs, and a job that imported `bootstrap` would make an import cycle. A [package](packages.md#services) keeps its own services, which you reach through the package, such as `inspire.From(ctx)`. Install packages in `bootstrap.Options`, not in `Services`.

<a name="the-storage-directory"></a>
### The `storage` directory

`storage` holds files the application writes while it runs, such as sessions when `SESSION_DRIVER` is `file`. `storage/app/private` and `storage/app/public` hold the files of the `local` and `public` [storage disks](filesystem.md). The user your application runs as must be able to write to it.

<a name="the-tests-directory"></a>
### The `tests` directory

`tests/tests.go` holds `tests.New`, which builds your application for a test from the same options as `main.go`. Your tests live in `tests/feature`, in the `feature_test` package, and send requests and run commands through the application that `tests.New` builds. The skeleton starts with `tests/feature/welcome_test.go`, which checks the welcome page. [Testing](testing.md#writing-tests) covers how to write them.

<a name="adding-your-own-packages"></a>
## Adding your own packages

As your application grows, add packages beside the ones you started with. The module is named `app`, so a directory called `billing` is the package `app/billing`.

Name a package for what it provides, not for the kind of code it holds. A package named `billing` with `billing.Charge` tells a reader more than `util.BillingService`. Two conventions keep the layout readable:

- Put your application's own code in ordinary packages at the root, like `app/billing`. An application doesn't need an `internal` directory, because no other module imports it.
- Put middleware you write in the package it belongs to, such as `billing.Subscribed` in `app/billing`. A package of your own named `middleware` would share its name with Laravel's, and every file that used both would need an import alias.

Code in your packages reaches the application through the context it receives, as a handler does. A function that takes `ctx` [runs queries](database.md#running-queries), reads `config.From(ctx)`, and reaches [`services.From(ctx)`](handlers.md#handlers-with-dependencies), so the same function works when a handler, a job, a command, or a test calls it.

<a name="business-logic"></a>
### Business logic

When a handler's work grows past reading input and returning a response, such as placing an order, move the work into a function of its own in a package named for the part of the business it belongs to. Write it as a plain function that takes `ctx` first, and pass it everything else it needs as arguments:

```go
// store/orders.go
package store

import (
	"context"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/queue"

	"app/models"
)

func PlaceOrder(ctx context.Context, customer models.User, productID, quantity int) (models.Order, error) {
	order := models.Order{UserID: customer.ID, ProductID: productID, Quantity: quantity}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &order); err != nil {
			return err
		}
		_, err := queue.Dispatch(ctx, FulfillOrder{OrderID: order.ID})

		return err
	})

	return order, err
}
```

The job it dispatches lives beside it:

```go
// store/fulfill_order.go
package store

import "context"

type FulfillOrder struct {
	OrderID int64
}

func (j FulfillOrder) Handle(ctx context.Context) error {
	// Pack and ship the order...

	return nil
}
```

The handler reads the request and passes on what the function needs:

```go
// handlers/orders/orders.go
package orders

import (
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/store"
)

func Store(r *web.Request) *web.Response {
	order, err := store.PlaceOrder(r, *r.User[models.User](), r.Int("product"), r.Int("quantity"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Created(order)
}
```

A job, a command, or a test calls `store.PlaceOrder` the same way, with its own `ctx`. A few conventions keep this working:

- Pass in the user and any request data as arguments. A job or a command has no request and no logged-in user, so a function that read them from one would work only in a handler. To check what the user may do, call the [ability](authorization.md#checking-types-other-than-users) with them, as in `policies.UpdatePost(&post)(&user)`. It returns the same denial that `auth.Authorize` returns in a handler, which responds with a `403` and its message.
- Reach the database, the cache, and your [services](handlers.md#handlers-with-dependencies) through `ctx`. Use a struct with methods only for code that keeps state between calls.
- Name the package for the business, such as `store` or `billing`, not for its handlers. Here the handlers are in `orders`, so a domain package also named `orders` would need an import alias in the handler.
- Keep the jobs a package dispatches in that package. `FulfillOrder` lives in `store`, beside `PlaceOrder`. In the `jobs` package it would import `store` for its work while `store` imports `jobs` to dispatch it, and Go doesn't allow that cycle. List it in `jobs.All` as `store.FulfillOrder{}`.
