# Database: query builder

- [Introduction](#introduction)
- [Running queries](#running-queries)
    - [Retrieving rows](#retrieving-rows)
    - [Aggregates](#aggregates)
    - [Chunking and streaming](#chunking-and-streaming)
- [Select statements](#select-statements)
- [Conditions](#conditions)
    - [Comparing columns and values](#comparing-columns-and-values)
    - [Combining conditions](#combining-conditions)
    - [Lists, nulls, and ranges](#lists-nulls-and-ranges)
    - [Subqueries and exists](#subqueries-and-exists)
    - [JSON columns](#json-columns)
    - [Dates](#dates)
    - [Full-text search](#full-text-search)
    - [Vector similarity](#vector-similarity)
- [Ordering, grouping, limit, and offset](#ordering-grouping-limit-and-offset)
    - [Limiting each group](#limiting-each-group)
- [Conditional clauses](#conditional-clauses)
- [Joins](#joins)
- [Unions](#unions)
- [Raw expressions](#raw-expressions)
- [Inserts](#inserts)
    - [Upserts](#upserts)
- [Updates](#updates)
- [Deletes](#deletes)
- [Transactions](#transactions)
    - [Pessimistic locking](#pessimistic-locking)
- [Debugging](#debugging)

<a name="introduction"></a>
## Introduction

Most of an application's database work is reading and writing rows: listing the newest posts, counting a user's orders, marking a batch of records as archived. The query builder lets you write those queries as Go method calls and scan the rows into your own structs. Laravel writes the SQL for your database, binds every value as a parameter, and runs it. The same query works on PostgreSQL, MySQL, MariaDB, and SQLite, on the same connection and in the same transactions as [raw queries](database.md#running-queries). [Models](models.md) build on it.

Start a query with `db.Table`, add clauses, and finish with a method that runs it. This handler lists the ten most popular published posts:

```go
// handlers/posts/posts.go
package posts

import (
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/web"
)

type Post struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Title       string     `json:"title"`
	Votes       int64      `json:"votes"`
	PublishedAt *time.Time `json:"published_at"`
}

func Index(r *web.Request) *web.Response {
	var posts []Post
	err := db.Table("posts").
		Where("votes", ">", 100).
		WhereNotNull("published_at").
		OrderByDesc("votes").
		Limit(10).
		Get(r, &posts)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

`Get` scans the rows into the slice you pass, by column name, as [Mapping rows to structs](database.md#mapping-rows-to-structs) describes.

A query is an ordinary Go value. Each clause method returns a new query and leaves the one you called it on as it was, so you may keep a query, pass it to a function, and run it more than once. Nothing reaches the database until you call a method that takes a context, such as `Get`, `Count`, or `Update`. The query runs on the database that context carries, such as the request in a handler, or the transaction it's in:

```go
published := db.Table("posts").WhereNotNull("published_at")

total, err := published.Count(ctx)
if err != nil {
	return err
}

var posts []Post
err = published.OrderByDesc("votes").Limit(20).Get(ctx, &posts)
```

To run a query on a `*db.DB` of your own, such as one that `db.Open` returned, call `On(conn)` before you run it.

The examples on the rest of this page use `ctx` for a context that carries the application, such as `r` in a handler, and the `Post` struct above. Examples that name `db.Values` or `*db.Query` import `github.com/laravel/go-framework/db`.

<a name="running-queries"></a>
## Running queries

<a name="retrieving-rows"></a>
### Retrieving rows

These methods run a select and scan what it returns. Each takes a pointer to scan into: a slice for every row, and a struct or a single value for one:

| Method | Scans |
| --- | --- |
| `Get(ctx, &rows)` | Every row, into a slice |
| `First(ctx, &row)` | The first row. No row is a `*db.NotFoundError` |
| `Find(ctx, &row, id)` | The row whose `id` column equals `id`. No row is a `*db.NotFoundError` |
| `Sole(ctx, &row)` | The only matching row. No row is a `*db.NotFoundError`, and several are a `*db.MultipleRowsError` |
| `Value(ctx, column, &value)` | One column of the first row. No row is a `*db.NotFoundError` |
| `Pluck(ctx, column, &values)` | One column of every row, into a slice |

A `*db.NotFoundError` responds with a `404`, so a handler that shows one record passes the error to `web.Fail` and needs no check of its own:

```go
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("post")
	if err != nil {
		return web.Fail(err)
	}

	var post Post
	if err := db.Table("posts").Find(r.Context(), &post, id); err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

Pass `Find` an integer from `r.PathInt`, not the string from `r.PathValue`. PostgreSQL refuses a string such as `hello` for an integer column, and the request fails with a `500` instead of a `404`.

`Value` and `Pluck` read one column:

```go
var email string
err := db.Table("users").Where("name", "=", "Taylor").Value(ctx, "email", &email)

var titles []string
err = db.Table("posts").Where("featured", "=", true).OrderBy("title").Pluck(ctx, "title", &titles)
```

To read a column that may be `NULL` with `Value`, pass a pointer to a pointer, such as a `**string`, which is `nil` for `NULL`.

`Exists` reports whether any row matches:

```go
exists, err := db.Table("users").Where("email", "=", "taylor@laravel.com").Exists(ctx)
```

<a name="aggregates"></a>
### Aggregates

`Count` returns how many rows match. `Sum`, `Min`, `Max`, and `Avg` scan a column's aggregate into the value you pass:

```go
users, err := db.Table("users").Count(ctx)

var votes int64
err = db.Table("posts").Where("user_id", "=", 42).Sum(ctx, "votes", &votes)

var average float64
err = db.Table("posts").Avg(ctx, "votes", &average)
```

`Sum` is `0` when no row matches. `Min`, `Max`, and `Avg` are `NULL` then, so when no row may match, pass a pointer to a pointer:

```go
var highest *int64
err := db.Table("posts").Where("user_id", "=", 42).Max(ctx, "votes", &highest)
```

`CountDistinct` counts the different values a column holds, such as how many customers placed this month's orders. It leaves out `NULL`:

```go
buyers, err := db.Table("orders").WhereMonth("created_at", "=", 11).CountDistinct(ctx, "user_id")
```

<a name="chunking-and-streaming"></a>
### Chunking and streaming

When you need to work through thousands of rows, you don't want them all in memory at once. `ChunkByID` returns an iterator over pages of rows, ordered by an integer key column. Each page starts after the last key of the page before, so the loop may update or delete the rows it reads. Give the row type in brackets:

```go
type User struct {
	ID    int64
	Email string
}

inactive := db.Table("users").Where("active", "=", false)

for users, err := range inactive.ChunkByID[User](ctx, 100, "id") {
	if err != nil {
		return err
	}

	ids := make([]int64, len(users))
	for i, user := range users {
		ids[i] = user.ID
	}

	if _, err := db.Table("users").WhereIn("id", ids).Update(ctx, db.Values{"archived": true}); err != nil {
		return err
	}
}
```

The query must read the key column, and the row type needs a field for it. `ChunkByID` orders the rows by the key itself, in place of any order the query has.

`LazyByID` takes the same arguments and hands you one row at a time, while it still reads a page per query:

```go
for user, err := range db.Table("users").LazyByID[User](ctx, 500, "id") {
	if err != nil {
		return err
	}

	fmt.Println(user.ID, user.Email)
}
```

<a name="select-statements"></a>
## Select statements

Without `Select`, a query reads every column. `Select` names the columns, each with an optional alias, and each call adds to the list. `Distinct` reads each distinct row once:

```go
var authors []struct {
	ID     int64
	Author string
}
err := db.Table("users").Select("id", "users.name as author").Get(ctx, &authors)

var roles []string
err = db.Table("users").Distinct().Pluck(ctx, "role", &roles)
```

Laravel quotes every table and column name, so `Select("count(*)")` reads a column named `count(*)`. Write an expression with `SelectRaw` instead:

```go
var totals []struct {
	UserID        int64
	LifetimeTotal int64
}
err := db.Table("orders").Select("user_id").SelectRaw("sum(total) as lifetime_total").GroupBy("user_id").Get(ctx, &totals)
```

> [!WARNING]
> Quoting stops SQL injection, but a column name from a request can still read data it shouldn't. Ordering by `password`, for example, reveals the order of everyone's password hashes. Check request input against a list of allowed columns before you use it as a name.

<a name="conditions"></a>
## Conditions

<a name="comparing-columns-and-values"></a>
### Comparing columns and values

`Where` keeps the rows where a column compares with a value. It takes the column, an operator, and the value:

```go
db.Table("users").Where("votes", ">=", 100)
db.Table("users").Where("role", "<>", "admin")
db.Table("users").Where("name", "like", "T%")
```

The operators are `=`, `<>`, `!=`, `<`, `<=`, `>`, `>=`, `like`, and `not like`. A query with any other operator fails with an error when it runs, so an operator from a variable can't inject SQL. `like` ignores case on MySQL and SQLite, but not on PostgreSQL, where `T%` doesn't match `taylor`.

Comparing with `nil` checks for `NULL`: `Where("deleted_at", "=", nil)` is `is null`, and `"<>"` with `nil` is `is not null`.

The value is always a bound parameter, so a string there is never a column. To compare two columns, use `WhereColumn`:

```go
db.Table("posts").WhereColumn("updated_at", ">", "created_at")
```

<a name="combining-conditions"></a>
### Combining conditions

Each `Where` adds a condition joined with `and`, and `OrWhere` joins one with `or`. They group the way SQL does, where `and` comes before `or`, so `Where(a).OrWhere(b).Where(c)` means `a or (b and c)`. To group conditions yourself, pass a function to `WhereGroup`. It adds the conditions that the function adds, in parentheses:

```go
posts := db.Table("posts").
	WhereNotNull("published_at").
	WhereGroup(func(q *db.Query) *db.Query {
		return q.Where("featured", "=", true).OrWhere("votes", ">=", 50)
	})
```

```sql
select * from "posts" where "published_at" is not null and ("featured" = $1 or "votes" >= $2)
```

`OrWhereGroup` joins its group with `or`. Group every `OrWhere` this way when other conditions sit beside it. A filter that a shared function adds later then still applies to every row.

<a name="lists-nulls-and-ranges"></a>
### Lists, nulls, and ranges

`WhereIn` takes a slice, and binds one value per item. An empty slice matches no rows. `WhereNotIn` keeps the rows whose value isn't in the slice, and an empty slice matches every row:

```go
db.Table("users").WhereIn("id", []int64{3, 7, 42})
db.Table("posts").WhereNotIn("status", []string{"draft", "archived"})
```

`WhereNull` and `WhereNotNull` check for `NULL`:

```go
db.Table("users").WhereNotNull("email_verified_at")
```

`WhereBetween` keeps the rows whose value is in a range, including both ends:

```go
db.Table("users").WhereBetween("votes", 1, 100)
```

<a name="subqueries-and-exists"></a>
### Subqueries and exists

A query works as the list in `WhereIn` and `WhereNotIn`, and as the value in `Where`. Build it with `Table` and leave off the method that runs it:

```go
following := db.Table("follows").Select("followed_id").Where("follower_id", "=", 42)

var feed []Post
err := db.Table("posts").WhereIn("user_id", following).Latest("created_at").Get(ctx, &feed)
```

```go
largest := db.Table("orders").SelectRaw("max(total)")

db.Table("orders").Where("total", "=", largest)
```

To keep the rows for which another table has a matching row, write `exists` with `WhereRaw`:

```go
db.Table("users").WhereRaw("exists (select 1 from orders where orders.user_id = users.id)")
```

<a name="json-columns"></a>
### JSON columns

A JSON column holds a document, such as a user's preferences. To read inside it, write `->` between the column and each key, and `[n]` for an array's element. A column with a path works in `Where`, `WhereIn`, `WhereNull`, `Select`, `OrderBy`, `GroupBy`, and the aggregates:

```go
db.Table("users").Where("options->language", "=", "en")
db.Table("users").Where("options->languages[0]", "=", "en")
db.Table("users").Where("options->notifications->mentions", "=", true)
```

Compare with the type the document holds: a number for a JSON number, and a string for a JSON string. On SQLite, `Where("options->size", "=", "3")` doesn't match `{"size": 3}`. A key may hold letters, digits, `_`, and `-`.

`WhereJSONContains` keeps the rows whose array holds a value, or every value of a slice. `WhereJSONDoesntContain` keeps the others, including rows without the path. `WhereJSONLength` compares an array's length:

```go
db.Table("users").WhereJSONContains("options->languages", "en")
db.Table("users").WhereJSONContains("options->languages", []string{"en", "de"})
db.Table("users").WhereJSONDoesntContain("roles", "admin")
db.Table("users").WhereJSONLength("options->languages", ">", 1)
```

A selected path scans into a `string` when it holds text. Give it an alias to scan it into a struct field:

```go
var users []struct {
	Name     string
	Language string
}
err := db.Table("users").Select("name", "options->language as language").Get(ctx, &users)
```

To [update](#updates) one key of a document and keep the others, name the path in the update's values.

<a name="dates"></a>
### Dates

Reports often filter by part of a timestamp, such as the orders placed on one day or in one month. `WhereDate`, `WhereTime`, `WhereYear`, `WhereMonth`, and `WhereDay` compare that part of a date and time column:

```go
db.Table("orders").WhereDate("created_at", "=", "2026-10-31")
db.Table("orders").WhereDate("created_at", "=", time.Now())
db.Table("orders").WhereTime("created_at", ">=", "17:00:00")
db.Table("orders").WhereYear("created_at", "=", 2026)
db.Table("orders").WhereMonth("created_at", "=", 10)
db.Table("orders").WhereDay("created_at", "<=", 15)
```

`WhereDate` and `WhereTime` take text, or a `time.Time`, which compares by its date or time of day in its own location. Laravel stores times in UTC, so a time in another location compares by a date the column may not hold. Convert it with `.UTC()` first when you mean the stored date.

These clauses wrap the column in a function, so the database can't use an index on it. On a large table, compare the column with a range instead, such as `WhereBetween("created_at", start, end)`.

<a name="full-text-search"></a>
### Full-text search

A `like` condition gets slow on large text columns and can't rank what it finds. For a search box over articles or posts, use a full-text search instead. It matches rows whose columns hold the search terms as words, not as an exact substring. Describe the search with a `db.FullText`, then pass it to `WhereFullText` to keep the matching rows, and to `OrderByRelevance` to put the best matches first:

```go
func Search(r *web.Request) *web.Response {
	search := db.FullText{Columns: []string{"title", "body"}, Terms: r.Query("q")}

	var articles []Article
	err := db.Table("articles").
		WhereFullText(search).
		OrderByRelevance(search).
		Limit(10).
		Get(r.Context(), &articles)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(articles)
}
```

Full-text search runs on PostgreSQL, MySQL, and MariaDB. The columns need a full-text index on exactly the searched columns. Create it in a migration with [`table.FullText`](schema.md#creating-indexes), such as `table.FullText("title", "body")`.

`Mode` changes how the database reads the terms:

| Mode | Database | Terms |
| --- | --- | --- |
| `db.NaturalLanguage` | Every database | Words to find. The default |
| `db.WebSearch` | PostgreSQL | Search engine syntax: quotes for a phrase, `or`, and `-` to leave out a word |
| `db.Phrase` | PostgreSQL | The words next to each other, in order |
| `db.Boolean` | MySQL and MariaDB | `+` before a required word, `-` before one to leave out, and `*` after a prefix |
| `db.Expanded` | MySQL and MariaDB | The terms, plus words from the best matches |

A search in another database's mode fails when it runs. PostgreSQL finds forms of a word, so "running" finds "run", and `Language` sets its text search configuration, `english` unless you set one. MySQL and MariaDB don't, so search for `run*` in `db.Boolean` mode to match word beginnings.

> [!WARNING]
> `db.Boolean` mode fails with a syntax error on ordinary input such as `taylor@example.com` or `C++`. Use it only for terms your application writes. For text from a search box, use the default mode, or `db.WebSearch` on PostgreSQL.

MySQL and MariaDB can't search rows that aren't committed yet, so a test that inserts rows in its own transaction finds nothing. Seed those rows outside the test's transaction.

<a name="vector-similarity"></a>
### Vector similarity

A full-text search finds the words you typed, so a search for "car" misses a document about automobiles. Vector search finds rows by meaning instead. You store an embedding for each row, the list of numbers an AI model returns for a piece of text, and then look for the rows whose embeddings are closest to the embedding of the search. Vector search runs on PostgreSQL with the [pgvector](https://github.com/pgvector/pgvector) extension, and on MariaDB 11.7 or later. Create the column with [`table.Vector`](schema.md#vector-columns).

Store an embedding as a `db.Vector`, which is a `[]float32`:

```go
// The embedding your AI provider returns for the document's text...
embedding := []float32{0.12, -0.53, 0.88}

err := db.Table("documents").Insert(r.Context(), db.Values{
	"title":     "Napa Valley wineries",
	"embedding": db.Vector(embedding),
})
```

`WhereVectorSimilarTo(column, embedding, minSimilarity)` keeps the rows whose similarity to the embedding is at least `minSimilarity`, and puts the most similar first. Similarity runs from 0 to 1, where 1 means the same meaning, and 0.4 is a reasonable start for embeddings of text. A stored embedding reads back into a `db.Vector` field:

```go
type Document struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Embedding db.Vector `json:"-"`
}

func Search(r *web.Request) *web.Response {
	// The embedding your AI provider returns for the search box's text...
	embedding := []float32{0.12, -0.53, 0.88}

	var documents []Document
	err := db.Table("documents").
		WhereVectorSimilarTo("embedding", embedding, 0.4).
		Limit(10).
		Get(r.Context(), &documents)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(documents)
}
```

To find the closest rows however similar they are, use `OrderByVectorDistance` with a limit. This handler lists the five documents nearest to the one a reader is viewing:

```go
func Related(r *web.Request) *web.Response {
	id, err := r.PathInt("document")
	if err != nil {
		return web.Fail(err)
	}

	var document Document
	if err := db.Table("documents").Find(r.Context(), &document, id); err != nil {
		return web.Fail(err)
	}

	var related []Document
	err = db.Table("documents").
		Where("id", "<>", document.ID).
		OrderByVectorDistance("embedding", document.Embedding).
		Limit(5).
		Get(r.Context(), &related)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(related)
}
```

The embedding you search with must have as many dimensions as the column. Vector search on MySQL or SQLite fails when the query runs.

<a name="ordering-grouping-limit-and-offset"></a>
## Ordering, grouping, limit, and offset

`OrderBy` sorts by a column, smallest first, and `OrderByDesc` sorts largest first. Each call sorts the rows that the calls before it leave tied:

```go
db.Table("users").OrderByDesc("created_at").OrderBy("name")
```

`Latest` and `Oldest` sort by a date column, newest or oldest first, which covers most feeds and activity logs:

```go
db.Table("logins").Latest("created_at").Limit(10)
```

Sort by columns that can't be `NULL`, such as `created_at`, because databases don't agree on where `NULL` goes. To sort posts by a nullable `published_at`, add `WhereNotNull("published_at")` to leave out the drafts.

To sort by an expression, such as ticket statuses in the order your support team works through them, use `OrderByRaw`:

```go
db.Table("tickets").
	OrderByRaw("case status when 'escalated' then 0 when 'open' then 1 else 2 end").
	OrderBy("id")
```

`GroupBy` groups rows. `HavingRaw` keeps the groups that meet a condition, written with the aggregate. This query finds the authors of more than ten posts:

```go
var authors []struct {
	UserID int64
	Posts  int64
}
err := db.Table("posts").
	Select("user_id").
	SelectRaw("count(*) as posts").
	GroupBy("user_id").
	HavingRaw("count(*) > ?", 10).
	Get(ctx, &authors)
```

`Limit` and `Offset` limit and skip rows. To show the third page of fifteen users:

```go
db.Table("users").OrderBy("id").Limit(15).Offset(30)
```

To show a list a page at a time, with links to the other pages, [paginate](pagination.md) the query instead. `Paginate` reads the page that the request asks for and counts the pages for you.

<a name="limiting-each-group"></a>
### Limiting each group

A page that lists posts often shows each post's newest comments. `Limit` counts all the rows together, so `Limit(3)` would give you three comments in all. `LimitPer` applies the limit, and any offset, to each group of rows with the same value in a column instead. This query reads the three newest comments of each post in one query:

```go
type Comment struct {
	ID     int64  `json:"id"`
	PostID int64  `json:"post_id"`
	Body   string `json:"body"`
}

func NewestComments(ctx context.Context, postIDs []int64) ([]Comment, error) {
	var comments []Comment
	err := db.Table("comments").
		WhereIn("post_id", postIDs).
		Latest("created_at").
		Limit(3).
		LimitPer("post_id").
		Get(ctx, &comments)

	return comments, err
}
```

Each group's rows follow the query's order. When you load comments through a model relationship, a [constrained eager load](model-relationships.md#constraining-eager-loads) with a limit does this for you.

<a name="conditional-clauses"></a>
## Conditional clauses

Sometimes a clause should apply only in some cases, such as a filter for a field the request may leave out. `When` applies a function's clauses only when its condition is true. This handler searches posts by any of the filters in the query string:

```go
func Search(r *web.Request) *web.Response {
	title := r.Query("title")
	author := r.Int("author")

	var posts []Post
	err := db.Table("posts").
		When(title != "", func(q *db.Query) *db.Query {
			return q.Where("title", "like", "%"+title+"%")
		}).
		When(author != 0, func(q *db.Query) *db.Query {
			return q.Where("user_id", "=", author)
		}).
		Latest("created_at").
		Get(r.Context(), &posts)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

`When` returns the query unchanged when the condition is false, so the search with no filters lists every post.

When several queries share the same clauses, move the clauses into a function that takes a `*db.Query` and returns one:

```go
func published(q *db.Query) *db.Query {
	return q.Where("status", "=", "published").WhereNotNull("published_at")
}

var posts []Post
err := published(db.Table("posts")).Latest("published_at").Limit(10).Get(ctx, &posts)

count, err := published(db.Table("posts")).Where("user_id", "=", 42).Count(ctx)
```

<a name="joins"></a>
## Joins

`Join` adds an inner join, and `LeftJoin` a left join. Each takes the table, which may have an alias, and two columns to compare with an operator:

```go
var lines []struct {
	ID       int64
	Email    string
	Refunded *int64
}
err := db.Table("orders as o").
	Join("users as u", "u.id", "=", "o.user_id").
	LeftJoin("refunds as r", "r.order_id", "=", "o.id").
	Select("o.id", "u.email", "r.amount as refunded").
	Get(ctx, &lines)
```

A left join's columns are `NULL` when no row matches, so scan them into pointer fields. Name the columns of a joined query with their table, as above, since a column such as `id` is in more than one table. `Find` does this itself and compares the first table's `id`.

<a name="unions"></a>
## Unions

`Union` adds another query's rows, each row once, and `UnionAll` keeps the rows both queries read. The queries must read the same number of columns. The first query's order, limit, and offset apply to all the rows:

```go
unnamed := db.Table("users").Select("id", "email").WhereNull("first_name")

var users []User
err := db.Table("users").
	Select("id", "email").
	WhereNull("last_name").
	Union(unnamed).
	OrderBy("id").
	Get(ctx, &users)
```

`Count`, `Exists`, and the [paginators](pagination.md) count the combined rows.

<a name="raw-expressions"></a>
## Raw expressions

Sometimes you need SQL the builder doesn't model, such as a window function. The raw methods write your SQL into the query as it is, with a `?` for each value, as in [raw queries](database.md#binding-values):

| Method | Adds |
| --- | --- |
| `SelectRaw(sql, args...)` | A column |
| `WhereRaw(sql, args...)`, `OrWhereRaw(sql, args...)` | A condition, in parentheses |
| `HavingRaw(sql, args...)` | A condition on the groups |
| `OrderByRaw(sql, args...)` | An ordering |

```go
var ranked []struct {
	Name     string
	Position int64
}
err := db.Table("players").
	Select("name").
	SelectRaw("rank() over (order by score desc) as position").
	WhereRaw("score * ? > ?", 2, 1000).
	OrderByRaw("score desc").
	Get(ctx, &ranked)
```

`db.Raw` makes a raw expression to use as a value, in `Where`, an insert, or an update:

```go
db.Table("posts").Where("votes", ">", db.Raw("downvotes * ?", 2))
```

> [!WARNING]
> Laravel writes a raw expression's SQL into the query without quoting it. Pass input as an argument for a `?`, and never build the SQL string from input.

<a name="inserts"></a>
## Inserts

`db.Values` describes a row, with each column and its value. `Insert` inserts one or more rows, and every row must have the same columns:

```go
err := db.Table("users").Insert(ctx, db.Values{"name": "Taylor", "email": "taylor@laravel.com", "votes": 0})

err = db.Table("users").Insert(ctx,
	db.Values{"name": "Taylor", "email": "taylor@laravel.com"},
	db.Values{"name": "Abigail", "email": "abigail@laravel.com"},
)
```

To insert a slice of rows, pass it with `...`, as in `Insert(ctx, rows...)`. Databases limit how many values one statement may bind, so split an import of thousands of rows into several calls.

The query builder doesn't set timestamp columns such as `created_at` for you, so include them in the values.

`InsertGetID` inserts one row and returns its `id` column. On MySQL and MariaDB, `id` must be the table's auto-increment column. A handler that creates a post may redirect to the new post's page. In your application, [validate](validation.md) the input first:

```go
func Store(r *web.Request) *web.Response {
	now := time.Now()

	id, err := db.Table("posts").InsertGetID(r.Context(), db.Values{
		"title":      r.String("title"),
		"created_at": now,
		"updated_at": now,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", id)
}
```

`InsertOrIgnore` skips the rows that would break a unique index, and returns how many it inserted:

```go
inserted, err := db.Table("subscribers").InsertOrIgnore(ctx,
	db.Values{"email_address": "taylor@laravel.com"},
	db.Values{"email_address": "abigail@laravel.com"},
)
```

`InsertUsing` inserts the rows another query reads, without loading them into Go. It fills the columns you name, in the order the query selects them, and returns how many rows it inserted:

```go
inactive := db.Table("users").Select("id", "email").Where("active", "=", false)

archived, err := db.Table("archived_users").InsertUsing(ctx, []string{"user_id", "email"}, inactive)
```

<a name="upserts"></a>
### Upserts

`Upsert` inserts rows, and updates the rows that already exist instead. After the rows, it takes the columns that identify a row, and the columns to update from the incoming row:

```go
_, err := db.Table("flights").Upsert(ctx,
	[]db.Values{
		{"departure": "Oakland", "destination": "San Diego", "price": 99},
		{"departure": "Chicago", "destination": "New York", "price": 150},
	},
	[]string{"departure", "destination"},
	[]string{"price"},
)
```

The identifying columns need a unique index. Pass `nil` as the last argument to update every column that isn't one of them, or an empty list to leave the rows that exist as they are.

<a name="updates"></a>
## Updates

`Update` sets columns on the matching rows, and returns how many rows matched, including rows that already held the new values. A value may be a `db.Raw` expression, so it may refer to the row's own columns:

```go
changed, err := db.Table("users").
	Where("id", "=", 1).
	Update(ctx, db.Values{"name": "Taylor", "votes": db.Raw("votes * ?", 2)})
```

A column with a [JSON path](#json-columns) sets one key of the document and keeps the rest. The value is written as JSON, so a number stays a number:

```go
_, err := db.Table("users").
	Where("id", "=", 1).
	Update(ctx, db.Values{"options->language": "es", "options->notifications->mentions": false})
```

`Increment` and `Decrement` add to or subtract from one column, in the database, so two requests that change the same row at once don't overwrite each other:

```go
_, err := db.Table("posts").Where("id", "=", 1).Increment(ctx, "votes", 1)
```

An update or delete can't have joins, groups, an ordering, or a limit, and returns an error if it does. Filter with a subquery instead, such as `WhereIn("id", db.Table(...))`.

<a name="deletes"></a>
## Deletes

`Delete` deletes the matching rows, and returns how many it deleted. `Truncate` deletes every row of the table and resets its auto-increment counter:

```go
deleted, err := db.Table("users").Where("votes", "<", 10).Delete(ctx)

err = db.Table("sessions").Truncate(ctx)
```

On PostgreSQL and MySQL, `Truncate` fails on a table that another table's foreign key refers to, so empty such a table with `Delete` instead.

<a name="transactions"></a>
## Transactions

A query runs on the database of the context that runs it, so inside a [transaction](database.md#transactions), the queries you run with the function's context join it, and commit or roll back together:

```go
func Transfer(ctx context.Context, from, to, amount int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		accounts := db.Table("accounts")

		if _, err := accounts.Where("id", "=", from).Decrement(ctx, "balance", amount); err != nil {
			return err
		}
		if _, err := accounts.Where("id", "=", to).Increment(ctx, "balance", amount); err != nil {
			return err
		}

		return db.Table("transfers").Insert(ctx, db.Values{"from_id": from, "to_id": to, "amount": amount})
	})
}
```

<a name="pessimistic-locking"></a>
### Pessimistic locking

When two requests read and then change the same row, such as an account balance, one can overwrite the other. Locking prevents that. Inside a transaction, `LockForUpdate` locks the rows a query reads until the transaction ends, so no other transaction can change or lock them. `SharedLock` stops other transactions from changing them, but lets them read:

```go
var ErrInsufficientFunds = errors.New("the account's balance is too low")

func Withdraw(ctx context.Context, id, amount int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		var balance int64
		err := db.Table("accounts").Where("id", "=", id).LockForUpdate().Value(ctx, "balance", &balance)
		if err != nil {
			return err
		}
		if balance < amount {
			return ErrInsufficientFunds
		}

		_, err = db.Table("accounts").Where("id", "=", id).Decrement(ctx, "balance", amount)

		return err
	})
}
```

SQLite lets one transaction write at a time, so both methods do nothing there. Retry transactions that wait too long for a lock with [`TransactionWithAttempts`](database.md#handling-deadlocks).

Normally a query waits for rows that another transaction has locked. `SkipLocked` leaves those rows out instead, which lets several workers each claim a different row from one table, as a job queue does. `NoWait` fails the query right away, with an error for which `db.FailureOf` returns `db.LockTimeout`. Both lock the rows for update when the query has no lock of its own, and need MySQL 8.0 or MariaDB 10.6:

```go
func ClaimExport(ctx context.Context, worker string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		var id int64
		err := db.Table("exports").WhereNull("started_at").OrderBy("id").SkipLocked().Value(ctx, "id", &id)
		if err != nil {
			return err // a *db.NotFoundError when every export is taken
		}

		_, err = db.Table("exports").Where("id", "=", id).Update(ctx, db.Values{"started_at": time.Now(), "worker": worker})

		return err
	})
}
```

<a name="debugging"></a>
## Debugging

`ToSQL` returns the SQL and the values that a query would send to your database, without running it:

```go
sql, args, err := db.Table("users").Where("votes", ">", 100).ToSQL(ctx)

// On PostgreSQL, sql is: select * from "users" where "votes" > $1
// and args is []any{100}.
```

To see the queries your application runs, set `LOG_LEVEL` to `debug`, as [Logging queries](database.md#logging-queries) describes.
