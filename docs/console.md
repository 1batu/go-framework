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
- [Stopping a command](#stopping-a-command)
    - [Long-running commands](#long-running-commands)
- [Testing commands](#testing-commands)

<a name="introduction"></a>
## Introduction

Not every job in your application starts with a web request. You may need to import a CSV file every night, delete stale drafts, or fix a few rows in production. Console commands handle these jobs. They're part of your application's own binary, so a command reads the same configuration and database as your routes.

Run the binary without a command and it serves your application. Name a command and it runs that command instead:

```shell
go run .                       # serve the application
go run . route:list            # run a command
go run . list                  # list every command
go run . help route:list       # show a command's help
```

In production, run the binary you built the same way, such as `./app migrate --force`.

Before it runs a command, Laravel makes your application's logger the default `slog` logger and sets the variables from `.env` in the process's environment, so the libraries your command calls see them too.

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

When you deploy, your process manager stops the old server with `SIGTERM`. The server stops accepting connections and gives the requests in progress time to finish. Ctrl+C does the same:

```text
● Stopping. Waiting up to 20s for requests in progress.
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

The application is also a plain `http.Handler`, so you may pass it to an `http.Server` of your own instead. Your server then decides when to stop, and you call `app.Close` to close the database connections once it has.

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

Besides the built-in commands, you may write your own. A command is a `laravel.Command`, with a name, a description for `list`, and a `Run` function. Keep your commands in a `commands` package, one file for each area of your application. This command deletes drafts that nobody has edited in a month:

```go
package commands

import (
	"context"
	"fmt"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
)

// PrunePosts deletes stale drafts.
var PrunePosts = laravel.Command{
	Name:        "posts:prune",
	Description: "Delete drafts that nobody has edited in a month",
	Run: func(ctx context.Context, app *laravel.App, args []string) error {
		deleted, err := PruneDrafts(ctx, app.DB(), time.Now().AddDate(0, -1, 0))
		if err != nil {
			return err
		}

		fmt.Printf("Deleted %d drafts.\n", deleted)

		return nil
	},
}

// PruneDrafts deletes the drafts last edited before cutoff, and returns
// how many it deleted.
func PruneDrafts(ctx context.Context, conn *db.DB, cutoff time.Time) (int64, error) {
	return conn.Table("posts").WhereNull("published_at").Where("updated_at", "<", cutoff).Delete(ctx)
}
```

`Run` receives the application, so `app.DB()`, `app.Cache()`, `app.Config()`, and `app.URLs()` give the command what `r.DB()` and the request's other methods give a handler. A command has no HTTP request, so it has no session or cookies. Print results to standard output, so they stay clean when you pipe them to another program, and print progress and warnings to standard error.

Once you [register the command](#registering-commands), you may run it:

```shell
go run . posts:prune
```

The work itself is in `PruneDrafts`, which takes the database rather than the application, so a [test](#testing-commands) may call it with the test's database.

<a name="arguments-and-options"></a>
### Arguments and options

`Run` receives the arguments after the command's name as they are. Parse them with a `flag.FlagSet` of your own. This version of `posts:prune` takes the age of the drafts to delete, and a switch that counts them instead:

```go
Run: func(ctx context.Context, app *laravel.App, args []string) error {
	flags := flag.NewFlagSet("posts:prune", flag.ExitOnError)
	days := flags.Int("days", 30, "Delete drafts last edited more than this many `days` ago")
	pretend := flags.Bool("pretend", false, "Count the drafts without deleting them")
	flags.Parse(args)

	cutoff := time.Now().AddDate(0, 0, -*days)
	if *pretend {
		count, err := app.DB().Table("posts").WhereNull("published_at").Where("updated_at", "<", cutoff).Count(ctx)
		if err != nil {
			return err
		}

		fmt.Printf("%d drafts would be deleted.\n", count)

		return nil
	}

	deleted, err := PruneDrafts(ctx, app.DB(), cutoff)
	if err != nil {
		return err
	}

	fmt.Printf("Deleted %d drafts.\n", deleted)

	return nil
},
```

```shell
go run . posts:prune --days=90 --pretend
```

With `flag.ExitOnError`, a mistake on the command line prints the flag set's usage and exits with status 2, as Go programs do. The remaining arguments, after the options, are in `flags.Args()`.

`go run . posts:prune --help` shows the command's description, but not the options your flag set declares.

<a name="exit-status"></a>
### Exit status

A command whose `Run` returns `nil` exits with status 0. When `Run` returns an error, Laravel prints the error to standard error and exits with status 1. A command that [stops because of Ctrl+C](#stopping-a-command) exits with status 130.

<a name="registering-commands"></a>
## Registering commands

Add your commands to `Commands` in `bootstrap/app.go`:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"

	"app/commands"
	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes:   laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
		Commands: []laravel.Command{commands.PrunePosts},
	}
}
```

`list` shows your commands with Laravel's. A colon in the name, as in `posts:prune`, groups the command with the others that start with `posts`.

[Packages](packages.md#commands) add their commands too. A command of yours with the same name as a package's replaces the package's command. A command with the same name as one of Laravel's, or as another of yours, stops the application from starting, with an error that names it.

<a name="stopping-a-command"></a>
## Stopping a command

The operating system tells your command to stop when someone presses Ctrl+C, or when a process manager sends `SIGTERM`. Laravel then ends the context that `Run` receives, so a query in progress fails and your command may finish the work in hand before it returns. A second Ctrl+C ends the process at once.

A command that returns an error wrapping the context's error, such as a query that Ctrl+C canceled, exits with status 130 and prints nothing more. A command that sees the context end and returns `nil` exits with status 0.

To stop between pieces of work, check `ctx.Err()` before each one. This command imports a list of users and stops after the user it's on:

```go
Run: func(ctx context.Context, app *laravel.App, args []string) error {
	users, err := readUsers("users.csv")
	if err != nil {
		return err
	}

	for i, user := range users {
		if ctx.Err() != nil {
			fmt.Fprintf(os.Stderr, "Stopped after %d users. Run the command again to import the rest.\n", i)

			return nil
		}

		if err := app.DB().Table("users").Insert(ctx, user); err != nil {
			return err
		}
	}

	return nil
},
```

Here, `readUsers` is your application's own code, which returns a `db.Values` for each row of the file.

<a name="long-running-commands"></a>
### Long-running commands

Some commands never finish on their own. A command that fetches your feeds every five minutes runs until you stop it, as `serve` does. Wait for the context with `select`, and return when it ends:

```go
var WatchFeeds = laravel.Command{
	Name:        "feeds:watch",
	Description: "Fetch new posts from every feed until stopped",
	Run: func(ctx context.Context, app *laravel.App, args []string) error {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()

		for {
			if err := refreshFeeds(ctx, app.DB()); err != nil {
				return err
			}

			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
		}
	},
}
```

<a name="testing-commands"></a>
## Testing commands

Test a command's work through the function that does it, with the [test database](testing.md#refreshing-the-database). The test for `posts:prune` creates an old draft and a new one, then checks that only the old one is gone:

```go
package commands_test

import (
	"testing"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/commands"
)

func TestPruningDeletesOnlyStaleDrafts(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)

	err := client.DB().Table("posts").Insert(t.Context(),
		db.Values{"title": "Old draft", "updated_at": time.Now().AddDate(0, -2, 0)},
		db.Values{"title": "New draft", "updated_at": time.Now()},
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := commands.PruneDrafts(t.Context(), client.DB(), time.Now().AddDate(0, -1, 0)); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseMissing("posts", db.Values{"title": "Old draft"})
	client.AssertDatabaseHas("posts", db.Values{"title": "New draft"})
}
```
