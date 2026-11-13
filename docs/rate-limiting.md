# Rate limiting

- [Introduction](#introduction)
    - [Cache configuration](#cache-configuration)
- [Defining limits](#defining-limits)
- [Throttling routes](#throttling-routes)
    - [Who a throttle counts](#who-a-throttle-counts)
    - [Several limits](#several-limits)
    - [One limit for every client](#one-limit-for-every-client)
    - [Choosing a limit for each request](#choosing-a-limit-for-each-request)
    - [Responses](#responses)
- [Limiting your own code](#limiting-your-own-code)
    - [Counting only some attempts](#counting-only-some-attempts)
    - [Outside a request](#outside-a-request)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Sooner or later, a client asks more of your application than it should. A bot guesses passwords on your login form, or one busy API client slows the site down for everyone else. A rate limit allows each client a number of attempts within a span of time, such as 60 requests a minute, and turns away the attempts over it.

The `middleware.Throttle` middleware limits the requests to a route, and the functions in the `rate` package limit any code you write.

<a name="cache-configuration"></a>
### Cache configuration

Laravel counts attempts in your application's [cache](cache.md). The `memory` store keeps counts in one process, so when you run more than one server, use the `database` or `redis` store so that every server shares the counts. The `discard` store keeps no counts, so with it nothing is throttled.

<a name="defining-limits"></a>
## Defining limits

A `rate.Limit` is a number of attempts and a span of time:

```go
import (
	"time"

	"github.com/laravel/go-framework/rate"
)

rate.PerSecond(10)
rate.PerMinute(60)
rate.PerHour(1000)
rate.PerDay(10000)
rate.Per(100, 5*time.Minute)
```

A client may use all of a limit's attempts at once, then gets them back one at a time. A client that makes 60 requests to a `PerMinute(60)` route in a few seconds may make its next request about a second later, and one more each second after that.

<a name="throttling-routes"></a>
## Throttling routes

To limit the requests to a route, put a `middleware.Throttle` in front of it in a route file:

```go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/rate"
	"github.com/laravel/go-framework/routing"

	"app/handlers/messages"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Post("/messages", messages.Store).Middleware(middleware.Throttle{Limit: rate.PerMinute(60)})
}
```

A `Throttle` goes anywhere [middleware](middleware.md) go, so you may also attach it to a group of routes, or to every route in the `api` group in `bootstrap/app.go`:

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.API.Append(middleware.Throttle{Limit: rate.PerMinute(60)})
},
```

Routes with the same limit share each client's count. A client that makes 60 requests to `/messages` above is also out of requests on every other route throttled at `PerMinute(60)`. To give a route a count of its own, put its throttle in a bucket:

```go
route.Post("/uploads", uploads.Store).Middleware(middleware.Throttle{Limit: rate.PerMinute(60), Bucket: "uploads"})
```

When a route has throttles from several groups, each one counts the request. To keep a group's throttle off one route, use [`Without(middleware.Throttle{})`](middleware.md#excluding-middleware).

<a name="who-a-throttle-counts"></a>
### Who a throttle counts

A throttle counts each logged-in user's requests together, from any device or IP address. It counts each guest by IP address, as your [trusted proxies](middleware.md#trusting-proxies) report it. Behind a load balancer, name the balancer as a trusted proxy, or every guest counts as the balancer.

The logged-in user comes from the session, or from a [request guard](authentication.md#authenticating-requests-without-a-session), such as one that reads API tokens. A request guard authenticates the user in its own middleware, so put the throttle after `auth.Via`. Otherwise the throttle runs first and counts every request by IP address:

```go
route.Middleware(auth.Via(apitokens.User), middleware.Throttle{Limit: rate.PerMinute(60)}).
	Get("/me", users.Me)
```

<a name="several-limits"></a>
### Several limits

To require several limits at once, list the others in `And`. A request must be within every limit:

```go
route.Prefix("/exports").
	Middleware(middleware.Throttle{Limit: rate.PerMinute(10), And: []rate.Limit{rate.PerDay(100)}}).
	Group(func(route *routing.Router) {
		// ...
	})
```

<a name="one-limit-for-every-client"></a>
### One limit for every client

To count every client's requests together, set `Global`. Give the throttle a bucket too, so that it doesn't share its count with another route's global throttle. This route allows 1,000 sign-ups a minute in total, whoever makes them:

```go
route.Post("/signups", signups.Store).
	Middleware(middleware.Throttle{Limit: rate.PerMinute(1000), Bucket: "signups", Global: true})
```

<a name="choosing-a-limit-for-each-request"></a>
### Choosing a limit for each request

To choose a limit from the request, write a [middleware](middleware.md#defining-middleware) that builds a `Throttle` and calls its `Handle` method. Say your API clients send a key, and each key's plan allows a number of requests a minute. This middleware counts each key's requests together, and gives requests without a key a lower limit:

```go
package apikeys

import (
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/rate"
	"github.com/laravel/go-framework/web"

	"app/store"
)

func Throttle(r *web.Request, next web.Next) *web.Response {
	key, err := store.FindAPIKey(r.Context(), r.BearerToken())
	if err != nil {
		return middleware.Throttle{Limit: rate.PerMinute(10)}.Handle(r, next)
	}

	throttle := middleware.Throttle{
		Limit:  rate.PerMinute(key.RequestsPerMinute),
		Bucket: "api-key:" + key.ID,
		Global: true,
	}

	return throttle.Handle(r, next)
}
```

Attach the function like any other middleware: `.Middleware(web.MiddlewareFunc(apikeys.Throttle))`.

<a name="responses"></a>
### Responses

A throttled route's responses tell the client how many requests it has left:

```text
X-RateLimit-Limit: 60
X-RateLimit-Remaining: 42
```

A request over the limit doesn't reach the handler. It gets a `429 Too Many Requests` instead, with a `Retry-After` header that gives the number of seconds until the client may try again.

The `429` is a `*rate.TooManyAttempts` [error](errors.md), so it renders as JSON for requests that expect JSON, and as an error page otherwise. To show your own page, check for it in the `Errors.Render` option. Laravel adds the rate limit headers to your response:

```go
Errors: web.Errors{
	Render: func(r *web.Request, err error) *web.Response {
		tooMany, ok := errors.AsType[*rate.TooManyAttempts](err)
		if !ok || r.ExpectsJSON() {
			return nil
		}

		seconds := int(tooMany.RetryAfter.Round(time.Second) / time.Second)

		return web.View(views.TooManyAttempts(max(seconds, 1))).WithStatus(429)
	},
},
```

<a name="limiting-your-own-code"></a>
## Limiting your own code

The functions in the `rate` package take the cache, a key, and a `rate.Limit`. The key may be any string you choose that names what you're limiting, such as `comments:` and the user's ID.

`rate.Attempt` counts an attempt. It returns the quota that's left when the attempt is within the limit, or a `*rate.TooManyAttempts` when it isn't. Pass that error to `web.Fail`, and the client gets the same `429` that `Throttle` responds with.

On a form, a `429` page replaces the page the visitor was on, and they lose what they typed. Answer with an error on the form's field instead, which sends them back to the form with their input. The error's `On` method returns that field error, with `:seconds` in the message replaced by the wait, rounded up to whole seconds. This handler lets each signed-in user post 5 comments a minute:

```go
package comments

import (
	"errors"
	"fmt"

	"github.com/laravel/go-framework/rate"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

func Store(r *web.Request) *web.Response {
	userID, _ := session.Value[int64](r.Session(), "user_id")

	_, err := rate.Attempt(r.Context(), r.Cache(), fmt.Sprintf("comments:%d", userID), rate.PerMinute(5))
	if tooMany, ok := errors.AsType[*rate.TooManyAttempts](err); ok {
		return web.Fail(tooMany.On("body", "You're commenting too often. Try again in :seconds seconds."))
	}
	if err != nil {
		return web.Fail(err)
	}

	// Store the comment...

	return web.Back()
}
```

`rate.Attempt` also takes more limits after the first, such as `rate.PerMinute(5), rate.PerDay(100)`, as a throttle's `And` does.

<a name="counting-only-some-attempts"></a>
### Counting only some attempts

Sometimes only some outcomes should count, such as failed logins. To check the limit without counting an attempt, call `rate.Check`, then count it afterward with `rate.Hit`. `rate.Clear` forgets a key's attempts.

This login handler allows 5 failed attempts a minute for each email address and IP address, and forgets the failures once the user logs in:

```go
package sessions

import (
	"errors"
	"strings"

	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/rate"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

var failedLogins = rate.PerMinute(5)

type Login struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (Login) Rules() validation.Rules {
	return validation.Rules{
		"email":    {rule.Required, rule.Email},
		"password": {rule.Required},
	}
}

func Store(r *web.Request) *web.Response {
	var form Login
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()
	if _, err := rate.Check(r.Context(), r.Cache(), key, failedLogins); err != nil {
		return web.Fail(err)
	}

	if err := auth.Attempt(r, form.Email, form.Password, false); err != nil {
		if _, failed := errors.AsType[*web.InputError](err); failed {
			if hitErr := rate.Hit(r.Context(), r.Cache(), key, failedLogins); hitErr != nil {
				return web.Fail(hitErr)
			}
		}
		return web.Fail(err)
	}

	if err := rate.Clear(r.Context(), r.Cache(), key, failedLogins); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/dashboard")
}
```

<a name="outside-a-request"></a>
### Outside a request

Outside a handler, check the error yourself. A [queued job](queues.md) can put itself back on the queue until the limit allows it to run. This job sends at most 14 newsletters a second, however many workers run it:

```go
// jobs/send_newsletter.go
package jobs

import (
	"context"
	"errors"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/rate"
)

type SendNewsletter struct {
	UserID int64
}

func (SendNewsletter) JobOptions() queue.Options {
	return queue.Options{RetryFor: time.Hour}
}

func (j SendNewsletter) Handle(ctx context.Context, app *laravel.App) error {
	_, err := rate.Attempt(ctx, app.Cache(), "newsletter", rate.PerSecond(14))
	if tooMany, ok := errors.AsType[*rate.TooManyAttempts](err); ok {
		return queue.Release(tooMany.RetryAfter)
	}
	if err != nil {
		return err
	}

	// Send the newsletter...

	return nil
}
```

A job that releases itself often needs a `RetryFor` rather than a number of tries, as [Queues](queues.md#limiting-errors) describes. When several kinds of job share one limit, put the check in [job middleware](queues.md#job-middleware) instead.

<a name="testing"></a>
## Testing

Each test application has its own memory cache, so counts don't carry over between tests. To test what happens later, run the test in a [`synctest`](https://pkg.go.dev/testing/synctest) bubble, where `time.Sleep` moves the clock forward at once rather than wait:

```go
package messages_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/services"
)

func TestMessagesAreThrottled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := laraveltest.New(t, bootstrap.Options(services.Services{}))

		for range 60 {
			client.PostJSON("/api/messages", map[string]any{"body": "Hello"}).AssertOK()
		}

		client.PostJSON("/api/messages", map[string]any{"body": "Hello"}).
			AssertStatus(429).
			AssertHeader("X-RateLimit-Remaining", "0")

		time.Sleep(2 * time.Minute)
		client.PostJSON("/api/messages", map[string]any{"body": "Hello"}).AssertOK()
	})
}
```

Keep tests that use a bubble on the `memory` store, which tests use by default. A database connection that a bubble opens can't outlive it.

Requests from a test come from `192.0.2.1`, the address `httptest` gives them. To send a request from another client, build it with `httptest.NewRequest`, set its `RemoteAddr`, and send it with `client.Do`. To send requests as a logged-in user, whose requests a throttle counts together, use `client.ActingAs(&user)`.
