# Templates

- [Introduction](#introduction)
- [Displaying data](#displaying-data)
    - [Escaping](#escaping)
    - [Comments](#comments)
- [Control structures](#control-structures)
    - [If statements](#if-statements)
    - [Loops](#loops)
    - [Setting variables](#setting-variables)
- [Layouts](#layouts)
    - [Including views](#including-views)
- [Laravel's helpers](#laravels-helpers)
    - [Assets with Vite](#assets-with-vite)
    - [URLs](#urls)
    - [Forms and CSRF](#forms-and-csrf)
    - [Validation errors and old input](#validation-errors-and-old-input)
    - [Session data](#session-data)
- [Functions of your own](#functions-of-your-own)
- [Whitespace control](#whitespace-control)

<a name="introduction"></a>
## Introduction

Most pages need more than fixed HTML. An orders page lists the signed-in user's orders, a sign-up form shows the errors from its last submission, and every page shares the same header and footer. Laravel's [views](views.md) are Go [`html/template`](https://pkg.go.dev/html/template) templates, with layouts, loops, and helpers for that work.

This page covers what you'll use day to day. For the rest of the syntax, see the [`text/template`](https://pkg.go.dev/text/template) documentation, which `html/template` shares.

<a name="displaying-data"></a>
## Displaying data

To display the data given to a view, write its field after a dot, between double braces. If a handler renders `web.View("welcome", map[string]any{"name": "Samantha"})`, the view may display the name like this:

```html
<h1>Hello, {{.name}}</h1>
```

A struct's exported fields and methods work the same way, as in `{{.User.Name}}`, and functions take their arguments after a space, as in `{{len .orders}}`. A map key that the data doesn't have displays as nothing.

<a name="escaping"></a>
### Escaping

Every value is escaped for where it appears, so a user's name can't add HTML to your page. In an attribute it's escaped for the attribute, in an `href` for a URL, and inside a `<script>` as a JavaScript value. So you may pass a value to a script directly:

```html
<script>
    const user = {{.user}};
</script>
```

Here `user` becomes a JavaScript object, encoded as JSON. To display HTML you trust as it is, such as the output of your own Markdown renderer, give the view a `template.HTML` value. Never convert user input to `template.HTML`.

<a name="comments"></a>
### Comments

Comments aren't sent to the browser:

```html
{{/* This comment won't be in the rendered HTML. */}}
```

<a name="control-structures"></a>
## Control structures

<a name="if-statements"></a>
### If statements

`if` treats `false`, `0`, `nil`, and empty text, lists, and maps as false. `else if` and `else` work as you'd expect:

```html
{{if eq (len .records) 1}}
    I have one record!
{{else if gt (len .records) 1}}
    I have multiple records!
{{else}}
    I don't have any records!
{{end}}
```

`with` is an `if` that also sets the dot to the value, which reads well for optional data:

```html
{{with .user}}
    Signed in as {{.Name}}
{{end}}
```

<a name="loops"></a>
### Loops

`range` loops over a list or a map. Inside it, the dot is the item, and `else` runs when there are none:

```html
<ul>
    {{range .users}}
        <li>{{.Name}}</li>
    {{else}}
        <li>No users yet.</li>
    {{end}}
</ul>
```

To also have the index, or a map's key, name the variables:

```html
{{range $i, $user := .users}}
    <p>{{$i}}: {{$user.Name}}</p>
{{end}}
```

Inside a loop, `$` is still the view's whole data, so `{{$.title}}` reads a field from outside the loop.

<a name="setting-variables"></a>
### Setting variables

To name a value you use more than once, assign it to a variable. A variable lasts until the end of the block it's set in:

```html
{{$count := len .orders}}
<p>You have {{$count}} orders.</p>
```

<a name="layouts"></a>
## Layouts

Most pages share a layout: the same `<head>`, header, and footer around different content. Write the layout as a view whose changing parts are `{{block}}`s. The text inside a block is its default:

```html
<!-- resources/views/layouts/app.html -->

<!DOCTYPE html>
<html lang="en">
    <head>
        <title>{{block "title" .}}My application{{end}}</title>
    </head>
    <body>
        <main>
            {{block "content" .}}{{end}}
        </main>
    </body>
</html>
```

A page uses the layout with `{{template}}`, passing its data on with the dot, and fills the blocks with `{{define}}`:

```html
<!-- resources/views/posts/create.html -->

{{template "layouts.app" .}}

{{define "title"}}New post{{end}}

{{define "content"}}
    <h1>Write a post</h1>
{{end}}
```

A page that doesn't define a block gets the layout's default, so this page keeps the layout's title:

```html
<!-- resources/views/about.html -->

{{template "layouts.app" .}}

{{define "content"}}
    <p>We make things.</p>
{{end}}
```

Laravel parses each page with only the views it uses, so two pages that both define `content` never meet.

<a name="including-views"></a>
### Including views

`{{template}}` includes any other view by name. Pass it the data it needs, such as one item in a loop:

```html
{{range .posts}}
    {{template "posts.card" .}}
{{end}}
```

```html
<!-- resources/views/posts/card.html -->

<article>
    <h2>{{.Title}}</h2>
</article>
```

<a name="laravels-helpers"></a>
## Laravel's helpers

Every view may call these functions, which know the current request:

| Helper | What it returns |
| --- | --- |
| `{{route "users.show" "user" 7}}` | The URL to a named route, with its parameters as names and values |
| `{{url "/about"}}` | The URL to a path |
| `{{vendorAsset "inspire" "inspire.css"}}` | The URL to a [package's](packages.md#assets) file, with a hash that changes with the file |
| `{{csrfField}}` | The hidden `_token` field for a form |
| `{{csrfToken}}` | The CSRF token itself |
| `{{methodField "PUT"}}` | The hidden `_method` field that makes a form's POST act as `PUT` |
| `{{old "title"}}`, `{{old "title" "Untitled"}}` | The value the user submitted before a failed validation, or a default |
| `{{error "title"}}` | The field's first validation error, or nothing |
| `{{errors}}` | Every field's validation errors |
| `{{session "status"}}` | A value from the session |
| `{{vite "resources/js/app.tsx"}}` | The tags that load Vite entry points |
| `{{viteReactRefresh}}` | React Fast Refresh, while Vite's development server runs |

<a name="assets-with-vite"></a>
### Assets with Vite

`vite` writes the `<script>` and `<link>` tags for your [Vite](https://vite.dev) entry points. While `npm run dev` runs, they load from Vite's development server, with hot reloading. Otherwise they load the build that `npm run build` wrote to `public/build`:

```html
<head>
    {{viteReactRefresh}}
    {{vite "resources/css/app.css" "resources/js/app.tsx"}}
</head>
```

`viteReactRefresh` is for React and renders nothing without the development server. Until you run `npm run build` or `npm run dev`, `vite` writes an HTML comment in place of the tags and logs a warning, so a page with no styles usually means there's no build yet. Outside debug mode, Laravel reads the build once, so restart your application after you deploy a new one.

<a name="urls"></a>
### URLs

`route` builds a URL to a [named route](routing.md#named-routes). Give the parameters as names and values in pairs:

```html
<a href="{{route "posts.show" "post" .post.ID}}">{{.post.Title}}</a>
```

A route that doesn't exist, or a parameter that's missing, fails the render, so a broken link shows up as an error rather than a dead link.

<a name="forms-and-csrf"></a>
### Forms and CSRF

Each form that posts to your application includes the [CSRF](csrf.md) token, which `csrfField` writes for you. HTML forms can only send `GET` and `POST`, so a form that updates or deletes adds `methodField`:

```html
<form method="POST" action="{{route "posts.update" "post" .post.ID}}">
    {{csrfField}}
    {{methodField "PUT"}}

    ...
</form>
```

<a name="validation-errors-and-old-input"></a>
### Validation errors and old input

After a form fails [validation](validation.md), the user is sent back to it, and the page shows what went wrong and what they typed:

```html
<label for="title">Title</label>
<input id="title" name="title" value="{{old "title"}}">

{{with error "title"}}
    <p class="error">{{.}}</p>
{{end}}
```

To list every message above the form, loop over `errors`:

```html
{{with errors}}
    <ul class="errors">
        {{range $field, $messages := .}}
            {{range $messages}}<li>{{.}}</li>{{end}}
        {{end}}
    </ul>
{{end}}
```

For a form whose errors go in a [named bag](validation.md#pages-with-several-forms), pass the bag's name: `{{error "email" "login"}}` and `{{errors "login"}}`.

<a name="session-data"></a>
### Session data

`session` reads a value from the session, such as a status message that a redirect [flashed](responses.md#redirecting-with-flashed-session-data):

```html
{{with session "status"}}
    <div class="alert">{{.}}</div>
{{end}}
```

<a name="functions-of-your-own"></a>
## Functions of your own

To give every view a function of your own, such as one that formats prices, pass it to the `ViewFuncs` option in `bootstrap/app.go`:

```go
package bootstrap

import (
	"fmt"
	"html/template"

	laravel "github.com/laravel/go-framework"

	"app/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
		ViewFuncs: template.FuncMap{
			"price": func(cents int) string {
				return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
			},
		},
	}
}
```

A view then calls it like any other function:

```html
<p>Total: {{price .order.TotalCents}}</p>
```

<a name="whitespace-control"></a>
## Whitespace control

A dash and a space inside the braces trim the whitespace on that side, so this renders `<p>Taylor</p>` on one line:

```html
<p>
    {{- .name -}}
</p>
```
