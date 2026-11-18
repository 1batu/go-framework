# Database: model relationships

- [Introduction](#introduction)
- [Declaring relationships](#declaring-relationships)
    - [Belongs to](#belongs-to)
    - [Has one and has many](#has-one-and-has-many)
    - [Belongs to many](#belongs-to-many)
    - [Has one of many](#has-one-of-many)
    - [Filtered relationships](#filtered-relationships)
    - [Has one through and has many through](#has-many-through)
- [Eager loading](#eager-loading)
    - [Nested eager loading](#nested-eager-loading)
    - [Constraining eager loads](#constraining-eager-loads)
    - [Counting related models](#counting-related-models)
    - [Sums, extremes, averages, and existence](#sums-extremes-averages-and-existence)
    - [Loading into models you already have](#loading-into-models-you-already-have)
- [Querying related models](#querying-related-models)
- [Filtering by related models](#filtering-by-related-models)
    - [Filtering by the number of related models](#filtering-by-the-number-of-related-models)
- [Creating related models](#creating-related-models)
- [Attaching and syncing join rows](#attaching-and-syncing-join-rows)
    - [Writing join-row columns](#writing-join-row-columns)
- [Reading join-row columns](#reading-join-row-columns)
    - [Filtering and ordering by join-row columns](#filtering-and-ordering-by-join-row-columns)
- [Polymorphic relationships](#polymorphic-relationships)
    - [Declaring polymorphic relationships](#declaring-polymorphic-relationships)
    - [Loading polymorphic relationships](#loading-polymorphic-relationships)
    - [Filtering by the model a relationship refers to](#filtering-polymorphic-relationships)
    - [Writing polymorphic relationships](#writing-polymorphic-relationships)
    - [Many-to-many polymorphic relationships](#many-to-many-polymorphic-relationships)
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
	post, err := model.Query[models.Post]().
		With("user", "comments").
		Find(r, r.PathValue("post"))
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

The shorter examples on the rest of this page run in a handler like this one, with the same imports. Examples with a form struct also import `validation` and `validation/rule`, examples that name `db.Values` import `db`, and examples that print import `fmt`.

<a name="declaring-relationships"></a>
## Declaring relationships

Tag a field with the kind of relationship, and give it the matching type:

| Tag | Field type | Holds |
| --- | --- | --- |
| `model:"belongs_to"` | `*User` | The model this one's foreign key refers to |
| `model:"has_one"` | `*Profile` | The model whose foreign key refers to this one |
| `model:"has_many"` | `[]Comment` | The models whose foreign keys refer to this one |
| `model:"belongs_to_many"` | `[]Tag` | The models a join table links to this one |
| `model:"morph_to"` | `Commentable`, an interface | The model of any of several types that this one's type and key columns refer to |
| `model:"morph_one,name=imageable"` | `*Image` | The model whose type and key columns refer to this one |
| `model:"morph_many,name=commentable"` | `[]Comment` | The models whose type and key columns refer to this one |
| `model:"morph_to_many,name=taggable"` | `[]Tag` | The models a polymorphic join table links to this one |
| `model:"morphed_by_many,name=taggable"` | `[]Post` | The models of one type that a polymorphic join table links to this one |
| `model:"has_one_through,through=car.owner"` | `*Owner` | The model that another model's relationship holds, through this one's relationship to that model |
| `model:"has_many_through,through=environments.deployments"` | `[]Deployment` | The models that other models' relationships hold, through this one's relationship to those models |

The `morph` kinds are [polymorphic relationships](#polymorphic-relationships), which refer to more than one kind of model, such as a comment on either a post or a video.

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

func createPostTagTable(ctx context.Context) error {
	return db.Schema(ctx).Create(ctx, "post_tag", func(table *db.Blueprint) {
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

<a name="has-one-of-many"></a>
### Has one of many

Sometimes a model has many related models, but you often need only one of them, such as a user's latest order. Declare a `has_one` field with the `of_many` option, next to the `has_many`:

```go
// models/user.go
type User struct {
	ID int64 `json:"id"`
	// ...

	Orders      []Order `json:"orders,omitzero" model:"has_many"`
	LatestOrder *Order  `json:"latest_order,omitzero" model:"has_one,of_many=latest"`
}
```

`LatestOrder` holds the order with the largest ID, and `of_many=oldest` picks the smallest. To pick by another column, name it after `max:` or `min:`. These pick the most recently placed order and the most expensive one:

```go
LatestOrder  *Order `json:"latest_order,omitzero" model:"has_one,of_many=max:placed_at"`
LargestOrder *Order `json:"largest_order,omitzero" model:"has_one,of_many=max:price"`
```

When two orders share the largest price, the one with the larger ID wins, and `min:` breaks ties toward the smaller ID. Orders whose column is NULL are never picked. A `morph_one` and a [`has_one_through`](#has-many-through) relationship take `of_many` too.

The relationship works like any `has_one`. You may load it with `With`, count it, query it with `model.Related`, and filter by it with `WhereHas`. A condition applies to the order the relationship picked, so this finds the users whose latest order is still pending, not the users with any pending order:

```go
waiting, err := model.Query[models.User]().
	WhereHas("latest_order", func(q *model.Builder[models.Order]) *model.Builder[models.Order] {
		return q.Where("status", "=", "pending")
	}).
	With("latest_order").
	Get(r)
```

The same goes for [constrained eager loads](#constraining-eager-loads): `WithQuery("latest_order", ...)` loads the latest order only when it meets the clauses. To declare the latest order that meets a condition, such as the latest paid order, give the relationship a [`scope`](#filtered-relationships), which applies before the pick.

Each query picks the order for every user at once, with a window function, so loading the latest orders of 25 users is one query.

<a name="filtered-relationships"></a>
### Filtered relationships

Some relationships hold only some of the related rows, such as a user's published posts or the roles a user administers. Write a method of the related model that adds the conditions, shaped like a [scope](models.md#scopes), and name it in the relationship's `scope` option:

```go
// models/post.go
func (Post) Published(q *model.Builder[Post]) *model.Builder[Post] {
	return q.WhereNotNull("published_at")
}
```

```go
// models/user.go
type User struct {
	ID int64 `json:"id"`
	// ...

	Posts          []Post `json:"posts,omitzero" model:"has_many"`
	PublishedPosts []Post `json:"published_posts,omitzero" model:"has_many,scope=Published"`
}
```

`PublishedPosts` works like any `has_many`. `model.Related[models.Post](&user, "published_posts")` queries only the published posts, and `With`, `WithCount`, `Has`, `WhereHas`, `DoesntHave`, and the [aggregates](#sums-extremes-averages-and-existence) read only them. This lists the users who have published a post, with their published posts:

```go
authors, err := model.Query[models.User]().Has("published_posts").With("published_posts").Get(r)
```

A method named in a tag that doesn't exist, or doesn't take and return the related model's builder, panics the first time the relationship is used, naming the method it expects. Every relationship tag takes `scope`, except `morph_to`.

A `belongs_to_many` scope may name the columns of the join table. These are the roles whose `role_user` row holds the level `admin`:

```go
// models/role.go
func (Role) Administered(q *model.Builder[Role]) *model.Builder[Role] {
	return q.Where("role_user.level", "=", "admin")
}
```

```go
AdminRoles []Role `json:"admin_roles,omitzero" model:"belongs_to_many,table=role_user,scope=Administered"`
```

`model.Detach`, `Sync`, `Toggle`, and `UpdateJoinRow` through a filtered `belongs_to_many` touch only the join rows of the roles the scope keeps, so `model.Sync(r, &user, "admin_roles", form.RoleIDs)` leaves the user's other roles alone.

A write through a filtered relationship doesn't set the columns its scope compares. `model.CreateRelated(r, &user, "published_posts", &post)` creates a draft until you set its `PublishedAt`, and `model.Attach(r, &user, "admin_roles", role.ID)` inserts a join row whose `level` is the column's default. Set those columns yourself, as with `model.AttachWith(r, &user, "admin_roles", map[int64]db.Values{role.ID: {"level": "admin"}})`.

The scope applies wherever the relationship does. `model:"has_one,of_many=latest,scope=Published"` holds the latest published post, and a [through relationship](#has-many-through) such as `model:"has_many_through,through=published_posts.comments"` reads only the comments on published posts.

<a name="has-many-through"></a>
### Has one through and has many through

A through relationship reaches distant rows through an intermediate model. Say a project has many environments, and each environment has many deployments. A project has no column that deployments refer to, but its deployments are the deployments of its environments:

```go
// models/project.go
type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`

	Environments []Environment `json:"environments,omitzero" model:"has_many"`
	Deployments  []Deployment  `json:"deployments,omitzero" model:"has_many_through,through=environments.deployments"`
}
```

```go
// models/environment.go
type Environment struct {
	ID        int64  `json:"id"`
	ProjectID int64  `json:"project_id"`
	Name      string `json:"name"`

	Deployments []Deployment `json:"deployments,omitzero" model:"has_many"`
}
```

The `through` option names two relationships, joined by a dot: this model's relationship to the intermediate model, then the intermediate model's relationship to the related model. Each may be a `has_one`, `has_many`, `morph_one`, or `morph_many` without `of_many`, and the keys and columns come from them, so a through relationship takes no key or column options. It does take [`scope`](#filtered-relationships), and `has_one_through` takes [`of_many`](#has-one-of-many). The first relationship's scope applies to the intermediate rows, so `through=production_environments.deployments` reads the deployments of the environments that scope keeps.

`has_one_through` works the same way when there's at most one related row, such as a mechanic's car's owner, where a mechanic has one car and a car has one owner. To pick one of many rows through the intermediate model, such as a project's latest deployment in any environment, give the through relationship `of_many` itself:

```go
CarOwner         *Owner      `json:"car_owner,omitzero" model:"has_one_through,through=car.owner"`
LatestDeployment *Deployment `json:"latest_deployment,omitzero" model:"has_one_through,through=environments.deployments,of_many=latest"`
```

A through relationship reads like a `has_many` or `has_one`: `With`, `WithCount`, `Has`, `WhereHas`, and `model.Related` work with it. Its query joins the intermediate table, so you may filter by that table's columns. These are the project's production deployments:

```go
deployments, err := model.Related[models.Deployment](&project, "deployments").
	Where("environments.name", "=", "production").
	Get(r)
```

A through relationship only reads, since it can't choose which environment a new deployment belongs to. Create a deployment through its environment, as in `model.CreateRelated(r, &environment, "deployments", &deployment)`. `model.CreateRelated` and `model.Relate` through `deployments` panic, naming `Environment`'s `deployments` relationship.

<a name="eager-loading"></a>
## Eager loading

Say you list 25 posts with each author's name. If you found each post's author in a loop, you'd run 26 queries: one for the posts and one for each author. Eager loading needs two. `With` loads a relationship into every model a query returns:

```go
posts, err := model.Query[models.Post]().With("user").Latest("created_at").Get(r)
if err != nil {
	return web.Fail(err)
}

for _, post := range posts {
	fmt.Println(post.Title, "by", post.User.Name)
}
```

The query of posts runs first. Then one query loads the users of all those posts, and puts each user in its post's `User` field. To load several relationships, name each one, as in `With("user", "comments", "tags")`. Each relationship runs one query, however many posts there are.

`With` works with every method that reads models: `Get`, `First`, `Find`, `Sole`, `ChunkByID`, `LazyByID`, and the [paginators](pagination.md).

<a name="nested-eager-loading"></a>
### Nested eager loading

To load the relationships of the related models, join the names with a dot. This loads each post's comments, and each comment's author:

```go
posts, err := model.Query[models.Post]().With("user", "comments.user").Get(r)
```

Each level runs one query, so this is four queries: the posts, their authors, their comments, and the comments' authors.

<a name="constraining-eager-loads"></a>
### Constraining eager loads

To load only some related models, use `WithQuery`, which takes the relationship's name and a function that adds clauses to the query that loads them. The function receives a builder of the related model. This loads each user's three newest posts, with their comments:

```go
users, err := model.Query[models.User]().
	WithQuery("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.With("comments").Latest("created_at").Limit(3)
	}).
	Get(r)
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
posts, err := model.Query[models.Post]().WithCount("comments").Get(r)
if err != nil {
	return web.Fail(err)
}

for _, post := range posts {
	fmt.Println(post.Title, "has", post.CommentsCount, "comments")
}
```

To count only some comments, use `WithCountQuery`, which takes a function as `WithQuery` does. This counts each post's approved comments:

```go
posts, err := model.Query[models.Post]().
	WithCountQuery("comments", func(q *model.Builder[models.Comment]) *model.Builder[models.Comment] {
		return q.Where("approved", "=", true)
	}).
	Get(r)
```

A count field may be an `*int`, which stays nil until a query counts it. Tag it `json:"comments_count,omitzero"` when a page should leave out a count it didn't load.

<a name="sums-extremes-averages-and-existence"></a>
### Sums, extremes, averages, and existence

Besides counting, you may add up, average, or pick the largest or smallest value of a related model's column, without loading the related models. A list of authors may show each author's total votes across their posts, and when they last published. Give the model a field for each value, tagged with the function, the relationship, and the related model's column:

```go
// models/user.go
type User struct {
	ID int64 `json:"id"`
	// ...

	Posts          []Post     `json:"posts,omitzero" model:"has_many"`
	PostsVotes     int64      `json:"posts_votes" model:"sum=posts.votes"`
	LastPublished  *time.Time `json:"last_published" model:"max=posts.published_at"`
	HasPosts       bool       `json:"has_posts" model:"exists=posts"`
}
```

Then pass the relationship and the column to `WithSum`, `WithAvg`, `WithMin`, or `WithMax`, and the relationships to `WithExists`:

```go
users, err := model.Query[models.User]().
	WithSum("posts", "votes").
	WithMax("posts", "published_at").
	WithExists("posts").
	Get(r)
if err != nil {
	return web.Fail(err)
}

for _, user := range users {
	fmt.Println(user.Name, "has", user.PostsVotes, "votes")
}
```

| Tag | Field | Without related models |
| --- | --- | --- |
| `sum=posts.votes` | An integer or a float | 0 |
| `avg=posts.votes` | A float, usually `*float64` | `nil` |
| `min=posts.votes`, `max=posts.votes` | The column's type, usually a pointer to it | `nil`, or the zero value |
| `exists=posts` | `bool` | `false` |

Each aggregate runs one query, whatever the number of users. A missing field panics with the tag to add. The column may be a [join-row column](#reading-join-row-columns), named with the join table, as in `max=roles.role_user.expires_at` with `WithMax("roles", "role_user.expires_at")`. To aggregate only some of the related rows, such as the votes on published posts, aggregate a [filtered relationship](#filtered-relationships), as in `sum=published_posts.votes`.

<a name="loading-into-models-you-already-have"></a>
### Loading into models you already have

When you already have a model, such as one that a helper returned, `model.Load` loads its relationships. It takes the same names as `With`, including dotted ones:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Load(r, &user, "posts.comments", "profile"); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

`model.LoadMany` loads relationships into a slice of models, with one query per relationship, as `With` does:

```go
err := model.LoadMany(r, users, "posts")
```

Both replace what the relationship fields already hold, and run their queries every time. When some of your models may already hold a relationship, use `model.LoadMissing` or `model.LoadManyMissing` instead. Say a helper prepares a feed of posts with their authors, and some of its callers loaded the authors with `With`. `LoadManyMissing` loads the authors only into the posts that don't hold one yet, and runs no query when every post holds its author:

```go
func withAuthors(ctx context.Context, posts []models.Post) error {
	return model.LoadManyMissing(ctx, posts, "user")
}
```

`model.LoadCount` counts a model's related models, as `WithCount` does in a query. `model.LoadSum`, `LoadAvg`, `LoadMin`, `LoadMax`, and `LoadExists` fill the [aggregate fields](#sums-extremes-averages-and-existence) the same way. This handler shows a user from the route with their number of posts and the posts' total votes:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.LoadCount(r, &user, "posts"); err != nil {
		return web.Fail(err)
	}
	if err := model.LoadSum(r, &user, "posts", "votes"); err != nil {
		return web.Fail(err)
	}

	return web.JSON(user)
}
```

They load into one model. When you read many models, add `WithCount` and the other aggregates to the query instead, which counts them all in one query.

A relationship field that isn't nil holds its relationship. A loaded `belongs_to` or `has_one` relationship without a model is nil too, so these functions query for it again.

<a name="querying-related-models"></a>
## Querying related models

Sometimes you want one model's related models with clauses of their own, such as a post's newest approved comments, or only how many there are. `model.Related` starts a query of them. Its type argument is the related model, and it takes the model and the relationship's name:

```go
post, err := model.FromRoute[models.Post](r, "post")
if err != nil {
	return web.Fail(err)
}

comments, err := model.Related[models.Comment](&post, "comments").
	Where("approved", "=", true).
	Latest("id").
	Limit(10).
	Get(r)
```

The query is a [model query](models.md#retrieving-models) that already keeps only this post's comments, so every clause and read works on it, including `Count`, `Pluck`, and `With`:

```go
approved, err := model.Related[models.Comment](&post, "comments").Where("approved", "=", true).Count(r)
```

`Related` works on each kind of relationship, so `model.Related[models.Tag](&post, "tags")` queries the post's tags through the join table, and `model.Related[models.User](&post, "user").First(r)` reads its author.

The query's own conditions are joined to the post's with `and`. A condition you add with `OrWhere` is joined to the post's with `or`, though, and would match other posts' comments, so group conditions that use `or` with `WhereGroup`.

<a name="filtering-by-related-models"></a>
## Filtering by related models

You may want only the models that have related models, such as the users who have written a post. Pass the relationship to `Has`:

```go
authors, err := model.Query[models.User]().Has("posts").Get(r)
lurkers, err := model.Query[models.User]().DoesntHave("posts").Get(r)
```

To keep the models whose related models match conditions, use `WhereHas`, which takes a function as `WithQuery` does. This finds the users who have written a popular post:

```go
popular, err := model.Query[models.User]().
	WhereHas("posts", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.Where("votes", ">", 100)
	}).
	Get(r)
```

| Method | Keeps the models that have |
| --- | --- |
| `Has("posts")` | At least one post |
| `WhereHas("posts", query)` | At least one post that `query` matches |
| `DoesntHave("posts")` | No posts |
| `WhereDoesntHave("posts", query)` | No post that `query` matches, which includes having no posts |

A dotted name looks through each relationship, so `Has("posts.comments")` keeps the users who have a post with a comment.

<a name="filtering-by-the-number-of-related-models"></a>
### Filtering by the number of related models

Sometimes one related model isn't enough, such as when a leaderboard lists only the users who have written three posts or more. `HasCount` compares the number of related models with a count:

```go
prolific, err := model.Query[models.User]().HasCount("posts", ">=", 3).Get(r)
```

To count only some of the related models, use `WhereHasCount`, which takes a function as `WhereHas` does. This finds the users with at least three posts that have more than 10 votes:

```go
popular, err := model.Query[models.User]().
	WhereHasCount("posts", ">=", 3, func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.Where("votes", ">", 10)
	}).
	Get(r)
```

The operator is `=`, `<>`, `<`, `<=`, `>`, or `>=`. A comparison that zero meets, such as `HasCount("posts", "<", 3)`, keeps the users with no posts too. With a dotted name, the count is of the last relationship's models, so `HasCount("posts.comments", ">=", 5)` keeps the users who have a post with five comments or more.

<a name="creating-related-models"></a>
## Creating related models

When a reader comments on a post, the new comment's `post_id` must hold the post's ID. `model.CreateRelated` sets it for you. It takes the post, the relationship's name, and the comment, then creates the comment as [`model.Create`](models.md#creating-models) does:

```go
type StoreComment struct {
	Body string `json:"body"`
}

func (StoreComment) Rules() validation.Rules {
	return validation.Rules{
		"body": {rule.Required, rule.Max(2000)},
	}
}

func Store(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	var form StoreComment
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	comment := models.Comment{UserID: r.User[models.User]().ID, Body: form.Body}
	if err := model.CreateRelated(r, &post, "comments", &comment); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

Afterward `comment` holds its new ID and `post_id`. A relationship that names its own keys, such as `foreign_key=author_email,local_key=email`, sets those columns instead. `model.CreateRelated` works through `has_one`, `has_many`, and `belongs_to_many` relationships.

A `belongs_to` relationship works the other way, because the foreign key is on the model you're writing. To set a post's author, pass the user to `model.Associate`. It sets the post's `user_id` to the user's ID and puts a copy of the user in the `User` field. Then create or save the post as usual:

```go
user := r.User[models.User]()

post := models.Post{Title: "Release notes"}
model.Associate(&post, "user", user)

if err := model.Create(r, &post); err != nil {
	return web.Fail(err)
}
```

Through a `belongs_to_many` relationship, `model.CreateRelated` inserts the related model and the join row that links it, in one transaction. If the join row fails, the tag doesn't stay either:

```go
tag := models.Tag{Name: "Go"}
if err := model.CreateRelated(r, &post, "tags", &tag); err != nil {
	return web.Fail(err)
}
```

To create several related models at once, pass a slice to `model.CreateManyRelated`. It creates them all in one transaction, or none of them, as [`model.CreateMany`](models.md#creating-many-models) does:

```go
tags := []models.Tag{{Name: "Go"}, {Name: "Laravel"}}
if err := model.CreateManyRelated(r, &post, "tags", tags); err != nil {
	return web.Fail(err)
}
```

Each created model runs its `Creating` [hook](models.md#hooks) and dispatches its `model.Created` [event](models.md#events), as `model.Create` does.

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
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	var form PostTags
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	if _, err := model.Sync(r, &post, "tags", form.TagIDs); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

| Function | What it does |
| --- | --- |
| `model.Attach(ctx, &post, "tags", ids...)` | Inserts a join row for each ID |
| `model.Detach(ctx, &post, "tags", ids...)` | Deletes the join rows of the IDs, and returns how many it deleted |
| `model.Sync(ctx, &post, "tags", ids)` | Links exactly `ids`. It attaches the IDs that aren't linked, and detaches the linked IDs that aren't in `ids`, in a transaction |
| `model.Toggle(ctx, &post, "tags", ids)` | Detaches the IDs in `ids` that are linked, and attaches the others, in a transaction |

Each takes the related models' IDs, of the type of the join table's column. This handler adds one tag to a post, from a route such as `/posts/{post}/tags/{tag}`:

```go
func AddTag(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	tag, err := model.FromRoute[models.Tag](r, "tag")
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Attach(r, &post, "tags", tag.ID); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

Removing it is the same, with `model.Detach(r, &post, "tags", tag.ID)`.

`Attach` inserts a row even when the tag is already linked, which fails on the join table's unique index, so use `Sync` when some of the tags may be linked already. To detach every tag, sync an empty list.

`Sync` and `Toggle` return a `model.Changes`, with the IDs they `Attached` and `Detached`:

```go
changes, err := model.Sync(r, &post, "tags", form.TagIDs)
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
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	var form GrantRole
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	err = model.AttachWith(r, &user, "roles", map[int64]db.Values{
		form.RoleID: {"level": form.Level},
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`SyncWith` sets each ID's values on the join rows it inserts, and on the rows it keeps, so a form that sends every role with its level both links the roles and updates their levels. It returns a `model.Changes`, as `Sync` does. Here `owner` and `editor` are `models.Role` values:

```go
changes, err := model.SyncWith(r, &user, "roles", map[int64]db.Values{
	owner.ID:  {"level": "owner"},
	editor.ID: {"level": "member"},
})
```

To change the columns of one join row, pass the related model's ID and the values to `model.UpdateJoinRow`. A user who isn't linked to the role is left as they are:

```go
err := model.UpdateJoinRow(r, &user, "roles", owner.ID, db.Values{"level": "member"})
```

The values may name any column of the join table. To have Laravel set a join row's `created_at` and `updated_at`, declare them on the relationship's join row, as [reading join-row columns](#reading-join-row-columns) shows.

<a name="reading-join-row-columns"></a>
## Reading join-row columns

Once a join row holds a user's level, the admin page wants to show each role with it. To read join-row columns with the related models, declare a struct with a field for each column you use, and an element type that embeds the related model and holds the join row in a field tagged `model:"join"`:

```go
// models/role.go
package models

import "time"

type Role struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Membership is a row of role_user: a user's level in a role.
type Membership struct {
	Level     string    `json:"level"`
	CreatedAt time.Time `json:"created_at"`
}

// UserRole is one of a user's roles, with its row of role_user.
type UserRole struct {
	Role
	Join Membership `json:"join" model:"join"`
}
```

The join row's fields map to columns as a model's do, so `CreatedAt` reads `created_at`. List only the columns you need. The key columns, `user_id` and `role_id`, may be fields too.

As on a model, `CreatedAt` and `UpdatedAt` fields turn on timestamps. The relationship's writes set both columns when they insert a join row, and `updated_at` when they change one, unless you pass a value for the column. A relationship whose field holds plain `[]Role` declares no join row, so its writes leave these columns alone.

Then give the relationship field the element type. The relationship still reads the `Role` table, with `role_user` as its join table:

```go
// models/user.go
type User struct {
	ID int64 `json:"id"`
	// ...

	Roles []UserRole `json:"roles,omitzero" model:"belongs_to_many"`
}
```

Loading the relationship reads each role's join row with it. A `UserRole` reads like a `Role`, because it embeds one, and holds its row in `Join`:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.Query[models.User]().With("roles").Find(r, r.PathValue("user"))
	if err != nil {
		return web.Fail(err)
	}

	for _, role := range user.Roles {
		fmt.Println(role.Name, "as", role.Join.Level)
	}

	// {"id":1,...,"roles":[{"id":2,"name":"admin","join":{"level":"owner","created_at":"..."}}]}
	return web.JSON(user)
}
```

To pass a role to a function that takes a `models.Role`, or to a write such as `model.Update`, pass `role.Role`.

To read one user's roles with their join rows without loading them into the user, such as a page of them, pass the element type to `model.Related`. This works on every `belongs_to_many` relationship, including one whose field holds plain `[]Role`, so a relationship that only some pages need join rows for can stay plain:

```go
roles, err := model.Related[models.UserRole](&user, "roles").
	OrderBy("name").
	Paginate(r, r.Page(15))
```

The query is a model query of roles, so `Get`, `First`, `Find`, the paginators, and `ChunkByID` return `UserRole` values. You may still read plain roles with `model.Related[models.Role]`.

<a name="filtering-and-ordering-by-join-row-columns"></a>
### Filtering and ordering by join-row columns

A query of a `belongs_to_many` relationship joins the join table, so its columns work in clauses when you name them with the table, as in `role_user.level`. That's true of `model.Related`, of the function you pass to `WithQuery` and `WithCountQuery`, and of the one you pass to `WhereHas`. This loads each user's owner roles, newest first:

```go
users, err := model.Query[models.User]().
	WithQuery("roles", func(q *model.Builder[models.UserRole]) *model.Builder[models.UserRole] {
		return q.Where("role_user.level", "=", "owner").Latest("role_user.created_at")
	}).
	Get(r)
```

To check one user's level without loading their roles, such as in a policy, filter the relationship's query:

```go
isOwner, err := model.Related[models.Role](&user, "roles").
	Where("name", "=", "billing").
	Where("role_user.level", "=", "owner").
	Exists(r)
```

And to find the users who own any role, filter `WhereHas` by the join table's column:

```go
owners, err := model.Query[models.User]().
	WhereHas("roles", func(q *model.Builder[models.Role]) *model.Builder[models.Role] {
		return q.Where("role_user.level", "=", "owner")
	}).
	Get(r)
```

A column without a table is the related model's, and Laravel checks it against the model's fields. A column of the join table isn't checked, so a misspelled one fails in the database.

<a name="polymorphic-relationships"></a>
## Polymorphic relationships

Sometimes one kind of model belongs to more than one kind of parent. Say your application lets users comment on both blog posts and videos. Rather than a `comments` table for each, a polymorphic relationship keeps every comment in one table, and each row says which kind of model it belongs to and which one.

The `comments` table holds a type column and a key column for the parent. The schema builder's `Morphs` adds both, with an index on the pair:

```go
// database/migrations/2026_11_13_090000_create_comments_table.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createCommentsTable(ctx context.Context) error {
	return db.Schema(ctx).Create(ctx, "comments", func(table *db.Blueprint) {
		table.ID()
		table.Text("body")
		table.Morphs("commentable")
		table.Timestamps()
	})
}
```

`Morphs("commentable")` adds `commentable_type`, a string, and `commentable_id`, a big integer. Use `UUIDMorphs` or `ULIDMorphs` when the parents have UUID or ULID keys, and the `Nullable` forms when a row may belong to nothing.

<a name="declaring-polymorphic-relationships"></a>
### Declaring polymorphic relationships

A comment's parent may be a post or a video, so its relationship field holds an interface that both of them implement. Declare the interface beside the model, give it an unexported method, and tag the field `model:"morph_to"`:

```go
// models/comment.go
package models

import "time"

// Commentable is a model that users comment on: a *Post or a *Video.
type Commentable interface{ commentable() }

type Comment struct {
	ID              int64     `json:"id"`
	Body            string    `json:"body"`
	CommentableType string    `json:"commentable_type"`
	CommentableID   int64     `json:"commentable_id"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	Commentable Commentable `json:"commentable,omitzero" model:"morph_to"`
}
```

Then give each parent the interface's method, so the compiler knows which models a comment may belong to:

```go
// models/post.go
func (*Post) commentable() {}
```

```go
// models/video.go
func (*Video) commentable() {}
```

A `morph_to` field reads the two columns named after it, so `Commentable` reads `commentable_type` and `commentable_id`. When those columns are nullable, make both fields pointers, `*string` and `*int64`.

The type column stores each model's morph name. A model's morph name is its type's name in snake case, so `Post` stores `post` and `BlogPost` stores `blog_post`. To store another name, such as one that rows already hold, give the model a `MorphName` method:

```go
func (Video) MorphName() string { return "clip" }
```

Renaming a type changes its morph name, so a model that rows already refer to keeps its old name with `MorphName`.

Go can't list the types that implement an interface, so you list the models a type column may name in `Morphs`, in `bootstrap/app.go`. Each `morph_to` relationship reads the ones that implement its interface:

```go
// bootstrap/app.go
return laravel.Options{
	// ...
	Morphs: []any{models.Post{}, models.Video{}},
}
```

Reading a row whose type column holds any other name fails, and two models that implement one interface can't share a morph name.

Then declare the other side on each parent. A `morph_many` field names the `morph_to` relationship that points back, with `name`:

```go
// models/post.go
type Post struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`

	Comments []Comment `json:"comments,omitzero" model:"morph_many,name=commentable"`
	Image    *Image    `json:"image,omitzero" model:"morph_one,name=imageable"`
}
```

`morph_one` works the same way for a parent with at most one related row, such as a post's cover image. Here `Image` has `ImageableType` and `ImageableID` columns and a `morph_to` field, `Imageable`, as `Comment` has `Commentable`.

`morph_many` and `morph_one` read like `has_many` and `has_one`, so `With`, `Has`, `WhereHas`, `WithCount`, `model.Related`, and `model.CreateRelated` take them. They read only the rows whose type column holds the parent's morph name, so a video's comments never show up under the post with the same ID.

<a name="loading-polymorphic-relationships"></a>
### Loading polymorphic relationships

Load a `morph_to` relationship with `With`, like any other. The field holds a pointer to the parent, so switch on its type to reach the model:

```go
func Index(r *web.Request) *web.Response {
	comments, err := model.Query[models.Comment]().
		With("commentable").
		Latest("created_at").
		Limit(50).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	for _, comment := range comments {
		switch parent := comment.Commentable.(type) {
		case *models.Post:
			fmt.Println(comment.Body, "on", parent.Title)
		case *models.Video:
			fmt.Println(comment.Body, "on", parent.Name)
		}
	}

	return web.JSON(comments)
}
```

The load runs one query for each type the comments refer to, so 50 comments on posts and videos take three queries. A comment whose parent is gone loads a nil `Commentable`.

Each parent has relationships of its own. To load them, pass `WithQuery` a function for each model whose relationships you need. Each function runs on that model's query only:

```go
comments, err := model.Query[models.Comment]().
	WithQuery("commentable", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.With("user")
	}).
	WithQuery("commentable", func(q *model.Builder[models.Video]) *model.Builder[models.Video] {
		return q.With("channel", "tags")
	}).
	Get(r)
```

A dotted name can't go past a `morph_to` relationship, because each parent's type has different relationships, so `With("commentable.user")` panics and points to `WithQuery`. `model.Load` and `model.LoadMissing` take `morph_to` relationships too. A `morph_to` relationship refers to one model, so it has no count. Filter with `Has` instead.

<a name="filtering-polymorphic-relationships"></a>
### Filtering by the model a relationship refers to

`Has("commentable")` keeps the comments whose parent exists, and `DoesntHave("commentable")` keeps the rest. To filter by the parent's columns, pass `WhereHas` a function of one model's builder. It keeps only the comments on that kind of model, so this skips every comment on a video:

```go
aboutGo, err := model.Query[models.Comment]().
	WhereHas("commentable", func(q *model.Builder[models.Post]) *model.Builder[models.Post] {
		return q.Where("title", "like", "%Go%")
	}).
	Get(r)
```

To find the comments of one model you already have, query from its side, with `model.Related[models.Comment](&post, "comments")`. To filter by type without a model, compare the type column with `model.MorphName`, which returns a model's morph name:

```go
onVideos, err := model.Query[models.Comment]().
	Where("commentable_type", "=", model.MorphName[models.Video]()).
	Get(r)
```

<a name="writing-polymorphic-relationships"></a>
### Writing polymorphic relationships

Creating a comment through its parent's relationship sets both columns:

```go
comment := models.Comment{Body: form.Body}
if err := model.CreateRelated(r, &post, "comments", &comment); err != nil {
	return web.Fail(err)
}
```

To set the parent directly, pass any model that implements the interface to `model.Associate`. It sets the type and key columns, and puts a copy of the parent in the field, so reading `comment.Commentable` runs no query:

```go
comment := models.Comment{Body: "Great video!"}
model.Associate(&comment, "commentable", &video)

if err := model.Create(r, &comment); err != nil {
	return web.Fail(err)
}
```

To move a comment to another parent, associate the new one and save the comment, with `model.Save(r, &comment)`.

When a form names the parent, such as an image's owner picked from a list, take the type and key as fields and find the model with `model.FindMorph`. Its type argument is the `morph_to` relationship's interface, and it finds only the models in `Morphs` that implement it:

```go
type ImageOwner struct {
	ImageableType string `json:"imageable_type"`
	ImageableID   int64  `json:"imageable_id"`
}

func (ImageOwner) Rules() validation.Rules {
	return validation.Rules{
		"imageable_type": {rule.Required, rule.In("post", "user")},
		"imageable_id":   {rule.Required},
	}
}

func UpdateOwner(r *web.Request) *web.Response {
	image, err := model.FromRoute[models.Image](r, "image")
	if err != nil {
		return web.Fail(err)
	}

	var form ImageOwner
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	owner, err := model.FindMorph[models.Imageable](r, form.ImageableType, form.ImageableID)
	if err != nil {
		return web.Fail(err)
	}

	model.Associate(&image, "imageable", owner)
	if err := model.Save(r, &image); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`FindMorph` returns a `*db.NotFoundError`, which responds with a 404, when no row of that model has the key, or when the type names none of the interface's models.

<a name="many-to-many-polymorphic-relationships"></a>
### Many-to-many polymorphic relationships

Tags are a common use of a polymorphic many-to-many relationship. A post has many tags and a video has many tags, and each tag belongs to many posts and many videos. One `taggables` join table holds every link, with the tag's key and the type and key of the model it tags:

```go
func createTaggablesTable(ctx context.Context) error {
	return db.Schema(ctx).Create(ctx, "taggables", func(table *db.Blueprint) {
		table.ForeignID("tag_id").Constrained().CascadeOnDelete()
		table.Morphs("taggable")

		table.Unique("tag_id", "taggable_type", "taggable_id")
	})
}
```

Each model that can be tagged declares a `morph_to_many` relationship, and the tag declares one `morphed_by_many` relationship for each type it tags. `name` is the prefix of the join table's type and key columns:

```go
// models/post.go
Tags []Tag `json:"tags,omitzero" model:"morph_to_many,name=taggable"`
```

```go
// models/tag.go
type Tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`

	Posts  []Post  `json:"posts,omitzero" model:"morphed_by_many,name=taggable"`
	Videos []Video `json:"videos,omitzero" model:"morphed_by_many,name=taggable"`
}
```

The join table is `name` made plural, `taggables`, and the tag's column is the tag model's name followed by `_id`, `tag_id`. Name others with `table`, and with `related_column` on `morph_to_many` or `parent_column` on `morphed_by_many`. Each side names its model types, so these relationships need no interface and no `Morphs`.

These relationships work as [`belongs_to_many`](#belongs-to-many) does, including an element type that [holds the join row](#reading-join-row-columns), and read only the join rows that hold the model's morph name. `model.Attach`, `Detach`, `Sync`, `Toggle`, `UpdateJoinRow`, and `CreateRelated` write the `taggable_type` column for you, so syncing a video's tags never touches a post's:

```go
if _, err := model.Sync(r, &post, "tags", form.TagIDs); err != nil {
	return web.Fail(err)
}
```

<a name="relationships-in-json"></a>
## Relationships in JSON

A loaded relationship encodes under its field's `json` name, so a page gets the related models without a response struct of its own. With `omitzero` in the tag, an unloaded relationship is left out, because it's nil, and a page gets only what you loaded. A loaded relationship with no models encodes as `[]`:

```go
func Show(r *web.Request) *web.Response {
	user, err := model.Query[models.User]().With("posts").Find(r, r.PathValue("user"))
	if err != nil {
		return web.Fail(err)
	}

	// {"id":1,"name":"Taylor",...,"posts":[]}
	return web.JSON(user)
}
```

A loaded `belongs_to` or `has_one` relationship whose model is missing is nil too, so `omitzero` leaves it out as well. Without `omitzero`, every unloaded relationship encodes as `null`.

A loaded `morph_to` relationship encodes as the model it holds, with no tag. The row's type column, such as `"commentable_type":"post"`, says which model it is:

```json
{"id":4,"body":"Great video!","commentable_type":"clip","commentable_id":1,"commentable":{"id":1,"name":"Intro"}}
```
