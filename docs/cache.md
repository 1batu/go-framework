# Cache

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [The database store](#the-database-store)
    - [The Redis store](#the-redis-store)
    - [The failover store](#the-failover-store)
    - [Using several stores](#using-several-stores)
- [Using the cache](#using-the-cache)
    - [Retrieving items](#retrieving-items)
    - [Retrieve and store](#retrieve-and-store)
    - [Stale while revalidate](#stale-while-revalidate)
    - [Storing items](#storing-items)
    - [Counters](#counters)
    - [Removing items](#removing-items)
- [Atomic locks](#atomic-locks)
    - [Managing locks](#managing-locks)
    - [Waiting for a lock](#waiting-for-a-lock)
    - [Managing locks across processes](#managing-locks-across-processes)
    - [Refreshing locks](#refreshing-locks)
- [Cache stores of your own](#cache-stores-of-your-own)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Some of the work your application does is slow, such as a report that takes seconds to compute, or a call to an API that limits how often you may call it. When the result doesn't change on every request, you may cache it for a while, so later requests read the stored result instead of doing the work again.

Laravel gives you one API for every cache store, so you may start with the memory store and move to the database without changing your code. This dashboard handler counts the users at most once every 10 minutes:

```go
package dashboard

import (
	"context"
	"fmt"
	"time"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/web"
)

func Show(r *web.Request) *web.Response {
	users, err := cache.Remember(r, "users:count", 10*time.Minute, func(ctx context.Context) (int, error) {
		return db.Table("users").Count(ctx)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(fmt.Sprintf("%d users", users))
}
```

<a name="configuration"></a>
## Configuration

`CACHE_STORE` in your `.env` file chooses where the cache keeps its values:

| Store | Keeps values |
| --- | --- |
| `memory` | In each process's memory, for as long as the process runs. The default. |
| `database` | In a database table that every server shares. See [The database store](#the-database-store). |
| `redis` | In Redis, which every server shares. See [The Redis store](#the-redis-store). |
| `failover` | In the first of several stores that works. See [The failover store](#the-failover-store). |
| `discard` | Nowhere. Every read misses, which turns caching off. |

The `memory` store is fine while your application runs on one server. Once you run several servers that should share cached values, [locks](#atomic-locks), and [rate limits](rate-limiting.md), switch to the `database` store, or to `redis` when you run a Redis server:

```ini
CACHE_STORE=database
```

`CACHE_PREFIX` goes in front of every key, so applications that share a store don't read each other's values. It defaults to your application's name, as in `laravel_cache_`.

<a name="the-database-store"></a>
### The database store

The `database` store keeps values in a `cache` table and locks in a `cache_locks` table, on the database that `DATABASE_URL` names. Before you switch to the store, create both tables. Generate a [migration](migrations.md), which `make:migration` adds to your migrations' `All` list:

```shell
go run . make:migration create_cache_table
```

Then give it both tables, and run `go run . migrate`:

```go
// database/migrations/2026_11_10_000001_create_cache_table.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createCacheTable(ctx context.Context) error {
	err := db.Schema(ctx).Create(ctx, "cache", func(table *db.Blueprint) {
		table.String("key").Primary()
		table.MediumText("value")
		table.BigInteger("expiration").Index()
	})
	if err != nil {
		return err
	}

	return db.Schema(ctx).Create(ctx, "cache_locks", func(table *db.Blueprint) {
		table.String("key").Primary()
		table.String("owner")
		table.BigInteger("expiration").Index()
	})
}
```

`DB_CACHE_TABLE` and `DB_CACHE_LOCK_TABLE` name other tables. To keep the cache on another database, add the database to [`cfg.Database.Connections`](database.md#using-more-than-one-database) and name it in `DB_CACHE_CONNECTION`. The store deletes expired rows for you, so you don't need to schedule a cleanup.

<a name="the-redis-store"></a>
### The Redis store

Redis keeps values in memory, so reads and writes are faster than a database's, and it expires each value by itself. Set the store, and the [Redis connections](redis.md#connections) do the rest:

```ini
CACHE_STORE=redis
```

The store keeps values on the `cache` [Redis connection](redis.md#connections), which uses database 1 unless `REDIS_CACHE_DB` says otherwise, and locks on the `default` connection. Flushing the cache empties the cache connection's database, so keep your own keys elsewhere. Locks stay on `default`, so a flush doesn't release them. `REDIS_CACHE_CONNECTION` and `REDIS_CACHE_LOCK_CONNECTION` name other connections.

<a name="the-failover-store"></a>
### The failover store

When the cache's server goes down, every request that reads the cache fails with it. The `failover` store keeps values in the first of several stores that works, so the cache carries on in the next store during an outage:

```ini
CACHE_STORE=failover
CACHE_FAILOVER_STORES=redis,database
```

`CACHE_FAILOVER_STORES` lists the stores in order, and defaults to `database,memory`. When a store fails, the cache logs a warning and moves on to the next. The last store is always tried, so a full outage returns its error.

Locks stay in the first store and don't fail over, so taking a lock fails while the first store is down. A lock in the second store couldn't stop another process from taking the same lock in the first store once it recovers.

<a name="using-several-stores"></a>
### Using several stores

`CACHE_STORE` chooses the store that the `cache` package's functions use. To reach another store as well, such as to keep reports in the database while everything else is in Redis, name it with `cache.Named`. It returns a `*cache.Cache`, whose methods are the functions this page describes:

```go
reports := cache.Named(r, "database")

total, err := reports.Remember[int](r, "reports:total", time.Hour, func(ctx context.Context) (int, error) {
	return db.Table("orders").Count(ctx)
})
```

`cache.Named` takes the name of any store in the table above, or of a store a [package](packages.md) added. Each store opens the first time you name it, and keeps its values for as long as the application runs, so a `memory` store named twice is the same store. The store that `CACHE_STORE` names is the application's cache itself. Naming a store that doesn't exist, or the `database` store in an application without a database, panics with what to fix.

<a name="using-the-cache"></a>
## Using the cache

The `cache` package's functions use the cache of the application that their context carries. In a handler, pass the request. A [job](queues.md), a [listener](events.md), or a [command](console.md) passes the `ctx` it receives, so the same code works in each of them.

<a name="retrieving-items"></a>
### Retrieving items

`Get` returns a value as the type you ask for, and reports `false` when the key is missing or expired. Write the type in brackets, because Go can't tell it from a key. `Has` tells you whether a key has a value:

```go
name, ok, err := cache.Get[string](r, "user:42:name")

has, err := cache.Has(r, "user:42:name")
```

`Many` reads several keys at once, and returns the values it found by key. A key without a value isn't in the map:

```go
names, err := cache.Many[string](r, "user:1:name", "user:2:name")
```

`Pull` retrieves a value and removes it, which suits a value you use once:

```go
code, ok, err := cache.Pull[string](r, "invitation:42:code")
```

The cache stores values as JSON, so you may cache anything that `encoding/json` can encode, and read it back as any type it decodes into. A value that doesn't decode as the type you ask for is an error.

<a name="retrieve-and-store"></a>
### Retrieve and store

Most often, you'll want to read a value and compute it when it's missing. `Remember` does both. It returns the cached value, or calls your function and caches what the function returns. This caches the titles of your published posts for an hour:

```go
titles, err := cache.Remember(r, "posts:titles", time.Hour, func(ctx context.Context) ([]string, error) {
	var titles []string
	err := db.Table("posts").WhereNotNull("published_at").Pluck(ctx, "title", &titles)

	return titles, err
})
```

When the function fails, `Remember` returns its error and caches nothing. When several requests miss at the same time, each of them calls the function, so if the work must happen only once, use a [lock](#atomic-locks).

<a name="stale-while-revalidate"></a>
### Stale while revalidate

With `Remember`, the request that finds the value expired waits while the function runs. When the function takes seconds, that request is slow. `Flexible` instead serves the old value while it computes a new one in the background. It takes how long the value stays fresh, and how long after that it may still serve the value:

```go
posts, err := cache.Flexible(r, "posts:count", 5*time.Minute, 10*time.Minute, func(ctx context.Context) (int, error) {
	return db.Table("posts").Count(ctx)
})
```

For the first 5 minutes, `Flexible` returns the cached value. Between 5 and 10 minutes, it returns the cached value right away and calls the function in a new goroutine to replace it, so no request waits. After 10 minutes, the value has expired, and the function runs before `Flexible` returns, as with `Remember`.

The background call may finish after the response is sent, so it receives a context that the end of the request doesn't cancel. Use that context, not the request's, for the work inside the function. When the background call fails, the stale value stays and the error is logged.

<a name="storing-items"></a>
### Storing items

`Put` stores a value for a length of time. Every value has a lifetime, so give a value that rarely changes a long one:

```go
err := cache.Put(r, "user:42:name", "Taylor", 10*time.Minute)

err = cache.Put(r, "settings", map[string]string{"theme": "dark"}, 24*time.Hour)
```

`PutMany` stores several values with one lifetime:

```go
err = cache.PutMany(r, map[string]any{"user:1:name": "Taylor", "user:2:name": "Abigail"}, 10*time.Minute)
```

The Redis store reads and writes the keys of `Many` and `PutMany` in one round trip. The other stores take one key at a time.

`Add` stores a value only if the key doesn't have one, and tells you whether it stored the value. The check and the write happen in one step, so when several requests race, exactly one of them wins:

```go
started, err := cache.Add(r, "report:monthly:started", true, 10*time.Minute)
if err != nil {
	return web.Fail(err)
}
if started {
	// This request generates the report...
}
```

`Touch` gives a value that's already cached a new lifetime without changing it, and reports whether the key had one:

```go
touched, err := cache.Touch(r, "report:monthly", 30*time.Minute)
```

<a name="counters"></a>
### Counters

`IncrementOrAdd` adds to a counter, or creates it with that amount and lifetime when it's missing, and returns the new value. This counts a client's requests in the minute since its first one:

```go
hits, err := cache.IncrementOrAdd(r, "hits:"+r.IP(), 1, time.Minute)
```

`Increment` changes only a counter that already exists, and keeps its lifetime. Pass a negative amount to subtract. It reports `false` when the key is missing:

```go
visits, ok, err := cache.Increment(r, "visits", 1)
```

Counters add up when requests race, on every store.

<a name="removing-items"></a>
### Removing items

`Forget` removes a key. `Flush` removes every value in the store:

```go
err := cache.Forget(r, "user:42:name")

err = cache.Flush(r)
```

> [!WARNING]
> Flushing ignores the cache prefix. Flushing a `database` store empties its whole table, including other applications' values in it.

To flush the cache after a deploy, run [`cache:clear`](console.md#clearing-the-cache):

```shell
go run . cache:clear
```

<a name="atomic-locks"></a>
## Atomic locks

Sometimes only one process should do a piece of work at a time, such as generating a report that several requests ask for at once. A lock lets the first process claim the work, and tells the others that it's taken. Every server that uses the `database` or `redis` store shares its locks. The `memory` store's locks cover only one process, and the `discard` store's locks exclude nothing.

<a name="managing-locks"></a>
### Managing locks

`Lock` takes a name and how long to hold the lock once you take it. `Acquire` tries to take the lock and tells you whether it did:

```go
package reports

import (
	"time"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/web"
)

func Generate(r *web.Request) *web.Response {
	lock := cache.Lock(r, "reports", 10*time.Second)

	acquired, err := lock.Acquire(r)
	if err != nil {
		return web.Fail(err)
	}
	if !acquired {
		return web.Text("The report is already being generated.")
	}
	defer lock.Release(r)

	// Generate the report...

	return web.Text("Report generated.")
}
```

Release a lock you take. A lock you don't release stays held until its time runs out, so choose a time longer than the work the lock protects.

<a name="waiting-for-a-lock"></a>
### Waiting for a lock

To wait for a lock that someone else holds, call `Block` with how long to wait. When the lock isn't free in time, `Block` returns a `*cache.LockTimeoutError`, which responds with `423 Locked` when you pass it to `web.Fail`:

```go
lock := cache.Lock(r, "reports", 10*time.Second)
if err := lock.Block(r, 5*time.Second); err != nil {
	return web.Fail(err)
}
defer lock.Release(r)
```

To handle the timeout yourself, check the error with `errors.AsType`:

```go
if _, ok := errors.AsType[*cache.LockTimeoutError](err); ok {
	// Unable to acquire the lock...
}
```

To protect a database transaction with a lock, take the lock first and run the transaction inside it, so the lock is released only after the commit.

<a name="managing-locks-across-processes"></a>
### Managing locks across processes

Sometimes you take a lock in one request and release it in another, such as a handler that starts a video encoding and the webhook handler that the encoding service calls when it's done. `Owner` returns the token that identifies the lock's holder. Pass it along, and the other side restores the lock with `RestoreLock`:

```go
lock := cache.Lock(r, "processing", 2*time.Minute)

acquired, err := lock.Acquire(r)
if err != nil {
	return web.Fail(err)
}
if acquired {
	owner := lock.Owner()

	// Send owner to the encoding service, which passes it back to your webhook...
}
```

The webhook handler reads the owner from the request and releases the lock:

```go
released, err := cache.RestoreLock(r, "processing", r.String("lock_owner")).Release(r)
```

To release a lock whoever holds it, call `ForceRelease`.

<a name="refreshing-locks"></a>
### Refreshing locks

For long work, take a short lock and extend it as the work makes progress, rather than guessing a long time up front. `Refresh` extends the lock by its lifetime from now, and returns `false` when someone else holds the lock:

```go
lock := cache.Lock(r, "yearly-reports", time.Minute)

acquired, err := lock.Acquire(r)
if err != nil {
	return web.Fail(err)
}
if !acquired {
	return web.Text("The reports are already being generated.")
}
defer lock.Release(r)

for month := 1; month <= 12; month++ {
	refreshed, err := lock.Refresh(r)
	if err != nil {
		return web.Fail(err)
	}
	if !refreshed {
		return web.Text("Another process took over the reports.")
	}

	// Generate the month's report...
}
```

When the lock has expired and nobody else has taken it, `Refresh` takes it again and returns `true`. Another process could have done some of the work while the lock was free, so refresh before each step, not after it, and choose a lifetime longer than one step takes.

<a name="cache-stores-of-your-own"></a>
## Cache stores of your own

To keep values in a backend that Laravel has no store for, such as Memcached or DynamoDB, implement `cache.Store`. A store keeps encoded values by key. `cache.Cache` handles the prefix and JSON for you:

```go
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	CompareAndSwap(ctx context.Context, key string, old, value []byte, ttl time.Duration) (bool, error)
	Increment(ctx context.Context, key string, by int64) (int64, bool, error)
	Forget(ctx context.Context, key string) error
	Flush(ctx context.Context) error
	AcquireLock(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	ReleaseLock(ctx context.Context, name, owner string) (bool, error)
}
```

Each method's Go doc comment says what it must do. `CompareAndSwap` must check and write in one step, because `Add` and [rate limiting](rate-limiting.md) depend on it. A store that can read and write several keys in one round trip may also implement `cache.ManyStore`'s `GetMany` and `PutMany`, which `Many` and `PutMany` then use.

Give the store to your application in the `Cache` option of `bootstrap/app.go`. Laravel adds the prefix, and the `cache` package's functions reach the store as before. In this example, `stores` is a package of your own that holds the Memcached store:

```go
return laravel.Options{
	// ...

	Cache: stores.NewMemcachedStore("127.0.0.1:11211"),
}
```

With the `Cache` option set, `CACHE_STORE` is ignored. To use your store as one of the failover store's, wrap them yourself, as in `Cache: cache.NewFailoverStore(stores.NewMemcachedStore("127.0.0.1:11211"), cache.NewMemoryStore())`.

<a name="testing"></a>
## Testing

Tests that use [`laraveltest.Config`](testing.md#configuring-your-tests), as the skeleton's do, use the `memory` store. Each call to `laraveltest.New` builds a new application with an empty cache, so tests share no values.

`client.Context()` carries the test's application, so a test reads the cache the way a handler does:

```go
package feature_test

import (
	"testing"

	"github.com/laravel/go-framework/cache"

	"app/tests"
)

func TestTheUserCountIsCached(t *testing.T) {
	client := tests.New(t)

	client.Get("/dashboard").AssertOK()

	cached, err := cache.Has(client.Context(), "users:count")
	if err != nil || !cached {
		t.Errorf("the user count isn't cached (%v)", err)
	}
}
```

Values expire on the application's clock, so to test what happens once a value expires, [travel in time](testing.md#time-travel) rather than wait. If the dashboard caches the count for an hour, this checks that the count is gone two hours later:

```go
client.Travel(2 * time.Hour)

if cached, err := cache.Has(client.Context(), "users:count"); err != nil || cached {
	t.Errorf("the user count is still cached (%v)", err)
}
```
