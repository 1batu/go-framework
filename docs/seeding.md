# Database: seeding

- [Introduction](#introduction)
- [Writing seeders](#writing-seeders)
    - [Writing many rows](#writing-many-rows)
    - [Seeders you can run again](#seeders-you-can-run-again)
- [Running seeders](#running-seeders)
    - [Seeding after migrating](#seeding-after-migrating)
    - [Choosing a connection](#choosing-a-connection)
    - [Forcing seeders to run in production](#forcing-seeders-to-run-in-production)
- [Seeding in tests](#seeding-in-tests)

<a name="introduction"></a>
## Introduction

A fresh database is empty, so a new teammate who clones your application has nothing to work with, and every page that lists products shows an empty state. A seeder fills the database with the rows you need: the roles your application expects, a catalog of products, a few dozen posts.

A seeder is a function that writes rows, with a name. Like [migrations](migrations.md), the skeleton lists its seeders in one place, `database/seeders/seeders.go`, and `db:seed` runs them in the order of the list:

```go
// database/seeders/seeders.go
package seeders

import laravel "github.com/laravel/go-framework"

var All = []laravel.Seeder{
	{Name: "roles", Run: roles},
	{Name: "products", Run: products},
}
```

The skeleton passes the list to your application in `bootstrap/app.go`:

```go
return laravel.Options{
	// ...
	Migrations: migrations.All,
	Seeders:    seeders.All,
}
```

Run every seeder with the `db:seed` command:

```shell
go run . db:seed
```

<a name="writing-seeders"></a>
## Writing seeders

A seeder's `Run` function takes a context, the application, and `tx`, the transaction to write in, and returns an error. Inside it, write rows however you like: with [models](models.md), the [query builder](queries.md), or raw SQL. Give each seeder a file of its own in `database/seeders`. This seeder creates the roles an application expects:

```go
// database/seeders/roles.go
package seeders

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
)

func roles(ctx context.Context, app *laravel.App, tx *db.DB) error {
	_, err := tx.Table("roles").InsertOrIgnore(ctx,
		db.Values{"name": "admin"},
		db.Values{"name": "editor"},
		db.Values{"name": "viewer"},
	)

	return err
}
```

Then add it to `All`, as `{Name: "roles", Run: roles}`. Write every row on `tx`, so it belongs to the run's transaction.

The application reaches the rest of Laravel, as it does in a [command](console.md): `app.Hasher()`, `app.Storage()`, `app.Config()`, and so on. `app.DB()` is outside the run's transaction, so don't write rows with it.

A seeder's writes through the `model` package run the models' [hooks](models.md#hooks), so a slug that a `Creating` hook sets is set for seeded rows too. They also dispatch model events, whose listeners might send a welcome email to every seeded user. To write without events, pass the writes `tx.WithoutEvents()`. This seeder also hashes its user's password with the application's [hasher](hashing.md), so it uses the rounds your `BCRYPT_ROUNDS` sets:

```go
// database/seeders/users.go
package seeders

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"

	"app/models"
)

func users(ctx context.Context, app *laravel.App, tx *db.DB) error {
	password, err := app.Hasher().Make("password")
	if err != nil {
		return err
	}

	user := models.User{Name: "Taylor", Email: "taylor@laravel.com", Password: password}

	return model.Create(ctx, tx.WithoutEvents(), &user)
}
```

<a name="writing-many-rows"></a>
### Writing many rows

Writing out fifty products by hand is tedious, so build them in a loop. This seeder creates fifty products with the `Product` model from the [models guide](models.md#upserts), each with a random price:

```go
// database/seeders/products.go
package seeders

import (
	"context"
	"fmt"
	"math/rand/v2"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"

	"app/models"
)

func products(ctx context.Context, app *laravel.App, tx *db.DB) error {
	for i := range 50 {
		product := models.Product{
			SKU:   fmt.Sprintf("SKU-%03d", i+1),
			Name:  fmt.Sprintf("Product %d", i+1),
			Price: rand.Int64N(10_000) + 100,
		}
		if err := model.Create(ctx, tx, &product); err != nil {
			return err
		}
	}

	return nil
}
```

To fill each column with realistic values instead, such as names and email addresses, use [model factories](factories.md#using-factories-in-seeders), which also hash a user's password once for every user they create.

`model.Create` runs one insert for each product. When you seed thousands of rows and don't need them back as models, build a slice and write it with [`model.Upsert`](models.md#upserts) or the query builder's [`Insert`](queries.md#inserts), which write every row in one statement. Databases limit how many values one statement may bind, so insert a very large slice in chunks of a few thousand values.

When two seeders need the same rows with different values, such as two teams of different sizes, write a plain function that takes them, and call it from both.

<a name="seeders-you-can-run-again"></a>
### Seeders you can run again

Running the products seeder twice fails on the `sku` column's unique index, because the products already exist. During development, that's rarely a problem: `migrate:fresh --seed` starts from an empty database. A seeder you run in production, such as one that adds new roles, should be safe to run again. Find or create its rows with [`model.FirstOrCreate`](models.md#finding-or-creating-models), `model.UpdateOrCreate`, or `model.Upsert`, or insert them with `InsertOrIgnore`, as the `roles` seeder above does. Each of these needs a unique index on the columns that identify a row.

Rows that your code needs before it can run, such as a setting it reads on every request, belong in a [migration](migrations.md) instead, which runs once in every database and in every deploy.

<a name="running-seeders"></a>
## Running seeders

`db:seed` runs every seeder in `All`, in order. To run one seeder, name it:

```shell
go run . db:seed
go run . db:seed roles
```

`db:seed` prints each seeder as it starts:

```text
◇ Seeding `roles`...
◇ Seeding `products`...
◆ Database seeded.
```

A seeder that you run alone doesn't run the seeders before it, so the rows it needs, such as the users that posts belong to, must already exist.

An installed [package](packages.md#seeders) may add seeders of its own, such as a billing package's plans. `db:seed` runs them before yours, so your seeders may use their rows.

Every seeder of a run shares one transaction, so if one fails, nothing that it or any other seeder wrote is kept. Fix the seeder, and run `db:seed` again. On MySQL and MariaDB, a statement that changes a table, such as `truncate`, commits the transaction early, so the rows written before it stay.

<a name="seeding-after-migrating"></a>
### Seeding after migrating

To rebuild your development database and seed it in one step, pass `--seed` to `migrate:fresh`. `migrate` takes it too, and seeds after it runs the pending migrations:

```shell
go run . migrate:fresh --seed
```

<a name="choosing-a-connection"></a>
### Choosing a connection

Seeders write to the default database. To seed another [connection](database.md#using-more-than-one-database), pass its name to `--database`, and `tx` is a transaction on that connection:

```shell
go run . db:seed --database reporting
```

<a name="forcing-seeders-to-run-in-production"></a>
### Forcing seeders to run in production

Seeding can change or replace data, so in production `db:seed` asks before it runs, as `migrate` does. To seed without the prompt, such as in a deploy script, pass `--force`. On a server, you run your compiled binary instead of `go run .`:

```shell
./app db:seed roles --force
```

<a name="seeding-in-tests"></a>
## Seeding in tests

A seeder is a function, so a test runs it on the test's database, with the test's application. With [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database), `client.DB()` is the test's transaction, and the seeded rows disappear when the test ends. This test seeds every seeder, then checks a page that lists the products:

```go
// routes/web_test.go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/database/seeders"
	"app/services"
)

func TestTheCatalogListsTheProducts(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}), laraveltest.RefreshDatabase)
	for _, seeder := range seeders.All {
		if err := seeder.Run(t.Context(), client.App(), client.DB()); err != nil {
			t.Fatal(err)
		}
	}

	client.Get("/products").AssertOK()
	client.AssertDatabaseCount("products", 50)
}
```

To seed one seeder in a test, export its function, such as `seeders.Roles`, and call it the same way.
