# Strings, numbers, and dates

- [Introduction](#introduction)
- [Strings](#strings)
    - [Case](#case)
    - [Plurals](#plurals)
    - [Shortening and cleaning](#shortening-and-cleaning)
- [Numbers](#numbers)
    - [Money](#money)
- [Dates](#dates)
- [In views](#in-views)

<a name="introduction"></a>
## Introduction

While building your application, you'll often reshape a value before you store or show it. A post's title becomes the slug in its URL, a column's name becomes a heading, a long post becomes a one-line preview, and an order's total in cents becomes `$1,999.50`. The `str`, `number`, and `date` packages hold functions for this work, and you may call them anywhere: in handlers, views, mail, and commands. Given a `models.Post` loaded from your database:

```go
import (
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/number"
	"github.com/laravel/go-framework/str"
)

slug := str.Slug(post.Title)             // my-first-post
preview := str.Limit(post.Body, 80)      // the first 80 characters, then ...
views := number.Abbreviate(post.Views)   // 1.3M
posted := date.ForHumans(post.CreatedAt) // 3 minutes ago
```

For upper and lower case, use the standard library's `strings.ToUpper` and `strings.ToLower`. To format a date, use its `Format` method with a layout, as in `post.CreatedAt.Format("January 2, 2006")`.

<a name="strings"></a>
## Strings

Lengths count characters, not bytes, so `str.Limit("这是一段中文", 2)` is `这是...`.

<a name="case"></a>
### Case

Case functions move a name from one convention to another, such as a type's name to a table's name, or a field to a heading:

| Function | Result |
| --- | --- |
| `str.Title("a nice title")` | `A Nice Title` |
| `str.UpperFirst("taylor otwell")` | `Taylor otwell` |
| `str.Headline("EmailNotificationSent")` | `Email Notification Sent` |
| `str.Headline("first_name")` | `First Name` |
| `str.Snake("BlogPost")` | `blog_post` |
| `str.Kebab("BlogPost")` | `blog-post` |
| `str.Studly("blog_post")` | `BlogPost` |
| `str.Camel("blog_post")` | `blogPost` |
| `str.Slug("Hello World!")` | `hello-world` |

Capitals in a row stay together, so `str.Snake("UserID")` is `user_id`. A slug keeps accented letters, so `str.Slug("Café")` is `café`.

<a name="plurals"></a>
### Plurals

`str.Plural` and `str.Singular` follow English rules, and change only the last word of a name, keeping its case:

| Function | Result |
| --- | --- |
| `str.Plural("category")` | `categories` |
| `str.Plural("child")` | `children` |
| `str.Plural("BlogPost")` | `BlogPosts` |
| `str.Singular("people")` | `person` |
| `str.Singular("blog_posts")` | `blog_post` |

Give `str.Plural` a count, and it returns the word the count needs. A page that shows how many comments a post has needs no `if` for the singular:

```html
<p>{{len .Comments}} {{plural "comment" (len .Comments)}}</p>
```

Laravel names your [models' tables](models.md#table-and-column-names) and your [resource routes' parameters](routing.md#resource-routes) with the same rules.

<a name="shortening-and-cleaning"></a>
### Shortening and cleaning

| Function | Result |
| --- | --- |
| `str.Limit("The quick brown fox", 9)` | `The quick...` |
| `str.Words("Perfectly balanced, as all things should be.", 3)` | `Perfectly balanced, as...` |
| `str.Squish("  laravel    framework  ")` | `laravel framework` |

`str.Limit` and `str.Words` leave text that's already short enough as it is, so a short comment shows without the `...`.

<a name="numbers"></a>
## Numbers

The `number` package formats numbers for people to read. Each function takes any integer or floating-point type, so a model's `int64` count and a `float64` average format the same way:

| Function | Result |
| --- | --- |
| `number.Format(1234567)` | `1,234,567` |
| `number.Format(1234.567, 2)` | `1,234.57` |
| `number.Abbreviate(1_250_000)` | `1.3M` |
| `number.FileSize(1536)` | `1.5 KB` |
| `number.Percentage(87.25, 1)` | `87.3%` |
| `number.Ordinal(22)` | `22nd` |

A half rounds away from zero, so `number.Format(1234.5)` is `1,235`. The formats are English ones, with a comma between thousands.

<a name="money"></a>
### Money

Most applications store money as a whole number of cents, so a total never picks up a floating-point error. `number.Cents` shows an amount in cents, and `number.Currency` shows one in whole units:

```go
number.Cents(199950, "USD")    // $1,999.50
number.Currency(19.5, "EUR")   // €19.50
number.Currency(1999.5, "CHF") // 1,999.50 CHF
```

`USD`, `EUR`, `GBP`, `JPY`, `CAD`, and `AUD` show their sign before the amount. Other currencies show their code after it.

Currencies without a minor unit, such as the yen and the won, show no decimals. Their amounts are stored in whole units, so `number.Cents` doesn't divide them:

```go
number.Currency(1999, "JPY") // ¥1,999
number.Cents(1999, "JPY")    // ¥1,999
```

<a name="dates"></a>
## Dates

A list of posts or notifications reads best with relative times. `date.ForHumans` describes how long ago a time was, or how long until it comes:

```go
date.ForHumans(post.CreatedAt)               // 3 minutes ago
date.ForHumans(time.Now().AddDate(0, 0, 15)) // in 2 weeks
```

To describe a length of time instead, such as how long an outage lasted, pass a `time.Duration` to `date.DurationForHumans`:

```go
date.DurationForHumans(incident.ResolvedAt.Sub(incident.StartedAt)) // 4 minutes
```

`ForHumans` measures from `time.Now`. To test a page that shows it, run the test in a [`synctest`](https://pkg.go.dev/testing/synctest) bubble, where the clock starts at a fixed time and `time.Sleep` moves it forward at once. [Rate limiting](rate-limiting.md#testing) shows a test in a bubble.

<a name="in-views"></a>
## In views

These functions are a view's filters. A view calls only the functions you give it, so add the ones your views use to `ViewFuncs` in `bootstrap/app.go`, under the names your views call. A generic function needs its type in brackets:

```go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"slug":       str.Slug,
		"title":      str.Title,
		"limit":      str.Limit,
		"plural":     str.Plural,
		"abbreviate": number.Abbreviate[int64],
		"forHumans":  date.ForHumans,
	}
},
```

```html
<!-- resources/views/posts/card.html -->

<article>
    <h2><a href="/posts/{{slug .Title}}">{{title .Title}}</a></h2>
    <p>{{limit .Body 120}}</p>
    <p>{{abbreviate .Views}} views · {{forHumans .CreatedAt}}</p>
</article>
```
