# Database: models

- [Introduction](#introduction)
- [Declaring models](#declaring-models)
    - [Table and column names](#table-and-column-names)
    - [Primary keys](#primary-keys)
    - [Timestamps](#timestamps)
    - [Database defaults](#database-defaults)
- [Retrieving models](#retrieving-models)
    - [Column names are checked](#column-names-are-checked)
    - [Ordering results](#ordering-results)
    - [Scopes](#scopes)
    - [Chunking and streaming](#chunking-and-streaming)
- [Finding a model from a route](#finding-a-model-from-a-route)
- [Creating models](#creating-models)
    - [Taking values from a form](#taking-values-from-a-form)
    - [Creating many models](#creating-many-models)
    - [Finding or creating models](#finding-or-creating-models)
    - [Upserts](#upserts)
- [Updating models](#updating-models)
    - [Saving every column](#saving-every-column)
    - [Incrementing a column](#incrementing-a-column)
    - [Reloading from the database](#reloading-from-the-database)
- [Deleting models](#deleting-models)
- [Models in transactions](#models-in-transactions)
- [Hooks](#hooks)
    - [Which writes run hooks](#which-writes-run-hooks)
- [Events](#events)
    - [Muting events](#muting-events)

<a name="introduction"></a>
## Introduction

Nearly every page of an application reads or writes rows, such as the users who sign up and the posts they write. A model is a Go struct that stands for one table. Each field is a column, and each value of the struct is one row. The `model` package reads rows into your structs and writes your structs back, with the clauses of the query builder, and it returns your own types, so a query for posts returns a `[]Post`.

Before you start, set `DATABASE_URL` in your `.env` file, list its driver in your application's `Options.Drivers`, and create the model's table. Models usually live in a `models` package, one file per model. Here's a `Post` model, which the examples on this page use:

```go
// models/post.go
package models

import "time"

type Post struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Title       string     `json:"title"`
	Body        *string    `json:"body"`
	Votes       int64      `json:"votes" db:",default"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}
```

A model needs nothing besides its fields: no base type to embed and no methods to write. `Body` and `PublishedAt` are pointers because their columns may be NULL, which reads as `nil`. `db:",default"` marks a column that has a default in the database, as [Database defaults](#database-defaults) explains.

A handler queries the model and uses the rows it gets back. Each function in the `model` package takes the connection to run on, which a handler gets from `r.DB()`:

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	posts, err := model.Query[models.Post](r.DB()).
		Where("votes", ">", 100).
		WhereNotNull("published_at").
		Latest("published_at").
		Get(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

`Get` returns a `[]models.Post`. When no post matches, it's an empty slice, so the JSON is `[]` rather than `null`.

The shorter examples on the rest of this page run in a handler like this one, with the same imports. Examples that name `db.Values` or `*db.DB` also import `github.com/laravel/go-framework/db`.

<a name="declaring-models"></a>
## Declaring models

A model's fields may be any type that `database/sql` reads and writes: integers, floats, `bool`, `string`, `[]byte`, `time.Time`, a pointer to one of them for a nullable column, and a type of your own that implements `sql.Scanner` and `driver.Valuer`. An embedded struct adds its fields as columns, so several models can share a set of columns.

A model encodes every field when you return it as JSON. Tag a field that must stay on the server `json:"-"`, such as a password hash.

<a name="table-and-column-names"></a>
### Table and column names

Laravel names the table and the columns for you, so most models need no overrides:

| Convention | Rule | Override |
| --- | --- | --- |
| Table | The type's name in snake case, made plural: `Post` is `posts`, `BlogPost` is `blog_posts`, and `Category` is `categories` | A `TableName` method |
| Column | The field's name in snake case: `UserID` is `user_id`, and `PublishedAt` is `published_at` | A `db` tag, as in `db:"is_admin"` |
| Not a column | | `db:"-"`, or a `model` tag for a [relationship](model-relationships.md) |

A model whose table doesn't follow the convention, such as one that keeps people in `members`, has a `TableName` method:

```go
type Person struct {
	ID    int64  `json:"id"`
	Admin bool   `json:"admin" db:"is_admin"`
	Notes string `json:"-" db:"-"`
}

func (Person) TableName() string {
	return "members"
}
```

<a name="primary-keys"></a>
### Primary keys

A model's key is its `ID` field, which is usually an `int64` that the database assigns, such as from an auto-incrementing column. When you [create a model](#creating-models) with a zero ID, the database assigns one and `Create` sets the field.

The key may be a `string` instead, or a type of your own, such as a UUID type. Then set the ID before you create the model. A key type that implements `encoding.TextUnmarshaler` lets [`model.FromRoute`](#finding-a-model-from-a-route) parse it from a route parameter.

<a name="timestamps"></a>
### Timestamps

When a model has fields for the `created_at` and `updated_at` columns, such as `CreatedAt` and `UpdatedAt`, `Create` sets both, and every update sets `UpdatedAt`, so you don't need to set them yourself. The fields may be `time.Time` or `*time.Time`. Laravel writes them in UTC, to the second.

A create that sets a timestamp itself keeps your value, which lets an import keep the original times.

<a name="database-defaults"></a>
### Database defaults

A create writes every column, including fields you left at their zero value, so a post created without a `Body` gets NULL. When a column has a default of its own in the database, such as an order's status that starts as `'draft'`, writing the zero value would replace the default with an empty string.

Tag those fields `db:",default"`. A create leaves the field out of the insert when it's zero, so the database's default applies, and the created model holds the value the database chose:

```go
type Order struct {
	ID        int64     `json:"id"`
	Status    string    `json:"status" db:",default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
```

A create that sets the field, such as `Order{Status: "paid"}`, writes it. The tag may follow a column name, as in `db:"state,default"`.

A create can't tell a zero value you chose from a field you left unset, so it never writes `false` or `""` to a field tagged `db:",default"`. When you need to write the zero value, such as an inactive account when the `active` column defaults to true, make the field a pointer. A nil `Active *bool` takes the default, and a pointer to `false` writes `false`.

<a name="retrieving-models"></a>
## Retrieving models

Once you've declared a model and created its table, you may retrieve its rows. Start a query with `model.Query`, which takes the model's type and the connection. Every clause from the query builder that filters or orders rows works on it, and these methods run it:

| Method | Returns |
| --- | --- |
| `Get(ctx)` | `[]Post` |
| `First(ctx)` | `Post`, or a `*db.NotFoundError` when no post matches |
| `Find(ctx, key)` | `Post` whose ID is `key`, or a `*db.NotFoundError` |
| `Sole(ctx)` | `Post`, or an error unless exactly one post matches |
| `Count(ctx)` | `int` |
| `Exists(ctx)` | `bool` |
| `Pluck[V](ctx, column)` | `[]V`, one column of each post |

A `*db.NotFoundError` responds with a 404, so a handler passes it to `web.Fail` like any other error and needs no check of its own:

```go
post, err := model.Query[models.Post](r.DB()).Where("title", "=", "Hello").First(r.Context())
if err != nil {
	return web.Fail(err) // a 404 when no post has the title
}
```

To handle a missing row yourself, such as in code that skips a post someone deleted, check `errors.Is(err, sql.ErrNoRows)`, which matches a `*db.NotFoundError`.

`Pluck` takes the type of the column's values, because Go can't infer it from the column's name:

```go
titles, err := model.Query[models.Post](r.DB()).OrderBy("title").Pluck[string](r.Context(), "title")
```

A model query reads every column, so its rows fill the whole struct, and it has no `Select`. To read some of the columns, to group rows, or to map them into another type, start with [`conn.Table`](queries.md) instead.

Like the query builder's queries, a model query is a value. Each clause returns a new query, so you may keep one and build several queries from it.

<a name="column-names-are-checked"></a>
### Column names are checked

A clause names its columns as strings, such as `"votes"`. A model query checks each one against the model's fields when you add the clause, and a column the model doesn't have panics:

```text
model: Post has no column "vots": its columns are id, user_id, title, body, votes, published_at, created_at, updated_at
```

A typo is a mistake in your code, so the first test that runs the query finds it. Because a column from a request could panic too, check a sort parameter against the columns you allow before you pass it to a clause.

To filter by another table, join it and name its columns with the table. A column without a table is the model's:

```go
posts, err := model.Query[models.Post](r.DB()).
	Join("users", "users.id", "=", "user_id").
	Where("users.active", "=", true).
	Get(r.Context())
```

The check skips raw SQL, such as `WhereRaw("extract(dow from created_at) = 1")`.

<a name="ordering-results"></a>
### Ordering results

A list page usually shows its rows in a set order, such as the most popular posts first. `OrderBy` sorts by a column, smallest first, and `OrderByDesc` sorts largest first. Each later order sorts the rows that the earlier ones leave tied:

```go
posts, err := model.Query[models.Post](r.DB()).
	OrderByDesc("votes").
	OrderBy("title").
	Get(r.Context())
```

To show the newest rows first, pass a timestamp column to `Latest`. `Oldest` sorts the other way:

```go
posts, err := model.Query[models.Post](r.DB()).Latest("created_at").Limit(10).Get(r.Context())
```

To show a list a page at a time, with links to the other pages, [paginate](pagination.md) the query with `Paginate` in place of `Get`.

<a name="scopes"></a>
### Scopes

You'll often filter by the same conditions in many places, such as posts that are popular or published. A scope gives those conditions a name. Write it as a function that takes the query and returns it, next to the model, and apply it with `Scope`:

```go
// models/post.go
func Popular(q *model.Builder[Post]) *model.Builder[Post] {
	return q.Where("votes", ">", 100)
}

func Published(q *model.Builder[Post]) *model.Builder[Post] {
	return q.WhereNotNull("published_at")
}
```

```go
posts, err := model.Query[models.Post](r.DB()).
	Scope(models.Popular).
	Scope(models.Published).
	Latest("published_at").
	Get(r.Context())
```

A scope that takes arguments, such as the user whose posts you want, is a function that returns a scope:

```go
func By(userID int64) func(*model.Builder[Post]) *model.Builder[Post] {
	return func(q *model.Builder[Post]) *model.Builder[Post] {
		return q.Where("user_id", "=", userID)
	}
}
```

For a clause that depends on input, such as a search box, use `When`. It applies its function only when its condition is true:

```go
search := r.Query("search")

posts, err := model.Query[models.Post](r.DB()).
	When(search != "", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.Where("title", "like", "%"+search+"%")
	}).
	Get(r.Context())
```

<a name="chunking-and-streaming"></a>
### Chunking and streaming

Code that cleans up old posts or backfills a column may need to work through tens of thousands of rows, more than you want to hold in memory at once. Read them in pages instead. `ChunkByID` reads the models in pages ordered by their ID, and each page starts after the last ID of the page before, so the loop may change or delete the rows it reads. Code below a handler takes the context and the connection as arguments:

```go
func DeleteUnvotedPosts(ctx context.Context, conn *db.DB) error {
	unvoted := model.Query[models.Post](conn).Where("votes", "=", 0)

	for posts, err := range unvoted.ChunkByID(ctx, 100) {
		if err != nil {
			return err
		}
		for _, post := range posts {
			if err := model.Delete(ctx, conn, &post); err != nil {
				return err
			}
		}
	}

	return nil
}
```

`LazyByID` reads the same pages and yields one model at a time, as in `for post, err := range unvoted.LazyByID(ctx, 100)`.

<a name="finding-a-model-from-a-route"></a>
## Finding a model from a route

A route that shows or changes one model usually takes its ID in the URL, such as `/posts/42`. `model.FromRoute` finds the model whose ID the route parameter holds:

```go
// routes/web.go
route.Get("/posts/{post}", posts.Show).Name("posts.show")
```

```go
func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

`FromRoute` parses the parameter to the type of the model's `ID` field. An ID with no row responds with a 404, and so does a parameter that doesn't parse, such as `/posts/hello`. To add conditions, pass the parameter to a query's `Find` method, which works the same way, so `model.Query[models.Post](r.DB()).Scope(models.Published).Find(r.Context(), r.PathValue("post"))` finds only a published post.

When you already have the ID, such as a post's `UserID`, pass it to `model.Find`: `model.Find[models.User](r.Context(), r.DB(), post.UserID)`.

A blog may link to its posts by slug, such as `/blog/hello-world`, while its admin pages keep using the ID. When `Post` has a `Slug` field, query its column and call `First`, which responds with a 404 when no post has the slug:

```go
post, err := model.Query[models.Post](r.DB()).Where("slug", "=", r.PathValue("post")).First(r.Context())
```

In a nested route such as `/users/{user}/posts/{post}`, find the post through the user's [relationship](model-relationships.md#querying-related-models). A request for another user's post then gets a 404, the same as a missing one, so a handler can't show one user's post under another user's URL:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	post, err := model.Related[models.Post](r.DB(), &user, "posts").Find(r.Context(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

<a name="creating-models"></a>
## Creating models

`model.Create` inserts a model and sets its fields to the row the database stored. Afterward the model holds its new ID, its [timestamps](#timestamps), and the [database's defaults](#database-defaults):

```go
post := models.Post{Title: "My first post"}
if err := model.Create(r.Context(), r.DB(), &post); err != nil {
	return web.Fail(err)
}

return web.RedirectRoute("posts.show", "post", post.ID)
```

When a write breaks a unique index, such as a second user with an email address that's taken, the error matches `db.IsUniqueViolation(err)`, so a handler can tell the user instead of failing.

<a name="taking-values-from-a-form"></a>
### Taking values from a form

Most creates take their values from a form, and a request can send fields that your form never showed. A request that sets every field it sends could add `votes=1000`, or make itself an administrator. In Go, the struct literal decides which columns a request writes. [Validate](validation.md) the input into a form struct of its own, then copy the fields you allow into the model:

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type StorePost struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (StorePost) Rules() validation.Rules {
	return validation.Rules{
		"title": {rule.Required, rule.Max(255)},
		"body":  {rule.Required},
	}
}

func Store(r *web.Request) *web.Response {
	var form StorePost
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	post := models.Post{Title: form.Title, Body: &form.Body}
	if err := model.Create(r.Context(), r.DB(), &post); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

A request can't set a column that the handler doesn't copy, such as `votes` here, whatever it sends. Don't validate input into the model struct itself, because then every field is one the request may set.

<a name="creating-many-models"></a>
### Creating many models

Sometimes one action creates several rows, such as an import that adds a few posts at once. `model.CreateMany` creates each model in a slice, as `model.Create` does, in one transaction. If any insert fails, none of the rows stay, and the slice keeps the values it had:

```go
posts := []models.Post{
	{Title: "Release notes", UserID: user.ID},
	{Title: "Upgrade guide", UserID: user.ID},
}
if err := model.CreateMany(r.Context(), r.DB(), posts); err != nil {
	return web.Fail(err)
}

// posts[0].ID and posts[1].ID hold the new IDs.
```

Each model runs its [`Creating` hook](#hooks), and its [`model.Created` event](#events) waits for the transaction to commit. To create a model through a relationship, such as a comment on a post, see [creating related models](model-relationships.md#creating-related-models).

<a name="finding-or-creating-models"></a>
### Finding or creating models

Sometimes you want a row that may already exist, such as the tag a user types into a post's form. Here's a `Tag` model, whose `slug` column has a unique index:

```go
// models/tag.go
type Tag struct {
	ID        int64     `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
```

`model.FirstOrCreate` returns the first model whose columns equal the first set of values, or creates one from both sets when none does. In this handler, a `StoreTag` form struct has the tag's name, such as `Go Tips`, and its slug, such as `go-tips`:

```go
package tags

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Store(r *web.Request) *web.Response {
	var form StoreTag
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	tag, err := model.FirstOrCreate[models.Tag](r.Context(), r.DB(),
		db.Values{"slug": form.Slug},
		db.Values{"name": form.Name},
	)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(tag)
}
```

The first values find the row, and a new row gets both, along with its timestamps and the database's defaults. The second values may be `nil`.

`model.UpdateOrCreate` takes the same arguments. When it finds the row, it updates the row with the second values, as [`model.Update`](#updating-models) does, instead of returning it unchanged:

```go
tag, err := model.UpdateOrCreate[models.Tag](r.Context(), r.DB(),
	db.Values{"slug": form.Slug},
	db.Values{"name": form.Name},
)
```

Add a unique index on the columns that find the row, such as `slug`. Two requests may both look for the row before either inserts it. With the index, the second insert fails, and the second call returns the row the other request inserted. Without the index, you get two rows.

<a name="upserts"></a>
### Upserts

When you import a batch of rows, such as products from a supplier's feed, some of them may already exist. `model.Upsert` inserts the models in one statement, and updates the rows that already exist. Here's a `Product` model, whose `sku` column has a unique index:

```go
// models/product.go
type Product struct {
	ID        int64     `json:"id"`
	SKU       string    `json:"sku"`
	Name      string    `json:"name"`
	Price     int64     `json:"price"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
```

Pass the models, the columns that identify an existing row, and the columns to update:

```go
func ImportProducts(ctx context.Context, conn *db.DB) error {
	products := []models.Product{
		{SKU: "TSHIRT-M", Name: "T-shirt, medium", Price: 2500},
		{SKU: "TSHIRT-L", Name: "T-shirt, large", Price: 2500},
	}

	_, err := model.Upsert(ctx, conn, products, []string{"sku"}, "name", "price")

	return err
}
```

`Upsert` inserts a product with a new SKU and sets both timestamps. For a SKU that exists, it updates `name`, `price`, and `updated_at`, and keeps the rest of the row. Without update columns, it updates every column but the ID and `created_at`. The identifying columns need a unique index, as with the query builder's `Upsert`.

`Upsert` writes the rows without reading them back, so the models you pass keep a zero ID.

<a name="updating-models"></a>
## Updating models

`model.Update` writes the columns you name, along with `updated_at`, then sets those fields on the model to what the database stored. This handler finds the post from the route and changes its title from an `UpdatePost` form, a form struct like `StorePost` above:

```go
package posts

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Update(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	var form UpdatePost
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	if err := model.Update(r.Context(), r.DB(), &post, db.Values{"title": form.Title}); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

The model's other fields keep the values they have, including changes you made to the struct and didn't write. When the row is gone, `Update` returns a `*db.NotFoundError`. A model with a zero ID has no row yet, so `Update` returns an error that says to create it.

To update many rows without loading them, run `Update` on a query. It sets `updated_at` too, and returns how many rows it changed. This publishes every draft:

```go
published, err := model.Query[models.Post](r.DB()).
	WhereNull("published_at").
	Update(r.Context(), db.Values{"published_at": time.Now()})
```

<a name="saving-every-column"></a>
### Saving every column

When your code has changed several fields of a model, `model.Save` writes every column but the ID and `created_at`, sets `updated_at`, and reads the stored row back:

```go
published := time.Now()
post.Title = "Laravel for Go"
post.PublishedAt = &published

err := model.Save(r.Context(), r.DB(), &post)
```

`Save` updates a model that exists, and a model with a zero ID returns an error. Use `model.Create` for a new one.

<a name="incrementing-a-column"></a>
### Incrementing a column

A counter such as a post's votes goes up with every reader's vote, and two votes can arrive at the same time. Set the column with `db.Raw`, which runs in the database as `votes = votes + 1`, so two requests that increment at once don't overwrite each other. The model then holds the count the database stored:

```go
err := model.Update(r.Context(), r.DB(), &post, db.Values{"votes": db.Raw("votes + ?", 1)})
```

<a name="reloading-from-the-database"></a>
### Reloading from the database

After a query update, or another request, changes a row, the model you hold still has the old values. `model.Refresh` reads the model's row again and replaces the struct with it:

```go
if err := model.Refresh(r.Context(), r.DB(), &post); err != nil {
	return web.Fail(err)
}
```

<a name="deleting-models"></a>
## Deleting models

`model.Delete` deletes the model's row. When the row is already gone, such as when two requests delete the same post, it returns a `*db.NotFoundError`:

```go
func Destroy(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r.Context(), r.DB(), &post); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.index")
}
```

To delete many rows without loading them, run `Delete` on a query, as in `model.Query[models.Post](r.DB()).WhereNull("published_at").Delete(r.Context())`. It returns how many rows it deleted.

<a name="models-in-transactions"></a>
## Models in transactions

Every function in the `model` package takes the connection to run on, and a transaction is a connection too. Pass the transaction to the writes that belong to it. This handler records a reader's vote, with a `Vote` model that has `ID`, `PostID`, and `CreatedAt` fields, and counts it on the post. If either write fails, neither stays:

```go
func Vote(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	err = r.DB().Transaction(r.Context(), func(tx *db.DB) error {
		vote := models.Vote{PostID: post.ID}
		if err := model.Create(r.Context(), tx, &vote); err != nil {
			return err
		}

		return model.Update(r.Context(), tx, &post, db.Values{"votes": db.Raw("votes + ?", 1)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

A write that receives `r.DB()` instead of `tx` runs outside the transaction, and doesn't roll back with it.

<a name="hooks"></a>
## Hooks

Some rules apply to every write of a model, wherever the write comes from, such as a slug that always follows an article's title, or a locked article that nobody may change. A hook is a method on the model's pointer that runs inside the model's own writes, before the row changes. It may change what's written, or return an error to stop the write, and the caller gets the error. Implement only the hooks you need:

```go
// models/article.go
package models

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/laravel/go-framework/db"
)

var ErrLocked = errors.New("the article is locked")

type Article struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Slug      string    `json:"slug"`
	Locked    bool      `json:"locked"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (a *Article) Creating(ctx context.Context, tx *db.DB) error {
	a.Slug = slug(a.Title)

	return nil
}

func (a *Article) Updating(ctx context.Context, tx *db.DB, values db.Values) error {
	if a.Locked {
		return ErrLocked
	}
	if title, ok := values["title"].(string); ok {
		values["slug"] = slug(title)
	}

	return nil
}

func (a *Article) Deleting(ctx context.Context, tx *db.DB) error {
	if a.Locked {
		return ErrLocked
	}

	return nil
}

func slug(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), "-"))
}
```

| Hook | Receives | Runs |
| --- | --- | --- |
| `Creating(ctx, tx)` | The model about to be inserted | Before an insert. The insert writes the changes the hook makes to the model |
| `Updating(ctx, tx, values)` | The model as it was, and the columns about to be written | Before an update. The update writes the entries the hook adds to `values` or changes |
| `Deleting(ctx, tx)` | The model | Before the delete |

The slug needs both hooks. `Creating` sets it on the new model, and `Updating` sets it again when the title changes. `Updating` receives the values because the model still holds its old fields: `model.Update` writes only the columns it names, so the hook reads the new title from `values`, not from `a.Title`. For `model.Save`, `values` holds every column.

A handler passes a hook's error to `web.Fail` like any other, which answers with a `500`. To answer a locked article with a `409` instead, check `errors.Is(err, models.ErrLocked)` and return `web.Abort(http.StatusConflict)`, or give the error a [status of its own](errors.md#errors-with-their-own-status) with a `StatusCode` method.

A write that has a hook runs the hook and the write in one transaction, and `tx` is that transaction, so a hook's own writes, such as a row in an audit table, roll back when the write fails. Run the hook's queries on `tx`. Inside a transaction of your own, the write and its hook join it, as a savepoint.

<a name="which-writes-run-hooks"></a>
### Which writes run hooks

Hooks run for the writes of one model. Query writes and `model.Upsert` change rows without reading them as models, so they run no hooks:

| Write | Hook |
| --- | --- |
| `model.Create`, `model.CreateMany`, `model.CreateRelated`, and `model.CreateManyRelated` | `Creating` |
| `model.FirstOrCreate` and `model.UpdateOrCreate` | `Creating` when they insert, and `UpdateOrCreate` runs `Updating` when it finds the row |
| `model.Update` and `model.Save` | `Updating` |
| `model.Delete` | `Deleting` |
| `model.Upsert`, and `Update` and `Delete` on a query | None |

<a name="events"></a>
## Events

Hooks run inside a write. Sometimes you want to react to a write without changing the code that makes it, such as to send a welcome email when a user signs up. After each write of one model, Laravel dispatches an [event](events.md) through the database the write was given: `model.Created`, `model.Updated`, or `model.Deleted`, each with the model's type. Register a listener for one in `listeners.All`, as for any other event:

```go
// listeners/send_welcome_email.go
package listeners

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/model"

	"app/models"
)

func SendWelcomeEmail(ctx context.Context, app *laravel.App, e model.Created[models.User]) error {
	// Send the welcome email to e.Model.Email...

	return nil
}
```

Each event has a `Model` field. `Created` and `Updated` hold the row as the database stored it, and `Deleted` holds the model whose row is gone. Inside a [transaction](#models-in-transactions), the listener waits until the transaction commits, and doesn't run after a rollback, so the email never goes out for a user who doesn't exist. A listener registered with [`laravel.ListenAtDispatch`](events.md#running-listeners-in-the-transaction) runs during the write instead, so its own writes roll back with the transaction.

`Updated` also has `Changes`, the columns whose values the write changed, each with its `Column` name and its `Old` and `New` values. `Changed` finds one column's change:

```go
func VerifyNewEmail(ctx context.Context, app *laravel.App, e model.Updated[models.User]) error {
	if change, ok := e.Changed("email"); ok {
		previous := change.Old.(string)

		// Tell the previous address about the change...
		_ = previous
	}

	return nil
}
```

`model.Update` knows each column's old value from the model you pass. `model.Save` writes every column, so when `Updated` has a listener, it reads the row first, in a transaction with the update, to find which columns changed.

<a name="muting-events"></a>
### Muting events

To write without dispatching events, such as in a seeder that shouldn't send email, pass the writes a database from `WithoutEvents`. Hooks still run, so a slug that `Creating` sets is still written:

```go
quiet := tx.WithoutEvents()

for _, user := range users {
	if err := model.Create(ctx, quiet, &user); err != nil {
		return err
	}
}
```

Events follow the same rule as hooks: the writes of one model dispatch them, and query writes and `model.Upsert` don't.

| Write | Event |
| --- | --- |
| `model.Create`, `model.CreateMany`, `model.CreateRelated`, and `model.CreateManyRelated` | `Created` |
| `model.FirstOrCreate` and `model.UpdateOrCreate` | `Created` when they insert, and `UpdateOrCreate` dispatches `Updated` when it finds the row |
| `model.Update` and `model.Save` | `Updated` |
| `model.Delete` | `Deleted` |
| `model.Upsert`, and `Update` and `Delete` on a query | None |
