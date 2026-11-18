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
    - [Subquery joins and sources](#subquery-joins-and-sources)
- [Unions](#unions)
- [Raw expressions](#raw-expressions)
- [Inserts](#inserts)
    - [Upserts](#upserts)
- [Updates](#updates)
- [Deletes](#deletes)
- [Returning the rows a write changes](#returning-the-rows-a-write-changes)
- [Pessimistic locking](#pessimistic-locking)
- [Debugging](#debugging)

<a name="introduction"></a>
## Introduction

Most of an application's database work is reading and writing rows, such as listing the newest posts, counting a user's orders, or marking a batch of records as archived. The query builder lets you write those queries as Go method calls and scan the rows into your own structs. Laravel writes the SQL for your database, binds every value as a parameter, and runs it. The same query works on PostgreSQL, MySQL, MariaDB, and SQLite, on the same connection and in the same transactions as [raw queries](database.md#running-queries). [Models](models.md) build on it.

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

A query is an ordinary Go value. Each clause method returns a new query and leaves the one you called it on as it was, so you may keep a query, pass it to a function, and run it more than once. Nothing reaches the database until you call a method that takes a context, such as `Get`, `Count`, or `Update`. The query runs on the database that context carries, and joins the [transaction](database.md#transactions) the context is in:

```go
published := db.Table("posts").WhereNotNull("published_at")

total, err := published.Count(ctx)
if err != nil {
	return err
}

var posts []Post
err = published.OrderByDesc("votes").Limit(20).Get(ctx, &posts)
```

The examples on the rest of this page use `ctx` for a context that carries the application, such as `r` in a handler or the context a job receives, and the `Post` struct above. They import `db`, and handlers import `web`, as the example above does.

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
	if err := db.Table("posts").Find(r, &post, id); err != nil {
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

Sum a `decimal` column, such as an order's total, into a [`numeric.Decimal`](database.md#dates-times-and-decimals), which keeps every digit that a `float64` would round:

```go
import "github.com/laravel/go-framework/numeric"

var revenue numeric.Decimal
err := db.Table("orders").Where("status", "=", "paid").Sum(ctx, "total", &revenue)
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

The query must read the key column, and the row type needs a field for it. On a query with joins, a key without a table is the first table's, and you may name another table's, as in `ChunkByID[Row](ctx, 100, "orders.id")`. `ChunkByID` orders the rows by the key itself, in place of any order the query has.

`LazyByID` takes the same arguments and hands you one row at a time, while it still reads a page per query:

```go
for user, err := range db.Table("users").LazyByID[User](ctx, 500, "id") {
	if err != nil {
		return err
	}

	fmt.Println(user.ID, user.Email)
}
```

To walk the keys from the largest to the smallest, such as the newest users first, use `ChunkByIDDesc` and `LazyByIDDesc`, which take the same arguments.

`Chunk(ctx, size)` reads pages in the query's own order. It pages with a limit and an offset, so the query needs an `OrderBy`. Use it only when the loop doesn't change which rows match, since a row that stops matching shifts the later pages. `Cursor` runs one query and yields its rows one at a time as the database sends them:

```go
for email, err := range db.Table("subscribers").Select("email").OrderBy("id").Cursor[string](ctx) {
	if err != nil {
		return err
	}

	// Send the newsletter...
}
```

A cursor holds a connection from the pool until the loop ends, so keep slow work out of the loop. Inside a transaction, the loop can't run other queries, since the cursor holds the transaction's connection. Read the rows with `Get` first when the loop needs to write.

<a name="select-statements"></a>
## Select statements

Without `Select`, a query reads every column. `Select` names the columns, each with an optional alias, and each call adds to the list. `Distinct` reads each distinct row once. PostgreSQL can't compare a `json` column, so `Distinct` and [`Union`](#unions) fail on a query that reads one: create the column with [`table.JSONB`](schema.md#column-types), whose values PostgreSQL compares, or leave it out of the select:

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

The operators are `=`, `<>`, `!=`, `<`, `<=`, `>`, `>=`, `like`, and `not like`. A query with any other operator fails with an error when it runs, so an operator from a variable can't inject SQL. The `like` operator ignores case on MySQL and SQLite, but not on PostgreSQL, where `T%` doesn't match `taylor`.

For a pattern that ignores case, or respects it, on every database, use `WhereLike`. Its last argument says whether case matters. A search box usually ignores case, while a coupon code may not, so `SUMMER25` and `summer25` are different codes:

```go
db.Table("users").WhereLike("name", "%taylor%", false)
db.Table("coupons").WhereLike("code", "SUMMER%", true)
```

`WhereNotLike` keeps the rows that don't match.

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

In SQL, `Where("team_id", "<>", 2)` leaves out the rows whose `team_id` is `NULL`. When you want those rows too, such as every user who isn't on team 2, use `WhereDistinctFrom`, which treats `NULL` as a value of its own. `WhereNotDistinctFrom` is its opposite, an equality where `NULL` matches `NULL`:

```go
var teamID *int64 // nil for users without a team

db.Table("users").WhereDistinctFrom("team_id", 2)
db.Table("users").WhereNotDistinctFrom("team_id", teamID)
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

To keep the users who have placed an order, pass a query on the orders to `WhereExists`. The subquery refers to the outer query's columns by their table's name, with `WhereColumn`. `WhereNotExists` keeps the users without one:

```go
orders := db.Table("orders").WhereColumn("orders.user_id", "=", "users.id")

var customers []User
err := db.Table("users").WhereExists(orders).Get(ctx, &customers)
```

To compare a subquery's value with a value, such as the name of each user's plan, use `WhereSub`. The subquery reads one column of one row:

```go
plan := db.Table("plans").Select("name").WhereColumn("plans.id", "=", "users.plan_id")

db.Table("users").WhereSub(plan, "=", "Pro")
```

`SelectSub` reads a subquery's value as a column, under an alias, such as how many posts each user wrote:

```go
posts := db.Table("posts").SelectRaw("count(*)").WhereColumn("posts.user_id", "=", "users.id")

var authors []struct {
	Name       string
	PostsCount int64
}
err := db.Table("users").Select("name").SelectSub(posts, "posts_count").Get(ctx, &authors)
```

<a name="json-columns"></a>
### JSON columns

A JSON column holds a document, such as a user's preferences. To read inside it, write `->` between the column and each key, and `[n]` for an array's element. A column with a path works in `Where`, `WhereIn`, `WhereNull`, `Select`, `OrderBy`, `GroupBy`, and the aggregates:

```go
db.Table("users").Where("options->language", "=", "en")
db.Table("users").Where("options->languages[0]", "=", "en")
db.Table("users").Where("options->notifications->mentions", "=", true)
```

Compare with the type the document holds: a number for a JSON number, and a string for a JSON string. On SQLite, `Where("options->size", "=", "3")` doesn't match `{"size": 3}`.

`WhereJSONContains` keeps the rows whose array holds a value, or every value of a slice. `WhereJSONDoesntContain` keeps the others, including rows without the path. `WhereJSONContainsKey` keeps the rows whose document has a key, even one that holds `null`, and `WhereJSONDoesntContainKey` keeps the others. `WhereJSONLength` compares an array's length:

```go
db.Table("users").WhereJSONContains("options->languages", "en")
db.Table("users").WhereJSONContains("options->languages", []string{"en", "de"})
db.Table("users").WhereJSONDoesntContain("roles", "admin")
db.Table("users").WhereJSONContainsKey("options->theme")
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

Many date conditions compare with the current time, such as the invoices that are overdue or the orders placed today. `WherePast` and `WhereFuture` compare a column with now. `WhereToday`, `WhereBeforeToday`, and `WhereAfterToday` compare its date with today's date:

```go
db.Table("invoices").WherePast("due_at").WhereNull("paid_at")
db.Table("orders").WhereToday("created_at")
db.Table("events").WhereAfterToday("starts_at")
```

To include the present, use `WhereNowOrPast`, `WhereNowOrFuture`, `WhereTodayOrBefore`, or `WhereTodayOrAfter`. A `NULL` date matches none of these conditions.

The query reads the time when it runs, from the context you run it with, so a query you keep and run tomorrow compares with tomorrow. Today is the date in UTC, the timezone Laravel stores times in. For a user's day in their own timezone, compare with the start and end of that day instead:

```go
chicago, err := time.LoadLocation("America/Chicago")
if err != nil {
	return err
}

now := time.Now().In(chicago)
start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, chicago)

db.Table("orders").Where("created_at", ">=", start).Where("created_at", "<", start.AddDate(0, 0, 1))
```

<a name="full-text-search"></a>
### Full-text search

A `like` condition gets slow on large text columns and can't rank what it finds. For a search box over articles or posts, use a full-text search instead. It matches rows whose columns hold the search terms as words, not as an exact substring. Describe the search with a `db.FullText`, then pass it to `WhereFullText` to keep the matching rows, and to `OrderByRelevance` to put the best matches first:

```go
func Search(r *web.Request) *web.Response {
	search := db.FullText{Columns: []string{"title", "body"}, Terms: r.Query("q")}

	var posts []Post
	err := db.Table("posts").
		WhereFullText(search).
		OrderByRelevance(search).
		Limit(10).
		Get(r, &posts)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

Full-text search runs on PostgreSQL, MySQL, and MariaDB. The columns need a full-text index on exactly the searched columns. Create it in a migration with [`table.FullText`](schema.md#creating-indexes), such as `table.FullText("title", "body")`.

`Mode` changes how the database reads the terms:

| Mode | Database | Terms |
| --- | --- | --- |
| `db.NaturalLanguage` | Every database | Words to find. The default. PostgreSQL keeps the rows that have every word, while MySQL and MariaDB keep those with any of them and rank the rows with more first |
| `db.WebSearch` | PostgreSQL | Search engine syntax: quotes for a phrase, `or`, and `-` to leave out a word |
| `db.Phrase` | PostgreSQL | The words next to each other, in order |
| `db.Boolean` | MySQL and MariaDB | `+` before a required word, `-` before one to leave out, and `*` after a prefix |
| `db.Expanded` | MySQL and MariaDB | The terms, plus words from the best matches |

A search in another database's mode fails when it runs. PostgreSQL finds forms of a word, so "running" finds "run", and `Language` sets its text search configuration, `english` unless you set one. MySQL and MariaDB don't, so search for `run*` in `db.Boolean` mode to match word beginnings.

> [!WARNING]
> `db.Boolean` mode fails with a syntax error on ordinary input such as `taylor@example.com` or `C++`. Use it only for terms your application writes. For text from a search box, use the default mode, or `db.WebSearch` on PostgreSQL.

MySQL and MariaDB can't search rows that aren't committed yet, and a test's rows never commit, so a test that inserts the rows it searches finds nothing. Insert them in a seeder that the test runs with [`laraveltest.SeedOnce`](testing.md#seeding-the-database), whose rows are committed.

<a name="vector-similarity"></a>
### Vector similarity

A full-text search finds the words you typed, so a search for "car" misses a document about automobiles. Vector search finds rows by meaning instead. You store an embedding for each row, the list of numbers an AI model returns for a piece of text, and then look for the rows whose embeddings are closest to the embedding of the search. Vector search runs on PostgreSQL with the [pgvector](https://github.com/pgvector/pgvector) extension, and on MariaDB 11.7 or later. Create the column with [`table.Vector`](schema.md#vector-columns).

Store an embedding as a `db.Vector`, which is a `[]float32`:

```go
// The embedding your AI provider returns for the document's text...
embedding := []float32{0.12, -0.53, 0.88}

err := db.Table("documents").Insert(ctx, db.Values{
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
		Get(r, &documents)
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
	if err := db.Table("documents").Find(r, &document, id); err != nil {
		return web.Fail(err)
	}

	var related []Document
	err = db.Table("documents").
		Where("id", "<>", document.ID).
		OrderByVectorDistance("embedding", document.Embedding).
		Limit(5).
		Get(r, &related)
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

To sort rows by a list of values in an order you choose, such as ticket statuses in the order your support team works through them, use `InOrderOf`. Rows whose value isn't in the list come last:

```go
db.Table("tickets").InOrderOf("status", "escalated", "open", "pending").OrderBy("id")
```

`InRandomOrder` sorts rows in a random order, such as to show a random quote. `Reorder` removes every order, so the `OrderBy` calls after it start a new one:

```go
var quote string
err := db.Table("quotes").InRandomOrder().Value(ctx, "body", &quote)

newest := db.Table("posts").Latest("created_at")
byTitle := newest.Reorder().OrderBy("title")
```

To sort in a direction from the request, such as `?direction=desc`, parse it with `db.ParseDirection`. It accepts `asc` and `desc` in any case, and anything else, including an empty string, is an error that responds with a `400`. A link to the page usually leaves the direction out, so give it a default with `cmp.Or`:

```go
import (
	"cmp"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/web"
)

func Index(r *web.Request) *web.Response {
	direction, err := db.ParseDirection(cmp.Or(r.Query("direction"), "asc"))
	if err != nil {
		return web.Fail(err)
	}

	var posts []Post
	if err := db.Table("posts").OrderByDirection("title", direction).Get(r, &posts); err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

`GroupBy` groups rows, and `Having` keeps the groups that meet a condition. Its column may be a grouped column or an aggregate of one: `count(*)`, or `count`, `sum`, `avg`, `min`, or `max` of a column. Write the aggregate again rather than its alias, because PostgreSQL can't refer to an alias there. This query finds the authors of more than ten posts:

```go
var authors []struct {
	UserID int64
	Posts  int64
}
err := db.Table("posts").
	Select("user_id").
	SelectRaw("count(*) as posts").
	GroupBy("user_id").
	Having("count(*)", ">", 10).
	Get(ctx, &authors)
```

`OrHaving` joins a condition with `or`, and `HavingRaw` takes any other expression, written with a `?` for each value.

`Limit` and `Offset` limit and skip rows, and `ForPage(page, perPage)` sets both, counting pages from 1. To show the third page of fifteen users:

```go
db.Table("users").OrderBy("id").ForPage(3, 15) // limit 15 offset 30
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

Each group's rows follow the query's order. The rows come back ranked across the groups: each post's newest comment first, then each post's second newest, and so on. Sort them by `post_id` in Go when the page shows them grouped. When you load comments through a model relationship, a [constrained eager load](model-relationships.md#constraining-eager-loads) with a limit does this for you.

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
		Get(r, &posts)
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

`RightJoin` keeps the joined table's rows that no row of the query matches, and `CrossJoin(table)` pairs every row with every row of the other table.

When a join needs more than one condition, such as only the approved refunds, use `JoinOn`, `LeftJoinOn`, or `RightJoinOn`. The function you pass adds the join's conditions, with `WhereColumn` for columns and the other `Where` methods for values:

```go
err := db.Table("orders as o").
	LeftJoinOn("refunds as r", func(q *db.Query) *db.Query {
		return q.WhereColumn("r.order_id", "=", "o.id").Where("r.status", "=", "approved")
	}).
	Select("o.id", "r.amount as refunded").
	Get(ctx, &lines)
```

<a name="subquery-joins-and-sources"></a>
### Subquery joins and sources

Sometimes the rows you join are themselves a query's result, such as each author's most recent post. `JoinSub` and `LeftJoinSub` join a query under an alias, which names its columns in the rest of the query:

```go
latest := db.Table("posts").
	Select("user_id").
	SelectRaw("max(created_at) as last_posted_at").
	GroupBy("user_id")

var authors []struct {
	Name         string
	LastPostedAt time.Time
}
err := db.Table("users").
	JoinSub(latest, "latest", "latest.user_id", "=", "users.id").
	Select("users.name", "latest.last_posted_at").
	Get(ctx, &authors)
```

`db.TableSub` starts a query on another query's rows, as `db.Table` starts one on a table. Such a query reads rows, but can't insert, update, or delete them:

```go
totals := db.Table("orders").Select("user_id").SelectRaw("sum(total) as spent").GroupBy("user_id")

var bigSpenders []int64
err := db.TableSub(totals, "totals").Where("spent", ">", 1000).Pluck(ctx, "user_id", &bigSpenders)
```

<a name="unions"></a>
## Unions

`Union` adds another query's rows, each row once, and `UnionAll` keeps the rows both queries read. The queries must read the same number of columns. The first query's order, limit, and offset apply to all the rows:

```go
unnamed := db.Table("users").Select("id", "email").WhereNull("first_name")

var users []struct {
	ID    int64
	Email string
}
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

To match a raw condition against a list, pass the list with [`db.In`](database.md#binding-values), which binds one value per item:

```go
db.Table("players").WhereRaw("season in (?)", db.In([]int{2025, 2026}))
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

	id, err := db.Table("posts").InsertGetID(r, db.Values{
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

`UpdateOrInsert` takes two sets of values. It updates the rows that match the first set with the second, or inserts a row that holds both when no row matches. It checks first and writes second, so two requests at the same moment can both insert. When that matters, use [`Upsert`](#upserts) and a unique index:

```go
err := db.Table("users").UpdateOrInsert(ctx,
	db.Values{"email": "taylor@laravel.com"},
	db.Values{"name": "Taylor"},
)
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

<a name="returning-the-rows-a-write-changes"></a>
## Returning the rows a write changes

After a write, you'll sometimes need the rows as the database stored them, with their defaults and generated keys, such as to return a new post as JSON. `InsertReturning`, `UpdateReturning`, and `DeleteReturning` run the write and scan the rows it changed in one statement. Pass a pointer to a struct for the first row, or to a slice for every row:

```go
func Store(r *web.Request) *web.Response {
	var post Post
	err := db.Table("posts").InsertReturning(r, &post, db.Values{"title": r.String("title"), "user_id": 42})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

They return every column, or the columns you name with `Select`:

```go
var archived []int64
err := db.Table("posts").Select("id").Where("votes", "<", 10).UpdateReturning(ctx, &archived, db.Values{"archived": true})
```

PostgreSQL and SQLite support all three. MariaDB supports `InsertReturning` and `DeleteReturning`, and MySQL supports none of them, so on MySQL run the write, then read the rows. With a struct, `UpdateReturning` and `DeleteReturning` return a `*db.NotFoundError` when no row matched.

<a name="pessimistic-locking"></a>
## Pessimistic locking

When two requests read and then change the same row, such as an account balance, one can overwrite the other. Locking prevents that. Inside a [transaction](database.md#transactions), `LockForUpdate` locks the rows a query reads until the transaction ends, so no other transaction can change or lock them. `SharedLock` stops other transactions from changing them, but lets them read:

```go
import (
	"context"
	"errors"

	"github.com/laravel/go-framework/db"
)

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

To see the queries your application runs, set `LOG_LEVEL` to `debug`. To act on each query, such as to report the slow ones, register a [query listener](database.md#listening-for-queries).
