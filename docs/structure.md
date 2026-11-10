# Directory structure

- [Introduction](#introduction)
- [The root directory](#the-root-directory)
    - [The `bootstrap` directory](#the-bootstrap-directory)
    - [The `handlers` directory](#the-handlers-directory)
    - [The `public` directory](#the-public-directory)
    - [The `resources` directory](#the-resources-directory)
    - [The `routes` directory](#the-routes-directory)
    - [The `storage` directory](#the-storage-directory)
- [Adding your own packages](#adding-your-own-packages)

<a name="introduction"></a>
## Introduction

A new application has a small layout that gives every file an obvious home, so you and your teammates find a route or a handler where you expect it. The layout is a starting point. Laravel doesn't look for your code by its location, so you may move a package wherever your application reads best.

<a name="the-root-directory"></a>
## The root directory

The root of a new application holds these files and directories:

| Path | What it holds |
| --- | --- |
| `main.go` | The program's entry point. It builds the application and runs it. |
| `bootstrap/` | The application's options: its routes, middleware, and error handling. |
| `handlers/` | The functions that answer requests, in a package for each part of your application. |
| `public/` | Files that browsers load directly, such as the favicon and your built assets. |
| `resources/` | Your frontend: page components, CSS, and images, and the views. |
| `routes/` | The route files. |
| `storage/` | Files the application writes while it runs. |
| `.env.example` | The environment variables the application reads, with placeholder values. |
| `go.mod`, `go.sum` | The module's name and its dependencies. |
| `package.json`, `vite.config.ts`, `tsconfig.json` | The frontend's npm packages, its Vite build, and its TypeScript settings. |

`main.go` is short, and most applications never change it. It builds the application from the options in `bootstrap` and runs the command you named on the command line, which starts the server unless you say otherwise:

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

If the application can't start, such as when a setting in `.env` is invalid, `laravel.Run` prints the error and exits with status `1`. A mistake on the command line, such as a command that doesn't exist, exits with status `2`.

<a name="the-bootstrap-directory"></a>
### The `bootstrap` directory

`bootstrap/app.go` has one function, `Options`, which describes your application. It names your route files and the path of the [health route](routing.md#the-health-route), and adds the [Inertia middleware](inertia.md#the-inertia-middleware) to your web routes:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/web"

	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
	}
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{"name": r.Config().App.Name}, nil
}
```

This is also where you [change the default middleware](middleware.md#customizing-the-defaults) and [customize error handling](errors.md#customizing-the-error-handler). The options are in a package of their own so that `main.go` and your tests build the same application. A test calls `laraveltest.New(t, bootstrap.Options())`, as the [testing guide](testing.md) describes.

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

The skeleton's `welcome` package renders the `Welcome` page component with `inertia.Render`. A package may also hold whatever else its handlers need, such as files it embeds in the binary with Go's `embed` package.

<a name="the-public-directory"></a>
### The `public` directory

Laravel serves the files in `public` to requests that match no route, so `public/favicon.ico` answers `/favicon.ico`. A route always wins over a file of the same path. `npm run build` writes your compiled assets to `public/build`, and `npm run dev` writes `public/hot`, which points pages at Vite's development server. Git ignores both.

Everything in this directory is visible to anyone, so keep templates, uploads you haven't checked, and configuration out of it.

<a name="the-resources-directory"></a>
### The `resources` directory

`resources/js/pages` holds your [Inertia](inertia.md) page components, such as `Welcome.tsx` and `Error.tsx`, and `resources/js/app.tsx` starts Inertia in the browser. `resources/css` holds your Tailwind CSS, and `resources/images` the images your components import. `resources/views` holds your [views](views.md), including `app.html`, the root view that every Inertia page renders into.

<a name="the-routes-directory"></a>
### The `routes` directory

`routes/web.go` registers the routes that browsers visit, which have sessions, encrypted cookies, and CSRF protection. `routes/api.go` registers stateless routes, which answer under `/api` and report errors as JSON. The [routing guide](routing.md#the-default-route-files) covers both.

The web routes end with a [fallback route](routing.md#fallback-routes), so a page that doesn't exist renders as the `Error` page. The skeleton keeps a test file beside each route file, `routes/web_test.go` and `routes/api_test.go`, which send requests to those routes.

<a name="the-storage-directory"></a>
### The `storage` directory

`storage` holds files the application writes while it runs. With `SESSION_DRIVER=file`, Laravel keeps sessions in `storage/framework/sessions`. The directory's contents are ignored by Git, and the user your application runs as must be able to write to it.

<a name="adding-your-own-packages"></a>
## Adding your own packages

As your application grows, add packages beside the ones you started with. The module is named `app`, so a directory called `billing` is the package `app/billing`.

Name a package for what it provides, not for the kind of code it holds. A package named `billing` with `billing.Charge` tells a reader more than `services.BillingService`. Two conventions keep the layout readable:

- Put your application's own code, such as its data access, in ordinary packages at the root, like `app/store`. An application doesn't need an `internal` directory, because no other module imports it.
- Put middleware you write in the package it belongs to, such as `auth.Required` in `app/auth`. A package of your own named `middleware` would share its name with Laravel's, and every file that used both would need an import alias.

Handlers get what they need, such as an API client, from the code that registers them, not from a global registry, as [Handlers with dependencies](handlers.md#handlers-with-dependencies) shows. The database comes with the request instead: every handler reaches it with [`r.DB()`](database.md#running-queries).
