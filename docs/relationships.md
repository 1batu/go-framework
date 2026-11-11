# Database: model relationships

- [Introduction](#introduction)
- [Declaring relationships](#declaring-relationships)
    - [Belongs to](#belongs-to)
    - [Has one and has many](#has-one-and-has-many)
    - [Belongs to many](#belongs-to-many)
- [Eager loading](#eager-loading)
    - [Nested eager loading](#nested-eager-loading)
    - [Constraining eager loads](#constraining-eager-loads)
    - [Counting related models](#counting-related-models)
    - [Loading into models you already have](#loading-into-models-you-already-have)
- [Querying related models](#querying-related-models)
- [Filtering by related models](#filtering-by-related-models)
- [Attaching and syncing join rows](#attaching-and-syncing-join-rows)
    - [Writing join-row columns](#writing-join-row-columns)
- [Relationships in JSON](#relationships-in-json)

<a name="introduction"></a>
## Introduction

Tables are often related to each other. A blog post belongs to the user who wrote it, and it has many comments. Relationships let you declare these connections on your [models](models.md) once, then load and filter by the related models without writing those queries yourself.

A relationship is a field of a model with a `model` tag. This `Post` belongs to a user and has many comments:

```go
// models/post.go
package models

import "time"

type Post struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User     *User     `json:"user,omitzero" model:"belongs_to"`
	Comments []Comment `json:"comments,omitzero" model:"has_many"`
}
```

```go
// models/comment.go
package models

type Comment struct {
	ID       int64  `json:"id"`
	PostID   int64  `json:"post_id"`
	UserID   int64  `json:"user_id"`
	Body     string `json:"body"`
	Approved bool   `json:"approved" db:",default"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}
```

A relationship field isn't a column. A query leaves it empty until you ask for it with [`With`](#eager-loading). This handler loads a post with its author and its comments, then reads them as the struct's own fields:

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	post, err := model.Query[models.Post](r.DB()).
		With("user", "comments").
		Find(r.Context(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"title":    post.Title,
		"author":   post.User.Name,
		"comments": len(post.Comments),
	})
}
```

Reading a relationship field never runs a query. Every query takes a context, so you can always see where one runs.

<a name="declaring-relationships"></a>
## Declaring relationships

Tag a field with the kind of relationship, and give it the matching type:

| Tag | Field type | Holds |
| --- | --- | --- |
| `model:"belongs_to"` | `*User` | The model this one's foreign key refers to |
| `model:"has_one"` | `*Profile` | The model whose foreign key refers to this one |
| `model:"has_many"` | `[]Comment` | The models whose foreign keys refer to this one |
| `model:"belongs_to_many"` | `[]Tag` | The models a join table links to this one |

A relationship's name is its field's name in snake case, as a column's is, so `Comments` is `comments` and `BlogPosts` is `blog_posts`. You pass that name to `With`, `Has`, and the other methods on this page. A name the model doesn't have panics with the relationships it does have, the way an [unknown column](models.md#column-names-are-checked) does:

```text
model: Post has no relationship "coments": its relationships are user, comments
```

A nil pointer or a nil slice means the relationship wasn't loaded. A loaded `has_many` or `belongs_to_many` relationship with no models is an empty slice that isn't nil, and a loaded `belongs_to` or `has_one` relationship with no model stays nil.

Relationships follow Laravel's naming conventions for keys and tables. When your columns don't, name them in the tag, after the kind and a comma, as in `model:"belongs_to,foreign_key=author_id"`.

<a name="belongs-to"></a>
### Belongs to

A `belongs_to` relationship reads a foreign key column of this model. By default, the foreign key is the relationship's name followed by `_id`, and it holds the related model's ID, so `User` reads `user_id`. A pointer field for a nullable column, such as `EditorID *int64`, works too, and a post without an editor loads a nil `Editor`:

```go
type Post struct {
	ID       int64  `json:"id"`
	UserID   int64  `json:"user_id"`
	EditorID *int64 `json:"editor_id"`

	User   *User `json:"user,omitzero" model:"belongs_to"`
	Editor *User `json:"editor,omitzero" model:"belongs_to"`
}
```

When your columns don't follow the convention, name them. `foreign_key` is this model's column, and `owner_key` is the related model's column that it matches. This `Author` reads the post's `author_email` column, which holds a user's `email` instead of their ID:

```go
Author *User `json:"author,omitzero" model:"belongs_to,foreign_key=author_email,owner_key=email"`
```

<a name="has-one-and-has-many"></a>
### Has one and has many

A `has_many` relationship is the other side of a `belongs_to`. A user has many posts, and each post's `user_id` column holds the user's ID. By default, the foreign key is this model's type name in snake case followed by `_id`, such as `user_id` for `User` and `blog_post_id` for `BlogPost`. To give the skeleton's `User` its posts, add a field:

```go
// models/user.go
type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	// The skeleton's other fields...

	Posts []Post `json:"posts,omitzero" model:"has_many"`
}
```

A `has_one` relationship works the same way, for a model with at most one row per user, such as a `Profile` with a `user_id` column. Its field is a pointer, which stays nil when the user has no profile:

```go
Profile *Profile `json:"profile,omitzero" model:"has_one"`
```

When the related model's column has another name, or holds something other than this model's ID, name them with `foreign_key` and `local_key`. These are the posts whose `author_email` column holds the user's `email`:

```go
AuthoredPosts []Post `json:"authored_posts,omitzero" model:"has_many,foreign_key=author_email,local_key=email"`
```

<a name="belongs-to-many"></a>
### Belongs to many

Some relationships go both ways. A post has many tags, and each tag is on many posts. A `belongs_to_many` relationship links two models like these through a join table, where each row holds one key of each model:

```go
// models/post.go
type Post struct {
	ID int64 `json:"id"`
	// ...

	Tags []Tag `json:"tags,omitzero" model:"belongs_to_many"`
}
```

```go
// models/tag.go
type Tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`

	Posts []Post `json:"posts,omitzero" model:"belongs_to_many"`
}
```

The relationship expects these names for the join table and its columns:

| Option | Default | For `Post` and `Tag` |
| --- | --- | --- |
| `table` | Both models' type names in snake case, in alphabetical order, joined by `_` | `post_tag` |
| `parent_column` | This model's type name in snake case, followed by `_id` | `post_id` |
| `related_column` | The related model's type name in snake case, followed by `_id` | `tag_id` |

Create the join table in a [migration](migrations.md). Give its two key columns a unique index, so a post can't get the same tag twice:

```go
// database/migrations/2026_11_10_130000_create_post_tag_table.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createPostTagTable(ctx context.Context, tx *db.DB) error {
	return tx.Schema().Create(ctx, "post_tag", func(table *db.Blueprint) {
		table.ForeignID("post_id").Constrained().CascadeOnDelete()
		table.ForeignID("tag_id").Constrained().CascadeOnDelete()

		table.Unique("post_id", "tag_id")
	})
}
```

To use other names, pass the options:

```go
Roles []Role `json:"roles,omitzero" model:"belongs_to_many,table=role_user,parent_column=member_id,related_column=role_id"`
```

<a name="eager-loading"></a>
## Eager loading

Say you list 25 posts with each author's name. If you found each post's author in a loop, you'd run 26 queries: one for the posts and one for each author. Eager loading needs two. `With` loads a relationship into every model a query returns:

```go
posts, err := model.Query[models.Post](r.DB()).With("user").Latest("created_at").Get(r.Context())
if err != nil {
	return web.Fail(err)
}

for _, post := range posts {
	fmt.Println(post.Title, "by", post.User.Name)
}
```

The query of posts runs first. Then one query loads the users of all those posts, and puts each user in its post's `User` field. To load several relationships, name each one, as in `With("user", "comments", "tags")`. Each relationship runs one query, however many posts there are.

`With` works with every method that reads models: `Get`, `First`, `Find`, `Sole`, `ChunkByID`, and `LazyByID`.

<a name="nested-eager-loading"></a>
### Nested eager loading

To load the relationships of the related models, join the names with a dot. This loads each post's comments, and each comment's author:

```go
posts, err := model.Query[models.Post](r.DB()).With("user", "comments.user").Get(r.Context())
```

Each level runs one query, so this is four queries: the posts, their authors, their comments, and the comments' authors.

<a name="constraining-eager-loads"></a>
### Constraining eager loads

To load only some related models, use `WithQuery`, which takes the relationship's name and a function that adds clauses to the query that loads them. The function receives a builder of the related model. This loads each user's three newest posts, with their comments:

```go
users, err := model.Query[models.User](r.DB()).
	WithQuery("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.With("comments").Latest("created_at").Limit(3)
	}).
	Get(r.Context())
```

A `Limit` or `Offset` applies to each user's posts, not to all the posts together, so every user gets their own three. Give a limited load an order, so you choose which posts each user gets.

With a dotted name, the clauses apply to the last relationship, and the ones before it load whole. `WithQuery("posts.comments", ...)` loads every post of each user, and only the comments that match.

<a name="counting-related-models"></a>
### Counting related models

To show how many comments each post has without loading them, use `WithCount`. It sets the field named for the relationship followed by `Count`, tagged `model:"count"`:

```go
type Post struct {
	// ...

	Comments      []Comment `json:"comments,omitzero" model:"has_many"`
	CommentsCount int       `json:"comments_count" model:"count"`
}
```

```go
posts, err := model.Query[models.Post](r.DB()).WithCount("comments").Get(r.Context())
if err != nil {
	return web.Fail(err)
}

for _, post := range posts {
	fmt.Println(post.Title, "has", post.CommentsCount, "comments")
}
```

To count only some comments, use `WithCountQuery`, which takes a function as `WithQuery` does. This counts each post's approved comments:

```go
posts, err := model.Query[models.Post](r.DB()).
	WithCountQuery("comments", func(q *model.Builder[models.Comment]) *model.Builder[models.Comment] {
		return q.Where("approved", "=", true)
	}).
	Get(r.Context())
```

A count field may be an `*int`, which stays nil until a query counts it. Use one when a page should leave out a count that it didn't load, as `json:",omitzero"` does for a relationship.

<a name="loading-into-models-you-already-have"></a>
### Loading into models you already have

When you already have a model, such as one that a helper returned, `model.Load` loads its relationships. It takes the same names as `With`, including dotted ones:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.Find[models.User](r.Context(), r.DB(), r.PathValue("user"))
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Load(r.Context(), r.DB(), &user, "posts.comments", "profile"); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

`model.LoadMany` loads relationships into a slice of models, with one query per relationship, as `With` does:

```go
err := model.LoadMany(r.Context(), r.DB(), users, "posts")
```

Both replace what the relationship fields already hold, and run their queries every time. When some of your models may already hold a relationship, use `model.LoadMissing` or `model.LoadManyMissing` instead. Say a helper renders posts with their authors, and some of its callers loaded the authors with `With`. `LoadManyMissing` loads the authors only into the posts that don't hold one yet, and runs no query when every post holds its author:

```go
func renderFeed(r *web.Request, posts []models.Post) *web.Response {
	if err := model.LoadManyMissing(r.Context(), r.DB(), posts, "user"); err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

A relationship field that isn't nil holds its relationship. A loaded `belongs_to` or `has_one` relationship without a model is nil too, so these functions query for it again. A dotted name such as `"posts.comments"` loads the comments of every post that doesn't hold them, including the posts that a user already held.

<a name="querying-related-models"></a>
## Querying related models

Sometimes you want one model's related models with clauses of their own, such as a post's newest approved comments, or only how many there are. `model.Related` starts a query of them. Its type argument is the related model, and it takes the model and the relationship's name:

```go
post, err := model.Find[models.Post](r.Context(), r.DB(), r.PathValue("post"))
if err != nil {
	return web.Fail(err)
}

comments, err := model.Related[models.Comment](r.DB(), &post, "comments").
	Where("approved", "=", true).
	Latest("id").
	Limit(10).
	Get(r.Context())
```

The query is a [model query](models.md#retrieving-models) that already keeps only this post's comments, so every clause and read works on it, including `Count`, `Pluck`, and `With`:

```go
approved, err := model.Related[models.Comment](r.DB(), &post, "comments").Where("approved", "=", true).Count(r.Context())
```

`Related` works on each kind of relationship, so `model.Related[models.Tag](r.DB(), &post, "tags")` queries the post's tags through the join table, and `model.Related[models.User](r.DB(), &post, "user").First(r.Context())` reads its author.

The query's own conditions are joined to the post's with `and`. A condition you add with `OrWhere` is joined to the post's with `or`, though, and would match other posts' comments, so group conditions that use `or` with `WhereGroup`.

<a name="filtering-by-related-models"></a>
## Filtering by related models

You may want only the models that have related models, such as the users who have written a post. Pass the relationship to `Has`:

```go
authors, err := model.Query[models.User](r.DB()).Has("posts").Get(r.Context())
lurkers, err := model.Query[models.User](r.DB()).DoesntHave("posts").Get(r.Context())
```

To keep the models whose related models match conditions, use `WhereHas`, which takes a function as `WithQuery` does. This finds the users who have written a popular post:

```go
popular, err := model.Query[models.User](r.DB()).
	WhereHas("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.Where("votes", ">", 100)
	}).
	Get(r.Context())
```

| Method | Keeps the models that have |
| --- | --- |
| `Has("posts")` | At least one post |
| `WhereHas("posts", query)` | At least one post that `query` matches |
| `DoesntHave("posts")` | No posts |

A dotted name looks through each relationship, so `Has("posts.comments")` keeps the users who have a post with a comment.

<a name="attaching-and-syncing-join-rows"></a>
## Attaching and syncing join rows

A `belongs_to_many` relationship's join rows are yours to write. When a user saves a post with the tags they picked, `model.Sync` links exactly those tags:

```go
type PostTags struct {
	TagIDs []int64 `json:"tag_ids"`
}

func (PostTags) Rules() validation.Rules {
	return validation.Rules{
		"tag_ids":   {rule.Max(20)},
		"tag_ids.*": {rule.Exists("tags", "id")},
	}
}

func UpdateTags(r *web.Request) *web.Response {
	post, err := model.Find[models.Post](r.Context(), r.DB(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	var form PostTags
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	if _, err := model.Sync(r.Context(), r.DB(), &post, "tags", form.TagIDs); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

| Function | What it does |
| --- | --- |
| `model.Attach(ctx, conn, &post, "tags", ids...)` | Inserts a join row for each ID |
| `model.Detach(ctx, conn, &post, "tags", ids...)` | Deletes the join rows of the IDs, and returns how many it deleted |
| `model.Sync(ctx, conn, &post, "tags", ids)` | Links exactly `ids`. It attaches the IDs that aren't linked, and detaches the linked IDs that aren't in `ids`, in a transaction |
| `model.Toggle(ctx, conn, &post, "tags", ids)` | Detaches the IDs in `ids` that are linked, and attaches the others, in a transaction |

Each takes the related models' IDs, of the type of the join table's column:

```go
if err := model.Attach(r.Context(), r.DB(), &post, "tags", rust.ID, release.ID); err != nil {
	return web.Fail(err)
}

_, err = model.Detach(r.Context(), r.DB(), &post, "tags", release.ID)
```

`Attach` inserts a row even when the tag is already linked, which fails on the join table's unique index, so use `Sync` when some of the tags may be linked already. To detach every tag, sync an empty list.

`Sync` and `Toggle` return a `model.Changes`, with the IDs they `Attached` and `Detached`:

```go
changes, err := model.Sync(r.Context(), r.DB(), &post, "tags", form.TagIDs)
if err != nil {
	return web.Fail(err)
}

if len(changes.Attached) > 0 {
	// Tell the followers of the new tags...
}
```

<a name="writing-join-row-columns"></a>
### Writing join-row columns

A join table often holds more than the two keys. A user's role may have a level, so `role_user` has a `level` column next to `user_id` and `role_id`, and the admin page sets each user's level as it grants a role. `model.AttachWith` and `model.SyncWith` take a map from each related model's ID to the values of its join row:

```go
type GrantRole struct {
	RoleID int64  `json:"role_id"`
	Level  string `json:"level"`
}

func (GrantRole) Rules() validation.Rules {
	return validation.Rules{
		"role_id": {rule.Required, rule.Exists("roles", "id")},
		"level":   {rule.Required, rule.In("owner", "member")},
	}
}

func Grant(r *web.Request) *web.Response {
	user, err := model.Find[models.User](r.Context(), r.DB(), r.PathValue("user"))
	if err != nil {
		return web.Fail(err)
	}

	var form GrantRole
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	err = model.AttachWith(r.Context(), r.DB(), &user, "roles", map[int64]db.Values{
		form.RoleID: {"level": form.Level},
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`SyncWith` sets each ID's values on the join rows it inserts, and on the rows it keeps, so a form that sends every role with its level both links the roles and updates their levels. It returns a `model.Changes`, as `Sync` does:

```go
changes, err := model.SyncWith(r.Context(), r.DB(), &user, "roles", map[int64]db.Values{
	owner.ID:  {"level": "owner"},
	editor.ID: {"level": "member"},
})
```

To change the columns of one join row, pass the related model's ID and the values to `model.UpdateJoinRow`. A user who isn't linked to the role is left as they are:

```go
err := model.UpdateJoinRow(r.Context(), r.DB(), &user, "roles", owner.ID, db.Values{"level": "member"})
```

The values may name any column of the join table, and Laravel doesn't set timestamps on join rows, so give a `created_at` column a default, or set it in the values. Loading a relationship reads only the related models' columns. To read a join row's columns, query the join table with the [query builder](queries.md):

```go
var level string
err := r.DB().Table("role_user").Where("user_id", "=", user.ID).Where("role_id", "=", owner.ID).Value(r.Context(), "level", &level)
```

<a name="relationships-in-json"></a>
## Relationships in JSON

A loaded relationship encodes under its field's `json` name, so a page gets the related models without a response struct of its own. With `omitzero` in the tag, an unloaded relationship is left out, because it's nil, and a page gets only what you loaded. A loaded relationship with no models encodes as `[]`:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.Query[models.User](r.DB()).With("posts").Find(r.Context(), r.PathValue("user"))
	if err != nil {
		return web.Fail(err)
	}

	// {"id":1,"name":"Taylor",...,"posts":[]}
	return web.JSON(user)
}
```

A loaded `belongs_to` or `has_one` relationship whose model is missing is nil too, so `omitzero` leaves it out as well. Without `omitzero`, every unloaded relationship encodes as `null`.
