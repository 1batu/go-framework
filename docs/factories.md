# Database: model factories

- [Introduction](#introduction)
- [Defining factories](#defining-factories)
    - [Generating factories](#generating-factories)
    - [Factory states](#factory-states)
    - [States that take values](#states-that-take-values)
- [Creating models with factories](#creating-models-with-factories)
    - [Overriding columns](#overriding-columns)
    - [Making models without saving them](#making-models-without-saving-them)
    - [Sequences](#sequences)
- [Factory relationships](#factory-relationships)
- [Using factories in seeders](#using-factories-in-seeders)
- [Fake data](#fake-data)
    - [Unique values](#unique-values)
    - [Passwords](#passwords)
    - [Repeatable values](#repeatable-values)

<a name="introduction"></a>
## Introduction

When you test your application or seed your database, you need rows to work with. A test that checks that users can delete their own posts needs a user and a post, and a demo database needs fifty users with a few posts each. Writing out every column in every test makes each test name values it doesn't care about, and when a column becomes required, every one of those tests breaks.

A model factory gives a model a default value for each column. Your tests and seeders then ask for the rows they need, and name only the values they check:

```go
user := client.Create(factories.User)
posts := client.CreateMany(3, factories.Post, factories.ForUser(user))
```

The skeleton includes a factory for its `User` model, in `database/factories/user.go`:

```go
// database/factories/user.go
package factories

import (
	"time"

	"github.com/laravel/go-framework/factory"

	"app/models"
)

// User returns a verified user whose password is "password".
func User(fake *factory.Faker) models.User {
	return models.User{
		Name:            fake.Name(),
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(time.Now()),
		Password:        fake.Password(),
	}
}

// Unverified makes the user's email address unverified.
func Unverified(user *models.User) {
	user.EmailVerifiedAt = nil
}
```

A factory is a plain function that takes a `*factory.Faker` and returns a model. The faker makes [fake data](#fake-data), such as names and email addresses. `Unverified` is a [state](#factory-states): a plain function that changes a model the factory built. Neither one is registered anywhere, and the compiler checks that each state takes a pointer to the factory's model.

Factories insert their models with [`model.Create`](models.md#creating-models), so [hooks](models.md#hooks), [events](models.md#events), timestamps, and database defaults work as they do in a handler.

<a name="defining-factories"></a>
## Defining factories

Keep each model's factory in `database/factories`, in a file named for the model, beside its states. Here's a factory for the `Post` model from the [models guide](models.md#introduction):

```go
// database/factories/post.go
package factories

import (
	"time"

	"github.com/laravel/go-framework/factory"

	"app/models"
)

// Post returns a draft post. Give it a user with ForUser.
func Post(fake *factory.Faker) models.Post {
	return models.Post{
		Title: fake.Sentence(),
		Body:  new(fake.Paragraph()),
	}
}

// Published publishes the post now.
func Published(post *models.Post) {
	post.PublishedAt = new(time.Now())
}
```

A definition sets each column that has no default in the database. It leaves out the ID and the timestamps, which the database and `model.Create` fill, and columns that you mark `db:",default"`, such as `Votes`. A definition can't create other rows, since it has no database to write to, so `Post` leaves `UserID` for the test to set, as [Factory relationships](#factory-relationships) shows.

<a name="generating-factories"></a>
### Generating factories

To start a factory, run `make:factory` with the model's name. It reads the model's fields in `models` and writes a factory with a fake value for each column it can fill:

```shell
go run . make:factory Post
```

```text
◆ Factory created at `database/factories/post.go`.
```

The factory picks the fake value from each field's name and type, such as `fake.Unique().Email()` for `Email` and `fake.Sentence()` for `Title`. It leaves out the ID, the timestamps, foreign keys such as `UserID`, relationships, and pointer fields, whose columns may be NULL. Read the factory it writes and adjust the values to your data.

<a name="factory-states"></a>
### Factory states

A state is a change to a factory's model that tests can combine, such as a post that's published or a user who hasn't verified their email address. Write each state as a function that takes a pointer to the model and sets the columns it changes, as `Published` and the skeleton's `Unverified` do.

Pass states after the factory. They apply in order, after the factory builds the model, so a later state's value for a column replaces an earlier one's:

```go
user := client.Create(factories.User, factories.Unverified)
post := client.Create(factories.Post, factories.ForUser(user), factories.Published)
```

<a name="states-that-take-values"></a>
### States that take values

When a state needs a value, such as the user a post belongs to, write a function that takes the value and returns the state:

```go
// database/factories/post.go
func ForUser(user models.User) func(post *models.Post) {
	return func(post *models.Post) {
		post.UserID = user.ID
	}
}
```

Tests then pass `factories.ForUser(user)` like any other state.

<a name="creating-models-with-factories"></a>
## Creating models with factories

In a test, create models with the test client's `Create` and `CreateMany`. Each inserts through the client's database, so with [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database) the rows disappear when the test ends, and each fails the test when the insert fails, so you don't check an error:

```go
// routes/web_test.go
package routes_test

import (
	"fmt"
	"testing"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/database/factories"
)

func TestUsersCanDeleteTheirPosts(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)
	user := client.Create(factories.User)
	post := client.Create(factories.Post, factories.ForUser(user))

	client.ActingAs(&user).Delete(fmt.Sprintf("/posts/%d", post.ID)).AssertRedirect("/posts")

	client.AssertDatabaseMissing("posts", db.Values{"id": post.ID})
}
```

`Create` returns the model as the database stored it, with its ID, timestamps, and defaults. `CreateMany` creates several models in one transaction, so when one insert fails, none of them stay:

```go
users := client.CreateMany(3, factories.User, factories.Unverified)
```

Fake values change from one test to the next, so assert the values your test set, or read them from the models that the factory returned, as in `user.Email`.

<a name="overriding-columns"></a>
### Overriding columns

To set a column of your own, pass a function literal as a state. It sets any field, and the compiler checks the field's name and type:

```go
taylor := client.Create(factories.User, func(u *models.User) {
	u.Name = "Taylor"
	u.Email = "taylor@laravel.com"
})
```

When a test needs the same change in several places, give it a name, and make it a state in `database/factories`.

<a name="making-models-without-saving-them"></a>
### Making models without saving them

Some code takes a model but never reads the database, such as a [policy](authorization.md) or a function that formats a user's name. `Make` builds the model the same way without inserting it, so its ID is zero:

```go
post := client.Make(factories.Post, factories.Published)
```

<a name="sequences"></a>
### Sequences

Sometimes each model needs a different value, such as a list where every other post is published. `factory.Sequence` turns a function that takes the model and its index, counting from 0, into a state:

```go
everyOther := factory.Sequence(func(post *models.Post, i int) {
	if i%2 == 0 {
		factories.Published(post)
	}
})

posts := client.CreateMany(10, factories.Post, factories.ForUser(user), everyOther)
```

Five of the ten posts are published. A sequence keeps counting each time it's used, so make a new one for each `CreateMany` that should start from 0.

<a name="factory-relationships"></a>
## Factory relationships

A factory can't create the rows its model belongs to, because a definition has no database. Create the parent first, then pass it to the children with a [state that takes a value](#states-that-take-values), such as `ForUser`:

```go
user := client.Create(factories.User)

posts := client.CreateMany(3, factories.Post, factories.ForUser(user))
```

All three posts belong to `user`. To give each post a user of its own, create the users first and pass each one:

```go
for _, user := range client.CreateMany(3, factories.User) {
	client.Create(factories.Post, factories.ForUser(user))
}
```

A post created without `ForUser` has a `UserID` of zero, so its insert fails on the foreign key, and the test fails with the database's error.

For a [many-to-many relationship](model-relationships.md#belongs-to-many), create both models, then link them with [`model.Attach`](model-relationships.md#attaching-and-syncing-join-rows), as a handler would.

<a name="using-factories-in-seeders"></a>
## Using factories in seeders

[Seeders](seeding.md) use the `factory` package's own `Create` and `CreateMany`, which take a context, the connection to write to, and a faker, and return an error. Give the faker the application's [hasher](hashing.md), so passwords use the rounds that your `BCRYPT_ROUNDS` sets. This seeder creates ten users with three posts each:

```go
// database/seeders/users.go
package seeders

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/factory"

	"app/database/factories"
)

func users(ctx context.Context, app *laravel.App, tx *db.DB) error {
	fake := &factory.Faker{Hasher: app.Hasher()}

	users, err := factory.CreateMany(ctx, tx, fake, 10, factories.User)
	if err != nil {
		return err
	}
	for _, user := range users {
		if _, err := factory.CreateMany(ctx, tx, fake, 3, factories.Post, factories.ForUser(user)); err != nil {
			return err
		}
	}

	return nil
}
```

Share one faker across a seeder's calls, so its [unique values](#unique-values) don't repeat and it hashes the password once. Writes through a factory dispatch [model events](models.md#events), so to seed without them, pass `tx.WithoutEvents()` in place of `tx`.

<a name="fake-data"></a>
## Fake data

A factory's definition receives a `*factory.Faker`, which makes random values that look like real data:

| Method | Returns |
| --- | --- |
| `Name()`, `FirstName()`, `LastName()`, `UserName()` | A person's name, or part of one |
| `Email()` | An address at `example.com`, `example.org`, or `example.net`, which can't receive mail |
| `Word()`, `Words(5)`, `Sentence()`, `Paragraph()`, `Paragraphs(3)` | Lorem ipsum text |
| `Number(1, 100)` | A whole number from 1 to 100 |
| `Boolean(25)` | `true` 25% of the time |
| `Pick("draft", "review", "live")` | One of the values |
| `Past(30 * 24 * time.Hour)`, `Future(7 * 24 * time.Hour)` | A `time.Time` within the span before or after now |
| `Company()`, `City()`, `StreetAddress()`, `PhoneNumber()`, `URL()` | Address book data |
| `UUID()`, `Alphanumeric(10)` | Identifiers |
| `Password()` | A hash of `"password"` |

A faker is safe to use from several goroutines.

<a name="unique-values"></a>
### Unique values

For a column with a unique index, such as `email`, call `Unique()` first. Its values don't repeat for that faker:

```go
Email: fake.Unique().Email(),
```

When ten values in a row repeat, `Unique()` adds a number to the next one, as in `ayla.hirthe.2@example.net`, so it doesn't run out. `Unique().Number(1, 10)` can't add a number, so it panics once it has given out every number in the range. `Unique()` knows only the values it made, not the rows already in the table.

<a name="passwords"></a>
### Passwords

`Password()` returns a bcrypt hash of `"password"`, so a test can log in as a factory's user with that password. The faker hashes it once, with its hasher, and returns the same hash after that, so creating a thousand users costs one hash instead of a thousand.

In a test, the client's faker hashes with the application's hasher, which [`laraveltest.Config`](testing.md#configuring-your-tests) gives bcrypt's fewest rounds, so tests stay fast. In a seeder, set the faker's `Hasher` to `app.Hasher()`, as [the seeder above](#using-factories-in-seeders) does. A faker without a hasher uses bcrypt's default of 12 rounds.

<a name="repeatable-values"></a>
### Repeatable values

The client's faker is seeded from the test's name, so a test gets the same fake values each time it runs, and a test that fails on a value fails again on the next run. Every client in one test shares that faker, through `client.Faker()`, so their unique values don't repeat either.

To make the same values outside a test, such as in a seeder that builds a demo database, set the faker's `Seed`:

```go
fake := &factory.Faker{Hasher: app.Hasher(), Seed: 42}
```
