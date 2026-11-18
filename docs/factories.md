# Database: model factories

- [Introduction](#introduction)
- [Defining factories](#defining-factories)
    - [Generating factories](#generating-factories)
    - [Parents in a factory](#parents-in-a-factory)
    - [Factory states](#factory-states)
- [Creating models with factories](#creating-models-with-factories)
    - [Overriding columns](#overriding-columns)
    - [Making models without saving them](#making-models-without-saving-them)
    - [Sequences](#sequences)
- [Factory relationships](#factory-relationships)
    - [Belongs to](#belongs-to)
    - [Has one and has many](#has-one-and-has-many)
    - [Belongs to many](#belongs-to-many)
    - [Recycling models](#recycling-models)
- [Callbacks](#callbacks)
- [Inserting many rows](#inserting-many-rows)
- [Using factories in seeders](#using-factories-in-seeders)
- [Fake data](#fake-data)
    - [Unique values](#unique-values)
    - [Passwords](#passwords)
    - [Repeatable values](#repeatable-values)
- [Testing with factories](#testing-with-factories)

<a name="introduction"></a>
## Introduction

When you test your application or seed your database, you need rows to work with. A test that checks that users can delete their own posts needs a user and a post, and a demo database needs fifty users with a few posts each. Writing out every column in every test makes each test name values it doesn't care about, and when a column becomes required, every one of those tests breaks.

A model factory gives a model a default value for each column. Your tests and seeders then ask for the rows they need, and name only the values they check:

```go
user := client.Create(factories.User)
posts := client.CreateMany(3, factories.Post.For("user", user))
```

The skeleton includes a factory for its `User` model, in `database/factories/user.go`:

```go
// database/factories/user.go
package factories

import (
	"github.com/laravel/go-framework/factory"

	"app/models"
)

// User makes a verified user whose password is "password".
var User = factory.New(func(fake *factory.Faker) models.User {
	return models.User{
		Name:            fake.Name(),
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(fake.Now()),
		Password:        fake.Password(),
	}
})

// Unverified makes the user's email address unverified.
func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerifiedAt = nil
}
```

`factory.New` takes a definition: a function that receives a `*factory.Faker` for [fake data](#fake-data) and returns the model with a value in each column. It returns a `*factory.Factory[models.User]`. `Unverified` is a [state](#factory-states): a plain function that receives the faker and changes a model the factory built. You don't register factories or states anywhere.

Factories insert their models with [`model.Create`](models.md#creating-models), so [hooks](models.md#hooks), [events](models.md#events), timestamps, and database defaults work as they do in a handler. Each call is one transaction, so a model, its parents, and its children go in together, and an error rolls all of them back.

<a name="defining-factories"></a>
## Defining factories

Keep each model's factory in `database/factories`, in a file named for the model, beside its states. A definition sets each column that has no default in the database. It leaves out the ID and the timestamps, which the database and `model.Create` fill, and columns that you mark `db:",default"`.

<a name="generating-factories"></a>
### Generating factories

To start a factory, run `make:factory` with the model's name. It reads the model's fields in `models` and writes a factory with a fake value for each column it can fill:

```shell
go run . make:factory Post
```

```text
◆ Factory created at `database/factories/post.go`.
```

The factory picks each fake value from the field's name and type, such as `fake.Unique().Email()` for `Email` and `fake.Sentence()` for `Title`. A field of a type that your `models` package declares constants of, such as a `Status` with `Draft` and `Published`, gets the type's first constant, `models.Draft`. It leaves out the ID, the timestamps, foreign keys such as `UserID`, relationships, and pointer fields, whose columns may be NULL. For each `belongs_to` or `morph_to` relationship whose key can't be NULL, it ends the factory with a [`For`](#parents-in-a-factory) that creates the parent with the parent's factory, such as `For("user", User)`. When the parent has no factory yet, the command tells you to run `make:factory` for it and add the `For` yourself. Read the factory it writes, and adjust the values to your data.

<a name="parents-in-a-factory"></a>
### Parents in a factory

A post belongs to a user, so a post's factory needs a user to create it with. Here's a factory for a `Post` model like the one in the [model relationships guide](model-relationships.md#belongs-to), with a `UserID` column, a `PublishedAt` column that may be NULL, and a `User` field tagged `model:"belongs_to"`:

```go
// database/factories/post.go
package factories

import (
	"github.com/laravel/go-framework/factory"

	"app/models"
)

// Post makes a draft post, with a user of its own.
var Post = factory.New(func(fake *factory.Faker) models.Post {
	return models.Post{Title: fake.Sentence()}
}).For("user", User)

// Published makes the post published a day ago.
func Published(fake *factory.Faker, post *models.Post) {
	post.PublishedAt = new(fake.Now().AddDate(0, 0, -1))
}
```

`For("user", User)` creates a user with the `User` factory before it inserts each post, sets the post's `user_id`, and puts the user in the post's `User` field, so each post gets a user of its own. When a test gives the post its user, with [`For`](#belongs-to) or a state that sets `UserID`, the `User` factory doesn't run.

A [`morph_to`](model-relationships.md#polymorphic-relationships) relationship takes a factory the same way. A comment's factory may end with `For("commentable", Post)`, so each comment gets a post of its own, and a test that passes `For("commentable", video)` puts the comment on a video instead.

<a name="factory-states"></a>
### Factory states

A state is a change to a model that tests can combine, such as a post that's published or a user who hasn't verified their email address. Write each state as a function that takes the faker and a pointer to the model, and sets the columns it changes, as `Published` and the skeleton's `Unverified` do.

To apply states, pass them to the factory's `State`. They apply in order, after the definition, so a later state's value for a column replaces an earlier one's:

```go
user := client.Create(factories.User.State(factories.Unverified))
post := client.Create(factories.Post.State(factories.Published))
```

A state that sets a time should read it from `fake.Now()`, the application's time, rather than `time.Now()`. In a test that [travels in time](testing.md#time-travel), `Published` then sets a time a day before the test's time. For example, say your `/posts/recent` page lists the posts published in the last week. This test travels to a day in 2030 before it creates the post, and the post still shows, because it was published the day before:

```go
client := tests.New(t).TravelTo(time.Date(2030, time.March, 4, 9, 0, 0, 0, time.UTC))
client.Create(factories.Post.State(factories.Published), func(p *models.Post) { p.Title = "Hello" })

client.Get("/posts/recent").AssertSee("Hello")
```

As the example shows, you may also pass a function literal after a factory with states, to [override columns](#overriding-columns) for that call.

A factory's methods return a new factory and leave the one you call them on unchanged. To name a variation that several tests use, call `State` and keep the result in a variable:

```go
// database/factories/post.go
var PublishedPost = Post.State(Published)
```

<a name="creating-models-with-factories"></a>
## Creating models with factories

In a test, create models with the test client's `Create` and `CreateMany`. Each inserts through the client's database, so with [`laraveltest.RefreshDatabase`](testing.md#refreshing-the-database) the rows disappear when the test ends, and each fails the test when the insert fails, so you don't check an error:

```go
user := client.Create(factories.User)
users := client.CreateMany(3, factories.User.State(factories.Unverified))
```

`Create` returns the model as the database stored it, with its ID, timestamps, and defaults. `CreateMany` creates several models in one transaction, so when one insert fails, none of them stay.

<a name="overriding-columns"></a>
### Overriding columns

To set a column of your own for one call, pass a function literal after the factory. It takes only the model, sets any field, and the compiler checks the field's name and type:

```go
taylor := client.Create(factories.User, func(u *models.User) {
	u.Name = "Taylor"
	u.Email = "taylor@laravel.com"
})
```

When tests need the same change in several places, make it a named state in `database/factories`, and apply it with `State`.

<a name="making-models-without-saving-them"></a>
### Making models without saving them

Some code takes a model but never reads the database, such as a [policy](authorization.md) or a function that formats a user's name. `Make` builds the model the same way without inserting it, so its ID is zero. It creates no parents, so the post below has no user unless you give it one that exists:

```go
post := client.Make(factories.Post.State(factories.Published))
```

<a name="sequences"></a>
### Sequences

Sometimes each model of a call needs a different value, such as a list where every other post is published. `Sequence` returns a factory that passes the faker and each model its index in the call, counting from 0:

```go
posts := client.CreateMany(10, factories.Post.Sequence(func(fake *factory.Faker, post *models.Post, i int) {
	if i%2 == 0 {
		factories.Published(fake, post)
	}
}))
```

Five of the ten posts are published. Each `CreateMany` counts from 0 again.

<a name="factory-relationships"></a>
## Factory relationships

Each relationship method takes the name of a relationship field, in snake case, as `model.Load` does: `"user"` for `User`, and `"posts"` for `Posts`. It panics with the fix when the model has no relationship by that name, or when the relationship is of the wrong kind, so the first test that uses the factory finds the mistake.

<a name="belongs-to"></a>
### Belongs to

`For` gives every model a parent through a `belongs_to` relationship. It takes a model that exists, or a factory:

```go
user := client.Create(factories.User)

posts := client.CreateMany(3, factories.Post.For("user", user))
posts = client.CreateMany(3, factories.Post.For("user", factories.User.State(factories.Unverified)))
```

The first call gives all three posts to `user`. The second creates an unverified user for each post. In both, the `For("user", User)` in the `Post` factory doesn't run, because a later `For` on the same relationship replaces it. To give several models one new parent, create it first and pass the model, as the first call does.

`For` also takes a [`morph_to`](model-relationships.md#polymorphic-relationships) relationship, with a model or a factory of any model that implements its interface. It sets the type column along with the key, so every comment below goes on one video:

```go
video := client.Create(factories.Video)

comments := client.CreateMany(3, factories.Comment.For("commentable", video))
comments = client.CreateMany(3, factories.Comment.For("commentable", factories.Post))
```

<a name="has-one-and-has-many"></a>
### Has one and has many

`Has` creates related models for each model, through a `has_one` or `has_many` relationship. It takes the relationship, how many to create, and their factory:

```go
user := client.Create(factories.User.Has("posts", 3, factories.Post.State(factories.Published)))

fmt.Println(len(user.Posts)) // 3
```

Each post's `user_id` is the new user's ID, so the post factory's own `For("user", User)` doesn't create another user. The models a factory creates come back holding the relationships it wrote, so `user.Posts` holds the three posts without a query, and each post's `User` holds the user.

`Has` works the same way through a `morph_one` or `morph_many` relationship, and sets each child's type column too. `factories.Post.Has("comments", 2, factories.Comment)` puts both comments on the new post, so the comment factory's `For("commentable", Post)` creates no other post, and each comment's `Commentable` holds the new post. `Has` nests:

```go
users := client.CreateMany(5, factories.User.Has("posts", 3, factories.Post.Has("comments", 2, factories.Comment)))
```

This creates 5 users, 15 posts, and 30 comments in one transaction.

<a name="belongs-to-many"></a>
### Belongs to many

Through a `belongs_to_many` relationship, `Has` creates the related models and their join rows, and `Attach` links models that exist, by their keys:

```go
post := client.Create(factories.Post.Has("tags", 3, factories.Tag))

tags := client.CreateMany(3, factories.Tag)
posts := client.CreateMany(5, factories.Post.Attach("tags", tags[0].ID, tags[1].ID, tags[2].ID))
```

The second call links the same three tags to each of the five posts, and each post holds its tags. `Has` and `Attach` work the same way through [`morph_to_many` and `morphed_by_many`](model-relationships.md#many-to-many-polymorphic-relationships) relationships, and write the type column of each join row. To set columns on the join rows, use `HasWith`, whose function returns the values for each related model by its index, or `AttachWith`, which takes a map of keys to values, as [`model.AttachWith`](model-relationships.md#attaching-and-syncing-join-rows) does:

```go
post := client.Create(factories.Post.HasWith("tags", 2, factories.Tag, func(i int) db.Values {
	return db.Values{"pinned": i == 0}
}))
```

<a name="recycling-models"></a>
### Recycling models

A comment belongs to a post and a user, and the post belongs to a user too. Without help, creating a comment with its factory creates two users: the comment's author and the post's author. `Recycle` gives every `For` in the create, including the parents' own, an existing model wherever it would create one of that model's type:

```go
user := client.Create(factories.User)

comments := client.CreateMany(3, factories.Comment.Recycle(user))
```

Every comment and every post belong to `user`. `Recycle` also takes a slice, such as `users`, and picks one of its models at random for each parent.

<a name="callbacks"></a>
## Callbacks

Some rows need work that isn't a column or a related model, such as linking a role that other users share. `AfterCreating` runs a function with each model the factory creates, inside the create's transaction:

```go
// database/factories/user.go
var Admin = User.AfterCreating(func(ctx context.Context, user *models.User) error {
	role, err := model.FirstOrCreate[models.Role](ctx, db.Values{"name": "admin"}, nil)
	if err != nil {
		return err
	}

	return model.Attach(ctx, user, "roles", role.ID)
})
```

The model already holds the relationships the factory wrote with `Has`. Write with the function's `ctx`, so the work joins the create's transaction. An error from the function rolls the create back, and the caller gets the error.

`AfterMaking` runs a function with each model once its states and parents are set, before it's inserted, and for `Make` too. Use it for a column that depends on others, such as a slug from the title.

<a name="inserting-many-rows"></a>
## Inserting many rows

A seeder that needs thousands of rows doesn't need each one back as a model. `InsertMany` writes the rows with multi-row inserts and returns only an error. This [seeder](#using-factories-in-seeders) spreads ten thousand comments over ten users and fifty posts:

```go
func comments(ctx context.Context) error {
	users, err := factories.User.CreateMany(ctx, 10)
	if err != nil {
		return err
	}

	posts, err := factories.Post.Recycle(users).CreateMany(ctx, 50)
	if err != nil {
		return err
	}

	return factories.Comment.Recycle(users, posts).InsertMany(ctx, 10_000)
}
```

`InsertMany` sets timestamps, and runs no hooks, no events, and no `AfterCreating` callbacks. It can't create related models, so give it parents that exist: recycle them, pass a model to `For`, or set the foreign key in a state. Otherwise it returns an error before it writes. In a test, `client.InsertMany` does the same and fails the test on an error.

<a name="using-factories-in-seeders"></a>
## Using factories in seeders

[Seeders](seeding.md) call the factory's own `Create`, `CreateMany`, and `InsertMany`, which take a context and return an error. They write with the context, so a seeder's rows belong to the run's transaction. This seeder creates ten users with three posts each:

```go
// database/seeders/users.go
package seeders

import (
	"context"

	"app/database/factories"
)

func users(ctx context.Context) error {
	_, err := factories.User.Has("posts", 3, factories.Post).CreateMany(ctx, 10)

	return err
}
```

Every factory in one `db:seed` run shares the run's faker, so its [unique values](#unique-values) don't repeat, and it hashes the password once with your application's [hasher](hashing.md). Writes through a factory dispatch [model events](models.md#events), so to seed without them, pass `event.Muted(ctx)` in place of `ctx`.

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
| `Past(30 * 24 * time.Hour)`, `Future(7 * 24 * time.Hour)` | A `time.Time` within the span before or after the application's time |
| `Company()`, `City()`, `StreetAddress()`, `PhoneNumber()`, `URL()` | Address book data |
| `UUID()`, `Alphanumeric(10)` | Identifiers |
| `Password()` | A hash of `"password"` |

`Past` and `Future` count from the application's clock, so in a test that [travels in time](testing.md#time-travel), a factory's `PublishedAt: fake.Past(7 * 24 * time.Hour)` is still a week before the test's time.

<a name="unique-values"></a>
### Unique values

For a column with a unique index, such as `email`, call `Unique()` first. Its values don't repeat for that faker:

```go
Email: fake.Unique().Email(),
```

When it runs short of new values, `Unique()` adds a number to one, as in `ayla.hirthe.2@example.net`. `Unique().Number(1, 10)` can't add a number, so it panics once it has given out every number in the range. `Unique()` knows only the values it made, not the rows already in the table.

<a name="passwords"></a>
### Passwords

`Password()` returns a bcrypt hash of `"password"`, so a test can log in as a factory's user with that password. The faker hashes it once, with the application's hasher, and returns the same hash after that, so creating a thousand users costs one hash instead of a thousand. The hash uses the rounds that your `BCRYPT_ROUNDS` sets. In a test, [`laraveltest.Config`](testing.md#configuring-your-tests) gives the hasher bcrypt's fewest rounds, so tests stay fast.

<a name="repeatable-values"></a>
### Repeatable values

The client's faker is seeded from the test's name, so a test gets the same fake values each time it runs, and a test that fails on a value fails again on the next run. Every client in one test shares that faker, through `client.Faker()`, so their unique values don't repeat either.

To make the same values outside a test, such as in a seeder that builds a demo database, give the factories a faker with a `Seed` of your own through `factory.WithFaker`:

```go
ctx = factory.WithFaker(ctx, &factory.Faker{Hasher: hash.Hasher{Rounds: config.From(ctx).Hashing.Rounds}, Seed: 42})
```

<a name="testing-with-factories"></a>
## Testing with factories

In a test, create the rows you need with factories, make your request, then check the database. `AssertModelExists` and `AssertModelMissing` find a model's row by its ID, and join the other [database assertions](testing.md#database-assertions):

```go
// tests/feature/posts_test.go
package feature_test

import (
	"fmt"
	"testing"

	"app/database/factories"
	"app/tests"
)

func TestUsersCanDeleteTheirPosts(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	post := client.Create(factories.Post.For("user", user))

	client.ActingAs(&user).Delete(fmt.Sprintf("/posts/%d", post.ID)).AssertRedirect("/posts")

	client.AssertModelMissing(&post)
}
```

Fake values change from one test to the next, so assert the values your test set, or read them from the models that the factory returned, as in `user.Email`.
