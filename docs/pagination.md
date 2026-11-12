# Database: pagination

- [Introduction](#introduction)
- [Basic usage](#basic-usage)
    - [Paginating query results](#paginating-query-results)
    - [Paginating models](#paginating-models)
    - [Cursor pagination](#cursor-pagination)
    - [Customizing pagination URLs](#customizing-pagination-urls)
    - [Multiple paginators per page](#multiple-paginators-per-page)
    - [Reading a page from elsewhere](#reading-a-page-from-elsewhere)
    - [Manually creating a paginator](#manually-creating-a-paginator)
- [Displaying pagination results](#displaying-pagination-results)
    - [Converting results to JSON](#converting-results-to-json)
    - [Rendering links with Inertia](#rendering-links-with-inertia)
    - [Infinite scroll](#infinite-scroll)
    - [Rendering links in views](#rendering-links-in-views)
- [Paginator methods](#paginator-methods)

<a name="introduction"></a>
## Introduction

Your users table may start with a dozen rows, but a list of every user soon grows past what one response should hold. Laravel paginates [query builder](queries.md) results and [models](models.md) with no configuration. A handler reads the page the request asks for with `r.Page`, and the query's `Paginate` reads only that page's rows and builds the links to the other pages. You may return a paginator from an API, pass it to an Inertia page, or render its links in a view.

<a name="basic-usage"></a>
## Basic usage

<a name="paginating-query-results"></a>
### Paginating query results

To paginate a query, pass the request's context and `r.Page` to `Paginate`, with the type of each row in brackets. `r.Page(15)` reads the page number from the request's `page` query parameter, with 15 rows a page. Order the query, so each row appears on exactly one page. This handler responds with a page of subscribers as JSON:

```go
package subscribers

import "github.com/laravel/go-framework/web"

type Subscriber struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

func Index(r *web.Request) *web.Response {
	subscribers, err := r.DB().Table("subscribers").OrderBy("email").Paginate[Subscriber](r.Context(), r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(subscribers)
}
```

`Paginate` returns a `*pagination.Paginator[Subscriber]`. A missing page, or one that isn't a whole number of at least 1, such as `?page=abc`, reads page 1. A page past the last one is empty.

`Paginate` runs a second query to count the matching rows, so it knows how many pages there are. If you only show "Previous" and "Next" links, you don't need that count. `SimplePaginate` skips it, which saves counting every matching row of a large table, and returns a `SimplePaginator`:

```go
subscribers, err := r.DB().Table("subscribers").OrderBy("id").SimplePaginate[Subscriber](r.Context(), r.Page(15))
```

<a name="paginating-models"></a>
### Paginating models

Model queries paginate the same way, without the brackets, because each row is a model. The examples on the rest of this page use the `Post` model from the [models guide](models.md):

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	posts, err := model.Query[models.Post](r.DB()).
		WhereNotNull("published_at").
		Latest("published_at").
		Paginate(r.Context(), r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(posts)
}
```

To send something other than the model, such as a smaller response struct, `Map` the paginator's items:

```go
type PostSummary struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

summaries := posts.Map(func(post models.Post) PostSummary {
	return PostSummary{ID: post.ID, Title: post.Title}
})
```

<a name="cursor-pagination"></a>
### Cursor pagination

`Paginate` and `SimplePaginate` skip rows with an SQL `offset`. On page 500, the database reads and discards every row before it. And when a new post arrives while someone reads, every row shifts down one place, so the next page repeats the last post of the page before.

`CursorPaginate` avoids both problems. Each page carries a cursor that holds the ordered values of its last row, and the next page starts after that row. It returns a `CursorPaginator`:

```go
posts, err := model.Query[models.Post](r.DB()).
	Latest("created_at").
	Latest("id").
	CursorPaginate(r.Context(), r.Page(15))
```

The two kinds of query show the difference. On page 500, `Paginate` asks the database to skip 7,485 rows:

```sql
select * from posts order by created_at desc, id desc limit 15 offset 7485
```

`CursorPaginate` asks for the rows after the last one it showed, which an index on the ordered columns finds directly. It reads one extra row to learn whether there's a next page:

```sql
select * from posts
where (created_at < ? or (created_at = ? and (id < ?)))
order by created_at desc, id desc
limit 16
```

We recommend cursor pagination for feeds, infinite scroll, and large tables. It links only to the previous and next pages, so use `Paginate` when your page shows numbered links.

Order by columns that together hold a different value for each row, such as a timestamp followed by the ID. A query without an order pages by `id`. The ordered columns can't hold NULL, and each row needs a field for every ordered column, because the paginator reads each page's cursor from its rows. `r.Page` reads the cursor from the request's `cursor` query parameter, and a cursor that isn't valid, such as one a user edited, reads the first page.

<a name="customizing-pagination-urls"></a>
### Customizing pagination URLs

Page URLs use the request's URL and add the page, as in `https://example.com/users?page=2`. They leave out the request's other query parameters, so a link to page 2 of a search drops the search. To keep the whole query string, such as a search and a sort order, call `WithQueryString`:

```go
users, err := model.Query[models.User](r.DB()).OrderBy("name").Paginate(r.Context(), r.Page(15))
if err != nil {
	return web.Fail(err)
}

return web.JSON(users.WithQueryString())
```

To keep only the parameters you read, pass them to `Appends` as `url.Values`, from the standard `net/url` package:

```go
search := r.Query("search")
users, err := model.Query[models.User](r.DB()).
	When(search != "", func(q *model.Builder[models.User]) *model.Builder[models.User] {
		return q.Where("name", "like", "%"+search+"%")
	}).
	OrderBy("name").
	Paginate(r.Context(), r.Page(15))
if err != nil {
	return web.Fail(err)
}

return web.JSON(users.Appends(url.Values{"search": {search}}))
```

`Appends` leaves out empty values, so when the request has no search, the page URLs have no `search=` either.

To build page URLs from another path, such as `/admin/users?page=2`, call `WithPath("/admin/users")`.

Each of these methods returns a new paginator and leaves the one you called it on as it was.

<a name="multiple-paginators-per-page"></a>
### Multiple paginators per page

To show two paginated lists on one page, give each its own query parameter with `r.PageNamed`. It reads the page number, or a cursor for `CursorPaginate`, from the parameter you name, and puts the page there in page URLs. Keep the request's query string, so a link for one list doesn't reset the other:

```go
users, err := model.Query[models.User](r.DB()).OrderBy("name").Paginate(r.Context(), r.PageNamed("users", 15))
if err != nil {
	return web.Fail(err)
}

posts, err := model.Query[models.Post](r.DB()).Latest("id").Paginate(r.Context(), r.PageNamed("posts", 15))
if err != nil {
	return web.Fail(err)
}

return inertia.Render("Dashboard", inertia.Props{
	"users": users.WithQueryString(),
	"posts": posts.WithQueryString(),
})
```

<a name="reading-a-page-from-elsewhere"></a>
### Reading a page from elsewhere

`r.Page` reads the page from the query string. When the page comes from somewhere else, such as a JSON body, set the `Number` of the page `r.Page` returns:

```go
type UserSearch struct {
	Page int `json:"page"`
}

func Search(r *web.Request) *web.Response {
	var search UserSearch
	if err := r.Bind(&search); err != nil {
		return web.Fail(err)
	}

	page := r.Page(15)
	page.Number = search.Page
	users, err := model.Query[models.User](r.DB()).OrderBy("id").Paginate(r.Context(), page)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(users)
}
```

For a cursor from a body, parse the text with `pagination.ParseCursor` and set `page.Cursor`. The zero cursor that it returns on an error reads the first page.

A command or a test has no request, so it builds the page itself. Without a `URL`, page URLs start from `/`:

```go
posts, err := model.Query[models.Post](conn).OrderBy("id").Paginate(ctx, pagination.Page{Number: 2, Size: 15})
```

<a name="manually-creating-a-paginator"></a>
### Manually creating a paginator

Sometimes your rows come from somewhere the query builder can't reach, such as a raw SQL query. Read one page of them yourself, then pass the page's rows, the total count, and the page to `pagination.New`. `page.Offset()` returns the number of rows before the page:

```go
package subscribers

import (
	"github.com/laravel/go-framework/pagination"
	"github.com/laravel/go-framework/web"
)

type Subscriber struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

func Index(r *web.Request) *web.Response {
	page := r.Page(15)

	var subscribers []Subscriber
	err := r.DB().Select(r.Context(), &subscribers, "select id, email from subscribers order by id limit ? offset ?", page.Size, page.Offset())
	if err != nil {
		return web.Fail(err)
	}

	var total int
	if err := r.DB().SelectOne(r.Context(), &total, "select count(*) from subscribers"); err != nil {
		return web.Fail(err)
	}

	return web.JSON(pagination.New(subscribers, total, page))
}
```

Without a count, `pagination.NewSimple` builds a simple paginator instead. Read one row more than the page holds, so it knows whether another page follows.

<a name="displaying-pagination-results"></a>
## Displaying pagination results

<a name="converting-results-to-json"></a>
### Converting results to JSON

A paginator encodes its items under `data`, beside its page numbers and URLs. Return it from a handler with `web.JSON`. Page 2 of `r.Page(15)` looks like this:

```json
{
    "current_page": 2,
    "data": [{ "id": 16, "name": "Taylor" }],
    "first_page_url": "https://example.com/users?page=1",
    "from": 16,
    "last_page": 3,
    "last_page_url": "https://example.com/users?page=3",
    "links": [
        { "url": "https://example.com/users?page=1", "label": "&laquo; Previous", "page": 1, "active": false },
        { "url": "https://example.com/users?page=1", "label": "1", "page": 1, "active": false },
        { "url": "https://example.com/users?page=2", "label": "2", "page": 2, "active": true },
        { "url": "https://example.com/users?page=3", "label": "3", "page": 3, "active": false },
        { "url": "https://example.com/users?page=3", "label": "Next &raquo;", "page": 3, "active": false }
    ],
    "next_page_url": "https://example.com/users?page=3",
    "path": "https://example.com/users",
    "per_page": 15,
    "prev_page_url": "https://example.com/users?page=1",
    "to": 16,
    "total": 45
}
```

With many pages, `links` shows three pages on each side of the current page, and `...` for the pages it leaves out. `OnEachSide(1)` shows one instead.

A simple paginator leaves out `last_page`, `last_page_url`, `links`, and `total`, and adds `current_page_url`. A cursor paginator has `data`, `path`, `per_page`, `next_cursor`, `next_page_url`, `prev_cursor`, and `prev_page_url`.

<a name="rendering-links-with-inertia"></a>
### Rendering links with Inertia

Pass the paginator as an [Inertia](inertia.md) prop, such as `inertia.Props{"users": users}`, and render its `links` with Inertia's `Link` component. The "Previous" and "Next" labels contain HTML entities, so render labels as HTML:

```tsx
import { Link } from '@inertiajs/react';

export default function Index({ users }) {
    return (
        <nav>
            {users.links.map((link, index) =>
                link.url ? (
                    <Link key={index} href={link.url} className={link.active ? 'font-bold' : ''} dangerouslySetInnerHTML={{ __html: link.label }} />
                ) : (
                    <span key={index} dangerouslySetInnerHTML={{ __html: link.label }} />
                ),
            )}
        </nav>
    );
}
```

<a name="infinite-scroll"></a>
### Infinite scroll

A feed often reads better as one long list that grows as the user scrolls than as numbered pages. Inertia's `<InfiniteScroll>` component loads the next page when the user nears the end of the list. Pass a function that reads the page to `inertia.Scroll`:

```go
package posts

import (
	"context"

	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	return inertia.Render("Posts/Index", inertia.Props{
		"posts": inertia.Scroll(func(ctx context.Context) (any, error) {
			return model.Query[models.Post](r.DB()).Latest("id").CursorPaginate(ctx, r.Page(15))
		}),
		"authors": inertia.Lazy(model.Query[models.User](r.DB()).OrderBy("name").Get),
	})
}
```

To load the next page, the component asks the server for the `posts` prop alone. Inertia runs a function prop only when the response includes it, so that request runs the posts query and skips the authors query. The client then appends the page's items to the ones it has, or puts them first when the user scrolls up to an earlier page.

`inertia.Scroll` also takes a paginator you already read, such as `inertia.Scroll(posts)`. Because the handler then runs every query before Inertia sees which props the request asked for, each scroll request runs every query on the page. Pass a paginator only when the page has no other props.

On the page, wrap the items in `<InfiniteScroll>`, and set `data` to the prop's name:

```tsx
import { InfiniteScroll } from '@inertiajs/react';

export default function Index({ posts }) {
    return (
        <InfiniteScroll data="posts">
            {posts.data.map((post) => (
                <article key={post.id}>{post.title}</article>
            ))}
        </InfiniteScroll>
    );
}
```

See [Inertia's infinite scroll docs](https://inertiajs.com/docs/v3/data-props/infinite-scroll) for manual loading, loading states, and tables.

<a name="rendering-links-in-views"></a>
### Rendering links in views

In a [view](views.md), take the paginator as a parameter, and render its links with `view.Links`. It renders numbered links styled with Tailwind, with **Previous** and **Next** at either end, and nothing when every item fits on one page:

```templ
package views

import (
	"github.com/laravel/go-framework/pagination"
	"github.com/laravel/go-framework/view"

	"app/models"
)

templ PostsIndex(posts *pagination.Paginator[models.Post]) {
	for _, post := range posts.Items() {
		<article>{ post.Title }</article>
	}

	@view.Links(posts)
}
```

`view.SimpleLinks` renders only **Previous** and **Next**, and suits every paginator, including one from [`SimplePaginate`](#paginating-query-results) or [`CursorPaginate`](#cursor-pagination), which doesn't count its pages.

Tailwind generates only the classes it finds in your own files, so the skeleton's `resources/css/app.css` names the classes that these links use. If your application started without it, add this line, or the links render unstyled:

```css
@source inline("flex items-center justify-between gap-1 rounded-md border border-gray-200 border-gray-300 border-gray-900 bg-gray-900 hover:bg-gray-50 px-3 py-1.5 text-sm text-white text-gray-400 text-gray-700");
```

For markup of your own, link to the pages around the current one with the paginator's `PreviousPageURL` and `NextPageURL` methods, which return `""` at either end:

```templ
templ PostsIndex(posts *pagination.Paginator[models.Post]) {
	for _, post := range posts.Items() {
		<article>{ post.Title }</article>
	}

	<nav>
		if url := posts.PreviousPageURL(); url != "" {
			<a href={ templ.SafeURL(url) } rel="prev">Previous</a>
		}
		<span>Page { posts.CurrentPage() } of { posts.LastPage() }</span>
		if url := posts.NextPageURL(); url != "" {
			<a href={ templ.SafeURL(url) } rel="next">Next</a>
		}
	</nav>
}
```

For numbered links, loop over `posts.Links()`. Each link has a `URL`, a `Label`, a `Page`, and `Active`. The labels are text, such as `« Previous`, `2`, and `Next »`, and a gap's label is `...`:

```templ
<nav>
	for _, link := range posts.Links() {
		if link.URL == "" {
			<span>{ link.Label }</span>
		} else {
			<a href={ templ.SafeURL(link.URL) } class={ templ.KV("active", link.Active) }>{ link.Label }</a>
		}
	}
</nav>
```

<a name="paginator-methods"></a>
## Paginator methods

Every paginator has these methods:

| Method | Description |
| --- | --- |
| `Items()` | The items on the current page. |
| `PerPage()` | The number of items a page holds. |
| `HasMorePages()` | Whether another page follows the current page. |
| `PreviousPageURL()`, `NextPageURL()` | The URLs of the previous and next pages, or `""` at either end. |
| `Map(fn)` | A paginator with each item replaced by what `fn` returns. |
| `WithQueryString()`, `Appends(values)`, `WithPath(path)` | A paginator with other page URLs. |

Each kind of paginator adds a few of its own:

| Method | Paginators | Description |
| --- | --- | --- |
| `CurrentPage()` | `Paginator`, `SimplePaginator` | The current page number, starting at 1. |
| `URL(page)` | `Paginator`, `SimplePaginator` | The URL of a page. |
| `LastPage()` | `Paginator` | The number of the last page. |
| `Total()` | `Paginator` | The number of matching rows across all pages. |
| `Links()` | `Paginator` | The links to render, as `links` holds them. |
| `OnEachSide(count)` | `Paginator` | A paginator with `count` page links on each side of the current page in `Links`. |
| `PreviousCursor()`, `NextCursor()` | `CursorPaginator` | The cursors of the previous and next pages, or the zero cursor at either end. |
| `OnFirstPage()` | `CursorPaginator` | Whether the current page is the first page. |
