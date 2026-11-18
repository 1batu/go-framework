# Inertia

- [Introduction](#introduction)
- [The Inertia middleware](#the-inertia-middleware)
- [The root view](#the-root-view)
- [Rendering pages](#rendering-pages)
    - [Props](#props)
    - [Lazy, deferred, and other props](#lazy-deferred-and-other-props)
- [Shared data](#shared-data)
- [Forms](#forms)
    - [Validation errors](#validation-errors)
    - [Flash data](#flash-data)
    - [Redirects](#redirects)
- [Error pages](#error-pages)
    - [Rendering an error as a page](#rendering-an-error-as-a-page)
    - [Expired pages](#expired-pages)
- [History encryption](#history-encryption)
- [Live props](#live-props)
    - [Set up the client](#set-up-the-client)
    - [Listen on one channel](#listen-on-one-channel)
    - [Throttle reloads](#throttle-reloads)
    - [Broadcast new values](#broadcast-new-values)
- [Asset versioning](#asset-versioning)
- [Server-side rendering](#server-side-rendering)
- [Testing pages](#testing-pages)
    - [Testing partial reloads](#testing-partial-reloads)

<a name="introduction"></a>
## Introduction

Building a single-page application usually means building two applications: a JSON API on the server, and a client in the browser that routes and loads data from it. Every change to one then needs a matching change to the other. [Inertia](https://inertiajs.com) lets you skip the API. You write routes and handlers as you would for any other page, and each handler renders a React, Vue, or Svelte page component with the props it needs.

Inertia support is built into Laravel, in the `inertia` package. The [application skeleton](installation.md) comes set up with React, TypeScript, Tailwind, and [Vite](vite.md), and adds the Inertia middleware for you, so you may start by [rendering a page](#rendering-pages).

<a name="the-inertia-middleware"></a>
## The Inertia middleware

Inertia pages need `inertia.Middleware` on their routes. The skeleton adds it to the `web` [middleware group](middleware.md) in `bootstrap/app.go`, after the [authentication](authentication.md) middleware, shares the application's name and the logged-in user with every page, and renders errors with the `Error` page component:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/resources"
)

func Options() laravel.Options {
	return laravel.Options{
		// ...
		Views: resources.Views,
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
	}
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":      config.From(r).App.Name,
		"auth.user": models.CurrentUser(r),
	}, nil
}
```

Every field is optional. `RootView` names [the root view](#the-root-view), the HTML document around each page, and defaults to `app`. `Share` returns the [props every page receives](#shared-data), `ErrorPage` names the [error page](#error-pages) component, `Version` returns the [asset version](#asset-versioning), and `EncryptHistory` turns on [history encryption](#history-encryption) for every page.

Inertia works only on routes that run this middleware, so an `api` route can't render a page.

<a name="the-root-view"></a>
## The root view

A visitor's first request to your application gets a full HTML document, the root view, with the page inside it. Later visits fetch only the next page's data. The root view is a [view](views.md) whose data is an `inertia.Root`, the skeleton's `resources/views/app.html`:

```html
<!DOCTYPE html>
<html lang="en">
    <head>
        <meta charset="utf-8">
        {{viteReactRefresh}}
        {{vite "resources/js/app.tsx" (print "resources/js/pages/" .Component ".tsx")}}
        {{.Head}}
    </head>
    <body>
        {{.Body}}
    </body>
</html>
```

The middleware renders the view that its `RootView` field names, or `app`. The root view receives three fields:

| Field | What it holds |
| --- | --- |
| `.Body` | The page itself. |
| `.Head` | The page's [head metadata](head.md#in-inertia-pages), such as its title, then the other head tags that [server-side rendering](#server-side-rendering) returns. |
| `.Component` | The page component's name, such as `Users/Show`. |

`.Head` and `.Body` are HTML that Laravel built and escaped, so they render as they are. The root view is a view like any other, so it may call every one of [Laravel's helpers](templates.md#laravels-helpers), such as `vite`, and it may use a layout. Outside [debug mode](errors.md#debug-mode), Laravel reads your Vite build once, so restart your application after you rebuild your assets.

To pass the root view data for one response without sending that data to the page, call `inertia.ViewData` before you render. The root view reads it from `.Data`:

```go
func Dashboard(r *web.Request) *web.Response {
	inertia.ViewData(r, "theme", "dark")

	return inertia.Render("Dashboard", inertia.Props{})
}
```

```html
<html lang="en" class="{{.Data.theme}}">
```

An Inertia visit receives the page as JSON, without the root view, so only a full visit uses the data. A handler that changes what the root view shows, such as one that switches the theme, ends with [`inertia.Location`](#redirects), so the browser loads the next page in full:

```go
func ToggleTheme(r *web.Request) *web.Response {
	theme := "dark"
	if c, err := r.Cookie("theme"); err == nil && c.Value == "dark" {
		theme = "light"
	}

	return inertia.Location(cmp.Or(r.Header.Get("Referer"), "/")).WithCookie(cookie.Forever("theme", theme))
}
```

<a name="rendering-pages"></a>
## Rendering pages

To render a page, return `inertia.Render` from a handler with a page component's name and its props:

```go
package users

import (
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Users/Show", inertia.Props{"user": user})
}
```

Page components live in `resources/js/pages`, so `Users/Show` renders `resources/js/pages/Users/Show.tsx`. The component receives the props as its own:

```tsx
export default function Show({ user }: { user: { name: string; email: string } }) {
    return (
        <div>
            <h1>{user.name}</h1>
            <p>{user.email}</p>
        </div>
    );
}
```

A first visit receives the root view with the page in it, and a visit from Inertia's client receives the page as JSON.

A page that needs no props besides the [shared ones](#shared-data) doesn't need a handler. [`route.Inertia("/about", "About")`](routing.md#view-and-inertia-routes) registers a route that renders the `About` component.

<a name="props"></a>
### Props

`inertia.Props` is a map from each prop's name to its value. A value may be anything that encodes to JSON, such as a model. A key with dots sets a nested prop, so `"auth.permissions"` becomes `permissions` inside `auth`:

```go
return inertia.Render("Users/Show", inertia.Props{
	"user":             user,
	"auth.permissions": []string{"users.edit"},
})
```

A key is the name the page reads, so name props the way your components expect, which is usually camelCase. To send a prop only sometimes, add it to the map in an `if` before you render. A prop you don't add isn't sent at all, while a nil pointer reaches the page as `null`:

```go
props := inertia.Props{"user": user}
if user.EmailVerifiedAt == nil {
	props["verificationNotice"] = "Please verify your email address."
}

return inertia.Render("Users/Show", props)
```

The browser receives every prop, and anyone using the page can read them. Send only what the page shows, and leave a struct's private fields out of its JSON with `json:"-"`, as the skeleton's `User` model does for its password.

<a name="lazy-deferred-and-other-props"></a>
<a name="partial-reloads"></a>
### Lazy, deferred, and other props

Some props are slow to load, and only some visits need others. Inertia's client may ask for only some of a page's props, in a partial reload, such as `router.reload({ only: ['posts'] })` after the user changes a filter. Inertia's prop types control when each prop loads and how the client combines it with what the page already has.

This page loads the user's posts right after the first render, so the slow query doesn't hold up the page:

```go
package users

import (
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Users/Show", inertia.Props{
		"user": user,
		"posts": inertia.Defer(model.Query[models.Post]().Where("user_id", "=", user.ID).Latest("created_at").Get),
	})
}
```

A prop's function takes a context and returns a value and an error, so a query's `Get` method is a prop function as it is. Every prop type takes one, and so does `inertia.Props` itself, as in `"plans": inertia.Once(model.Query[models.Plan]().Get)`. For other work, pass a function literal, as in `inertia.Defer(func(ctx context.Context) (int, error) { ... })`. A function prop runs after your handler returns, when the page renders, and receives the request's context. A partial reload that doesn't ask for the prop doesn't run it.

| Prop | Behavior |
| --- | --- |
| `inertia.Lazy(fn)` | Computed only when the response includes the prop. |
| `inertia.Optional(fn)` | Sent only when a partial reload asks for it. |
| `inertia.Defer(fn)` | Left out of the first render. The page fetches it right after, with the other deferred props. `inertia.Defer(fn, "sidebar")` fetches it in a separate request with the other props in the `sidebar` group. |
| `inertia.Always(value)` | Sent with every response, even partial reloads that didn't ask for it. |
| `inertia.Merge(value)` | Appended to its value on the page, as in "load more" lists. `.Prepend()` puts the new items first, and `.MatchOn("id")` replaces the items the page already has. |
| `inertia.DeepMerge(value)` | Merged into its value on the page at every depth. |
| `inertia.Scroll(fn)` | A page of a [paginated](pagination.md#infinite-scroll) list for Inertia's `<InfiniteScroll>` component, which loads each next page into the list. |
| `inertia.Once(value)` | Resolved once and kept by the page across visits. `.Until(t)` makes the page load it again after `t`, and `.As("billing.plans")` keeps it under a key of its own, so pages that name the prop differently share it. |

A merged prop doesn't have to be a list. To merge the list inside a value, such as the `data` of a [paginator](pagination.md), name its path with `AppendAt`, or `PrependAt` to put the new items first. The client appends the new page's users to the ones it has, and replaces the rest of the paginator, such as its links:

```go
func Index(r *web.Request) *web.Response {
	users, err := model.Query[models.User]().OrderBy("id").Paginate(r, r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Users/Index", inertia.Props{
		"users": inertia.Merge(users).AppendAt("data").MatchOn("data.id"),
	})
}
```

The methods combine, so `inertia.Defer(fn).Merge()` is a deferred prop that merges. When a function prop returns an error, the page fails as if your handler had passed the error to `web.Fail`. To keep a deferred prop that fails from failing the whole page, mark it `.Rescue()`. Laravel reports the error, the page receives the other props, and Inertia's client learns that this one failed:

```go
"posts": inertia.Defer(model.Query[models.Post]().Latest("created_at").Get).Rescue(),
```

<a name="shared-data"></a>
## Shared data

Some data belongs on every page, such as the signed-in user in your navigation bar. Instead of passing it from every handler, return it from the middleware's `Share` function, and every page receives it along with its own props. The skeleton's `share` function, [above](#the-inertia-middleware), shares the application's name and the [logged-in user](authentication.md#retrieving-the-logged-in-user), which is `null` for a guest. A page's own prop replaces a shared prop of the same name, and an error from `Share` fails the request, as an error from your handler does.

Every response carries the shared props, so share only what most pages use. `Share` runs on every request, before your handler. Make a prop a function when your handler changes its value, such as the number of items in a cart kept in the session, or when it's expensive to compute. Inertia runs the function when the page renders, after your handler returns:

```go
package bootstrap

import (
	"context"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":      config.From(r).App.Name,
		"auth.user": models.CurrentUser(r),
		"cartCount": inertia.Lazy(func(context.Context) (int, error) {
			cart, _ := session.Value[[]string](r.Session(), "cart")

			return len(cart), nil
		}),
	}, nil
}
```

Because `Share` runs before your handler, redirect after a login or logout, so the next page shares the new user.

<a name="forms"></a>
## Forms

Inertia's form helpers, such as `useForm` and `<Form>`, submit to your handlers like any other request. Your handler validates the input, saves it, and redirects, and Inertia's client shows the next page without a full page load.

<a name="validation-errors"></a>
### Validation errors

Validate a form with [`r.Validate`](validation.md). When validation fails, Laravel redirects the visitor back, and the errors arrive in the page's `errors` prop, where Inertia's form helpers read them. Each field has its first message, such as `{"title": "The title field is required."}`.

For an error you find in the handler itself, such as a name that's already taken, return [`web.Invalid`](validation.md#adding-errors-after-validation) with the field and its message. It redirects back the same way.

A form that sends its errors to a named bag, with `r.ValidateIn("login", &form)`, puts them under that name, such as `errors.login.email`. So does a form that sets Inertia's `errorBag` option.

<a name="flash-data"></a>
### Flash data

After a form saves, you'll often want to tell the visitor it worked, with a toast or a banner. Flash the message with `inertia.Flash`, which works like [session flash data](session.md#flash-data). The next page receives it in its `flash` field rather than its props, so the message doesn't come back when the visitor returns to the page through their browser history:

```go
func Store(r *web.Request) *web.Response {
	// Create the user...

	inertia.Flash(r, "toast", "User created!")

	return web.Back()
}
```

The value may be anything that encodes to JSON. To flash data to the page you're rendering rather than the next one, call `inertia.Flash` before `inertia.Render`.

<a name="redirects"></a>
### Redirects

Redirect with [`web.Redirect`](responses.md#redirects), as you would anywhere else. After a `PUT`, `PATCH`, or `DELETE` request, the middleware turns a `302` into a `303`, so the browser follows the redirect with a `GET` request.

An Inertia visit can't follow a redirect to another site, though. To send the visitor to an external URL, such as a payment page, or to force a full page load, return `inertia.Location` from your handler:

```go
func Billing(r *web.Request) *web.Response {
	return inertia.Location("https://billing.stripe.com/p/session/test_123")
}
```

A browser doesn't send a URL's fragment to the server, so a redirect loses it. When a visitor follows a link to `/articles/old-slug#install` and your handler redirects to the article's new address, they land at the top of the page. To keep the fragment, call `inertia.PreserveFragment` before you redirect, and the client carries `#install` over to the redirect's URL, `/articles/new-slug#install`:

```go
func OldArticle(r *web.Request) *web.Response {
	inertia.PreserveFragment(r)

	return web.Redirect("/articles/new-slug")
}
```

`PreserveFragment` needs the route to have a session, as `inertia.Flash` does.

<a name="error-pages"></a>
## Error pages

When a page fails, or a visitor follows a link to a page that doesn't exist, you want the error page to keep your application's layout. Name a page component in the middleware's `ErrorPage` field, as the skeleton's [`bootstrap/app.go`](#the-inertia-middleware) does with `ErrorPage: "Error"`, and errors render as that Inertia page, from `resources/js/pages/Error.tsx`.

The `Error` component receives `status` and `message` props, along with your shared props. Requests that expect JSON still get JSON, and server errors in [debug mode](errors.md#debug-mode) still show the debug page.

On routes that run the middleware, the error page replaces your [error views](views.md#error-pages). A URL that matches no route doesn't run the middleware, so the skeleton's web routes end with a [fallback route](routing.md#fallback-routes) that returns a `404`, and "not found" pages render as the error page too:

```go
route.Fallback(func(*web.Request) *web.Response {
	return web.Abort(http.StatusNotFound)
})
```

<a name="rendering-an-error-as-a-page"></a>
### Rendering an error as a page

To give one kind of error a page of its own, such as a declined card with a link to update it, give the error a [`Respond` method](errors.md#errors-that-build-their-own-response) that renders the page. The error page leaves a response that an error builds itself alone:

```go
type CardDeclined struct {
	Code string
}

func (e *CardDeclined) Error() string {
	return "Your card was declined."
}

func (e *CardDeclined) Respond(r *web.Request) *web.Response {
	return inertia.Render("Billing/CardDeclined", inertia.Props{"code": e.Code}).
		WithStatus(http.StatusPaymentRequired)
}
```

<a name="expired-pages"></a>
### Expired pages

A request that fails [CSRF protection](csrf.md#how-laravel-protects-your-application) gets a `419 Page Expired`. Modern browsers on HTTPS pass its origin check, but a browser that doesn't, such as one on plain HTTP, gets a `419` when the visitor's session expires while a form is open. CSRF protection runs before the Inertia middleware, so the response is Laravel's error page rather than your `Error` component, and Inertia's client shows it in a modal over the form. A better experience sends the visitor back to the form with a message. Add a [`Respond` function](errors.md#adjusting-every-error-response) to your options' `Errors` in `bootstrap/app.go`:

```go
func finishError(r *web.Request, res *web.Response, err error) *web.Response {
	if res.Status == 419 && r.Header.Get("X-Inertia") != "" {
		return web.Back().
			WithStatus(http.StatusSeeOther).
			With("notice", "The page expired. Please try again.")
	}

	return res
}
```

Keep both the `X-Inertia` check and the `303`:

- The `X-Inertia` header limits the redirect to Inertia visits. A JSON client still gets the `419` with its message, and a form that another site submits still gets the error page, not a redirect back to that site.
- The `303` makes the browser follow the redirect with a `GET`. The Inertia middleware turns a `302` into a `303` after a `PUT`, `PATCH`, or `DELETE` request, but it hasn't run yet. With a `302`, the browser repeats a `PATCH` against the previous page, and loops when the form's page is also its URL.

The message is [session flash data](session.md#flash-data), not Inertia flash data, because `inertia.Flash` needs the Inertia middleware too. Share it from your middleware's `Share` function so the page can show it. Don't name it `status` or `message`, because your `Error` component receives shared props along with its own:

```go
func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		// The application's name and user...
		"notice": r.Session().Get("notice"),
	}, nil
}
```

<a name="history-encryption"></a>
## History encryption

Inertia keeps each page's props in the browser's history, so the back button can show a page without a request. After a visitor logs out, the back button could still show the private pages they visited. To prevent that, turn on history encryption in the middleware in `bootstrap/app.go`:

```go
m.Web.Append(inertia.Middleware{
	Share:          share,
	ErrorPage:      "Error",
	EncryptHistory: true,
})
```

Then call `inertia.ClearHistory(r)` in the handler that logs the visitor out. The next page tells the client to discard its key, so the back button can't restore the encrypted pages. To encrypt only some pages, leave the middleware's field alone and call `inertia.EncryptHistory(r)` in their handlers instead.

The client encrypts with the browser's Web Crypto API, which works only on HTTPS sites and `localhost`.

<a name="live-props"></a>
## Live props

Some pages show values that change while the user looks at them, such as an order's status or an unread count. A live prop reloads when the page receives one of its [broadcast events](broadcasting.md). The client reloads the prop with a partial reload, so it gets whatever your handler returns at that moment.

To make a prop live, pass the event to its `Live` method. The prop listens for the event on each channel the event's `BroadcastOn` returns:

```go
package orders

import (
	"context"
	"fmt"

	"github.com/laravel/go-framework/broadcast"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type OrderUpdated struct {
	OrderID int64 `json:"order_id"`
}

func (e OrderUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}

func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("order")
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Orders/Show", inertia.Props{
		"order": inertia.Lazy(func(ctx context.Context) (models.Order, error) {
			return model.Find[models.Order](ctx, id)
		}).Live(OrderUpdated{OrderID: int64(id)}),
	})
}
```

In an application, `OrderUpdated` lives in your `app/events` package with your other events. `Live` only reads the event's channels and its name. It doesn't broadcast the event. To reload a prop on several events, pass each of them. Other props take the same method, as in `inertia.Defer(fn).Live(event)`, and `inertia.Live(value, event)` makes a plain value live. A prop that merges can't be live.

<a name="set-up-the-client"></a>
### Set up the client

Live props need Inertia's client 3.11 or later, with a transport passed to the `live` option of `createInertiaApp`. Update the client first:

```shell
npm install @inertiajs/react@^3.11.0 @inertiajs/vite@^3.11.0
```

For Reverb, [install and configure Echo](broadcasting.md#installing-echo), then pass the `echo()` transport in `resources/js/app.tsx`:

```js
import { createInertiaApp } from '@inertiajs/react';
import { echo } from '@inertiajs/react/echo';
import { configureEcho } from '@laravel/echo-react';

configureEcho({
    broadcaster: 'reverb',
    namespace: false,
});

createInertiaApp({
    live: echo(),
    // ...
});
```

The client subscribes and unsubscribes as the user navigates. Private and presence channels need authorization, as [Authorizing subscriptions](broadcasting.md#authorizing-subscriptions) describes.

<a name="listen-on-one-channel"></a>
### Listen on one channel

A prop listens on every channel its event broadcasts on. If `OrderUpdated` broadcasts on `orders.42` and `orders`, the prop reloads when any order changes. To listen on one channel, name it with `LiveOn`. An event's zero value names the event:

```go
"orders": inertia.Defer(model.Query[models.Order]().Latest("id").Get).
	LiveOn(broadcast.Private("orders"), events.OrderUpdated{}),
```

<a name="throttle-reloads"></a>
### Throttle reloads

By default, the client reloads each live prop at most once a second. To change the interval for one prop, pass a length of time to `Throttle`. The client reloads once for all the events it receives in that time:

```go
"orders": inertia.Defer(model.Query[models.Order]().Latest("id").Get).
	LiveOn(broadcast.Private("orders"), events.OrderUpdated{}).
	Throttle(5 * time.Second),
```

<a name="broadcast-new-values"></a>
### Broadcast new values

By default, every page that listens for an event asks for the new value, so a dashboard open in a thousand tabs turns one event into a thousand requests. To avoid them, send the new values with the event. Give it a `BroadcastProps` method that returns them, keyed by prop name:

```go
type OrderUpdated struct {
	OrderID int64  `json:"order_id"`
	Status  string `json:"status"`
}

func (e OrderUpdated) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private(fmt.Sprintf("orders.%d", e.OrderID))}
}

func (e OrderUpdated) BroadcastProps() any {
	return map[string]any{"order": map[string]any{"id": e.OrderID, "status": e.Status}}
}
```

The client writes each value into the page without a request, replacing the prop's value whole. Key each value by the live prop's path, such as `order`, or `order.status` for a live prop nested under `order`. A listening prop that the event carries no value for reloads as usual. [Broadcasting](broadcasting.md#inertia-live-props) describes the payload.

> [!WARNING]
> Every subscriber to a channel receives the same values. Broadcast only values that every subscriber may see, and leave values that depend on the user to a reload.

Inertia's client sends the page's socket ID with each of its requests, so when your handler broadcasts the event with [`broadcast.ToOthers`](broadcasting.md#only-to-others), the page that made the change doesn't reload.

<a name="asset-versioning"></a>
## Asset versioning

When you deploy new assets, visitors who already have your application open are still running the old JavaScript. Inertia notices the new asset version on their next visit and reloads the page, so they pick up the new assets. By default, the asset version is a hash of your Vite build, so each build gets a new version. To use a version of your own, return it from the middleware's `Version` function.

<a name="server-side-rendering"></a>
## Server-side rendering

Without server-side rendering, a first visit gets an empty page until the browser has downloaded and run your JavaScript. Server-side rendering (SSR) renders the first visit on the server, so the browser and search engines receive the complete HTML. SSR is off by default. Turn it on with `INERTIA_SSR=true`.

While `npm run dev` runs, Vite renders your pages. In production, build the SSR bundle with `npm run build:ssr`, and run it alongside your application with `node bootstrap/ssr/app.js`. Laravel sends it each page at `http://127.0.0.1:13714`, and `INERTIA_SSR_URL` changes that address.

If the SSR server is down, takes more than 5 seconds, or fails to render a page, Laravel logs the failure and the page renders in the browser instead. While Vite's development server starts up, pages render in the browser too.

<a name="testing-pages"></a>
## Testing pages

In your [HTTP tests](testing.md), use `AssertInertia` to check which page a response rendered, and `AssertProp` to check its props:

```go
package feature_test

import (
	"fmt"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestTheUserPageShowsTheUser(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)

	user := client.Create(factories.User, func(u *models.User) { u.Name = "Taylor" })

	client.Get(fmt.Sprintf("/users/%d", user.ID)).
		AssertOK().
		AssertInertia("Users/Show").
		AssertProp("user.name", "Taylor").
		AssertPropMissing("user.password")
}
```

Prop paths use "dot" notation, such as `user.name` or `users.0.name`. `AssertProp` compares the prop with the JSON that your value encodes to, so you may pass a struct, a map, or a slice. `AssertInertia` also checks that the component has a file in `resources/js/pages`, such as `Users/Show.tsx`, so a misspelled component name fails the test.

| Assertion | What it checks |
| --- | --- |
| `AssertInertia(component)` | The page's component. |
| `AssertProp(path, want)` | A prop's value. |
| `AssertPropMissing(path)` | That the page doesn't have the prop. |
| `AssertDeferred(props...)` | That the page loads each prop after it renders. |
| `AssertFlash(path, want)` | The page's [flash data](#flash-data), such as `AssertFlash("toast", "User created!")`. |
| `AssertInertiaMatches(check)` | The props, with the [fluent JSON assertions](testing.md#fluent-json-assertions). |
| `AssertTitle(text)`, `AssertMeta(name, content)` | The page's [head metadata](head.md#testing-the-head). |

To use a prop later in the test, such as a link to follow, decode it with `Prop`, which takes a pointer as `JSON` does:

```go
var link string
client.Get("/events/7").AssertOK().Prop("inviteLink", &link)

client.Get(link).AssertOK()
```

`Flash` decodes [flash data](#flash-data) the same way, for a value the page shows once, such as a new API token:

```go
var token string
client.Post("/profile/token", nil).Flash("token", &token)

client.WithHeader("Authorization", "Bearer "+token).GetJSON("/api/me").AssertOK()
```

To check a list of props without leaking a field you didn't mean to send, use `AssertInertiaMatches`. Inside `Scope`, `First`, and `Each`, the function must check every key of the prop, or call `Etc`:

```go
client.Get("/users").AssertInertia("Users/Index").AssertInertiaMatches(func(props *webtest.JSON) {
	props.Count("users", 3).
		First("users", func(user *webtest.JSON) { user.Equals("name", "Taylor").Missing("password").Etc() })
})
```

The top level may leave props unchecked, such as `errors` and the props that every page shares.

<a name="testing-partial-reloads"></a>
### Testing partial reloads

To test the props a [partial reload](#lazy-deferred-and-other-props) gets, reload the page you asserted on. `ReloadOnly` asks for only the given props, as `router.reload({ only: [...] })` does in the browser. `ReloadExcept` asks for every prop except the given ones, and `Reload` reloads the whole page. Each reload sends the client's cookies and user, and returns the reloaded page's response:

```go
page := client.Get("/dashboard").AssertPropMissing("stats")

page.ReloadOnly("stats").AssertProp("stats.visits", 120)

page.ReloadExcept("stats").AssertProp("user.name", "Taylor").AssertPropMissing("stats")
```

To load a page's [deferred props](#lazy-deferred-and-other-props) as the browser does after the first render, use `LoadDeferredProps`. To load the props of only some groups, use `LoadDeferredGroups`:

```go
page := client.Get("/dashboard").AssertDeferred("stats").AssertPropMissing("stats")

page.LoadDeferredProps().AssertProp("stats.visits", 120)

page.LoadDeferredGroups("sidebar").AssertProp("teams.0.name", "Laravel")
```
