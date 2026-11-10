# Cookies

- [Introduction](#introduction)
- [Reading cookies](#reading-cookies)
- [Sending cookies](#sending-cookies)
    - [Cookie attributes](#cookie-attributes)
    - [Deleting cookies](#deleting-cookies)
- [Cookies and encryption](#cookies-and-encryption)
    - [Excluding cookies from encryption](#excluding-cookies-from-encryption)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

A cookie is a small value that your application asks the visitor's browser to keep and send back with each request, such as the theme they chose or whether they dismissed a banner. A cookie in Laravel is Go's own `http.Cookie`, and the `cookie` package builds one with the attributes most cookies want.

Routes in the `web` [middleware group](middleware.md#middleware-groups) encrypt their cookies, so visitors can't read or change the values. Routes outside it, such as your API's, send cookies as they are. For data that should stay on your server, use the [session](session.md).

<a name="reading-cookies"></a>
## Reading cookies

To read a cookie in a handler, call `r.Cookie`. It returns `http.ErrNoCookie` when the browser didn't send the cookie:

```go
package settings

import "github.com/laravel/go-framework/web"

func Show(r *web.Request) *web.Response {
	theme := "light"
	if c, err := r.Cookie("theme"); err == nil {
		theme = c.Value
	}

	return web.Text("Your theme is " + theme)
}
```

On routes in the `web` group, the value is the decrypted one. `r.Cookies()` returns every cookie the request sent.

<a name="sending-cookies"></a>
## Sending cookies

To send a cookie, attach it to the response with `WithCookie`. `cookie.New` makes a cookie that lasts until the visitor closes their browser:

```go
package settings

import (
	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/web"
)

func Update(r *web.Request) *web.Response {
	return web.Text("Saved").WithCookie(cookie.New("theme", "dark"))
}
```

Every response has `WithCookie`, so a handler that redirects after a form sets the cookie on the redirect:

```go
return web.Redirect("/settings").WithCookie(cookie.New("theme", "dark"))
```

A cookie replaces any cookie on the response with the same name, path, and domain. [Middleware](middleware.md#middleware-and-responses) may also attach cookies to the response that `next` returns.

<a name="cookie-attributes"></a>
### Cookie attributes

Most cookies should outlive the browser window. `cookie.Lasting` takes a lifetime, and `cookie.Forever` keeps the cookie for 400 days, the longest that browsers allow:

```go
import "time"

return web.Text("Saved").
	WithCookie(cookie.Lasting("theme", "dark", 30*24*time.Hour)).
	WithCookie(cookie.Forever("cookie_consent", "accepted"))
```

Each function returns an `*http.Cookie`, so you set any other attribute on its fields:

```go
import "net/http"

embed := cookie.New("embed", "1")
embed.SameSite = http.SameSiteNoneMode
embed.Secure = true

return web.Text("Saved").WithCookie(embed)
```

| Field | Attribute | Effect |
| --- | --- | --- |
| `MaxAge` | `Max-Age` | Keeps the cookie for this many seconds. `cookie.Lasting` sets it from a duration. |
| `Expires` | `Expires` | Keeps the cookie until a time. |
| `Path`, `Domain` | `Path`, `Domain` | Where the browser sends the cookie. |
| `Secure` | `Secure` | Sends the cookie only over HTTPS. |
| `HttpOnly` | `HttpOnly` | Hides the cookie from JavaScript. Set it to `false` to let scripts read the cookie. |
| `SameSite` | `SameSite` | Whether the browser sends the cookie with requests from other sites: `http.SameSiteLaxMode`, `http.SameSiteStrictMode`, or `http.SameSiteNoneMode`. |

The cookies that the `cookie` package builds are `HttpOnly`. When Laravel sends a response, each cookie takes your [session cookie's](session.md#configuration) `Path`, `Domain`, and `SameSite` attributes unless you set them yourself, and it is `Secure` when the session cookie is. These defaults are right for most cookies, so you'll usually choose only the name, the value, and the lifetime.

A cookie's value may hold any text. Laravel percent-encodes it when it sends the cookie and decodes it when the browser sends it back.

Browsers ignore a cookie over 4096 bytes, counting its name and its encoded value. When a cookie grows past that, Laravel fails the request in [debug mode](errors.md#debug-mode) and in tests, and otherwise reports the error, so you find out before visitors lose the cookie.

<a name="deleting-cookies"></a>
### Deleting cookies

To remove a cookie from the browser, send `cookie.Forget`, which is an expired cookie with the same name:

```go
func Dismiss(r *web.Request) *web.Response {
	return web.Text("Dismissed").WithCookie(cookie.Forget("tour"))
}
```

If you set the cookie with a path or a domain of its own, the browser deletes it only when the expired cookie has the same ones:

```go
tour := cookie.Forget("tour")
tour.Path = "/admin"

return web.Text("Dismissed").WithCookie(tour)
```

<a name="cookies-and-encryption"></a>
## Cookies and encryption

The `EncryptCookies` middleware, the first in the `web` middleware group, encrypts the cookies on each response with your application's [encryption key](encryption.md#configuration). When the browser sends them back, the middleware decrypts them before your handler runs. If a value doesn't decrypt, such as one the visitor edited, the middleware drops the cookie, and `r.Cookie` returns `http.ErrNoCookie` as if the browser hadn't sent it.

Each value is encrypted for its own cookie, so a visitor can't copy one cookie's value into another.

Encryption makes a value about twice as long, so an encrypted cookie reaches the [4096-byte limit](#cookie-attributes) of browsers sooner.

> [!WARNING]
> `EncryptCookies` encrypts only the cookies on the response that passes back through it. A middleware that runs outside it, such as a global middleware, sends its cookies unencrypted.

<a name="excluding-cookies-from-encryption"></a>
### Excluding cookies from encryption

Sometimes JavaScript or another application needs to read a cookie, such as a script that applies the visitor's theme before the page renders. To leave the cookie out of encryption, replace `EncryptCookies` in your application's [`Middleware` option](middleware.md#customizing-the-defaults), in `bootstrap/app.go`:

```go
import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
)

Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.EncryptCookies{Except: []string{"theme"}})
},
```

A script can only read a cookie that isn't `HttpOnly`, so clear that field when you build the cookie:

```go
theme := cookie.Forever("theme", "dark")
theme.HttpOnly = false
```

Anyone can read and change a cookie that isn't encrypted, so treat its value as you treat any other input.

<a name="testing"></a>
## Testing

The [test client](testing.md) keeps the cookies it receives and sends them with its later requests, as a browser does. `WithCookie` returns a client that also sends a cookie of your choosing, and the response's assertions read cookies as your application set them, so a test never handles an encrypted value:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestTheThemeIsRemembered(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Post("/settings/theme", nil).AssertCookie("theme", "dark")
	client.Get("/settings").AssertSee("Your theme is dark")

	client.WithCookie("theme", "solarized").Get("/settings").AssertSee("Your theme is solarized")

	client.Post("/tour/dismiss", nil).AssertCookieExpired("tour")
}
```

`AssertCookieMissing` checks that a response doesn't mention a cookie, and `res.Cookie(name)` returns the `*http.Cookie` for anything else, such as its lifetime.
