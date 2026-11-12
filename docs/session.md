# Sessions

- [Introduction](#introduction)
    - [Configuration](#configuration)
    - [The database session table](#the-database-session-table)
- [Interacting with the session](#interacting-with-the-session)
    - [Retrieving data](#retrieving-data)
    - [Storing data](#storing-data)
    - [Flash data](#flash-data)
    - [Deleting data](#deleting-data)
    - [Regenerating the session ID](#regenerating-the-session-id)
- [Concurrent requests](#concurrent-requests)
- [Session stores of your own](#session-stores-of-your-own)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

HTTP doesn't remember a visitor from one request to the next, so an application that needs to know who is signed in, what is in their cart, or which message to show after a form succeeds keeps those values in a session. A session holds a small set of values for one visitor, and Laravel loads it with each of their requests.

Routes in the `web` [middleware group](middleware.md#middleware-groups) have a session, which the `StartSession` middleware loads before your handler runs and saves afterward. Routes in the `api` group don't, because an API's clients identify themselves with each request.

<a name="configuration"></a>
### Configuration

`SESSION_DRIVER` in your `.env` file chooses where session data is kept:

| Driver | Where the data is kept |
| --- | --- |
| `cookie` | In the visitor's own cookie, encrypted. This is the default, and it needs no storage on the server. |
| `file` | In files under `storage/framework/sessions`. |
| `database` | In a [table](#the-database-session-table) in the database that `DATABASE_URL` names. |
| `redis` | In [Redis](#redis-sessions). |
| `memory` | In the process's memory, where it is lost on restart. Tests use this driver. |

The `cookie` driver suits small sessions, because a browser keeps at most 4096 bytes in a cookie. When a session grows past that, Laravel fails the request in development and reports the error in production, so you find out before visitors lose their data. Use the `database` or `redis` driver for larger sessions, for applications that must be able to end a session from the server, and for applications that run on several servers, which can't share the `file` driver's disk.

These variables configure the session and its cookie. The framework reads them once at startup into [`cfg.Session`](configuration.md#the-built-in-settings):

| Variable | Default | Purpose |
| --- | --- | --- |
| `SESSION_DRIVER` | `cookie` | Where session data is kept. |
| `SESSION_CONNECTION` | none | The `database` driver's connection, from [`cfg.Database.Connections`](database.md#using-more-than-one-database), or the `redis` driver's, from [`cfg.Redis.Connections`](redis.md#connections). None means the database that `DATABASE_URL` names, or the `default` Redis connection. |
| `SESSION_TABLE` | `sessions` | The `database` driver's table. |
| `SESSION_LIFETIME` | `120` | How many minutes an idle session lasts. |
| `SESSION_EXPIRE_ON_CLOSE` | `false` | End the session when the browser closes. |
| `SESSION_ENCRYPT` | `false` | Encrypt the data before it is stored. The `cookie` driver always encrypts. |
| `SESSION_COOKIE` | `laravel_session` | The cookie's name, which comes from `APP_NAME`. |
| `SESSION_PATH` | `/` | The path the cookie is sent to. |
| `SESSION_DOMAIN` | none | The domain the cookie is sent to. Set it to `.example.com` to share a session across subdomains. |
| `SESSION_SECURE_COOKIE` | automatic | Send the cookie only over HTTPS. By default, a request that arrived over HTTPS gets a secure cookie. |
| `SESSION_HTTP_ONLY` | `true` | Hide the cookie from JavaScript. |
| `SESSION_SAME_SITE` | `lax` | The cookie's `SameSite` attribute: `lax`, `strict`, or `none`. |

<a name="the-database-session-table"></a>
### The database session table

The `database` driver needs a table to hold the sessions. Create it in a migration:

```go
// database/migrations/2026_11_10_000000_create_sessions_table.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createSessionsTable(ctx context.Context, tx *db.DB) error {
	return tx.Schema().Create(ctx, "sessions", func(table *db.Blueprint) {
		table.String("id").Primary()
		table.BigInteger("user_id").Nullable().Index()
		table.String("ip_address").Length(45).Nullable()
		table.Text("user_agent").Nullable()
		table.LongText("payload")
		table.Integer("last_activity").Index()
	})
}
```

Then select the driver:

```ini
SESSION_DRIVER=database
```

Each row records the session's data, and the logged-in user's ID, the time, the IP address, and the user agent of its latest request, so you may use the table to show users the devices they're logged in on. When a user [changes their password](authentication.md#changing-a-password), Laravel deletes their other sessions from the table. You don't need to schedule a cleanup, because Laravel deletes the sessions that have been idle longer than `SESSION_LIFETIME` for you.

<a name="redis-sessions"></a>
### Redis sessions

The `redis` driver keeps each session in Redis, which every server shares, and Redis expires the sessions that go idle, so nothing has to clean them up. Set the driver:

```ini
SESSION_DRIVER=redis
```

Sessions go on the `default` [Redis connection](redis.md#connections), under keys that start with the cache prefix, `CACHE_PREFIX`. The cache's [Redis store](cache.md#the-redis-store) uses another database, so clearing the cache keeps your visitors signed in. A user who [changes their password](authentication.md#changing-a-password) is still logged out on their other devices, and Redis removes those sessions once they expire.

<a name="interacting-with-the-session"></a>
## Interacting with the session

A handler reads the session from the request:

```go
package profile

import (
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

func Show(r *web.Request) *web.Response {
	locale, ok := session.Value[string](r.Session(), "locale")
	if !ok {
		locale = "en"
	}

	// ...
}
```

`r.Session()` panics on a route that has no session, with a message that names the route, because a handler that expects a session can't do its work without one. Middleware that runs on both kinds of routes may check `r.HasSession()` first.

<a name="retrieving-data"></a>
### Retrieving data

The session keeps its data as JSON, so a value you read has the type JSON gave it: a number you stored as an `int` comes back as a `float64`, and a struct comes back as a map. `session.Value` converts the value back to the type you ask for, and reports `false` when the key is missing or holds something else:

```go
visits, ok := session.Value[int](r.Session(), "visits")

cart, ok := session.Value[store.Cart](r.Session(), "cart")
```

`Get` returns the value with its JSON type, or `nil` when there is none, which is enough for a string you only print:

```go
s := r.Session()

s.Get("status")    // any
s.Has("status")    // true when the key holds a value other than nil
s.Exists("status") // true when the key is present, even when its value is nil
s.All()            // a copy of everything in the session
```

Keys are dot paths, so `"cart.items"` reads the `items` key of the `cart` map.

`Pull` returns a value and removes it in one step, which suits a value you use once:

```go
intended, _ := r.Session().Pull("url.intended").(string)
```

<a name="storing-data"></a>
### Storing data

`Put` stores a value, which stays until you remove it or the session expires:

```go
r.Session().Put("locale", "fr")
r.Session().Put("cart.items", []string{"keyboard", "mouse"})
```

Store values that JSON can encode: strings, numbers, booleans, slices, maps, and structs with exported fields. `Put` stores a copy, and `Get` and `session.Value` return copies, so changing a slice or map you stored or read leaves the session alone until you `Put` it again.

Keep the session small. It is loaded and saved with every request, and it isn't the place for data that belongs in your database.

<a name="flash-data"></a>
### Flash data

Some values are for the next request only, such as a status message after a form submission. `Flash` stores a value for this request and the next one, and then the session deletes it:

```go
package posts

import "github.com/laravel/go-framework/web"

func Store(r *web.Request) *web.Response {
	// Create the post...

	r.Session().Flash("status", "Post published!")

	return web.Redirect("/posts")
}
```

The next page reads the message with `Get` or `session.Value`, like any other value. You may also flash data as part of the redirect, with [`With`](responses.md#redirecting-with-flashed-session-data):

```go
return web.Redirect("/posts").With("status", "Post published!")
```

To keep all of the flash data for another request, use `Reflash`. To keep only some of it, use `Keep`. To flash data for the current request only, use `Now`:

```go
s := r.Session()

s.Reflash()
s.Keep("status", "error")

s.Now("status", "Post published!")
```

The input that a failed form [flashes](responses.md#redirecting-with-flashed-session-data) is flash data too. The [requests guide](requests.md#old-input) shows how the next page reads it.

<a name="deleting-data"></a>
### Deleting data

`Forget` removes the keys you name, and `Flush` removes all of the session's data. `Flush` keeps the [CSRF token](csrf.md), so the forms the visitor has open still submit:

```go
r.Session().Forget("coupon", "cart.items")

r.Session().Flush()
```

<a name="regenerating-the-session-id"></a>
### Regenerating the session ID

Give the session a new ID when a visitor signs in, so that an attacker who planted a session ID in the visitor's browser can't use it. [Authentication](authentication.md) does this for you when users log in. If you write your own login, call `Regenerate`. It keeps the session's data under the new ID:

```go
r.Session().Regenerate()
```

When a visitor signs out, `Invalidate` removes the session's data and gives it a new ID. Authentication's `auth.Logout` calls it for you:

```go
r.Session().Invalidate()
```

Both methods also give the session a new CSRF token. With a server-side driver, such as `database`, the old ID stops working. The `cookie` driver keeps no data on the server, so a copy of an old session cookie keeps working until it expires. Use a server-side store when signing out must end the session everywhere.

<a name="concurrent-requests"></a>
## Concurrent requests

Each request reads the session when it starts and saves the whole session when it finishes. When two requests for the same session overlap, such as a page's parallel API calls, the request that finishes last overwrites the other's changes. Keep data that overlapping requests change, such as a shopping cart, in your database.

Signing out is the exception. When one request [invalidates](#regenerating-the-session-id) the session while another is still running, the other request's save doesn't bring the session back, so the visitor stays signed out.

<a name="session-stores-of-your-own"></a>
## Session stores of your own

To keep sessions somewhere the built-in drivers don't cover, such as DynamoDB, implement `session.Store`. A store reads, writes, and removes one session's data by its ID, and never needs to understand the data:

```go
package sessions

import (
	"context"
	"time"

	"github.com/laravel/go-framework/session"

	"app/store"
)

// A DynamoStore keeps sessions in a DynamoDB table.
type DynamoStore struct {
	Client   *store.Dynamo
	Lifetime time.Duration
}

func (s DynamoStore) Read(ctx context.Context, id string) ([]byte, error) {
	return s.Client.Get(ctx, "session:"+id)
}

func (s DynamoStore) Write(ctx context.Context, id string, payload []byte, write session.Write) error {
	if write.Existing {
		// A conditional write that fails when the item is gone...
		return s.Client.SetIfExists(ctx, "session:"+id, payload, s.Lifetime)
	}

	return s.Client.Set(ctx, "session:"+id, payload, s.Lifetime)
}

func (s DynamoStore) Destroy(ctx context.Context, id string) error {
	return s.Client.Delete(ctx, "session:"+id)
}
```

`Read` returns `nil` and no error when it has no session with that ID or the session has expired. The store is responsible for expiry: `Write` is called with every request, so setting the lifetime on each write expires a session once it has been idle that long.

`write.Existing` is `true` when `Read` found the session at the start of the request. Another request may have destroyed it since, such as by signing out, so store the payload only if the session is still there, as `SetIfExists` does above. Otherwise the request would bring a signed-out session back. `write` also carries the client's `IP` and `UserAgent`, and the logged-in user's `UserID`, for a store that keeps them. A store that keeps user IDs may also implement `session.UserSessions`, whose `DestroyOthers` method deletes a user's other sessions when they change their password.

Register the store by replacing the `StartSession` middleware in your application's [`Middleware` option](middleware.md#customizing-the-defaults), in `bootstrap/app.go`. In this example, `dynamo` is the `*store.Dynamo` that your `Options` function takes as an argument, as it takes [any dependency](handlers.md#handlers-with-dependencies):

```go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Replace(middleware.StartSession{
		Store: sessions.DynamoStore{Client: dynamo, Lifetime: cfg.Session.Lifetime},
	})
},
```

Once `StartSession` has a store of its own, `SESSION_DRIVER` may name it, as in `SESSION_DRIVER=dynamodb`. When `SESSION_ENCRYPT` is `true`, Laravel encrypts the payload before it reaches your store.

A store that can't expire sessions by itself, such as a directory of files, may implement `session.GarbageCollector`. Laravel then calls its `CollectGarbage` method now and then to delete the expired sessions.

<a name="testing"></a>
## Testing

The [test client](testing.md) keeps its cookies between requests, as a browser does, so one test can follow a session across several requests. `AssertSessionHas` and `AssertSessionMissing` check the session as the request left it, flash data included:

```go
package routes_test

import (
	"net/url"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestPublishingAPostFlashesAStatus(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Post("/posts", url.Values{"title": {"Hello"}}).
		AssertRedirect("/posts").
		AssertSessionHas("status", "Post published!")

	client.Get("/posts").AssertSee("Post published!")
	client.Get("/posts").AssertDontSee("Post published!")
}
```

To start a request with data already in the session, such as a coupon that an earlier page stored, call `WithSession`. The client's next requests carry that session:

```go
func TestPlacingAnOrderUsesTheCoupon(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.WithSession(map[string]any{"coupon": "WELCOME10"}).
		Post("/orders", url.Values{"product": {"42"}}).
		AssertSessionHas("status", "Order placed!").
		AssertSessionMissing("coupon")
}
```

Tests keep sessions in memory, and each call to `laraveltest.New` builds a new application, so tests share no sessions. `WithSession` needs a session store, so it fails a test whose configuration sets `SESSION_DRIVER` to `cookie`.
