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
    - [Work after the commit](#after-commit-work)
    - [Work outside the transaction](#work-outside-the-transaction)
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

Most of your application's queries will go through models and the query builder. This guide covers connecting to your database, transactions, and the raw SQL you'll write when a query is easier to say in SQL. To create and change tables, write [migrations](migrations.md).

<a name="configuration"></a>
## Configuration

`DATABASE_URL` in your `.env` file names the database. A new application points it at PostgreSQL:

```ini
DATABASE_URL=postgres://postgres@127.0.0.1/laravel
```

The URL's scheme picks the driver: `postgres://`, `mysql://`, `mariadb://`, or `sqlite:`. MySQL and MariaDB share a driver, but each accepts SQL that the other rejects, so use `mariadb://` for a MariaDB server, and the query builder writes MariaDB's SQL.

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
	"app/database/seeders"
)

func Options() laravel.Options {
	return laravel.Options{
		// ...
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Seeders:    seeders.All,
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

Percent-encode a password with characters such as `@`, `/`, or `:` in the URL, so `p@ss` becomes `p%40ss`.

<a name="running-queries"></a>
## Running queries

Once `DATABASE_URL` is set, a handler runs SQL with `db.Select`, `db.SelectOne`, and `db.Exec`, and passes them the request, which carries the application's database. Write a `?` for each value. Laravel binds each value as a query parameter, so a value can never inject SQL. This handler shows a user by the ID in the URL, and responds with a `404` when there's no such user:

```go
// handlers/users/users.go
package users

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("user")
	if err != nil {
		return web.Fail(err)
	}

	var user models.User
	if err := db.SelectOne(r, &user, "select * from users where id = ?", id); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

`?` works on every database. On PostgreSQL, Laravel numbers the placeholders `$1`, `$2`, and so on before it sends the query, so that's what you'll see in its errors and your log.

Pass the request to every query, so a query stops when [the request ends](context.md#when-a-request-ends). Code below your handlers takes a context, not the request, and runs its queries with it:

```go
// orders/orders.go
package orders

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func Ship(ctx context.Context, id int64) error {
	_, err := db.Exec(ctx, "update orders set status = 'shipped' where id = ?", id)

	return err
}
```

A handler calls `orders.Ship(r, id)`. A function written this way also runs in a test, in a console command, and in a [transaction](#transactions), which its queries join.

<a name="running-a-select-query"></a>
### Running a select query

`Select` scans every row into the slice that its second argument points to, and `SelectOne` scans the first row. A row scans into a struct by its column names, as [Mapping rows to structs](#mapping-rows-to-structs) describes, or into a single value when the query selects one column:

```go
import (
	"context"

	"github.com/laravel/go-framework/db"

	"app/models"
)

func Verified(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := db.Select(ctx, &users, "select * from users where email_verified_at is not null order by name")

	return users, err
}
```

```go
var emails []string
err := db.Select(ctx, &emails, "select email from users where name like ?", "T%")

var count int64
err = db.SelectOne(ctx, &count, "select count(*) from users")
```

When no row matches, `Select` leaves the slice empty, and `SelectOne` returns a `*db.NotFoundError`, which responds with a `404`, as [Handling errors](#handling-errors) describes.

`Select` loads every row into memory, which is too much when you send a newsletter to every subscriber. To work through a large table, use the query builder's [`LazyByID`](queries.md#chunking-and-streaming), which reads a page of rows at a time.

<a name="running-insert-update-and-delete-statements"></a>
### Running insert, update, and delete statements

`Exec` runs a statement that changes rows, and returns a `sql.Result`. Its `RowsAffected` method returns how many rows the statement changed:

```go
_, err := db.Exec(ctx, "insert into posts (user_id, title) values (?, ?)", 42, "Hello")

result, err := db.Exec(ctx, "update posts set votes = votes + 1 where user_id = ?", 42)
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

_, err := db.Exec(ctx, "update users set nickname = ?, updated_at = ? where id = ?", nickname, time.Now(), 42)
```

Laravel writes and reads every time in UTC, whatever its location.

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
err := db.Select(ctx, &subscribers, "select * from subscribers order by id")
```

Watch for names that Go capitalizes inside a word: `GitHubLogin` reads `git_hub_login` unless a tag says `github_login`. The `db` and `json` tags are separate, so a struct that you return as JSON needs both.

Mapping ignores columns that have no field. When a [model](models.md) or a [query builder](queries.md) query reads every column, a field that no column matches is an error, so a misspelled tag fails with `db: subscribers has no column git_hub_login for Subscriber.GitHubLogin`. Tag a field that isn't a column `db:"-"`. A `NULL` in a field that isn't a pointer fails with an error such as `converting NULL to string is unsupported`.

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
err := db.SelectOne(ctx, &id, "insert into posts (title) values (?) returning id", "Hello")
```

MySQL has no `returning` clause. Run the insert with `Exec`, and read the auto-increment ID with the result's `LastInsertId` method, which works on MySQL, MariaDB, and SQLite:

```go
result, err := db.Exec(ctx, "insert into posts (title) values (?)", "Hello")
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

_, err := db.Exec(ctx, "update users set preferences = ? where id = ?", preferences, 42)

var user struct {
	ID          int64
	Preferences Preferences
}
err = db.SelectOne(ctx, &user, "select id, preferences from users where id = ?", 42)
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

	_, err := db.Exec(r, "insert into subscribers (email_address) values (?)", form.Email)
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

When you move money between two accounts, both updates must happen, or neither may. A transaction makes related writes succeed or fail together. `db.Transaction` runs a function in a transaction. It commits when the function returns `nil`, and rolls back when the function returns an error or panics. The function receives a context that's in the transaction, and every query you run with it joins the transaction:

```go
// accounts/accounts.go
package accounts

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func Transfer(ctx context.Context, from, to, amount int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		_, err := db.Exec(ctx, "update accounts set balance = balance - ? where id = ?", amount, from)
		if err != nil {
			return err
		}

		_, err = db.Exec(ctx, "update accounts set balance = balance + ? where id = ?", amount, to)

		return err
	})
}
```

`Transaction` returns the function's error as it is, so a `*db.NotFoundError` inside still responds with a `404`, and `errors.Is` still matches your own errors.

The same goes for everything that runs with the function's context: the [query builder](queries.md), [model](models.md) writes and their hooks, [factories](factories.md), and the functions you call with it. So functions compose. `accounts.Transfer` runs its own transaction when a handler calls it with `r`. Called with the context of a transaction, its `Transaction` creates a savepoint inside the caller's transaction: when its function fails, only its writes roll back, and the outer transaction carries on.

A transaction runs one query at a time, so don't run queries with its context from several goroutines at once. On MySQL and MariaDB, keep statements that change a table, such as `create table`, out of transactions, because they commit the transaction as they run.

<a name="handling-deadlocks"></a>
### Handling deadlocks

Busy applications sometimes see two transactions deadlock, and the database cancels one of them. `TransactionWithAttempts` runs the whole function again when that happens, up to the number of attempts you give it, counting the first. It also retries when a transaction gives up waiting for a lock:

```go
err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
	_, err := db.Exec(ctx, "update accounts set balance = balance + ? where id = ?", 25, 42)

	return err
})
```

Other errors, such as a unique violation, don't retry. Keep work that can't run twice, such as sending an email, out of the function, or hold it until the commit with [`AfterCommit`](#after-commit-work).

<a name="managing-a-transaction-yourself"></a>
### Managing a transaction yourself

`Transaction` commits and rolls back for you, and it's the right choice for most code. When you need to decide yourself when to commit, call `Begin` on the `*db.DB` that `db.From` returns, and then `Commit` or `Rollback` on the transaction it returns. Rolling back a transaction that has already committed does nothing, so defer `Rollback` right after `Begin`, and any early return rolls back:

```go
tx, err := db.From(ctx).Begin(ctx)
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

Calling `Begin` on a transaction creates a savepoint, whose `Rollback` undoes only the writes since it began. To run the query builder and models in the transaction, give them `tx.Context(ctx)`, a copy of the context whose queries run on `tx`.

<a name="after-commit-work"></a>
### Work after the commit

Some work should happen only once a transaction's writes are saved, such as emailing a receipt for an order. If the transaction rolled back after the email went out, the customer would have a receipt for an order that doesn't exist. `AfterCommit` holds a function until the transaction commits, and a rollback discards it:

```go
import (
	"context"

	"github.com/laravel/go-framework/db"

	"app/store"
)

func PlaceOrder(ctx context.Context, email string, total int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "insert into orders (email, total) values (?, ?)", email, total); err != nil {
			return err
		}

		return db.AfterCommit(ctx, func(ctx context.Context) error {
			return store.SendReceipt(ctx, email, total)
		})
	})
}
```

Outside a transaction, `AfterCommit` runs the function at once, so a function that calls it works the same both ways. Inside a savepoint, the function waits for the outermost transaction to commit. The function's context is outside the transaction, which has ended by the time it runs.

When a held function fails, `Transaction` returns its error in a `*db.AfterCommitError`. The data is committed by then, so don't run the transaction again. Check for it with `errors.AsType[*db.AfterCommitError](err)`. [Events](events.md#database-transactions) and [jobs](queues.md#jobs-and-database-transactions) dispatched with a context that's in a transaction wait for the commit in the same way.

<a name="work-outside-the-transaction"></a>
### Work outside the transaction

Some writes must stay even when the transaction rolls back, such as a record of a failed payment attempt. `db.Outside` returns a copy of the context whose queries run outside the transaction, on the connection it began on:

```go
err := db.Transaction(r, func(ctx context.Context) error {
	if err := db.Table("payment_attempts").Insert(db.Outside(ctx), db.Values{"order_id": order.ID}); err != nil {
		return err
	}

	return payments.Charge(ctx, order)
})
```

On SQLite, which writes one transaction at a time, a write outside a transaction that has written waits for it to end, so keep such writes before the transaction's first write, or after it.

Work that outlives the transaction never runs in it. [`r.Background`](context.md#background-work) work, functions that `AfterCommit` holds, and queued jobs all run outside their caller's transaction. A goroutine of your own that keeps the function's context must not query with it once `Transaction` returns: the query fails with `db.ErrTransactionEnded`, whose message says the work outlived the transaction. Give such a goroutine `db.Outside(ctx)`.

<a name="queries-outside-a-request"></a>
## Queries outside a request

Some code runs where there is no request, such as a program in your module that a scheduled job runs each morning. `app.Context` returns a context that carries the application, so its queries run on the same database that a handler's do:

```go
// cmd/shipping/main.go
package main

import (
	"context"
	"fmt"
	"log"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"

	"app/bootstrap"
)

func main() {
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	ctx := app.Context(context.Background())

	var pending int64
	err = db.SelectOne(ctx, &pending, "select count(*) from orders where status = ?", "pending")
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("%d orders are waiting to ship.\n", pending)
}
```

`laravel.New` reads your `.env` file and opens the pool, and `app.Close` closes it. A [console command](console.md), a queued job, and a listener each receive a context that carries the application already, so they run queries with it.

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

`db.Connection` returns a copy of a context whose queries run on the connection by name. Raw SQL, the [query builder](queries.md), [models](models.md), and transactions all run there with it:

```go
func Totals(r *web.Request) *web.Response {
	var totals []struct {
		Region string `json:"region"`
		Total  int64  `json:"total"`
	}
	reporting := db.Connection(r, "reporting")
	err := db.Select(reporting, &totals, "select region, sum(total) as total from sales group by region")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(totals)
}
```

Outside a request, pass the context you have, such as a command's, and `app.Close` closes the connection with the default database. A name that isn't in `config.Database.Connections` panics with the names that are, since a misspelled name is a mistake in the program.

To run your [migrations](migrations.md#choosing-a-connection) on a named connection, pass its name to `migrate --database`.

[`laraveltest.RefreshDatabase`](#testing) gives a test a transaction on the default database only. Point a named connection at a database for your tests, so a test can't write to the one you develop with.

<a name="opening-databases-at-runtime"></a>
### Opening databases at runtime

Some applications keep each customer in a database of its own, and store each customer's database URL in a table rather than in configuration. Open such a database with `db.Open`, which takes the URL and the drivers to choose from. A `*db.DB`'s `Context` method returns a copy of a context whose queries run on it, so a handler's queries, models, and transactions run on the customer's database with `conn.Context(r)`:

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

A `*db.DB` is a pool of connections, so open each database once and reuse it, as `For` does. Opening one for each request would leave its connections open.

<a name="read-and-write-connections"></a>
## Read and write connections

As your traffic grows, you may want to send `select` statements to read replicas and every write to your primary database. List the replicas' hosts in `DB_READ_HOSTS`:

```ini
DATABASE_URL=postgres://app:secret@primary.internal/app
DB_READ_HOSTS=replica-1.internal,replica-2.internal:5433
DB_STICKY=true
```

Each replica connects with `DATABASE_URL`'s credentials, database, and options, and changes only the host. Laravel picks a replica at random for each select. A named connection takes the same settings as the `ReadHosts` and `Sticky` fields of its `config.Connection`.

A select outside a transaction reads from a replica, unless it locks rows with `LockForUpdate` or `SharedLock`. Every other statement, including a `with` query and an `insert ... returning`, and every query in a transaction, uses the primary. Raw queries, the query builder, and models all follow these rules, so your handlers don't change.

Replicas can lag a moment behind the primary, so a page that saves a form and then reads the row back might not find it yet. With `DB_STICKY` on, once a request, console command, or queued job writes to a connection, its later reads use the primary, and it reads its own writes. To read one query from the primary, such as a row another request has just written, call `Writer`:

```go
var order Order
err := db.Table("orders").On(db.From(r).Writer()).Find(r, &order, id)
```

To send every read to the primary for the rest of the request, call `db.ReadFromWriter` with the request's context:

```go
db.ReadFromWriter(r.Context())
```

<a name="logging-queries"></a>
## Logging queries

To see each query your application runs, set `LOG_LEVEL` to `debug`:

```ini
LOG_LEVEL=debug
```

Laravel then [logs](logging.md) each query with its SQL and how long it took. The line leaves out the values bound to the query, so passwords and tokens stay out of your log. A query that a handler runs carries the request's ID, so you can find every query that one request made:

```text
time=2026-11-10T14:03:27.512Z level=DEBUG msg=query sql="select * from users where id = $1" duration_ms=0.42 dialect=postgres request_id=6f1c0a9d2b3e4f5a8c7d9e0f1a2b3c4d
```

<a name="using-databasesql-directly"></a>
## Using database/sql directly

When you need something Laravel doesn't wrap, use `database/sql`'s own methods. A `*db.DB` has `ExecContext`, `QueryContext`, `QueryRowContext`, and `PrepareContext`, so you may pass it to a library that takes them, such as the code that [sqlc](https://sqlc.dev) generates. `db.From` returns the context's `*db.DB`, which is the transaction inside `db.Transaction`, so the library's queries join it:

```go
// sqlc generated the queries package from your SQL.
post, err := queries.New(db.From(r)).FindPost(r, id)
```

These methods send the SQL to the driver as written, so a query uses the driver's own placeholders: `$1` on PostgreSQL, and `?` on MySQL and SQLite. A missing row is `sql.ErrNoRows`, which isn't a `*db.NotFoundError`, so check for it with `errors.Is` and answer with `web.Abort(http.StatusNotFound)` when that's what you want.

`Pool` returns the underlying `*sql.DB`, for a library that needs one. Its queries don't join a transaction, even when you call `Pool` on one.

<a name="testing"></a>
## Testing

Tests that touch the database need a database of their own, so a test run can't change the rows you develop with. Pass [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database) to `tests.New`, and the test gets a database beside yours, such as `laravel_test_1`, that your [migrations](migrations.md) built. The test runs in a transaction that's rolled back when it ends, and its requests and `client.Context()` run in that transaction:

```go
// routes/api_test.go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/tests"
)

func TestPostsAreListed(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	if err := db.Table("posts").Insert(client.Context(), db.Values{"title": "Hello"}); err != nil {
		t.Fatal(err)
	}

	client.Get("/api/posts").AssertOK().AssertJSONPath("0.title", "Hello")
}
```
