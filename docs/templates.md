# Templates

- [Introduction](#introduction)
- [Displaying data](#displaying-data)
    - [Escaping](#escaping)
    - [Passing data to scripts](#passing-data-to-scripts)
    - [Comments](#comments)
- [Control structures](#control-structures)
    - [If statements](#if-statements)
    - [Loops](#loops)
    - [Setting variables](#setting-variables)
- [Layouts](#layouts)
    - [Named slots](#named-slots)
    - [Including views](#including-views)
- [Components](#components)
    - [Component attributes](#component-attributes)
- [Laravel's helpers](#laravels-helpers)
    - [Assets with Vite](#assets-with-vite)
    - [URLs](#urls)
    - [Forms and CSRF](#forms-and-csrf)
    - [Validation errors and old input](#validation-errors-and-old-input)
    - [Users and abilities](#users-and-abilities)
    - [Session data](#session-data)
- [Formatting values](#formatting-values)
    - [Working with lists](#working-with-lists)
    - [More formatting functions](#more-formatting-functions)
- [Functions of your own](#functions-of-your-own)
- [Catching mistakes](#catching-mistakes)
    - [Dumping values](#dumping-values)
- [What isn't supported](#what-isnt-supported)

<a name="introduction"></a>
## Introduction

Most pages need more than fixed HTML. An orders page lists the signed-in user's orders, a sign-up form shows the errors from its last submission, and every page shares the same header and footer. Laravel's [views](views.md) are written with Go's own [`html/template`](https://pkg.go.dev/html/template), which escapes every value for the place it appears. It has layouts, named blocks, `if` and `range`, and Laravel adds functions for the work most pages share.

This page covers what you'll use day to day. For the rest of the syntax, see the [`text/template`](https://pkg.go.dev/text/template) package's documentation, which `html/template` shares.

A view is an `.html` file in `resources/views`. Its name is its path without the extension, with dots for slashes, so `resources/views/posts/show.html` is `posts.show`. The handler gives it one value, which the view calls `.`:

```html
<!-- resources/views/posts/show.html -->

<article>
    <h1>{{.Title}}</h1>
    <p>{{.Votes}} votes</p>
</article>
```

```go
return web.View("posts.show", post)
```

<a name="displaying-data"></a>
## Displaying data

To display a value, write it between double braces. `.` is the data the handler passed, and `.Name` reads a field or calls a method without arguments:

```html
<h1>Hello, {{.User.Name}}</h1>
<p>You have {{len .Orders}} orders, placed since {{.User.CreatedAt.Format "January 2, 2006"}}.</p>
```

A function takes its arguments after its name, separated by spaces, and parentheses group a call inside another, as in `{{len (index .Orders 0).Items}}`. A method that returns a value and an error fails the render when the error isn't nil.

An attribute's value goes between quotes, as in HTML:

```html
<img src="{{.User.AvatarURL}}" alt="{{.User.Name}}">
```

<a name="escaping"></a>
### Escaping

Every value is escaped for where it appears, so a comment that contains a `<script>` tag shows as text and never runs, and a `javascript:` link that a user typed renders as `#ZgotmplZ`, which goes nowhere. A value in a `style` attribute is checked too, so a user can't add a background image of their own. To display HTML you trust as it is, such as the output of your own Markdown renderer, [pass it as markup](views.md#passing-markup).

<a name="passing-data-to-scripts"></a>
### Passing data to scripts

Sometimes a script on the page needs your handler's data, such as the points of a chart. Inside a `<script>` element, a value is written as a JavaScript value, so a slice becomes an array and a string is quoted:

```html
<script>
    const points = {{.Points}};
</script>
```

For an attribute that holds JavaScript, such as Alpine's `x-data`, encode the value as JSON with `json`:

```html
<div x-data="{{json .Chart}}"></div>
```

<a name="comments"></a>
### Comments

`html/template` drops every HTML comment from a view, so `<!-- ... -->` never reaches the browser. For notes about the view itself, write a template comment:

```html
{{/* The public page of a published post. */}}
<h1>{{.Title}}</h1>
```

A mail view that needs Outlook's conditional comments writes them with [`mso`](mail.md#outlook).

<a name="control-structures"></a>
## Control structures

<a name="if-statements"></a>
### If statements

`if`, `else if`, and `else` choose what to render. `eq`, `ne`, `lt`, `le`, `gt`, and `ge` compare, and `and`, `or`, and `not` combine:

```html
{{if eq (len .Orders) 1}}
    <p>You have one order.</p>
{{else if gt (len .Orders) 1}}
    <p>You have {{len .Orders}} orders.</p>
{{else}}
    <p>You haven't ordered anything yet.</p>
{{end}}
```

An empty value is false, so `{{if .Orders}}` checks for any orders, and `{{if .Notes}}` for notes that aren't empty.

To render something only in one environment, such as an analytics script in production, compare the application's [environment](configuration.md) from `config`:

```html
{{if eq config.App.Env "production"}}
    <script defer src="/js/analytics.js"></script>
{{end}}
```

<a name="loops"></a>
### Loops

`range` loops over a slice, a map, or a number. Inside it, `.` is the item, and `$` is still the view's data. `else` renders when there's nothing to loop over:

```html
<ul>
    {{range $i, $user := .Users}}
        <li class="{{if eq $i 0}}first{{end}}">{{$user.Name}} of {{$.Team.Name}}</li>
    {{else}}
        <li>No users yet.</li>
    {{end}}
</ul>
```

<a name="setting-variables"></a>
### Setting variables

To name a value you use more than once, assign it to a variable. `with` does the same for one value, and skips its body when the value is empty:

```html
{{$total := orderTotal .Orders}}
<p>Total: {{$total}}</p>

{{with .Coupon}}<p>Coupon {{.Code}} applied.</p>{{end}}
```

`orderTotal` is a [function of your own](#functions-of-your-own). For more than a little logic, write a function, or work the value out in the handler and pass it in.

<a name="layouts"></a>
## Layouts

Most pages share the same structure, such as a header, a navigation bar, and a footer. Repeating that markup in every view would mean editing every view to change it. Instead, write the structure once as a layout, and mark where each page's content goes with a `block`:

```html
<!-- resources/views/layout.html -->

<!DOCTYPE html>
<html lang="en">
    <head>
        <meta charset="utf-8">
        {{head}}
        {{vite "resources/css/app.css"}}
    </head>
    <body>
        <nav><a href="/users">Users</a></nav>
        <main>
            {{block "content" .}}{{end}}
        </main>
    </body>
</html>
```

A page renders the layout, and defines its own `content`:

```html
<!-- resources/views/users/index.html -->

{{template "layout" .}}

{{define "content"}}
<ul>
    {{range .Users}}
        <li>{{.Name}}</li>
    {{end}}
</ul>
{{end}}
```

Each view renders from a set of its own, made of the view's file and the files it includes. So the `content` that `users.index` defines never shows in another page, and a page that defines no `content` keeps the layout's.

`head` renders the page's `<title>` through your application's title template, as in `Users · Laravel`, along with the description and social tags that the page's [head metadata](head.md) sets. The handler sets the title with `head.Merge(r, head.Head{Title: "Users"})`.

A page may set its own title by giving `head` one, as in `{{head "Users"}}`. `head` writes its tags where it's called, and the layout renders its `<head>` before the page's `content`, so a call inside `content` lands in the body. Wrap the layout's `head` in a block:

```html
{{block "head" .}}{{head}}{{end}}
```

Then the page defines the block, and may build the title from its data:

```html
{{define "head"}}{{head (print "Orders for " .Customer.Name)}}{{end}}
```

A layout may extend another layout. An `admin/layout.html` renders `layout` and defines `content` as its menu and a `{{block "admin" .}}{{end}}`, which its pages fill.

<a name="named-slots"></a>
### Named slots

Some layouts have more than one place for a page to fill, such as a sidebar beside the content. Give each its own `block`, with the default inside it:

```html
<aside>
    {{block "sidebar" .}}<nav><a href="/users">Users</a></nav>{{end}}
</aside>
<main>
    {{block "content" .}}{{end}}
</main>
```

A page fills the blocks it needs, and keeps the defaults of the rest:

```html
{{template "layout" .}}

{{define "sidebar"}}<p>Filter users by role.</p>{{end}}

{{define "content"}}...{{end}}
```

<a name="including-views"></a>
### Including views

To include one view in another, name it with `template`, and give it the data it needs:

```html
{{range .Posts}}
    {{template "posts.card" .}}
{{end}}
```

`template` passes one value. To pass several, build a map with `dict`, which takes names and values in pairs: `{{template "posts.card" (dict "Post" . "Compact" true)}}`.

<a name="components"></a>
## Components

Most applications repeat small pieces of markup, such as buttons and cards, across many pages. Write each piece once as a view, and include it wherever you need it. A component that wraps other markup takes it as one of its values:

```html
<!-- resources/views/components/card.html -->

<section class="card">
    <h2>{{.Title}}</h2>
    {{.Content}}
</section>
```

A view can't pass markup inline, so the page writes each card's content as a block of its own, and `render` turns the block into the value the card shows. The block reads the data that `render` gives it, here the page's:

```html
{{template "components.card" (dict "Title" "Orders" "Content" (render "orders" .))}}
{{template "components.card" (dict "Title" "Invoices" "Content" (render "invoices" .))}}

{{define "orders"}}<p>{{len .Orders}} this week</p>{{end}}
{{define "invoices"}}<p>{{len .Invoices}} unpaid</p>{{end}}
```

`render` escapes the block's values as it renders them, so the card shows the result as it is.

<a name="component-attributes"></a>
### Component attributes

A component often needs to accept extra HTML attributes, such as a class or a `data-` attribute. Take them as a map, and write them on the component's element with `merge`, which adds the component's defaults. A given `class` or `style` adds to its default, and any other given attribute replaces its default:

```html
<!-- resources/views/components/button.html -->

<button {{merge .Attrs (dict "type" "button" "class" "btn")}}>{{.Label}}</button>
```

```html
{{template "components.button" (dict "Label" "Ship order" "Attrs" (dict "type" "submit" "class" "mr-2" "data-order" .ID "disabled" (not .CanShip)))}}
```

```html
<button class="btn mr-2" data-order="42" disabled type="submit">Ship order</button>
```

`true` writes the bare name, as in `disabled`, and `false` leaves the attribute out. The attributes are escaped like any other value.

<a name="laravels-helpers"></a>
## Laravel's helpers

Laravel gives every view functions for the work most pages share, such as loading assets, linking to routes, and protecting forms. Each reads what it needs, such as the current request, from the render, so you call it without passing anything along:

| Helper | What it returns |
| --- | --- |
| `{{route "posts.show" "post" 7}}` | The URL to a named route, with its parameters as names and values |
| `{{url "/about"}}` | The URL to a path |
| `{{config.App.Name}}` | A value from the application's [configuration](configuration.md) |
| `{{vendorAsset "inspire" "inspire.css"}}` | The URL of a [package's asset](packages.md#assets) |
| `{{csrfField}}` | The hidden `_token` field for a form |
| `{{csrfToken}}` | The CSRF token itself |
| `{{methodField "PUT"}}` | The hidden `_method` field that makes a form's POST act as `PUT` |
| `{{old "title"}}`, `{{old "title" .Post.Title}}` | The value the user submitted before a failed validation, or a default |
| `{{selected "rating" 3 .Book.Rating}}` | Whether an option is the field's choice, from old input or the current value |
| `{{checked "tags" "go" .Post.Tags}}` | Whether a checkbox or radio button is checked, the same way |
| `{{error "title"}}` | The field's first validation error, or `""` |
| `{{errors}}` | Every field's validation errors, in the order the form declares its fields |
| `{{session "status"}}` | A value from the session, or nothing |
| `{{user}}` | The [logged-in user](authentication.md#retrieving-the-logged-in-user), or nothing for a guest |
| `{{if auth}}`, `{{if guest}}` | Whether there's a logged-in user, or a guest |
| `{{if can (updatePost .)}}`, `{{if cannot ...}}` | Whether the user may, or may not, do what an [ability](authorization.md) decides |
| `{{template "pagination::links" .Posts}}` | A paginator's [page links](pagination.md#rendering-links-in-views) |
| `{{head}}` | The page's title, description, and social tags, from its [head metadata](head.md) |
| `{{vite "resources/js/app.tsx"}}` | The tags that load Vite entry points |
| `{{viteReactRefresh}}` | React Fast Refresh, while Vite's development server runs |
| `{{viteAsset "resources/images/logo.png"}}` | The URL of a file that [Vite](vite.md#in-views) versioned |
| `{{dict "Title" "Orders"}}`, `{{render "orders" .}}`, `{{merge ...}}` | A map, a block's HTML, and a component's attributes, for [components](#components) |
| `{{json .Chart}}` | The value as JSON |

The helpers work in views that `web.View` renders, and that [`view.Render`](views.md#rendering-a-view-to-a-string) renders with a request. A [mail view](mail.md#mail-views), or a view that a job or a command renders, has no request, so the helpers that read it fail the render there: `csrfField`, `csrfToken`, `old`, `selected`, `checked`, `error`, `errors`, `session`, `auth`, `guest`, `can`, `cannot`, and `head`. `user` returns nothing there. `vite`, `viteAsset`, and `vendorAsset` need only the application, so they work there. `route` and `url` still work there, with URLs rooted at `APP_URL`.

<a name="assets-with-vite"></a>
### Assets with Vite

`vite` writes the `<script>` and `<link>` tags for your [Vite](vite.md) entry points, and `viteAsset` returns the URL of an image or font that Vite versioned:

```html
<head>
    {{viteReactRefresh}}
    {{vite "resources/css/app.css" "resources/js/app.tsx"}}
</head>
<img src="{{viteAsset "resources/images/logo.png"}}" alt="Acme">
```

[Asset bundling](vite.md) covers running Vite, listing entry points, and the files `viteAsset` can find.

<a name="urls"></a>
### URLs

`route` builds a URL to a [named route](routing.md#named-routes), on the host the request arrived at. Give the parameters as names and values in pairs. A parameter that isn't in the route's path goes in the query string:

```html
<a href="{{route "posts.show" "post" .ID}}">{{.Title}}</a>
<a href="{{route "posts.index" "page" 2}}">Next page</a>
```

A route that doesn't exist, or a parameter that's missing, fails the render, so a broken link shows up as an error rather than a dead link.

<a name="forms-and-csrf"></a>
### Forms and CSRF

Each form that posts to your application includes the [CSRF](csrf.md) token, which `csrfField` writes for you. HTML forms can only send `GET` and `POST`, so a form that updates or deletes adds `methodField`:

```html
<form method="POST" action="{{route "posts.update" "post" .ID}}">
    {{csrfField}}
    {{methodField "PUT"}}
    ...
</form>
```

<a name="validation-errors-and-old-input"></a>
### Validation errors and old input

After a form fails [validation](validation.md), Laravel sends the user back to it, and the page shows what went wrong and what they typed:

```html
<label for="title">Title</label>
<input id="title" name="title" value="{{old "title"}}">

{{with error "title"}}<p class="error">{{.}}</p>{{end}}
```

Name a nested field with dots, as in `{{old "address.city"}}`. `old` never returns password fields.

An edit form starts with the record's current values. Give `old` the value as its default, whatever its type, and it shows the value until the form is submitted. A number shows as text, and a `nil` pointer shows nothing. After a failed submission, the field shows what the user typed, and a field the user emptied stays empty:

```html
<input name="title" value="{{old "title" .Book.Title}}">
<input name="pages" value="{{old "pages" .Book.Pages}}">
<textarea name="notes">{{old "notes" .Book.Notes}}</textarea>
```

For a select, `selected` reports whether an option is the field's choice: what the user submitted, or else the current value. For checkboxes and radio buttons, `checked` does the same. Values match when they display the same, so the number `3` matches the submitted text `"3"`, and a list, such as a post's tags, matches any of its items:

```html
<select name="rating">
    {{range $rating := 6}}
        <option value="{{$rating}}"{{if selected "rating" $rating $.Book.Rating}} selected{{end}}>{{$rating}}</option>
    {{end}}
</select>

{{range .AllTags}}
    <input type="checkbox" name="tags[]" value="{{.}}"{{if checked "tags" . $.Post.Tags}} checked{{end}}>
{{end}}
```

A single checkbox may take a `bool` as its current value. A browser sends nothing for a box that isn't checked, so put a hidden field with the same name before the box. After a failed submission, the box then stays unchecked if the user unchecked it:

```html
<input type="hidden" name="published" value="0">
<input type="checkbox" name="published" value="1"{{if checked "published" 1 .Post.Published}} checked{{end}}>
```

To list every message above the form, loop over `errors`. It lists the fields in the order your form's struct declares them, so the list reads top to bottom like the form:

```html
{{with errors}}
    <ul class="errors">
        {{range .}}{{range .Messages}}<li>{{.}}</li>{{end}}{{end}}
    </ul>
{{end}}
```

For a form whose errors go in a [named bag](validation.md#pages-with-several-forms), pass the bag's name last: `{{error "email" "login"}}` and `{{errors "login"}}`. To show a form's errors without a redirect, such as for a form that htmx swaps in place, see [Rendering fragments](views.md#rendering-fragments).

<a name="users-and-abilities"></a>
### Users and abilities

Most layouts show something different to a logged-in user, such as their name and a **Log out** button in place of **Log in**. `auth` reports a logged-in user, and `guest` a guest. `user` returns the user, so `with` shows it only when there is one:

```html
<nav>
    {{with user}}
        <span>{{.Name}}</span>
    {{else}}
        <a href="{{route "login"}}">Log in</a>
    {{end}}
</nav>
```

To show a link only to users who may follow it, such as **Edit** on a post its author is reading, give `can` an [ability](authorization.md). `cannot` does the opposite. A view can only call the functions you give it, so add your policies to `ViewFuncs` in `bootstrap/app.go`, as [Functions of your own](#functions-of-your-own) shows. A view's values aren't pointers, so take the post as a value and pass its address on:

```go
"updatePost": func(post models.Post) auth.Ability[models.User] { return policies.UpdatePost(&post) },
```

```html
{{range .Posts}}
    <article>
        <h2>{{.Title}}</h2>
        {{if can (updatePost .)}}<a href="{{route "posts.edit" "post" .ID}}">Edit</a>{{end}}
    </article>
{{end}}
```

`can` checks the ability as `auth.Can` does in a handler, so your handler doesn't need to work out what each post's user may do. A hidden link doesn't protect anything, so the handler for the action still calls [`auth.Authorize`](authorization.md#checking-abilities).

<a name="session-data"></a>
### Session data

`session` reads a value from the session, such as a status message that a redirect [flashed](responses.md#redirecting-with-flashed-session-data). It returns nothing when the session has no value, so `with` skips its body:

```html
{{with session "status"}}<div class="alert">{{.}}</div>{{end}}
```

`csrfField`, `old`, `selected`, `checked`, `error`, and `session` need a session, so they render nothing, or return nothing, on routes outside the `web` group.

<a name="formatting-values"></a>
## Formatting values

Other template languages have filters, such as one that capitalizes a title. In a view, a function does that job, and Laravel gives every view the ones most pages need. A function that takes options takes the value last, so you may pass the value through a pipeline with `|`, as in `{{.Price | round 2}}`:

```html
<tr>
    <td>{{title .CustomerName}}</td>
    <td>{{.Status | upper}}</td>
    <td>{{date "Jan 2, 15:04" .PlacedAt}}</td>
    <td>{{forHumans .CreatedAt}}</td>
    <td>{{.Notes | default "No notes"}}</td>
</tr>
```

| Function | Result |
| --- | --- |
| `upper`, `lower` | The value's text in upper or lower case. |
| `title` | Each word capitalized: `{{title "a nice title"}}` is `A Nice Title`. |
| `date` | A `time.Time` in a [layout](https://pkg.go.dev/time#pkg-constants), `January 2, 2006` unless you give another: `{{date "Jan 2, 15:04" .PlacedAt}}`. Give a location after the layout to show it there: `{{date "Jan 2, 15:04" "America/Chicago" .PlacedAt}}`. Leave the location out for a `date` column, which holds a day rather than a moment. |
| `forHumans` | How long ago, or until, a time is: `3 minutes ago`, or `in 2 hours`. |
| `now` | The current time on the application's clock, which [time travel](testing.md#time-travel) moves in tests: `{{date "2006" now}}`. |
| `default` | A fallback for an empty value, such as `""`, `0`, `nil`, or a zero `time.Time`: `{{.Bio \| default "No bio yet."}}`. |
| `round` | A number rounded to whole numbers, or to the decimals you give: `{{round 2 .Average}}`. A [`numeric.Decimal`](database.md#dates-times-and-decimals) rounds exactly and keeps those decimals, so `{{round 2 .Price}}` of `19.5` is `19.50`. |

`date` and `forHumans` render nothing for a nil `*time.Time`, so a nullable column such as `PublishedAt` needs no `if`.

<a name="working-with-lists"></a>
### Working with lists

`len`, `index`, and `slice` come with `html/template`. Laravel adds these list functions to every view:

| Function | Result |
| --- | --- |
| `list` | A list of the values you give, such as fixed options: `{{range list "UTC" "America/Chicago"}}`. |
| `join` | The items as text, joined by a separator: `{{.Tags \| join ", "}}`. |
| `first`, `last` | The first or last item, or nothing for an empty list. |
| `sort` | The items in order, or ordered by a field: `{{range sort "Name" .Users}}`. |
| `reverse`, `unique` | The items in the opposite order, or without repeats. |
| `pluck` | A field of each item: `{{pluck "Email" .Users \| join ", "}}`. |
| `groupBy` | The items in groups that share a field, each with its `Key` and its `Items`. |
| `batch` | The items in rows of a size, for a grid: `{{range batch 3 .Products}}`. |
| `sum`, `min`, `max` | The total, smallest, or largest of the numbers, or of a field: `{{sum "Total" .Orders}}`. |
| `seq` | The numbers from 1 to a last one, or from a first to a last: `{{range seq 1 5}}`. |

A field may name a field of a field, such as `Author.Name`, and a key of a map. Money kept as [`numeric.Decimal`](database.md#dates-times-and-decimals) works in each of them: `sum` adds Decimals exactly, `sort`, `min`, and `max` compare them as numbers, and `unique` and `groupBy` treat `8.25` and `8.250` as one value. `sum` returns a Decimal even for an empty list, so a [function of your own](#functions-of-your-own) that formats a Decimal also works for a month without orders. `min` and `max` of an empty list return nothing, for `default` or `with` to handle. Here's an orders page that groups orders by their status and shows each group's total:

```html
{{range groupBy "Status" .Orders}}
    <h2>{{title .Key}} ({{len .Items}})</h2>
    <p>Total: {{sum "Total" .Items | round 2}}</p>
    <ul>
        {{range .Items}}<li>#{{.Number}}</li>{{end}}
    </ul>
{{end}}
```

<a name="more-formatting-functions"></a>
### More formatting functions

The `str`, `number`, and `date` packages have more functions than every view gets, such as `str.Slug`, `str.Limit`, and `number.Cents`. To use one in your views, add it to `ViewFuncs` in `bootstrap/app.go`. A generic function needs its type in brackets:

```go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"limit":  str.Limit,
		"plural": str.Plural,
		"cents":  number.Cents[int64],
	}
},
```

```html
<td>{{limit .Description 60}}</td>
<td>{{len .Items}} {{plural "item" (len .Items)}}</td>
<td>{{cents .TotalCents "USD"}}</td>
```

For the rest of the functions you may add, such as `str.Excerpt` and `number.FileSize`, see [Strings, numbers, and dates](strings.md).

<a name="functions-of-your-own"></a>
## Functions of your own

A helper of your own, such as one that names an order's status for your customers, is an ordinary function that you add to `ViewFuncs`. `ViewFuncs` receives `ctx`, the context of each render, so a function that needs the request or the application reads it from there, as Laravel's helpers do. Data a [middleware put on the context](views.md#sharing-data-with-all-views) is there too:

```go
// bootstrap/app.go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"statusLabel": orders.StatusLabel,
		"team":        func() *models.Team { return shared.Team(ctx) },
	}
},
```

```html
<p>{{statusLabel .Status}}</p>
{{with team}}<span>{{.Name}}</span>{{end}}
```

A function of yours with the same name as one of Laravel's replaces it in your views.

Templates pass a value to a function as it is, without converting it. A function that takes a `string` fails on a named string type, such as a `Status` of `type Status string`, with "wrong type for value; expected string". Take `any` and format the value with `fmt.Sprint`, or take your own type:

```go
"title": func(value any) string { return str.Headline(fmt.Sprint(value)) },
```

<a name="catching-mistakes"></a>
## Catching mistakes

Laravel parses every view when the application starts, so a view that doesn't parse, or that calls a function no one defined, stops the application with an error that names the file. A field or a view name that doesn't exist, such as `{{.Titel}}`, parses fine and fails only when that line renders, as a `500` with the view's name and line. Mistakes in a branch that rarely runs, such as an `{{if .Refunded}}`, can wait a long time to show up, so give each view a [test](views.md#testing-views) that renders it with each branch it has.

<a name="dumping-values"></a>
### Dumping values

When a view doesn't show what you expect, look at the data it has. `dump` renders a value in Go syntax, inside a `<pre>`, with each field on a line of its own. It shows what a pointer points to, so a nullable column reads `&"Pays by ACH"` and the logged-in user from `{{dump user}}` shows its fields:

```html
{{dump .Invoice.LineItems}}
```

```text
[]models.LineItem{
  models.LineItem{
    ID: 8,
    Description: "Design sprint",
    Notes: &"Workshop with the founders",
    Quantity: numeric.MustParse("1.50"),
  },
}
```

`dump` renders only in [debug mode](errors.md#debug-mode), so one you forget in a view never shows in production.

<a name="what-isnt-supported"></a>
## What isn't supported

Some things that other template languages offer aren't available:

- **Inline content for components.** A component can't wrap markup written in place. Write the content as a block, and pass it with `render`, as [Components](#components) shows.
- **Views chosen at run time.** `template` takes a name written in the view, not a value, so a view can't pick a component from its data.
- **Stacks and rendering once.** A view can't push content into a stack that a layout displays elsewhere, or render a script only the first time a component appears. Give the layout a [named slot](#named-slots) instead.
- **Translations.** Laravel has no translation helper for views.
