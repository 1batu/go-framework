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
    - [Rendering markup once](#rendering-markup-once)
- [Laravel's helpers](#laravels-helpers)
    - [Assets with Vite](#assets-with-vite)
    - [URLs](#urls)
    - [Forms and CSRF](#forms-and-csrf)
    - [Validation errors and old input](#validation-errors-and-old-input)
    - [Users and abilities](#users-and-abilities)
    - [Session data](#session-data)
- [Formatting values](#formatting-values)
- [Functions of your own](#functions-of-your-own)
- [What isn't supported](#what-isnt-supported)

<a name="introduction"></a>
## Introduction

Most pages need more than fixed HTML. An orders page lists the signed-in user's orders, a sign-up form shows the errors from its last submission, and every page shares the same header and footer. Laravel's [views](views.md) are written with [templ](https://templ.guide), a language for HTML components that compiles to Go. It has layouts, components with slots, and Go's own `if`, `for`, and `switch` for that work, and the compiler checks every value a view uses.

This page covers what you'll use day to day. For the rest of the syntax, see templ's [syntax and usage](https://templ.guide/syntax-and-usage/basic-syntax) guide.

A `.templ` file is a Go file with one addition: a `templ` declaration, which looks like a function and returns a component. Its body is HTML:

```templ
// resources/views/posts.templ

package views

import "app/models"

templ PostsShow(post models.Post) {
	<article>
		<h1>{ post.Title }</h1>
		<p>{ post.Votes } votes</p>
	</article>
}
```

Outside `templ` declarations, a `.templ` file holds ordinary Go: imports, types, and functions.

<a name="displaying-data"></a>
## Displaying data

To display a value, write a Go expression between single braces:

```templ
<h1>Hello, { user.Name }</h1>
<p>You have { len(orders) } orders, placed since { user.CreatedAt.Format("January 2, 2006") }.</p>
```

An expression may display a string, a number, or a boolean, and may call any function or method, as `user.CreatedAt.Format` does here. An expression may also return a string and an error, as in `{ price(order) }` when `price` returns `(string, error)`, and the error fails the render.

An attribute's value is an expression too, without quotes:

```templ
<img src={ user.AvatarURL } alt={ user.Name }/>
```

<a name="escaping"></a>
### Escaping

Every value is escaped for where it appears, so a comment that contains a `<script>` tag shows as text and never runs, and a `javascript:` link that a user typed can't run code. To display HTML you trust as it is, such as the output of your own Markdown renderer, [pass it as markup](views.md#passing-markup).

<a name="passing-data-to-scripts"></a>
### Passing data to scripts

Sometimes a script on the page needs your handler's data, such as the points of a chart. Inside a `<script>` element, write the value between double braces, and templ encodes it as a JavaScript value:

```templ
<script>
	const points = {{ points }};
</script>
```

For an attribute that holds JavaScript, such as Alpine's `x-data`, encode the value as JSON with `templ.JSONString`:

```templ
<div x-data={ templ.JSONString(map[string]any{"points": points}) }></div>
```

To leave a value in the page for your own script to read, `templ.JSONScript` renders a JSON `<script>` element with an ID, as in `@templ.JSONScript("points", points)`.

<a name="comments"></a>
### Comments

HTML comments reach the browser, so for notes about the view itself, use Go comments outside the `templ` declarations:

```templ
// PostsShow is the public page of a published post.
templ PostsShow(post models.Post) {
	<!-- Visible in the page's source. -->
	<h1>{ post.Title }</h1>
}
```

<a name="control-structures"></a>
## Control structures

Views use Go's own `if`, `switch`, and `for`, with HTML in their bodies.

<a name="if-statements"></a>
### If statements

`if`, `else if`, and `else` choose what to render:

```templ
if len(orders) == 1 {
	<p>You have one order.</p>
} else if len(orders) > 1 {
	<p>You have { len(orders) } orders.</p>
} else {
	<p>You haven't ordered anything yet.</p>
}
```

`switch` works too, as in `switch order.Status { case "shipped": ... }`.

To render something only in one environment, such as an analytics script in production, compare the application's [environment](configuration.md) from `config.From(ctx)`:

```templ
if config.From(ctx).App.Env == config.Production {
	<script defer src="/js/analytics.js"></script>
}
```

<a name="loops"></a>
### Loops

`for` loops over a slice, a map, or a number, as in Go:

```templ
<ul>
	for i, user := range users {
		<li class={ templ.KV("first", i == 0) }>{ user.Name }</li>
	}
</ul>
```

There's no `else` for an empty loop, so check the length first:

```templ
if len(users) == 0 {
	<p>No users yet.</p>
}
```

`templ.KV("first", i == 0)` adds the `first` class only when the condition is true. A class attribute takes several classes and conditions, as in `class={ "user", templ.KV("first", i == 0) }`.

<a name="setting-variables"></a>
### Setting variables

To name a value you use more than once, assign it in an `if`, or in a Go block between `{{` and `}}`:

```templ
{{ total := orderTotal(orders) }}
<p>Total: { total }</p>
```

For more than a line of Go, write a function next to the view and call it.

<a name="layouts"></a>
## Layouts

Most pages share the same structure, such as a header, a navigation bar, and a footer. Repeating that markup in every view would mean editing every view to change it. Instead, write the structure once as a layout, and display each page's content where `{ children... }` goes:

```templ
// resources/views/layout.templ

package views

import (
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/view"
)

templ Layout(title string) {
	<!DOCTYPE html>
	<html lang="en">
		<head>
			<meta charset="utf-8"/>
			@view.Head(head.Head{Title: title})
			@view.Vite("resources/css/app.css")
		</head>
		<body>
			<nav><a href="/users">Users</a></nav>
			<main>
				{ children... }
			</main>
		</body>
	</html>
}
```

A page renders the layout with `@` and gives it the content between braces:

```templ
// resources/views/users.templ

templ UsersIndex(users []models.User) {
	@Layout("Users") {
		<ul>
			for _, user := range users {
				<li>{ user.Name }</li>
			}
		</ul>
	}
}
```

`view.Head` renders the page's `<title>` through your application's title template, as in `Users · Laravel`, along with the description and social tags that the page's [head metadata](head.md) sets. A layout may use another layout the same way, such as an `AdminLayout` that renders `Layout` with an admin menu above its own `{ children... }`.

<a name="named-slots"></a>
### Named slots

Some layouts have more than one place for a page to fill, such as a sidebar beside the content. Take each extra part as a `templ.Component` parameter, and render it with `@`. A `nil` part keeps the layout's default:

```templ
templ Layout(title string, sidebar templ.Component) {
	<aside>
		if sidebar != nil {
			@sidebar
		} else {
			<nav><a href="/users">Users</a></nav>
		}
	</aside>
	<main>
		{ children... }
	</main>
}
```

A page passes the part as another view:

```templ
templ UsersIndex(users []models.User) {
	@Layout("Users", usersSidebar()) {
		...
	}
}

templ usersSidebar() {
	<p>Filter users by role.</p>
}
```

<a name="including-views"></a>
### Including views

To include one view in another, render it with `@`, giving it the data it needs as arguments:

```templ
for _, post := range posts {
	@PostCard(post)
}
```

<a name="components"></a>
## Components

Most applications repeat small pieces of markup, such as buttons and cards, across many pages. Every view is a component, so write each piece once as a view with parameters, and use it wherever you need it. A component that wraps other markup displays it with `{ children... }`, as a layout does:

```templ
// resources/views/components.templ

package views

templ Card(title string) {
	<section class="card">
		<h2>{ title }</h2>
		{ children... }
	</section>
}
```

```templ
@Card("Orders") {
	<p>{ len(orders) } this week</p>
}
@Card("Invoices") {
	<p>{ len(invoices) } unpaid</p>
}
```

Each card shows its own content. For a component with many settings, take a struct, so each use names only what it sets, as in `@Alert(AlertProps{Kind: "warning", Dismissible: true})`.

<a name="component-attributes"></a>
### Component attributes

A component often needs to accept extra HTML attributes, such as a class or a `data-` attribute. Take them as `templ.Attributes`, and spread them on the component's element with `view.Merge`, which sets the component's defaults. A given `class` or `style` adds to its default, and any other given attribute replaces its default:

```templ
templ Button(attrs templ.Attributes) {
	<button { view.Merge(attrs, templ.Attributes{"type": "button", "class": "btn"})... }>
		{ children... }
	</button>
}
```

```templ
@Button(templ.Attributes{"type": "submit", "class": "mr-2", "data-order": order.ID, "disabled": !order.CanShip}) {
	Ship order
}
```

```html
<button class="btn mr-2" data-order="42" disabled type="submit">Ship order</button>
```

`true` displays the bare name, as in `disabled`, and `false` leaves the attribute out. The attributes are escaped like any other value.

<a name="rendering-markup-once"></a>
### Rendering markup once

Some components need a script or a stylesheet on the page, such as a chart that loads a charting library. When a page shows ten charts, it should load the library once. Wrap that markup in a handle from `templ.NewOnceHandle`, and it renders the first time the page uses the component:

```templ
var chartScript = templ.NewOnceHandle()

templ Chart(points []int) {
	@chartScript.Once() {
		<script src="/js/chart.js"></script>
	}
	<canvas data-points={ templ.JSONString(points) }></canvas>
}
```

<a name="laravels-helpers"></a>
## Laravel's helpers

Laravel has functions for the work most pages share, such as loading assets, linking to routes, and protecting forms. Most are in the `view` package, and a few belong to the package they come from, such as `urls` and `auth`. The helpers that read the current request take `ctx`, the context that templ gives every view. Those that render markup are components, which you render with `@`:

| Helper | What it returns |
| --- | --- |
| `urls.Route(ctx, "posts.show", "post", 7)` | The URL to a named route, with its parameters as names and values |
| `urls.To(ctx, "/about")` | The URL to a path |
| `view.VendorAsset(ctx, "inspire", "inspire.css")` | The URL of a [package's asset](packages.md#assets) |
| `@view.CSRFField()` | The hidden `_token` field for a form |
| `view.CSRFToken(ctx)` | The CSRF token itself |
| `@view.MethodField("PUT")` | The hidden `_method` field that makes a form's POST act as `PUT` |
| `view.Old(ctx, "title")`, `view.Old(ctx, "title", post.Title)` | The value the user submitted before a failed validation, or a default |
| `view.Selected(ctx, "rating", 3, book.Rating)` | Whether an option is the field's choice, from old input or the current value |
| `view.Checked(ctx, "tags", "go", post.Tags)` | Whether a checkbox or radio button is checked, the same way |
| `view.Error(ctx, "title")` | The field's first validation error, or `""` |
| `view.Errors(ctx)` | Every field's validation errors, in the order the form declares its fields |
| `view.Session[string](ctx, "status")` | A value from the session, and whether it's there |
| `auth.User[models.User](ctx)` | The [logged-in user](authentication.md#retrieving-the-logged-in-user), or nil for a guest |
| `@view.Auth()`, `@view.Guest()` | Their content, only for a logged-in user, or only for a guest |
| `@view.Can(policies.UpdatePost(&post))`, `@view.Cannot(...)` | Their content, only when the user may, or may not, do what an [ability](authorization.md) decides |
| `@view.Links(posts)`, `@view.SimpleLinks(posts)` | A paginator's [page links](pagination.md#rendering-links-in-views) |
| `@view.Head(head.Head{Title: "Users"})` | The page's title, description, and social tags, from its [head metadata](head.md) |
| `@view.Vite("resources/js/app.tsx")` | The tags that load Vite entry points |
| `@view.ViteReactRefresh()` | React Fast Refresh, while Vite's development server runs |

The helpers work in views that `web.View` renders, and that [`view.Render`](views.md#rendering-a-view-to-a-string) renders with a request. A [mail view](mail.md#mail-views), or a view that a job renders, has no request, so the helpers that read it, such as `view.CSRFField` and `view.Old`, panic in it. `view.Vite` and `view.VendorAsset` need only the application, so they work there. `urls.Route` and `urls.To` still work there, with URLs rooted at `APP_URL`. Any view may read the application's [configuration](configuration.md) with `config.From(ctx)`.

<a name="assets-with-vite"></a>
### Assets with Vite

`view.Vite` writes the `<script>` and `<link>` tags for your [Vite](https://vite.dev) entry points. While `npm run dev` runs, they load from Vite's development server, with hot reloading. Otherwise they load the build that `npm run build` wrote to `public/build`:

```templ
<head>
	@view.ViteReactRefresh()
	@view.Vite("resources/css/app.css", "resources/js/app.tsx")
</head>
```

List each entry point in `input` in `vite.config.ts`. `view.ViteReactRefresh` is for React and renders nothing without the development server. Until you run `npm run build` or `npm run dev`, `view.Vite` writes an HTML comment in place of the tags and logs a warning, so a page with no styles usually means there's no build yet.

<a name="urls"></a>
### URLs

`urls.Route` builds a URL to a [named route](routing.md#named-routes), on the host the request arrived at. Give the parameters as names and values in pairs. A parameter that isn't in the route's path goes in the query string:

```templ
<a href={ urls.Route(ctx, "posts.show", "post", post.ID) }>{ post.Title }</a>
<a href={ urls.Route(ctx, "posts.index", "page", 2) }>Next page</a>
```

A route that doesn't exist, or a parameter that's missing, fails the render, so a broken link shows up as an error rather than a dead link.

<a name="forms-and-csrf"></a>
### Forms and CSRF

Each form that posts to your application includes the [CSRF](csrf.md) token, which `view.CSRFField` writes for you. HTML forms can only send `GET` and `POST`, so a form that updates or deletes adds `view.MethodField`:

```templ
<form method="POST" action={ urls.Route(ctx, "posts.update", "post", post.ID) }>
	@view.CSRFField()
	@view.MethodField("PUT")
	...
</form>
```

<a name="validation-errors-and-old-input"></a>
### Validation errors and old input

After a form fails [validation](validation.md), Laravel sends the user back to it, and the page shows what went wrong and what they typed:

```templ
<label for="title">Title</label>
<input id="title" name="title" value={ view.Old(ctx, "title") }/>

if message := view.Error(ctx, "title"); message != "" {
	<p class="error">{ message }</p>
}
```

Name a nested field with dots, as in `view.Old(ctx, "address.city")`. `view.Old` never returns password fields.

An edit form starts with the record's current values. Give `view.Old` the value as its default, whatever its type, and it shows the value until the form is submitted. A number shows as text, and a `nil` pointer shows nothing. After a failed submission, the field shows what the user typed, and a field the user emptied stays empty:

```templ
<input name="title" value={ view.Old(ctx, "title", book.Title) }/>
<input name="pages" value={ view.Old(ctx, "pages", book.Pages) }/>
<textarea name="notes">{ view.Old(ctx, "notes", book.Notes) }</textarea>
```

For a select, `view.Selected` reports whether an option is the field's choice: what the user submitted, or else the current value. For checkboxes and radio buttons, `view.Checked` does the same. An attribute written with `?=`, as in `selected?={ ... }`, renders only when its value is true. Values match when they display the same, so the number `3` matches the submitted text `"3"`, and a list, such as a post's tags, matches any of its items:

```templ
<select name="rating">
	for rating := range 6 {
		<option value={ strconv.Itoa(rating) } selected?={ view.Selected(ctx, "rating", rating, book.Rating) }>{ rating }</option>
	}
</select>

for _, tag := range allTags {
	<input type="checkbox" name="tags[]" value={ tag } checked?={ view.Checked(ctx, "tags", tag, post.Tags) }/>
}
```

A single checkbox may take a `bool` as its current value. A browser sends nothing for a box that isn't checked, so put a hidden field with the same name before the box. After a failed submission, the box then stays unchecked if the user unchecked it:

```templ
<input type="hidden" name="published" value="0"/>
<input type="checkbox" name="published" value="1" checked?={ view.Checked(ctx, "published", 1, post.Published) }/>
```

To list every message above the form, loop over `view.Errors`. It lists the fields in the order your form's struct declares them, so the list reads top to bottom like the form:

```templ
if errors := view.Errors(ctx); len(errors) > 0 {
	<ul class="errors">
		for _, field := range errors {
			for _, message := range field.Messages {
				<li>{ message }</li>
			}
		}
	</ul>
}
```

For a form whose errors go in a [named bag](validation.md#pages-with-several-forms), pass the bag's name last: `view.Error(ctx, "email", "login")` and `view.Errors(ctx, "login")`. To show a form's errors without a redirect, such as for a form that htmx swaps in place, see [Rendering fragments](views.md#rendering-fragments).

<a name="users-and-abilities"></a>
### Users and abilities

Most layouts show something different to a logged-in user, such as their name and a **Log out** button in place of **Log in**. `view.Auth` renders what it wraps only for a logged-in user, and `view.Guest` only for a guest:

```templ
<nav>
	@view.Auth() {
		<span>{ user(ctx).Name }</span>
	}
	@view.Guest() {
		<a href={ urls.Route(ctx, "login") }>Log in</a>
	}
</nav>
```

`user` is a function of your own, in `resources/views/auth.go`, that returns your `User` type. `auth.User` takes your user type in brackets, so naming it once keeps your views short:

```go
package views

import (
	"github.com/laravel/go-framework/auth"

	"app/models"
)

// user returns the logged-in user, or nil for a guest.
var user = auth.User[models.User]
```

To show a link only to users who may follow it, such as **Edit** on a post its author is reading, give `view.Can` an [ability](authorization.md). `view.Cannot` does the opposite:

```templ
for _, post := range posts {
	<article>
		<h2>{ post.Title }</h2>
		@view.Can(policies.UpdatePost(&post)) {
			<a href={ urls.Route(ctx, "posts.edit", "post", post.ID) }>Edit</a>
		}
	</article>
}
```

`view.Can` checks the ability as `auth.Can` does in a handler, so your handler doesn't need to work out what each post's user may do. A hidden link doesn't protect anything, so the handler for the action still calls [`auth.Authorize`](authorization.md#checking-abilities).

<a name="session-data"></a>
### Session data

`view.Session` reads a value from the session, such as a status message that a redirect [flashed](responses.md#redirecting-with-flashed-session-data). Name the value's type in brackets, as `session.Value` does in a handler. The second result reports whether the session has a value of that type:

```templ
if status, ok := view.Session[string](ctx, "status"); ok {
	<div class="alert">{ status }</div>
}
```

`view.CSRFField`, `view.Old`, `view.Selected`, `view.Checked`, `view.Error`, and `view.Session` need a session, so they render nothing, or return nothing, on routes outside the `web` group.

<a name="formatting-values"></a>
## Formatting values

Other template languages have filters, such as one that capitalizes a title. In a view, any Go function does that job, and the `str`, `number`, and `date` packages have the ones most pages need:

```templ
import (
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/number"
	"github.com/laravel/go-framework/str"

	"app/models"
)

templ OrderRow(order models.Order) {
	<tr>
		<td>{ str.Title(order.CustomerName) }</td>
		<td>{ len(order.Items) } { str.Plural("item", len(order.Items)) }</td>
		<td>{ number.Cents(order.TotalCents, "USD") }</td>
		<td>{ date.ForHumans(order.CreatedAt) }</td>
	</tr>
}
```

[Strings, numbers, and dates](strings.md) lists every function, such as `str.Slug`, `str.Limit`, and `number.FileSize`.

<a name="functions-of-your-own"></a>
## Functions of your own

A view may call any Go function, so a helper of your own, such as one that names an order's status for your customers, is an ordinary function in your `views` package or any package it imports:

```go
// resources/views/format.go

package views

func statusLabel(status string) string {
	switch status {
	case "shipped":
		return "On its way"
	case "delivered":
		return "Delivered"
	default:
		return "Being prepared"
	}
}
```

```templ
<p>{ statusLabel(order.Status) }</p>
```

A helper that needs the request or the application takes `ctx` from the view, as Laravel's helpers do, so it may call `config.From(ctx)` or `auth.User`. Data a [middleware put on the context](views.md#sharing-data-with-all-views) is there too.

<a name="what-isnt-supported"></a>
## What isn't supported

Some things that other template languages offer aren't available:

- **Views by name.** Views are Go functions, so a handler names a view by calling it, as in `views.Greeting("James")`, not with a string.
- **Stacks.** A view can't push content into a stack that a layout displays elsewhere. Give the layout a [named slot](#named-slots) instead.
- **Translations.** Laravel has no translation helper for views.
