# Database: seeding

- [Introduction](#introduction)
- [Writing seeders](#writing-seeders)
    - [Writing many rows](#writing-many-rows)
    - [Calling other seeders](#calling-other-seeders)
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

A seeder's `Run` function takes a context and returns an error. The context is in the run's transaction, so every row you write with it commits or rolls back with the run. Inside it, write rows however you like: with [models](models.md), the [query builder](queries.md), or raw SQL. Give each seeder a file of its own in `database/seeders`. This seeder creates the roles an application expects:

```go
// database/seeders/roles.go
package seeders

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func roles(ctx context.Context) error {
	_, err := db.Table("roles").InsertOrIgnore(ctx,
		db.Values{"name": "admin"},
		db.Values{"name": "editor"},
		db.Values{"name": "viewer"},
	)

	return err
}
```

Then add it to `All`, as `{Name: "roles", Run: roles}`. A function of your own that you call with `ctx` writes in the run's transaction too.

The seeder's `ctx` reaches the rest of your application, as a [command](console.md)'s does, so `config.From(ctx)` and `storage.From(ctx)` work in a seeder too.

A seeder's writes through the `model` package run the models' [hooks](models.md#hooks), so a slug that a `Creating` hook sets is set for seeded rows too. They also dispatch model events, whose listeners might send a welcome email to every seeded user. To write without events, pass the writes `event.Muted(ctx)`. This seeder also hashes its user's password with the application's [hasher](hashing.md), so it uses the rounds your `BCRYPT_ROUNDS` sets:

```go
// database/seeders/users.go
package seeders

import (
	"context"

	"github.com/laravel/go-framework/event"
	"github.com/laravel/go-framework/hash"
	"github.com/laravel/go-framework/model"

	"app/models"
)

func users(ctx context.Context) error {
	password, err := hash.Make(ctx, "password")
	if err != nil {
		return err
	}

	user := models.User{Name: "Taylor", Email: "taylor@laravel.com", Password: password}

	return model.Create(event.Muted(ctx), &user)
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

	"github.com/laravel/go-framework/model"

	"app/models"
)

func products(ctx context.Context) error {
	for i := range 50 {
		product := models.Product{
			SKU:   fmt.Sprintf("SKU-%03d", i+1),
			Name:  fmt.Sprintf("Product %d", i+1),
			Price: rand.Int64N(10_000) + 100,
		}
		if err := model.Create(ctx, &product); err != nil {
			return err
		}
	}

	return nil
}
```

To fill each column with realistic values instead, such as names and email addresses, use [model factories](factories.md#using-factories-in-seeders), which also hash a user's password once for every user they create.

`model.Create` runs one insert for each product. When you seed thousands of rows and don't need them back as models, build a slice and pass it to [`model.InsertMany`](models.md#creating-many-models), which writes many rows in each statement. It sets the timestamps, but runs no hooks and dispatches no events.

<a name="calling-other-seeders"></a>
### Calling other seeders

Some seeders need rows that another seeder writes: comments need posts to belong to. To run another seeder first, call `laravel.CallSeeder` with its name and your `ctx`. Its rows join the run's transaction:

```go
// database/seeders/comments.go
package seeders

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
)

func comments(ctx context.Context) error {
	if err := laravel.CallSeeder(ctx, "posts"); err != nil {
		return err
	}

	var posts []int64
	if err := db.Table("posts").Pluck(ctx, "id", &posts); err != nil {
		return err
	}
	for _, post := range posts {
		if err := db.Table("comments").Insert(ctx, db.Values{"post_id": post, "body": "First!"}); err != nil {
			return err
		}
	}

	return nil
}
```

Each seeder runs at most once each time you seed, even when `All` lists it and other seeders call it too. So `go run . db:seed comments` seeds the posts first, and `go run . db:seed` with `posts` and `comments` both in `All` still writes the posts once. A seeder you call runs with your `ctx`, so it's muted when you pass it `event.Muted(ctx)`.

`CallSeeder` fails for a name that isn't one of your seeders. It needs a seeding run's `ctx`, so call it from a seeder, not from a command or a handler.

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

Seeders write to the default database. To seed another [connection](database.md#using-more-than-one-database), pass its name to `--database`, and the seeders' context is in a transaction on that connection:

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

A test that checks a page of products needs the products. The client's `Seed` runs your seeders by name in the test's transaction, with the test's application, so with [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database), the seeded rows disappear when the test ends. With no names, it runs every seeder, as `db:seed` does:

```go
// tests/feature/products_test.go
package feature_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/tests"
)

func TestTheCatalogListsTheProducts(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	client.Seed("products").Get("/products").AssertOK()
	client.AssertDatabaseCount("products", 50)
}
```

When most of your tests need the same rows, such as your roles, pass `laraveltest.SeedOnce("roles")` in `tests.New`, and each copy of the test database is seeded once, right after its migrations. [Seeding the database](testing.md#seeding-the-database) shows how.
