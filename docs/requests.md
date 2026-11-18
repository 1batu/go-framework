# Requests

- [Introduction](#introduction)
- [Accessing the request](#accessing-the-request)
- [Request path, host, and method](#request-path-host-and-method)
- [Request headers](#request-headers)
- [Content negotiation](#content-negotiation)
- [Cookies](#cookies)
- [Input](#input)
    - [Retrieving input](#retrieving-input)
    - [Determining if input is present](#determining-if-input-is-present)
    - [Typed input values](#typed-input-values)
    - [Binding input to a struct](#binding-input-to-a-struct)
    - [The raw body and JSON lists](#the-raw-body)
    - [Old input](#old-input)
- [Files](#files)
    - [Retrieving uploaded files](#retrieving-uploaded-files)
    - [File names, types, and extensions](#file-names-types-and-extensions)
    - [Keeping uploaded files](#keeping-uploaded-files)
- [Input in middleware](#input-in-middleware)

<a name="introduction"></a>
## Introduction

Every handler starts from the same place: what did the visitor send? A sign-up form posts a name and an email address, a search page puts its terms in the query string, and a mobile app sends JSON. Laravel's `web.Request` reads all of them, and uploaded files, through one set of methods, so a handler reads `r.String("email")` wherever the value came from.

For most forms and API endpoints, describe the input as a struct and check it with [`r.Validate`](validation.md). When the input fails its rules, Laravel redirects a browser back to the form with its errors and gives an API client a `422`. The methods on this page suit everything else: headers, cookies, uploads, and input that no struct describes.

<a name="accessing-the-request"></a>
## Accessing the request

The request is the argument of every [handler](handlers.md) and [middleware](middleware.md):

```go
package users

import "github.com/laravel/go-framework/web"

func Index(r *web.Request) *web.Response {
	search := r.String("search")

	// ...
}
```

A `web.Request` embeds Go's `*http.Request`, so everything you know from `net/http` is there under its usual name: `r.Method`, `r.URL`, `r.Header`, and `r.PathValue`. You may pass `r.Request` to any library that takes a standard request. The request is also a `context.Context`, so you pass `r` itself to a query, a cache call, or any function of your own that takes a `ctx`.

<a name="request-path-host-and-method"></a>
## Request path, host, and method

The path and the method are the standard request's fields. `r.Is` tests the path against patterns, where `*` stands for any text:

```go
import "net/http"

path := r.URL.Path // "/admin/users"

if r.Is("admin/*") {
	// ...
}

if r.Method == http.MethodPost {
	// ...
}
```

To test the route's name in place of the path, use [`r.RouteIs`](routing.md#accessing-the-current-route).

The request also describes how the visitor reached your application:

| Method | Returns |
| --- | --- |
| `r.Root()` | The scheme and host, such as `https://example.com`. |
| `r.FullURL()` | The whole URL, with its query string. |
| `r.Host` | The host, with its port when the URL has one. |
| `r.Hostname()` | The host without its port. |
| `r.IsSecure()` | Whether the request arrived over HTTPS. |
| `r.IP()` | The visitor's address. |

Behind a load balancer, the scheme, the host, and the address come from the balancer's `X-Forwarded-*` headers, which Laravel believes only once you [trust the proxy](middleware.md#trusting-proxies). Until then, every request seems to come from the load balancer over plain HTTP.

To link to the current page with its query string changed, such as for sorting or pagination, `r.FullURLWithQuery` sets parameters and `r.FullURLWithoutQuery` removes them. On `https://example.com/users?page=2`:

```go
import "net/url"

r.FullURLWithQuery(url.Values{"sort": {"name"}}) // "https://example.com/users?page=2&sort=name"
r.FullURLWithoutQuery("page")                    // "https://example.com/users"
```

To read a route parameter, such as the `{user}` in `/users/{user}`, use `r.PathValue` or `r.PathInt`, as [Route parameters](routing.md#route-parameters) shows.

<a name="request-headers"></a>
## Request headers

Read a header with the standard `r.Header.Get`, which returns `""` when the request has no such header:

```go
agent := r.Header.Get("User-Agent")
```

`r.BearerToken` returns the token of an `Authorization: Bearer` header, or `""`:

```go
token := r.BearerToken()
```

<a name="content-negotiation"></a>
## Content negotiation

One route sometimes serves both a page and its data. The `Accept` header says which the client wants. `r.Accepts` reports whether the client accepts a content type, and `r.Prefers` picks the one it likes most among those you offer:

```go
import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/resources/views"
)

func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	if r.Prefers("text/html", "application/json") == "application/json" {
		return web.JSON(user)
	}

	return web.View("users.show", user)
}
```

`Prefers` follows the `Accept` header's order and quality values. A request without an `Accept` header prefers the first type you list, and one that accepts none of them gets `""`.

To check whether the client accepts a type at all, such as before you offer a CSV export, use `r.Accepts("text/csv")`.

Most often the question is whether to answer with JSON, or what kind of client sent the request. These methods answer it:

```go
r.ExpectsJSON() // An API route, a client that prefers JSON, or a script that accepts anything
r.WantsJSON()   // JSON is the client's preferred type
r.IsJSON()      // The request's body is JSON
r.IsAJAX()      // An X-Requested-With: XMLHttpRequest request
r.IsPrefetch()  // The browser is loading the page ahead of a visit
```

Laravel uses `r.ExpectsJSON` to choose between an error page and [JSON errors](errors.md), so clients of API routes get JSON errors even without an `Accept` header.

<a name="cookies"></a>
## Cookies

To read a cookie the browser sent, such as the theme a visitor picked, use `r.Cookie`. Like the standard request's method, it returns `http.ErrNoCookie` when the browser didn't send one:

```go
theme := "light"
if c, err := r.Cookie("theme"); err == nil {
	theme = c.Value
}
```

On routes in the `web` middleware group, Laravel encrypts cookies, so `c.Value` is the decrypted value, and a cookie the browser changed reads as missing. To send or delete cookies, attach them to the response, as the [cookies guide](cookies.md#sending-cookies) describes.

<a name="input"></a>
## Input

<a name="retrieving-input"></a>
### Retrieving input

The request's input is its query string merged with its body, whether the body is a form, a multipart form, or JSON. `r.All` returns the whole of it, and `r.Input` returns one value:

```go
input := r.All() // map[string]any

name := r.Input("name")
```

A key is a dot path, so it reaches into nested JSON and into form fields named with brackets, such as `user[name]` and `tags[]`:

```go
name := r.Input("user.name")
first := r.Input("tags.0")
```

Numbered fields, such as `items[0][description]` and `items[1][description]`, arrive as a list, the same as a JSON array, so a form's rows read as a `[]any`:

```go
items, _ := r.Input("items").([]any)
```

The numbers must run from 0 with no gaps. When they don't, such as after a script removes row 1, the rows stay a `map[string]any` keyed `"0"` and `"2"`, so an error still names the row that the form sent.

`r.Only` and `r.Except` return part of the input, which suits passing it on:

```go
credentials := r.Only("email", "password")

profile := r.Except("_token", "_method")
```

When a value must come from the query string and not the body, use `r.Query`. It takes a dot path too, and returns `""` when the query string doesn't have the key:

```go
page := r.Query("page")

author := r.Query("filter.author")
```

By default, Laravel trims the white space around each string of input and turns empty strings into `nil`, so a field that a form left blank reads as missing. The [default middleware](middleware.md#customizing-the-defaults) section shows how to exclude a field.

<a name="determining-if-input-is-present"></a>
### Determining if input is present

`r.Has` reports whether the input has a key, and takes several keys when all of them must be there. `r.HasAny` needs one of them:

```go
if r.Has("name") {
	// ...
}

if r.Has("name", "email") {
	// ...
}

if r.HasAny("phone", "email") {
	// ...
}
```

`r.Filled` is stricter: the key must be there with a value that isn't `nil`, blank text, or an empty list. `r.Missing` is the opposite of `r.Has`:

```go
if r.Filled("coupon") {
	// ...
}

if r.Missing("newsletter") {
	// ...
}
```

<a name="typed-input-values"></a>
### Typed input values

`r.Input` returns an `any`: a string from a form or a query string, and the value's JSON type from a JSON body. Most of the time you know the type you want, so the request has a method for each common one. Each returns the type's zero value when the input is missing or isn't that type:

```go
name := r.String("name")
quantity := r.Int("quantity")
price := r.Float("price")
remember := r.Bool("remember")
```

`r.Bool` is true for `true`, `1`, `"1"`, `"true"`, `"on"`, and `"yes"`, which covers an HTML checkbox and a JSON boolean alike.

`r.Int` and `r.Float` parse the text a form sends, so `quantity=3` reads as `3`.

For a default, use Go's `cmp.Or`, which returns its first argument that isn't zero:

```go
import "cmp"

perPage := cmp.Or(r.Int("per_page"), 15)
```

For any other type, such as a date or a list, [bind the input to a struct](#binding-input-to-a-struct).

<a name="binding-input-to-a-struct"></a>
### Binding input to a struct

When a handler reads more than a couple of fields, describe them as a struct and let `r.Bind` fill it. It matches fields by their `json` tag and reads the same merged input, so one struct serves a form, a JSON body, and a query string:

```go
package users

import "github.com/laravel/go-framework/web"

type newUser struct {
	Name   string      `json:"name"`
	Email  string      `json:"email"`
	Age    int         `json:"age"`
	Roles  []string    `json:"roles"`
	Avatar *web.Upload `json:"avatar"`
}

func Store(r *web.Request) *web.Response {
	var input newUser
	if err := r.Bind(&input); err != nil {
		return web.Fail(err)
	}

	// ...
}
```

A field the request doesn't send keeps its zero value. A value of the wrong type, such as `age=abc`, makes `Bind` return an error that answers with a `422 Unprocessable Content` and names the field, so pass the error to `web.Fail` as it is.

`Bind` checks types and nothing else. To check input against rules, such as a required field or a maximum length, use [`r.Validate`](validation.md) instead, which binds the same way. To reject input for a reason of your own, return `web.Invalid` with the field and its message, which answers as a failed validation does. The [error handling guide](errors.md#invalid-input) describes what the visitor receives:

```go
if input.Email == "" {
	return web.Invalid("email", "The email field is required.")
}
```

<a name="the-raw-body"></a>
### The raw body and JSON lists

Laravel reads a form or JSON body before your handler runs, and leaves the bytes in place. A handler that needs them, such as one that verifies a webhook's signature, reads `r.Body` as it would in any Go program:

```go
import "io"

payload, err := io.ReadAll(r.Body)
```

Input is always a map of fields, so a JSON body that's a list or a single value, such as `[{"sku": "A-1", "quantity": 2}]`, gives the request no input. Decode the body yourself instead:

```go
package orders

import (
	"encoding/json/v2"
	"net/http"

	"github.com/laravel/go-framework/web"
)

type item struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

func Import(r *web.Request) *web.Response {
	var items []item
	if err := json.UnmarshalRead(r.Body, &items); err != nil {
		return web.Abortf(http.StatusBadRequest, "Send the items as a JSON list.")
	}

	// Import the items...
}
```

<a name="old-input"></a>
### Old input

When a form fails and you send the visitor back to it, they expect to find what they typed. Flash the input to the [session](session.md#flash-data) with the redirect, and it's there for the next request only:

```go
return web.Back().WithInput(r.All())
```

A [view](views.md) shows it with [`view.Old`](templates.md#validation-errors-and-old-input). Elsewhere, read it with `OldInput`, which also reports whether the input had the field:

```go
email, ok := r.Session().OldInput("email")
```

Laravel never keeps the `password`, `password_confirmation`, and `current_password` fields in old input, so you may flash the whole input.

<a name="files"></a>
## Files

<a name="retrieving-uploaded-files"></a>
### Retrieving uploaded files

`r.File` returns an uploaded file, or `nil` when the request has none at that key:

```go
import "net/http"

avatar := r.File("avatar")
if avatar == nil {
	return web.Abortf(http.StatusUnprocessableEntity, "Choose a photo to upload.")
}
```

`r.HasFile` reports whether the request has a file at a key. A file input left empty uploads nothing, so `r.HasFile("avatar")` is `false` for it.

For a field that sends several files, such as `<input type="file" name="photos[]" multiple>`, use `r.Files`:

```go
for _, photo := range r.Files("photos") {
	// ...
}
```

A form that uploads files needs `enctype="multipart/form-data"`. Uploads count against the route's [request limits](routing.md#request-limits), which allow 16 MiB and 20 files per request by default.

To check a file's type and size before you use it, declare it as a `*web.Upload` field of a [validated struct](validation.md#files).

<a name="file-names-types-and-extensions"></a>
### File names, types, and extensions

The client chooses a file's name and claims its type, and neither can be trusted. `Name` is what the client sent, with any directory removed. `ContentType` and `Extension` come from the file's own bytes:

```go
avatar.Name          // "holiday photo.PNG"
avatar.Size          // 482113
avatar.ContentType() // "image/png"
avatar.Extension()   // "png"
```

Decide what to accept from `ContentType`, and build the stored file's name yourself. Don't use `Name` as a path.

<a name="keeping-uploaded-files"></a>
### Keeping uploaded files

Laravel keeps an upload in a temporary file and deletes it once the response has been sent. To keep the file, store it on one of your [storage disks](filesystem.md) before your handler returns. `Store` saves it in a directory under a random name with the right extension, and returns its path on the disk:

```go
package avatars

import (
	"net/http"

	"github.com/laravel/go-framework/storage"
	"github.com/laravel/go-framework/web"
)

func Store(r *web.Request) *web.Response {
	avatar := r.File("avatar")
	if avatar == nil || avatar.ContentType() != "image/png" {
		return web.Abortf(http.StatusUnprocessableEntity, "Upload a PNG image.")
	}

	path, err := avatar.Store(r, storage.From(r).Disk("public"), "avatars")
	if err != nil {
		return web.Fail(err)
	}

	// Save the path on the user...

	return web.Back().With("status", "Photo saved.")
}
```

`StoreAs` takes the name to store the file under. [File uploads](filesystem.md#file-uploads) covers both.

`avatar.Path()` returns the temporary file's location, for a library that takes a path. To read a small file whole, such as a CSV to import, pass the path to `os.ReadFile`:

```go
contents, err := os.ReadFile(avatar.Path())
```

<a name="input-in-middleware"></a>
## Input in middleware

A [middleware](middleware.md) may change the input for everything that runs after it. `r.Merge` adds values, replacing the keys the input already has, and `r.Replace` swaps the whole input:

```go
r.Merge(map[string]any{"locale": "en"})
```

`r.Transform` applies a function to every value, and receives each value's dot path. This middleware lowercases every email address before a handler sees it:

```go
package input

import (
	"strings"

	"github.com/laravel/go-framework/web"
)

func LowercaseEmails(r *web.Request, next web.Next) *web.Response {
	r.Transform(func(key string, value any) any {
		if email, ok := value.(string); ok && key == "email" {
			return strings.ToLower(email)
		}

		return value
	})

	return next(r)
}
```

In [global middleware](middleware.md#global-middleware), which runs before the route's [limits](routing.md#request-limits) are known, use `Transform`. It waits for the body to be read, while `Merge` and the input methods read the body as soon as you call them.
