# Console

- [Introduction](#introduction)
- [Serving your application](#serving-your-application)
    - [Stopping gracefully](#stopping-gracefully)
    - [Serving the application yourself](#serving-the-application-yourself)
- [Listing routes](#listing-routes)
- [Generating an encryption key](#generating-an-encryption-key)
- [Clearing the cache](#clearing-the-cache)
- [Writing commands](#writing-commands)
    - [Arguments and options](#arguments-and-options)
    - [Exit status](#exit-status)
- [Registering commands](#registering-commands)
- [Writing output](#writing-output)
    - [Quiet and verbose output](#quiet-and-verbose-output)
- [Prompting for input](#prompting-for-input)
    - [Suggestions and multiline answers](#suggestions-and-multiline-answers)
    - [Running unattended](#running-unattended)
- [Showing progress](#showing-progress)
- [Stopping a command](#stopping-a-command)
    - [Long-running commands](#long-running-commands)
- [Background work](#background-work)
- [Testing commands](#testing-commands)

<a name="introduction"></a>
## Introduction

Not all of your application's work starts with a web request. You may need to import a CSV file every night, delete stale drafts, or fix a few rows in production. Console commands handle this work. They're part of your application's own binary, so a command reads the same configuration and database as your routes.

Run the binary without a command and it serves your application. Name a command and it runs that command instead:

```shell
go run .                       # serve the application
go run . route:list            # run a command
go run . list                  # list every command
go run . help route:list       # show a command's help
```

In production, run the binary you built the same way, such as `./app migrate --force`.

This page covers the commands every application uses and how to write your own. Each feature's guide covers the commands that come with it, such as `migrate` in [Migrations](migrations.md), `db:seed` in [Seeding](seeding.md), `queue:work` in [Queues](queues.md#running-the-worker), and `schedule:run` in [Task scheduling](scheduling.md#running-the-scheduler).

<a name="serving-your-application"></a>
## Serving your application

The `serve` command runs when you don't name one. It serves your application on `127.0.0.1:8000` until you press Ctrl+C:

```shell
go run .
go run . serve --host=0.0.0.0 --port=8080
```

The host and port come from the `SERVER_HOST` and `SERVER_PORT` [environment variables](configuration.md), and the options override them. In a container, listen on every interface with `SERVER_HOST=0.0.0.0`. On Laravel Cloud, the server listens on Cloud's `PORT` unless you set `SERVER_HOST` or `SERVER_PORT`.

The server logs one line for each request, with its status and duration. `LOG_LEVEL` sets which lines it shows, as the [logging guide](logging.md) describes.

<a name="stopping-gracefully"></a>
### Stopping gracefully

When you deploy, your process manager stops the old server with `SIGTERM`. The server stops accepting connections and gives the requests, [background work](context.md#background-work), and [ticks](scheduling.md#ticks) in progress time to finish. Ctrl+C does the same:

```text
● Stopping. Waiting up to 20s for the work in progress.
```

`SERVER_SHUTDOWN_TIMEOUT` sets how long the server waits, 20 seconds by default. Keep it below your process manager's grace period, so the server finishes stopping before the process manager kills it. [Shutting down](lifecycle.md#shutting-down) covers what happens to a request still running at the deadline.

<a name="serving-the-application-yourself"></a>
### Serving the application yourself

To serve your application from a `main` of your own, such as one that runs a queue consumer in the same process, build the application with `laravel.New` and call its `Serve` method:

```go
package main

import (
	"context"
	"log"

	laravel "github.com/laravel/go-framework"

	"app/bootstrap"
)

func main() {
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	if err := app.Serve(context.Background(), ":8080"); err != nil {
		log.Fatal(err)
	}
}
```

`Serve` stops gracefully, as the `serve` command does, when its context ends or the process gets `SIGINT` or `SIGTERM`. Unlike `laravel.Run`, it doesn't set the default logger or load `.env` into the process's environment. Laravel still reads `.env` for your configuration.

The application is also a plain `http.Handler`, so you may pass it to an `http.Server` of your own instead. Your server then decides when to stop, and it doesn't run [ticks](scheduling.md#ticks). Once it has stopped, call `app.WaitBackground` with a deadline to let the requests' [background work](context.md#background-work) finish, then `app.Close`.

<a name="listing-routes"></a>
## Listing routes

`route:list` shows every route your application defines, including the routes its packages add:

```shell
go run . route:list
```

| Option | What it does |
| --- | --- |
| `--path=admin` | Lists only routes whose URI contains `admin`. |
| `--name=users` | Lists only routes whose name contains `users`. |
| `--handler=users` | Lists only routes whose handler's name contains `users`. |
| `--method=POST` | Lists only routes that answer `POST`. |
| `--json` | Prints the routes as JSON, for other tools to read. |

<a name="generating-an-encryption-key"></a>
## Generating an encryption key

Your application [encrypts](encryption.md) its cookies and sessions with the key in `APP_KEY`, so every copy of your application needs one. The `key:generate` command sets `APP_KEY` in your `.env` file to a new, random key. If you don't have a `.env` file yet, it starts from your `.env.example`:

```shell
go run . key:generate
```

If a key is already set, the command refuses to replace it, because everything encrypted with the old key, such as your users' sessions, would become unreadable. To replace it anyway, pass `--force`, or see [rotating your encryption key](encryption.md#rotating-your-encryption-key) to keep the old key working. To print a new key without writing it anywhere, pass `--show`.

<a name="clearing-the-cache"></a>
## Clearing the cache

After a deploy that changes what your application caches, you may want to start from an empty cache. `cache:clear` removes every value from your application's [cache](cache.md) store:

```shell
go run . cache:clear
```

The `memory` store, the default, lives inside each process, so `cache:clear` empties only its own process's copy, and the command warns you. Restart your server to empty its cache.

<a name="writing-commands"></a>
## Writing commands

Besides the built-in commands, you may write your own. The skeleton keeps them in the `commands` package, one file per command. To start one, run `make:command` with the name you'll type to run it:

```shell
go run . make:command posts:prune
```

The command writes `commands/prune_posts.go` and adds the command to the `All` list in `commands/commands.go`, which `bootstrap/app.go` [registers](#registering-commands). A command is a type with four methods: `Name` is what you type to run it, `Description` is its line in `list` and `--help`, `Flags` declares its options, and `Run` does the work. This command deletes drafts that nobody has edited in a while:

```go
package commands

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
)

// PrunePosts deletes stale drafts.
type PrunePosts struct {
	days int
}

func (*PrunePosts) Name() string        { return "posts:prune" }
func (*PrunePosts) Description() string { return "Delete drafts that nobody has edited in a while" }

func (p *PrunePosts) Flags(flags *flag.FlagSet) {
	flags.IntVar(&p.days, "days", 30, "Delete drafts last edited more than this many `days` ago")
}

func (p *PrunePosts) Run(ctx context.Context, c *console.Console) error {
	cutoff := time.Now().AddDate(0, 0, -p.days)

	deleted, err := db.Table("posts").WhereNull("published_at").Where("updated_at", "<", cutoff).Delete(ctx)
	if err != nil {
		return err
	}

	c.Successf("Deleted %d drafts.", deleted)

	return nil
}
```

Now you may run it:

```shell
go run . posts:prune --days=90
go run . posts:prune --help
```

`Run`'s `ctx` carries the application, as `r` does in a handler, so `config.From(ctx)` returns your configuration, and queries and models run with it on the application's database. `services.From(ctx)` returns your application's own [services](structure.md#the-services-directory), such as a payment provider's client. A command has no HTTP request, so it has no session or cookies. The `*console.Console` writes the command's [output](#writing-output) and asks its [questions](#prompting-for-input).

<a name="arguments-and-options"></a>
### Arguments and options

`Flags` declares the command's options on a standard `flag.FlagSet`, usually bound to the command's fields, as `--days` is above. Laravel parses them before it calls `Run`, and lists them in `--help`. Each run starts from the value you registered, so an option set on one run doesn't stay for the next. Leave out `Flags` when a command has no options.

The command's arguments, after its options, are in `c.Args`. A command that takes arguments describes them in an `Arguments` method, which `--help` lists, and Laravel exits with status 2 when a required one is missing. This command publishes the posts whose IDs it receives:

```go
package commands

import (
	"context"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
)

// PublishPosts publishes drafts.
type PublishPosts struct{}

func (*PublishPosts) Name() string        { return "posts:publish" }
func (*PublishPosts) Description() string { return "Publish draft posts" }

func (*PublishPosts) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "ID", Description: "The IDs of the posts to publish", Required: true, Many: true}}
}

func (*PublishPosts) Run(ctx context.Context, c *console.Console) error {
	_, err := db.Table("posts").WhereIn("id", c.Args).Update(ctx, db.Values{"published_at": time.Now()})

	return err
}
```

```shell
go run . posts:publish 3 7 12
```

Without an `Arguments` method, a command takes no arguments, and Laravel rejects any it receives.

Every command also accepts `-q`, `-v`, `-n`, and `-h`, which [output](#quiet-and-verbose-output), [prompts](#running-unattended), and `--help` read, so a command can't declare options with those names.

<a name="exit-status"></a>
### Exit status

A command whose `Run` returns `nil` exits with status 0. When `Run` returns an error, Laravel prints the error and exits with status 1. A mistake on the command line, such as an option the command doesn't have, exits with status 2 and shows the command's usage.

To exit with another status, such as for a check that found problems, return `console.Exit`. Laravel exits with its status and prints nothing more:

```go
if len(problems) > 0 {
	c.Errorf("%d posts have broken links.", len(problems))

	return console.Exit(3)
}
```

A command that [stops because of Ctrl+C](#stopping-a-command) exits with status 130.

<a name="registering-commands"></a>
## Registering commands

Go can't find the types in a package on its own, so `commands/commands.go` lists your commands, and `make:command` adds each new one to the end of the list:

```go
var All = []laravel.Command{
	&PrunePosts{},
	&PublishPosts{},
}
```

`bootstrap/app.go` registers the list with `Commands`:

```go
func Options() laravel.Options {
	return laravel.Options{
		Routes:   laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
		Commands: commands.All,
	}
}
```

When you write a command by hand, add it to `All` yourself. `list` shows your commands with Laravel's. A colon in the name, as in `posts:prune`, groups the command with the others that start with `posts`.

[Packages](packages.md#commands) add their commands too. A command of yours with the same name as a package's replaces the package's command. A command with the same name as one of Laravel's, or as another of yours, stops the application from starting, with an error that names it.

<a name="writing-output"></a>
## Writing output

A command writes its results and its messages to separate streams, so its results stay clean when you pipe them to another program. Messages go to standard error, each with a colored marker:

```go
c.Info("Importing users...")
c.Step("Reading users.csv...")
c.Warn("Skipping a duplicate.")
c.Error("Could not read users.csv.")
c.Success("Imported.")
```

Results go to standard output. `Line` writes a line, and `Table` writes rows as aligned columns under their headers:

```go
c.Line("Import complete.")

c.Table([]string{"Name", "Email"}, [][]string{
	{"Taylor", "taylor@laravel.com"},
	{"Abigail", "abigail@laravel.com"},
})
```

Each method has a version ending in `f` that formats its message as `fmt.Sprintf` does:

```go
c.Successf("Imported %d users.", imported)
c.Linef("%d rows skipped", skipped)
```

For a library that writes to an `io.Writer`, such as an `encoding/csv` writer, pass it `c.Stdout()`.

<a name="quiet-and-verbose-output"></a>
### Quiet and verbose output

Every command accepts `-q`, or `--quiet`, which hides everything but `c.Error` and the command's failure, and `-v`, or `--verbose`, which also shows `c.Verbose` lines:

```go
c.Info("Importing users...")
c.Verbose("Reading users.csv")
```

```shell
go run . users:import -v
go run . users:import --quiet
```

<a name="prompting-for-input"></a>
## Prompting for input

Some commands need answers from the person running them, such as the name and email of a user to create. `Ask` asks a question, `Secret` asks for input that isn't shown as it's typed, such as a password, and `Confirm` asks a yes or no question:

```go
func (*CreateUser) Run(ctx context.Context, c *console.Console) error {
	name, err := c.Ask(ctx, "What is the user's name?", console.Required())
	if err != nil {
		return err
	}
	password, err := c.Secret(ctx, "Choose a password", console.Required())
	if err != nil {
		return err
	}

	create, err := c.Confirm(ctx, "Create the user?", true)
	if err != nil || !create {
		return err
	}

	// Create the user...

	c.Success("User created.")

	return nil
}
```

`Confirm`'s last argument is the answer that Enter gives. Give `Ask` a default with `console.Default("high")`, and check an answer with `console.Validate`, which shows the error's message and asks again:

```go
email, err := c.Ask(ctx, "What is their email address?", console.Required(), console.Validate(func(email string) error {
	if !strings.Contains(email, "@") {
		return errors.New("Enter an email address.")
	}

	return nil
}))
```

`Choice` asks for one of a list of choices and returns it. On a terminal, the choices are a menu to pick from with the arrow keys. Elsewhere, the person types a choice or its number:

```go
env, err := c.Choice(ctx, "Which environment?", []string{"production", "staging"}, console.Default("staging"))
```

Each prompt takes the command's context, so Ctrl+C stops it and the command exits with status 130.

<a name="suggestions-and-multiline-answers"></a>
### Suggestions and multiline answers

`console.Suggest` offers answers as the person types, from the ones that start with what they've typed. Tab takes the highlighted suggestion, and the arrow keys move between them. For suggestions that depend on what's typed, such as matching rows, pass a function to `console.SuggestFunc` instead:

```go
language, err := c.Ask(ctx, "Which language?", console.Suggest("Go", "Python", "TypeScript"))
if err != nil {
	return err
}

var emails []string
if err := db.Table("users").Pluck(ctx, "email", &emails); err != nil {
	return err
}

email, err := c.Ask(ctx, "Which user?", console.SuggestFunc(func(input string) []string {
	var matches []string
	for _, email := range emails {
		if strings.HasPrefix(email, input) {
			matches = append(matches, email)
		}
	}

	return matches
}))
```

Suggestions don't restrict the answer, so add `console.Validate` if the answer must be one of them. The function runs on every key, so load its values first, as this command loads `emails`, rather than querying the database inside it.

For a longer answer, such as a description, add `console.Multiline()`. Enter starts a new line, then Escape shows the answer and Enter submits it:

```go
description, err := c.Ask(ctx, "Describe your project", console.Multiline())
```

<a name="running-unattended"></a>
### Running unattended

When a deploy script or a cron job runs your command, nobody is there to answer its prompts. Pass `-n`, or `--no-interaction`, and each prompt takes its default. Laravel does the same when standard input isn't a terminal. A prompt without a default then fails with an error that names it, so give every prompt in a command that runs unattended a default, or an option that skips it, as `migrate --force` skips its confirmation.

<a name="showing-progress"></a>
## Showing progress

When a command works through thousands of rows, a progress bar tells the person running it how far along it is. Show a progress bar when you know how much work there is, or a spinner when you don't. This command deletes every stale draft, advancing the bar after each one:

```go
func (p *PrunePosts) Run(ctx context.Context, c *console.Console) error {
	drafts, err := model.Query[models.Post]().WhereNull("published_at").Get(ctx)
	if err != nil {
		return err
	}

	bar := c.Progress(len(drafts), "Deleting drafts...")
	for _, draft := range drafts {
		if err := model.Delete(ctx, &draft); err != nil {
			bar.Fail("Couldn't delete the drafts.")
			return err
		}
		bar.Advance(1)
	}
	bar.Finish("Drafts deleted.")

	return nil
}
```

End every bar with `Finish`, `Cancel`, or `Fail`, which replace it with a message. They change only what's shown, so return an error to fail the command too. `Message` changes the bar's label while it runs, such as to name the draft at hand, and `Advance` is safe to call from several goroutines at once.

`console.Spin` shows a spinner while a function runs, and returns the function's result. If the function fails, the spinner shows the failure, and `Spin` returns the error:

```go
users, err := console.Spin(c, "Loading users...", func() ([]models.User, error) {
	return model.Query[models.User]().Get(ctx)
})
```

To end a spinner yourself, start it with `c.Spinner("Loading users...")` and end it as you'd end a bar.

Messages that the command writes while a bar or spinner is showing, such as `c.Warn`, appear above it. Ask your questions before you start one, and show one at a time. When the output isn't a terminal, such as in a log file or a test, a bar shows only the message it ends with, and `-q` hides everything but `Fail`.

<a name="stopping-a-command"></a>
## Stopping a command

The operating system tells your command to stop when someone presses Ctrl+C, or when a process manager sends `SIGTERM`. Laravel then ends the context that `Run` receives, so a query in progress fails and your command may finish the work in hand before it returns. A second Ctrl+C ends the process at once.

A command that returns an error wrapping the context's error, such as a query that Ctrl+C canceled, exits with status 130 and prints nothing more. A command that sees the context end and returns `nil` exits with status 0.

To stop between pieces of work, check `ctx.Err()` before each one. This command imports a list of users and stops after the user it's on:

```go
func (i *ImportUsers) Run(ctx context.Context, c *console.Console) error {
	users, err := readUsers(i.file)
	if err != nil {
		return err
	}

	for n, user := range users {
		if ctx.Err() != nil {
			c.Warnf("Stopped after %d users. Run the command again to import the rest.", n)

			return nil
		}

		if err := db.Table("users").Insert(ctx, user); err != nil {
			return err
		}
	}

	return nil
}
```

Here, `readUsers` is your application's own code, which returns a `db.Values` for each row of the file.

<a name="long-running-commands"></a>
### Long-running commands

Some commands never finish on their own. A command that fetches your feeds every five minutes runs until you stop it, as `serve` does. Wait for the context with `select`, and return when it ends:

```go
func (*WatchFeeds) Run(ctx context.Context, c *console.Console) error {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		if err := refreshFeeds(ctx); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
```

Here, `refreshFeeds` is your application's own code that fetches the feeds.

Laravel runs every command inside a span of its [trace](tracing.md), which lasts as long as the command does. Under a command that never ends, the span would stay open for the life of the process, and everything the command does would become part of one trace that never finishes. Add a `LongRunning` method that returns `true`, and the command runs without the span, as `serve` and `queue:work` do:

```go
func (*WatchFeeds) LongRunning() bool { return true }
```

When the work only needs to happen on a timetable, [schedule](scheduling.md) it instead. The scheduler runs your command each time it's due, and you don't need a process manager to keep it running.

<a name="background-work"></a>
## Background work

A command may start [background work](context.md#background-work) with `laravel.Background` and its `ctx`, as a handler starts it with `r.Background`. When the command returns, Laravel waits for the work before the process exits. This `posts:announce` command tells a webhook about the post whose ID it receives, in the background, and reports back right away:

```go
func (*AnnouncePost) Run(ctx context.Context, c *console.Console) error {
	post, err := model.Find[models.Post](ctx, c.Args[0])
	if err != nil {
		return err
	}

	laravel.Background(ctx, func(ctx context.Context) error {
		return webhooks.PostPublished(ctx, post)
	})

	c.Info("Announcing the post.")

	return nil
}
```

Here `webhooks` stands for code of your own that calls another service. The wait lasts up to `SERVER_SHUTDOWN_TIMEOUT`, 20 seconds by default, and Laravel cancels the context of work still running then. The work's errors and panics are logged, but don't change the command's exit status.

<a name="testing-commands"></a>
## Testing commands

To run a command in a test, build a test client with [`laraveltest.New`](testing.md) and call its `Command` method with the command line, as you'd type it after `go run .`:

```go
package commands_test

import (
	"testing"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/tests"
)

func TestPruningDeletesOnlyStaleDrafts(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	err := db.Table("posts").Insert(client.Context(),
		db.Values{"title": "Old draft", "updated_at": time.Now().AddDate(0, -2, 0)},
		db.Values{"title": "Older draft", "updated_at": time.Now().AddDate(0, -3, 0)},
		db.Values{"title": "New draft", "updated_at": time.Now()},
	)
	if err != nil {
		t.Fatal(err)
	}

	client.Command("posts:prune --days=30").
		AssertSuccessful().
		AssertErrorOutputContains("Deleted 2 drafts.")

	client.AssertDatabaseMissing("posts", db.Values{"title": "Old draft"})
	client.AssertDatabaseHas("posts", db.Values{"title": "New draft"})
}
```

The command runs in the test's process, with the client's database, so it sees the rows the test created. `Line` and `Table` go to standard output, so check them with `AssertOutputContains`. Messages go to standard error, so check them with `AssertErrorOutputContains`. `AssertExitCode` and `AssertFailed` check the exit status. The line is split on spaces, and quotes group words. To pass exact arguments, use `client.CommandArgs([]string{"posts:publish", "42"})`.

To answer prompts, pass `laraveltest.Answer` for each one, in the order the command asks them:

```go
client.Command("user:create",
	laraveltest.Answer("What is the user's name?", "Taylor"),
	laraveltest.Answer("Choose a password", "secret-password"),
	laraveltest.Answer("Create the user?", "yes"),
).AssertSuccessful()
```

The test fails when the command asks a question the next answer isn't for, or doesn't ask one you answered. Without any answers, each prompt takes its default, as with `-n`. Answer a prompt with suggestions as you'd answer any other, and a multiline prompt with the lines joined by `\n`.

> [!WARNING]
> Commands do their real work in tests. `key:generate` without `--show` writes your `.env` file, for example. `serve` doesn't return until its context ends, so test your routes with [HTTP tests](testing.md#making-requests) instead.
