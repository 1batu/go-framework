# Database

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Drivers](#drivers)
    - [SQLite](#sqlite)
    - [The connection pool](#the-connection-pool)
    - [Driver options](#driver-options)
- [Running queries](#running-queries)
    - [Running a select query](#running-a-select-query)
    - [Running insert, update, and delete statements](#running-insert-update-and-delete-statements)
    - [Binding values](#binding-values)
    - [Mapping rows to structs](#mapping-rows-to-structs)
    - [Returning inserted IDs](#returning-inserted-ids)
    - [JSON columns and types of your own](#json-columns-and-types-of-your-own)
    - [Handling errors](#handling-errors)
- [Transactions](#transactions)
    - [Handling deadlocks](#handling-deadlocks)
    - [Managing a transaction yourself](#managing-a-transaction-yourself)
- [Queries outside a request](#queries-outside-a-request)
- [Using more than one database](#using-more-than-one-database)
    - [Opening databases at runtime](#opening-databases-at-runtime)
- [Read and write connections](#read-and-write-connections)
- [Logging queries](#logging-queries)
- [Using database/sql directly](#using-databasesql-directly)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Almost every web application stores its data in a database. Laravel supports PostgreSQL, MySQL, MariaDB, and SQLite, and gives you three ways to work with them: raw SQL, the [query builder](queries.md), and [models](models.md). All three share the connection and the transactions this guide describes.

Most of your application's queries will go through models and the query builder. This guide covers connecting to your database, and the raw SQL you'll write when a query is easier to say in SQL. Laravel builds on Go's `database/sql` package. To create and change tables, write [migrations](migrations.md).

<a name="configuration"></a>
## Configuration

`DATABASE_URL` in your `.env` file names the database. A new application points it at PostgreSQL:

```ini
DATABASE_URL=postgres://postgres@127.0.0.1/laravel
```

The URL's scheme picks the driver: `postgres://`, `mysql://`, `mariadb://`, or `sqlite:`. MySQL and MariaDB share a driver, but each accepts statements the other rejects, so use `mariadb://` for a MariaDB server, and the query builder writes MariaDB's SQL.

<a name="drivers"></a>
### Drivers

Each driver is a package of its own, so your program compiles only the drivers you use. List them in the `Drivers` field of your application's options, in `bootstrap/app.go`. The skeleton lists the PostgreSQL driver:

```go
// bootstrap/app.go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/postgres"

	"app/database/migrations"
	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
	}
}
```

| Package | Driver | Databases | URL schemes |
| --- | --- | --- | --- |
| `db/postgres` | `postgres.Driver` | PostgreSQL | `postgres://`, `postgresql://` |
| `db/mysql` | `mysql.Driver` | MySQL and MariaDB | `mysql://`, `mariadb://` |
| `db/sqlite` | `sqlite.Driver` | SQLite | `sqlite:` |

When `DATABASE_URL`'s scheme has no driver in the list, the application refuses to start, and the error names the driver to add:

```text
db: the database URL's scheme is mysql, but the application's drivers open postgres, postgresql: add the driver for mysql to Options.Drivers
```

<a name="sqlite"></a>
### SQLite

SQLite keeps the whole database in one file, which suits local development and small applications. Its driver is written in Go, so it needs no C compiler. To use it instead of PostgreSQL, list `sqlite.Driver` in place of `postgres.Driver` in `bootstrap/app.go`, then point `DATABASE_URL` at the file:

```ini
DATABASE_URL=sqlite:storage/database.sqlite
```

The path is relative to your application's [base path](configuration.md#the-base-path), and `sqlite:///var/data/app.sqlite` is an absolute one. Laravel creates the file on first use, but the directory must already exist. SQLite connections enforce foreign key constraints, as the other databases do.

<a name="the-connection-pool"></a>
### The connection pool

Laravel keeps a pool of up to 10 open connections, which is fine for most applications. A busy server may need more, as long as the database allows them. Set `DB_MAX_CONNECTIONS` to change the limit:

```ini
DB_MAX_CONNECTIONS=25
```

Laravel opens a connection the first time a query needs one, so a database that's down doesn't stop your application from starting.

<a name="driver-options"></a>
### Driver options

Settings such as TLS go in the URL's query string, which each driver reads with its own names:

```ini
# PostgreSQL
DATABASE_URL=postgres://app:secret@db.internal/app?sslmode=require

# MySQL and MariaDB
DATABASE_URL=mysql://app:secret@db.internal/app?tls=true
```

PostgreSQL takes the same parameters as its `psql` tool, such as `sslmode` and `connect_timeout`. MySQL and MariaDB take the [options of Go's MySQL driver](https://github.com/go-sql-driver/mysql#parameters), such as `tls` and `timeout`.

A password with characters such as `@`, `/`, or `:` must be percent-encoded in the URL, so `p@ss` becomes `p%40ss`.

<a name="running-queries"></a>
## Running queries

Once `DATABASE_URL` is set, a handler reaches the database with `r.DB()`. It returns a `*db.DB`, which runs your SQL with a `?` for each value. Laravel binds each value as a query parameter, so a value can never inject SQL. This handler shows a user by the ID in the URL, and responds with a `404` when there's no such user:

```go
// handlers/users/users.go
package users

import "github.com/laravel/go-framework/web"

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	var user User
	if err := r.DB().SelectOne(r.Context(), &user, "select id, name, email from users where id = ?", id); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

`?` works on every database. On PostgreSQL, Laravel numbers the placeholders `$1`, `$2`, and so on before it sends the query, so that's what you'll see in its errors and your log.

Pass the request's context to every query, so a query stops when [the request ends](context.md#when-a-request-ends). Code below your handlers takes the context and a `*db.DB` as arguments, not the request:

```go
// orders/orders.go
package orders

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func Ship(ctx context.Context, conn *db.DB, id int64) error {
	_, err := conn.Exec(ctx, "update orders set status = 'shipped' where id = ?", id)

	return err
}
```

A handler calls `orders.Ship(r.Context(), r.DB(), id)`. A function written this way also runs in a test, in a program of your own, and in a [transaction](#transactions).

<a name="running-a-select-query"></a>
### Running a select query

`Select` scans every row into the slice that its second argument points to, and `SelectOne` scans the first row. A row scans into a struct by its column names, as [Mapping rows to structs](#mapping-rows-to-structs) describes, or into a single value when the query selects one column:

```go
import (
	"context"

	"github.com/laravel/go-framework/db"
)

func ActiveUsers(ctx context.Context, conn *db.DB) ([]User, error) {
	var users []User
	err := conn.Select(ctx, &users, "select * from users where active = ? order by name", true)

	return users, err
}
```

```go
var emails []string
err := conn.Select(ctx, &emails, "select email from users where active = ?", true)

var count int64
err = conn.SelectOne(ctx, &count, "select count(*) from users")
```

When no row matches, `Select` leaves the slice empty, and `SelectOne` returns a `*db.NotFoundError`, which responds with a `404`, as [Handling errors](#handling-errors) describes.

`Select` loads every row into memory, which is too much when you send a newsletter to every subscriber. To work through a large table, use the query builder's [`LazyByID`](queries.md#chunking-and-streaming), which reads a page of rows at a time.

<a name="running-insert-update-and-delete-statements"></a>
### Running insert, update, and delete statements

`Exec` runs a statement that changes rows, and returns a `sql.Result`. Its `RowsAffected` method returns how many rows the statement changed:

```go
_, err := conn.Exec(ctx, "insert into users (name, email) values (?, ?)", "Taylor", "taylor@laravel.com")

result, err := conn.Exec(ctx, "update users set votes = 100 where name = ?", "Taylor")
if err != nil {
	return err
}

updated, err := result.RowsAffected()
```

Run statements that return nothing, such as `drop table`, with `Exec` too. To get the new row's ID back, see [Returning inserted IDs](#returning-inserted-ids).

<a name="binding-values"></a>
### Binding values

Each `?` binds one value, in the order you pass them. A value may be a string, a number, a `bool`, a `time.Time`, a `[]byte`, or a pointer to one of those, and a `nil` pointer binds `NULL`:

```go
var nickname *string // nil, so the column becomes NULL

_, err := conn.Exec(ctx, "update users set nickname = ?, updated_at = ? where id = ?", nickname, time.Now(), 42)
```

Laravel writes and reads every time in UTC, whatever its location. A `Timestamp` column keeps whole seconds, and PostgreSQL and MySQL round a time with a fraction to the nearest one, while [models](models.md) truncate the times they write. To keep the times you write in SQL in step with a model's, truncate them too, with `time.Now().Truncate(time.Second)`.

A slice doesn't spread into a list, so `where id in (?)` with a `[]int64` fails. Use the query builder's [`WhereIn`](queries.md#lists-nulls-and-ranges), which binds one value per item.

<a name="mapping-rows-to-structs"></a>
### Mapping rows to structs

A struct field's column is its name in snake case, so `CreatedAt` reads `created_at` and `UserID` reads `user_id`. A `db` tag names another column, and `db:"-"` skips the field. Give a column that may be `NULL` a pointer field, which is `nil` for `NULL`:

```go
type Subscriber struct {
	ID          int64      `json:"id"`
	Email       string     `json:"email" db:"email_address"`
	Nickname    *string    `json:"nickname"`
	GitHubLogin string     `json:"github_login" db:"github_login"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	Unread      int        `json:"unread" db:"-"`
}

var subscribers []Subscriber
err := conn.Select(ctx, &subscribers, "select * from subscribers order by id")
```

Watch for names that Go capitalizes inside a word: `GitHubLogin` reads `git_hub_login` unless a tag says `github_login`. The `db` and `json` tags are separate, so a struct that you return as JSON needs both.

Mapping ignores columns that have no field. A field that no column matches is an error when the query reads every column, as a [model](models.md) query and a [builder](queries.md) query without `Select` do, so a misspelled tag fails with `db: subscribers has no column git_hub_login for Subscriber.GitHubLogin`. Tag a field that isn't a column `db:"-"`. A query that names its columns, or raw SQL such as the `select *` above, leaves such a field at its zero value. A `NULL` in a field that isn't a pointer fails with an error such as `converting NULL to string is unsupported`.

An embedded struct adds its fields, so several structs may share a set of columns:

```go
type Timestamps struct {
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Post struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Timestamps
}
```

<a name="returning-inserted-ids"></a>
### Returning inserted IDs

After an insert, you'll often need the new row's ID, such as to redirect to the page that shows it. The query builder's [`InsertGetID`](queries.md#inserts) returns it on every database. In raw SQL, PostgreSQL, SQLite, and MariaDB return the ID from a `returning` clause, which `SelectOne` reads:

```go
var id int64
err := conn.SelectOne(ctx, &id, "insert into users (name, email) values (?, ?) returning id", "Taylor", "taylor@laravel.com")
```

MySQL has no `returning` clause. Run the insert with `Exec`, and read the auto-increment ID with the result's `LastInsertId` method, which works on MySQL, MariaDB, and SQLite:

```go
result, err := conn.Exec(ctx, "insert into users (name, email) values (?, ?)", "Taylor", "taylor@laravel.com")
if err != nil {
	return err
}

id, err := result.LastInsertId()
```

<a name="json-columns-and-types-of-your-own"></a>
### JSON columns and types of your own

A field may have any type that `database/sql` knows how to read and write. To store a type of your own, give it a `Value` method, which returns what to write, and a `Scan` method, which reads the column back. This type stores a user's preferences as JSON:

```go
import (
	"database/sql/driver"
	"encoding/json/v2"
	"fmt"
)

type Preferences struct {
	Theme         string `json:"theme"`
	Notifications bool   `json:"notifications"`
}

func (p Preferences) Value() (driver.Value, error) {
	return json.Marshal(p)
}

func (p *Preferences) Scan(src any) error {
	switch src := src.(type) {
	case string:
		return json.Unmarshal([]byte(src), p)
	case []byte:
		return json.Unmarshal(src, p)
	}

	return fmt.Errorf("preferences: can't scan a %T", src)
}
```

Bind the type like any other value, and use it as a field:

```go
preferences := Preferences{Theme: "dark", Notifications: true}

_, err := conn.Exec(ctx, "update users set preferences = ? where id = ?", preferences, 42)

var user struct {
	ID          int64
	Preferences Preferences
}
err = conn.SelectOne(ctx, &user, "select id, preferences from users where id = ?", 42)
```

`Scan` accepts both a string and bytes, because drivers return a JSON column as either. A nullable JSON column scans into a pointer, such as `*Preferences`, which is `nil` for `NULL`.

<a name="handling-errors"></a>
### Handling errors

A query that fails returns a `*db.QueryError`. Its message includes the SQL, but not the values bound to it, so passwords and tokens stay out of your log. Pass it to `web.Fail`, and Laravel responds with a `500` and reports the error.

Two failures need something else, and `db` recognizes both on every database:

- When `SelectOne` finds no row, it returns a `*db.NotFoundError`. It responds with a `404`, so a handler that shows a record needs no check of its own. To handle a missing row yourself, check `errors.Is(err, sql.ErrNoRows)`, which matches it.
- When a write breaks a unique index, such as a second account with one email address, `db.IsUniqueViolation(err)` reports it.

This handler subscribes an email address to a newsletter, and answers a duplicate as invalid input:

```go
// handlers/subscribers/subscribers.go
package subscribers

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type Subscribe struct {
	Email string `json:"email"`
}

func (Subscribe) Rules() validation.Rules {
	return validation.Rules{"email": {rule.Required, rule.Email}}
}

func Store(r *web.Request) *web.Response {
	var form Subscribe
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	_, err := r.DB().Exec(r.Context(), "insert into subscribers (email_address) values (?)", form.Email)
	if db.IsUniqueViolation(err) {
		return web.Invalid("email", "That email address is already subscribed.")
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", "You're subscribed!")
}
```

For other failures, `db.FailureOf(err)` returns the kind, such as `db.ForeignKeyViolation` for a row whose foreign key matches nothing, or `db.ConnectionFailure` for a database that's down.

<a name="transactions"></a>
## Transactions

When you move money between two accounts, both updates must happen, or neither may. A transaction makes related writes succeed or fail together. `Transaction` runs a function in a transaction. It commits when the function returns `nil`, and rolls back when the function returns an error or panics. Run the transaction's queries on `tx`, the `*db.DB` that the function receives:

```go
// accounts/accounts.go
package accounts

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func Transfer(ctx context.Context, conn *db.DB, from, to, amount int64) error {
	return conn.Transaction(ctx, func(tx *db.DB) error {
		_, err := tx.Exec(ctx, "update accounts set balance = balance - ? where id = ?", amount, from)
		if err != nil {
			return err
		}

		_, err = tx.Exec(ctx, "update accounts set balance = balance + ? where id = ?", amount, to)

		return err
	})
}
```

`Transaction` returns the function's error as it is, so a `*db.NotFoundError` inside still responds with a `404`, and `errors.Is` still matches your own errors.

A query on `conn` instead of `tx` runs outside the transaction. It doesn't see the transaction's writes, and its own writes don't roll back with them.

Because a `*db.DB` is either the pool or a transaction, a function that takes one works in both. `accounts.Transfer` runs its own transaction when a handler calls it with `r.DB()`. Called with a `tx`, its `Transaction` creates a savepoint inside the caller's transaction: when its function fails, only its writes roll back, and the outer transaction carries on.

A transaction runs one query at a time, so don't share `tx` between goroutines. On MySQL and MariaDB, keep statements that change a table, such as `create table`, out of transactions, because they commit the transaction as they run.

<a name="handling-deadlocks"></a>
### Handling deadlocks

Busy applications sometimes see two transactions deadlock, and the database cancels one of them. `TransactionWithAttempts` runs the whole function again when that happens, up to the number of attempts you give it, counting the first. It also retries when a transaction gives up waiting for a lock:

```go
err := conn.TransactionWithAttempts(ctx, 3, func(tx *db.DB) error {
	_, err := tx.Exec(ctx, "update accounts set balance = balance + ? where id = ?", 25, 42)

	return err
})
```

Other errors, such as a unique violation, don't retry. Keep work that can't run twice, such as sending an email, out of the function, and do it after `TransactionWithAttempts` returns `nil`.

Only the outermost transaction can run again, so give it the attempts. Inside another transaction, `TransactionWithAttempts` runs the function once.

<a name="managing-a-transaction-yourself"></a>
### Managing a transaction yourself

`Transaction` commits and rolls back for you, and it's the right choice for most code. When you need to decide yourself when to commit, call `Begin`, and then `Commit` or `Rollback` on the transaction it returns. Rolling back a transaction that has already committed does nothing, so defer `Rollback` right after `Begin`, and any early return rolls back:

```go
tx, err := conn.Begin(ctx)
if err != nil {
	return err
}
defer tx.Rollback(ctx)

if _, err := tx.Exec(ctx, "update accounts set balance = balance - ? where id = ?", 25, 42); err != nil {
	return err
}
if _, err := tx.Exec(ctx, "update accounts set balance = balance + ? where id = ?", 25, 7); err != nil {
	return err
}

return tx.Commit(ctx)
```

Calling `Begin` on a transaction creates a savepoint, whose `Rollback` undoes only the writes since it began.

<a name="after-commit-work"></a>
### Work after the commit

Some work should happen only once a transaction's writes are saved, such as emailing a receipt for an order. If the transaction rolled back after the email went out, the customer would have a receipt for an order that doesn't exist. `AfterCommit` holds a function until the transaction commits, and a rollback discards it:

```go
err := conn.Transaction(ctx, func(tx *db.DB) error {
	if _, err := tx.Exec(ctx, "insert into orders (email, total) values (?, ?)", email, total); err != nil {
		return err
	}

	return tx.AfterCommit(ctx, func(ctx context.Context) error {
		return receipts.Send(ctx, email, total)
	})
})
```

Inside a savepoint, the function waits for the outermost transaction to commit, and a rollback of the savepoint discards it. Outside a transaction, `AfterCommit` runs the function at once and returns its error, so code that takes a `*db.DB` works the same both ways.

Held functions run in the order they were registered, with the context you gave `AfterCommit`. When one fails, the rest don't run, and `Transaction` returns the error in a `*db.AfterCommitError`. The data is committed by then, so don't run the transaction again. Check for it with `errors.AsType[*db.AfterCommitError](err)`. [Events](events.md#database-transactions) dispatched through `tx.Events()`, and [jobs](queues.md#jobs-and-database-transactions) dispatched through `r.Queue().In(tx)`, wait for the commit in the same way.

<a name="queries-outside-a-request"></a>
## Queries outside a request

Some code runs where there is no request, such as a program in your module that a scheduled job runs each morning. `app.DB()` returns the same database that `r.DB()` returns in a handler:

```go
// cmd/shipping/main.go
package main

import (
	"context"
	"fmt"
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

	var pending int64
	err = app.DB().SelectOne(context.Background(), &pending, "select count(*) from orders where status = ?", "pending")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("%d orders are waiting to ship.\n", pending)
}
```

`laravel.New` reads your `.env` file and opens the pool, and `app.Close` closes it.

<a name="using-more-than-one-database"></a>
## Using more than one database

Some applications read from a second database, such as a reporting database that another system fills. Give each extra database a named connection in `config.Database.Connections`. Build the configuration in `bootstrap/app.go`, and read each connection's URL from a variable of your choosing:

```go
// bootstrap/app.go
func Options() laravel.Options {
	env := config.ReadEnv(config.Root())
	cfg := config.FromEnv(env)
	cfg.Database.Connections = map[string]config.Connection{
		"reporting": {URL: env.String("REPORTING_DATABASE_URL", ""), MaxConnections: 20},
	}

	return laravel.Options{
		Config:  cfg,
		Drivers: []db.Driver{postgres.Driver},
		// ...
	}
}
```

A connection uses the drivers in `Options.Drivers`, so list the driver for each URL's scheme. Like the default database, a connection doesn't connect until its first query. A connection whose URL is empty, such as when the variable isn't set on your machine, fails each query with an error that says so.

In a handler, `r.Connection` returns the connection by name. It's a `*db.DB`, so raw SQL, the [query builder](queries.md), [models](models.md), and transactions all work on it:

```go
func Totals(r *web.Request) *web.Response {
	var totals []struct {
		Region string `json:"region"`
		Total  int64  `json:"total"`
	}
	err := r.Connection("reporting").Select(r.Context(), &totals, "select region, sum(total) as total from sales group by region")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(totals)
}
```

Outside a request, `app.Connection("reporting")` returns the same connection, and `app.Close` closes it with the default database. A name that isn't in `config.Database.Connections` panics with the names that are, since a misspelled name is a mistake in the program.

To run your [migrations](migrations.md#choosing-a-connection) on a named connection, pass its name to `migrate --database`.

[`laraveltest.RefreshDatabase`](#testing) gives a test a transaction on the default database only. Point a named connection at a database for your tests, so a test can't write to the one you develop with.

<a name="opening-databases-at-runtime"></a>
### Opening databases at runtime

Some applications keep each customer in a database of its own, and store each customer's database URL in a table rather than in configuration. Open such a database with `db.Open`, which takes the URL and the drivers to choose from. Every query in Laravel takes the connection it runs on, so a handler passes the customer's database where it would pass `r.DB()`, and its queries, models, and transactions run there:

```go
// tenants/tenants.go
package tenants

import (
	"sync"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/postgres"
)

// Databases opens each tenant's database once, and keeps it open.
type Databases struct {
	mu   sync.Mutex
	open map[string]*db.DB
}

func (d *Databases) For(url string) (*db.DB, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if conn, ok := d.open[url]; ok {
		return conn, nil
	}
	conn, err := db.Open(db.Config{URL: url, MaxConnections: 5}, postgres.Driver)
	if err != nil {
		return nil, err
	}
	if d.open == nil {
		d.open = map[string]*db.DB{}
	}
	d.open[url] = conn

	return conn, nil
}
```

A `*db.DB` is a pool of connections, so open each database once and reuse it, as `For` does. Opening one for each request would leave its connections open. Like a configured connection, `db.Open` doesn't connect until the first query.

<a name="read-and-write-connections"></a>
## Read and write connections

As your traffic grows, you may want to send `select` statements to read replicas and every write to your primary database. List the replicas' hosts in `DB_READ_HOSTS`:

```ini
DATABASE_URL=postgres://app:secret@primary.internal/app
DB_READ_HOSTS=replica-1.internal,replica-2.internal:5433
DB_STICKY=true
```

Each replica connects with `DATABASE_URL`'s credentials, database, and options, and changes only the host. Laravel picks a replica at random for each select. A named connection takes the same settings as the `ReadHosts` and `Sticky` fields of its `config.Connection`.

Laravel routes each query by its SQL. A select outside a transaction reads from a replica, unless it locks rows with `LockForUpdate` or `SharedLock`, since a replica can't lock the primary's rows. Every other statement, including a `with` query and an `insert ... returning`, and every query in a transaction, uses the primary. Raw queries, the query builder, and models all follow these rules, so your handlers don't change.

Replicas can lag a moment behind the primary, so a page that saves a form and then reads the row back might not find it yet. With `DB_STICKY` on, once a request, console command, or queued job writes to a connection, its later reads use the primary, and it reads its own writes. To read one query from the primary, such as a row another request has just written, call `Writer`:

```go
var order Order
err := r.DB().Writer().Table("orders").Find(r.Context(), &order, id)
```

To send every read to the primary for the rest of the request, call `db.ReadFromWriter` with the request's context:

```go
db.ReadFromWriter(r.Context())
```

`db.TrackWrites` gives a context of your own a fresh record of writes, for a unit of work that runs outside a request, a command, or a job, such as each message a long-running consumer handles.

<a name="logging-queries"></a>
## Logging queries

To see each query your application runs, set `LOG_LEVEL` to `debug`:

```ini
LOG_LEVEL=debug
```

Laravel then [logs](logging.md) each query with its SQL and how long it took. The line leaves out the values bound to the query, so passwords and tokens stay out of your log. A query that a handler runs carries the request's ID, so you can find every query that one request made:

```text
time=2026-11-10T14:03:27.512Z level=DEBUG msg=query sql="select id, name, email from users where id = $1" duration_ms=0.42 dialect=postgres request_id=6f1c0a9d2b3e4f5a8c7d9e0f1a2b3c4d
```

<a name="using-databasesql-directly"></a>
## Using database/sql directly

When you need something Laravel doesn't wrap, use `database/sql`'s own methods. A `*db.DB` has `ExecContext`, `QueryContext`, `QueryRowContext`, and `PrepareContext`, so you may pass it to a library that takes them, such as the code that [sqlc](https://sqlc.dev) generates. Passed a `tx`, the library's queries join the transaction:

```go
// sqlc generated the posts package from your SQL.
post, err := posts.New(r.DB()).FindPost(r.Context(), id)
```

These methods send the SQL to the driver as written, so a query uses the driver's own placeholders: `$1` on PostgreSQL, and `?` on MySQL and SQLite. A missing row is `sql.ErrNoRows`, which isn't a `*db.NotFoundError`, so check for it with `errors.Is` and answer with `web.Abort(http.StatusNotFound)` when that's what you want.

`Pool` returns the underlying `*sql.DB`, for a library that needs one. Its queries don't join a transaction, even when you call `Pool` on `tx`.

<a name="testing"></a>
## Testing

Tests that touch the database need a database of their own, so a test run can't change the rows you develop with. Pass [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database) to `laraveltest.New`, and the test gets a database beside yours, such as `laravel_test_1`, that your [migrations](migrations.md) built. The test runs in a transaction that's rolled back when it ends, and `r.DB()` returns that transaction:

```go
// routes/api_test.go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestPostsAreListed(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)

	if err := client.DB().Table("posts").Insert(t.Context(), db.Values{"title": "Hello"}); err != nil {
		t.Fatal(err)
	}

	client.Get("/api/posts").AssertOK().AssertJSONPath("0.title", "Hello")
}
```
