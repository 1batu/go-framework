# Package development

- [Introduction](#introduction)
- [Creating a package](#creating-a-package)
- [Installing a package](#installing-a-package)
- [Configuration](#configuration)
    - [Changing a package's settings](#changing-a-packages-settings)
- [Services](#services)
- [Routes](#routes)
    - [Broadcast channels](#broadcast-channels)
- [Middleware](#middleware)
- [Views](#views)
- [Assets](#assets)
    - [Building assets with Vite](#building-assets-with-vite)
- [Migrations](#migrations)
    - [Seeders](#seeders)
- [Commands](#commands)
- [Jobs, listeners, and scheduled tasks](#jobs-listeners-and-scheduled-tasks)
- [Feature flags](#feature-flags)
- [Stores and drivers](#stores-and-drivers)
- [Errors](#errors)
- [Logging](#logging)
- [Checks at startup](#checks-at-startup)
- [Testing packages](#testing-packages)

<a name="introduction"></a>
## Introduction

Packages are the main way to add features to Laravel. A package might be a client for a payment provider, or a complete admin panel with its own routes, views, and tables.

Many Go modules, such as an SDK for a payment provider, work in any Go program, and you add them with `go get` as usual. This page covers the other kind: modules built for Laravel, which add routes, middleware, views, assets, migrations, commands, and more to an application. Such a package is an ordinary Go module with a type that implements `laravel.Package`, and any application installs it by adding a value of that type to its options.

The examples on this page build `github.com/example/inspire`, a package that serves inspiring quotes. It adds settings, routes, middleware, a view, and a stylesheet to the applications that install it.

<a name="creating-a-package"></a>
## Creating a package

Create a module, and add Laravel to it:

```shell
go mod init github.com/example/inspire
go get github.com/laravel/go-framework
```

A package is any type with a `Register` method that takes a `*laravel.Registrar`. Laravel calls `Register` when the application starts, and the package adds itself through the registrar's methods, each of which matches one of the application's own options:

```go
// Package inspire serves inspiring quotes in a Laravel application.
package inspire

import (
	"math/rand/v2"

	laravel "github.com/laravel/go-framework"
)

// Quotes are inspiring quotes. Install them with laravel.Options.Packages.
type Quotes struct {
	all []string
}

// New returns the package.
func New() *Quotes {
	return &Quotes{}
}

// Register installs the package in an application.
func (q *Quotes) Register(app *laravel.Registrar) error {
	// Read settings, then add routes, middleware, assets, and more...

	return nil
}

// Random returns one of the quotes.
func (q *Quotes) Random() string {
	return q.all[rand.IntN(len(q.all))]
}
```

The sections below show the registrar's methods one at a time, but your package calls them all from its one `Register` method:

| Method | Adds |
| --- | --- |
| `Env()` | Nothing. It returns the environment to read [your settings](#configuration) from. |
| `Config()` | Nothing. It returns the application's configuration. |
| `Services` | The package's [services](#services), which its jobs and the application's handlers find through the context |
| `Web`, `API` | [Routes](#routes) in the web or API group |
| `Channels` | [Broadcast channels](#broadcast-channels) and who may subscribe to them |
| `Middleware` | [Middleware](#middleware), to the global, web, or API stack |
| `Assets` | [Files](#assets) served at `/vendor/<namespace>/` |
| `Migrations`, `Seeders` | [Migrations](#migrations) that `migrate` runs, and [seeders](#seeders) that `db:seed` runs |
| `Commands` | [Commands](#commands) that the application runs by name |
| `Jobs`, `Listeners`, `Schedule` | [Queued jobs, event listeners, and scheduled tasks](#jobs-listeners-and-scheduled-tasks) |
| `Features` | [Feature flags](#feature-flags) |
| `Mailer`, `NotificationChannels`, `QueueConnection`, `Ticks` | A [mailer](mail.md#writing-a-transport), [notification channels](notifications.md#channels-of-your-own), a [queue connection](queues.md#writing-a-driver), or [ticks](scheduling.md#ticks), which work as the application's own do |
| `SlackActions` | The [actions](slack.md#writing-actions) behind the package's Slack buttons and menus |

<a name="installing-a-package"></a>
## Installing a package

Installing a package takes two steps. First, add the module to your application:

```shell
go get github.com/example/inspire
```

Then add the package to `Packages` in `bootstrap/app.go`:

```go
package bootstrap

import (
	"github.com/example/inspire"
	laravel "github.com/laravel/go-framework"

	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{inspire.New()},
		Routes:   laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
	}
}
```

The package's routes, pages, migrations, and commands now work. Packages register in the order you list them, and your application's own options apply after every package, so your application can change or remove anything a package adds. Your tests build the same options as `main.go`, so they install the package too.

<a name="configuration"></a>
## Configuration

Most packages have settings that each application chooses, such as an API key or whether a feature is on. Give your package a `Config` type, and read it in `Register` from `app.Env()`, the same environment that Laravel reads, so the settings come from `.env` on a developer's machine and from the process on a server:

```go
// Config is the package's settings.
type Config struct {
	// Header adds an X-Inspiration header to every web response.
	// INSPIRE_HEADER sets it, and it is on unless set.
	Header bool
	// Quotes are added to the built-in ones. INSPIRE_QUOTES sets them,
	// separated by |.
	Quotes []string
}

func (q *Quotes) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		Header: env.Bool("INSPIRE_HEADER", true),
		Quotes: strings.FieldsFunc(env.String("INSPIRE_QUOTES", ""), func(c rune) bool { return c == '|' }),
	}
	q.all = slices.Concat(builtIn, cfg.Quotes)

	// ...

	return nil
}
```

Here `builtIn` is the package's own list of quotes. A variable set to a value that doesn't parse, such as `INSPIRE_HEADER=maybe`, stops the application from starting, in the same error that lists Laravel's own invalid settings.

<a name="changing-a-packages-settings"></a>
### Changing a package's settings

An application may want to set a value in code instead of in its environment, such as a quote of its own. Let it pass functions to your constructor that change the settings after you read them, as `Options.Middleware` changes Laravel's default middleware:

```go
// Quotes are inspiring quotes. Install them with laravel.Options.Packages.
type Quotes struct {
	configure []func(cfg *Config)
	all       []string
}

// New returns the package. Each configure function changes the settings
// that the package read from the environment.
func New(configure ...func(cfg *Config)) *Quotes {
	return &Quotes{configure: configure}
}
```

`Register` calls them after it reads the environment, and before it uses the settings:

```go
for _, change := range q.configure {
	change(&cfg)
}
q.all = slices.Concat(builtIn, cfg.Quotes)
```

In `bootstrap/app.go`, the application passes its change:

```go
quotes := inspire.New(func(cfg *inspire.Config) {
	cfg.Quotes = append(cfg.Quotes, "Ship it. - Taylor")
})
```

<a name="services"></a>
## Services

The value that `New` returns is also the package's service: it holds the quotes. Your package's routes close over it in `Register`, but its [jobs](#jobs-listeners-and-scheduled-tasks) can't, because a worker builds each job from the data that was queued. Register the value with `app.Services` instead, and give your package a `From` function that finds it again:

```go
func (q *Quotes) Register(app *laravel.Registrar) error {
	app.Services(q)

	// ...

	return nil
}

// From returns the Quotes that ctx's application installed.
func From(ctx context.Context) *Quotes {
	return laravel.ServicesOf[*Quotes](ctx)
}
```

`laravel.ServicesOf` finds the services by their type in the application that the context carries, so give them a type of your package's own. Two packages that register services of the same type stop the application from starting. Your job then reaches the quotes from the `ctx` it receives, and the application's handlers reach them from the request:

```go
quote := inspire.From(r).Random()
```

`From` panics when the package isn't installed, since every application that uses your package installs it in `bootstrap.Options`.

<a name="routes"></a>
## Routes

Add routes to the web group with `app.Web`, or to the API group under `/api` with `app.API`. Each takes a function like your application's route files, which receives the application's configuration, and the routes run the group's middleware:

```go
func (q *Quotes) Register(app *laravel.Registrar) error {
	app.Web(func(route *routing.Router, cfg *config.Config) {
		route.Get("/inspire", q.Show).Name("inspire")
		route.Get("/inspire/page", q.Page).Name("inspire.page")
	})

	return nil
}

// Show answers GET /inspire with a random quote.
func (q *Quotes) Show(r *web.Request) *web.Response {
	return web.Text(q.Random())
}
```

Name your routes with your package's name first, such as `inspire.page`, so applications link to them with `urls.Route(r, "inspire.page")` and their names don't collide with the application's. A route at the same path or with the same name as another route stops the application from starting, and the error says where each was registered.

<a name="broadcast-channels"></a>
### Broadcast channels

A package that [broadcasts](broadcasting.md) to private or presence channels, such as a billing package that pushes each invoice's status to the browser, decides who may subscribe to them. Authorize them with `app.Channels`, which takes the same kind of function as the application's `Routes.Channels`:

```go
app.Channels(func(channel *routing.Channels) {
	channel.Private("billing.invoices.{invoice}", b.AuthorizeInvoice)
})
```

Your patterns match before the application's, so start them with your package's name, as `billing.invoices.{invoice}` does. Leave `Via` to the application, because it picks the broadcast connection for every channel, not only yours.

<a name="middleware"></a>
## Middleware

Change the application's [middleware](middleware.md) with `app.Middleware`. It receives the same `*laravel.Middleware` that the application's `Middleware` option does. Your settings are read by the time `Register` runs, so you may add a middleware only when its setting is on, instead of checking the setting on every request:

```go
if cfg.Header {
	app.Middleware(func(m *laravel.Middleware) {
		m.Web.Append(AddInspiration{Quotes: q})
	})
}
```

Here, `AddInspiration` is the package's middleware, which adds a quote to each response's headers. The application's `Middleware` option runs after every package, so it may remove yours with `m.Remove(inspire.AddInspiration{})`.

<a name="views"></a>
## Views

A package ships its [views](views.md) as `html/template` files that it embeds, so they compile into the application's binary with the rest of the package. Keep them in a `views` directory in your module, and register them with `app.Views` under your package's namespace:

```go
//go:embed views
var views embed.FS

func (q *Quotes) Register(app *laravel.Registrar) error {
	files, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	app.Views("inspire", files)

	return nil
}
```

Here's the package's quote page:

```html
<!-- views/quote.html -->

<link rel="stylesheet" href="{{vendorAsset "inspire" "inspire.css"}}">
<blockquote>{{.}}</blockquote>
<a href="{{route "inspire.page"}}">Another</a>
```

Your handlers render a view by its namespace and name, as in `inspire::quote`, so they may call every one of [Laravel's helpers](templates.md#laravels-helpers), such as `csrfField` and `old`, and link to their routes with `route`:

```go
// Page answers GET /inspire/page with a quote on a page.
func (q *Quotes) Page(r *web.Request) *web.Response {
	return web.View("inspire::quote", q.Random())
}
```

Your views may include each other the same way, as in `{{template "inspire::card" .}}`, and use Laravel's own, such as `{{template "mail::button" ...}}` in a package's mail.

To give views functions of your own, such as one that formats a quote's author, add them with `app.ViewFuncs`. It takes the same kind of function as the application's [`ViewFuncs` option](views.md#sharing-data-with-all-views), which receives the context of each render. Your functions join Laravel's in every view, the application's too, and the application's functions of the same name replace yours, so start their names with your package's name:

```go
app.ViewFuncs(func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"inspireAuthor": func(name string) string { return "— " + name },
	}
})
```

An application that wants your page in its own design replaces the view with its own file, `resources/views/vendor/inspire/quote.html`, which it may start from a copy made by `go run . vendor:publish inspire quote`. The file replaces only that view, so tell your users which views take which data, and keep them small enough that replacing one is easy. The application fails to start when a file in `vendor/inspire` doesn't replace one of your views, and a package can't use a namespace of Laravel's, such as `mail`.

<a name="assets"></a>
## Assets

A deployed application may be a single binary, without your package's source files, so a package embeds its stylesheets, scripts, and images with `//go:embed`. Laravel serves them at `/vendor/<namespace>/<path>`. Register them with `app.Assets`:

```go
//go:embed public
var public embed.FS

func (q *Quotes) Register(app *laravel.Registrar) error {
	files, err := fs.Sub(public, "public")
	if err != nil {
		return err
	}
	app.Assets("inspire", files)

	return nil
}
```

Link to an asset with `vendorAsset`. It works in any view, including a mail view. A handler calls `view.VendorAsset(r, "inspire", "inspire.css")`:

```html
<link rel="stylesheet" href="{{vendorAsset "inspire" "inspire.css"}}">
```

The URL includes a hash of the file, as in `/vendor/inspire/inspire.css?id=34b6aba934cd2bfe`, so browsers may cache it for a year and still pick up each new version. An application may replace one of your assets by placing its own file in `public/vendor/inspire`.

<a name="building-assets-with-vite"></a>
### Building assets with Vite

A package may build its JavaScript and CSS with its own Vite setup. Build them before you release, and embed the build directory like any other assets. Applications that use your package don't need Node or Vite.

For a single JavaScript entry point, this Vite configuration builds `dist/app.js`, and `dist/style.css` if the entry imports CSS. The file names don't change between builds, so your views can link to them:

```js
import { defineConfig } from 'vite';

export default defineConfig({
	base: '/vendor/dashboard/',
	publicDir: false,
	build: {
		outDir: 'dist',
		cssCodeSplit: false,
		rolldownOptions: {
			input: 'resources/js/app.js',
			output: {
				entryFileNames: 'app.js',
				assetFileNames: '[name][extname]',
				codeSplitting: false,
			},
		},
	},
});
```

Set `base` to the URL your package serves its files from, so references to fonts and images resolve.

Go modules hold only the files committed to your repository, so commit `dist`. Don't list it in `.gitignore`, and build it before you tag a release.

<a name="migrations"></a>
## Migrations

If your package stores data, such as a billing package's invoices, it ships [migrations](migrations.md) that create its tables. Keep them in a `migrations` package of your module, in a list as the application keeps its own, and add them with `app.Migrations`:

```go
app.Migrations(migrations.All...)
```

The application's `migrate` command runs them with the application's own, in name order, and `laraveltest.RefreshDatabase` builds them into the test database. Name each migration with the time you made it, as `make:migration` does, such as `2026_11_11_090000_create_invoices_table`, so it runs after the tables it depends on.

<a name="seeders"></a>
### Seeders

When your tables need rows before the application works, such as a billing package's plans, ship a [seeder](seeding.md) and add it with `app.Seeders`:

```go
app.Seeders(laravel.Seeder{Name: "billing:plans", Run: seedPlans})
```

`db:seed` runs your seeders before the application's own, so the application's seeders may refer to the rows yours wrote. Name each seeder with your package's name first, as with commands. An application may replace one of your seeders by adding its own seeder with the same name.

<a name="commands"></a>
## Commands

Add [commands](console.md#writing-commands) with `app.Commands`. A command's `Run` receives a `ctx` that carries the application, so it reads the same configuration and database as your routes. Give the command a field for what it needs from your package, such as the quotes:

```go
// ListQuotes lists every inspiring quote.
type ListQuotes struct {
	quotes *Quotes
}

func (*ListQuotes) Name() string        { return "inspire:list" }
func (*ListQuotes) Description() string { return "List every inspiring quote" }

func (l *ListQuotes) Run(ctx context.Context, c *console.Console) error {
	for _, quote := range l.quotes.all {
		c.Line(quote)
	}

	return nil
}
```

`Register` adds it with the package's value:

```go
app.Commands(&ListQuotes{quotes: q})
```

Prefix your commands with your package's name, as `inspire:list` does, so `list` groups them together. An application may replace one of your commands by adding its own command with the same name.

<a name="jobs-listeners-and-scheduled-tasks"></a>
## Jobs, listeners, and scheduled tasks

A package may do its work outside a request too, such as emailing a quote of the day to its subscribers each morning. Write the work as a [queued job](queues.md#creating-jobs), and add a value of its type with `app.Jobs`, so the application's workers can run it. Dispatching a job whose type isn't added returns an error. Then schedule it with `app.Schedule`, which takes the same kind of function as the application's [schedule](scheduling.md#scheduling-from-packages):

```go
// SendDailyQuote emails the quote of the day to subscribers.
type SendDailyQuote struct{}

func (SendDailyQuote) Handle(ctx context.Context) error {
	quote := From(ctx).Random()

	// Email the quote...
	_ = quote

	return nil
}

func (q *Quotes) Register(app *laravel.Registrar) error {
	app.Services(q)
	app.Jobs(SendDailyQuote{})
	app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
		s.Job(SendDailyQuote{}).DailyAt("08:00")
	})

	return nil
}
```

Your package's tasks are defined before the application's own. To react to the application's [events](events.md), add your listeners with `app.Listeners`, as [Listeners from packages](events.md#listeners-from-packages) shows. They run before the application's own listeners of the same event.

<a name="feature-flags"></a>
## Feature flags

To roll out a change to your package slowly, such as a new quote picker, define a [feature flag](feature-flags.md) for it and add it with `app.Features`:

```go
var NewPicker = feature.Define("inspire.new_picker", func(ctx context.Context, _ feature.Global) (bool, error) {
	return false, nil
})

func (q *Quotes) Register(app *laravel.Registrar) error {
	app.Features(NewPicker)

	return nil
}
```

Your handlers check the flag with `feature.Active(r, NewPicker)`, as the application's do. Adding it to the application also keeps its stored values when someone runs `feature:purge --except-defined`. Start its name with your package's name, since two flags with the same name stop the application from starting.

<a name="stores-and-drivers"></a>
## Stores and drivers

A package may give the application another place to keep its data, such as a cache store backed by a service your package wraps. Add a store with a name, and the application picks it with the setting that picks Laravel's own:

| Method | Adds | Picked by |
| --- | --- | --- |
| `app.CacheStore(name, store)` | A [`cache.Store`](cache.md#cache-stores-of-your-own) | `CACHE_STORE`, `CACHE_FAILOVER_STORES`, or [`cache.Named`](cache.md#using-several-stores) |
| `app.SessionStore(name, store)` | A [`session.Store`](session.md#session-stores-of-your-own) | `SESSION_DRIVER` |
| `app.FeatureStore(name, store)` | A [`feature.Store`](feature-flags.md#feature-stores-of-your-own) | `FEATURE_STORE` |
| `app.Mailer(name, transport)` | A [`mail.Transport`](mail.md#writing-a-transport) | `MAIL_MAILER` |
| `app.QueueConnection(name, connection)` | A [`queue.Connection`](queues.md#writing-a-driver) | `QUEUE_CONNECTION` |

This package adds a cache store named `vault`, so an application that installs it sets `CACHE_STORE=vault`:

```go
func (v *Vault) Register(app *laravel.Registrar) error {
	app.CacheStore("vault", NewCacheStore(app.Env().String("VAULT_URL", "")))

	return nil
}
```

The names of Laravel's own stores, such as `redis` and `database`, are taken, and so is a name another package added, so registering one stops the application from starting. An application that sets its own store, as `Options.Cache` does, uses that store instead.

<a name="errors"></a>
## Errors

When a customer's card is declined, your package's error should reach the browser as a `402`, not a `500`. Give the error type a `StatusCode` method, and Laravel renders it with that status, with nothing for the application to register:

```go
// CardDeclined is a payment the customer's bank refused.
type CardDeclined struct{}

func (CardDeclined) Error() string { return "The card was declined." }

func (CardDeclined) StatusCode() int { return http.StatusPaymentRequired }
```

<a name="logging"></a>
## Logging

A package may send the application's logs somewhere of its own, such as an error tracker. `app.LogHandler` takes a function that receives the application's `slog` handler and returns the handler that receives every record first. Pass each record on to the application's handler, so the log channels still receive it. `slog.NewMultiHandler` does both:

```go
func (t *Tracker) Register(app *laravel.Registrar) error {
	if t.key == "" {
		return nil
	}
	app.LogHandler(func(next slog.Handler) slog.Handler {
		return slog.NewMultiHandler(next, t.Handler(slog.LevelError))
	})

	return nil
}
```

Here, `t.Handler` returns the package's own `slog.Handler`, which sends the records of a level to the tracker. It receives each record with the context it was logged with, so `web.RequestID(ctx)` returns the request's ID. The handler wraps the application's logger in tests too, so it receives the records that Laravel logs, such as each request's line and the errors a request reports. The application's own calls to `slog`, such as `slog.WarnContext(r, ...)`, go to the default logger, which only a running application points at its own, so a package's test that checks what its handler received makes a request rather than logging a line itself. [Testing](logging.md#testing) describes the default logger in tests. See the [logging guide](logging.md) for the records that Laravel logs.

<a name="checks-at-startup"></a>
## Checks at startup

A package that can't run with a bad setting should say so when the application starts, rather than on the first request. Return an error from `Register`, and the application doesn't start. The error names your package's type, so the developer knows which package to look at. When its header is on, the quotes package refuses to start if a quote can't be sent in a header:

```go
if !cfg.Header {
	return nil
}
if i := slices.IndexFunc(q.all, func(quote string) bool { return strings.ContainsFunc(quote, unicode.IsControl) }); i >= 0 {
	return fmt.Errorf("the quote %q can't be sent in a header: turn off INSPIRE_HEADER, or remove the quote", q.all[i])
}
```

Laravel may call `Register` more than once for one value, such as in tests, so set the package up the same way each time, as the examples on this page do.

<a name="testing-packages"></a>
## Testing packages

A package's tests build a small application around the package, the same way a real application installs it:

```go
package inspire_test

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/laraveltest"

	"github.com/example/inspire"
)

func TestTheRouteAnswersWithAQuote(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{inspire.New()},
	})

	client.Get("/inspire").AssertOK()
}
```

Tests shouldn't depend on the machine they run on, so `laraveltest.New` gives packages an empty environment. To test your package with a setting changed, set the variable with `laraveltest.Env`:

```go
func TestTheHeaderTurnsOff(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{inspire.New()},
	}, laraveltest.Env(map[string]string{"INSPIRE_HEADER": "off"}))

	client.Get("/inspire").AssertOK().AssertHeaderMissing("X-Inspiration")
}
```

See [Testing](testing.md) for everything the test client can do.
