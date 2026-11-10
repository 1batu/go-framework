// Package cache keeps values for a while, so later requests read a stored
// result instead of doing slow work again.
//
// A [Cache] stores values in a [Store]: in memory, in a database table, or
// nowhere. Handlers reach the application's cache with r.Cache():
//
//	users, err := r.Cache().Remember(r.Context(), "users:count", 10*time.Minute, func(ctx context.Context) (int64, error) {
//		return r.DB().Table("users").Count(ctx)
//	})
//
// Values are stored as JSON, so a value read back has the type you ask for
// with [Cache.Get].
package cache

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// A Store keeps encoded values by key. The framework's stores are
// [MemoryStore], [DatabaseStore], and [DiscardStore]. A store of your own
// implements these methods, and [Cache] adds prefixes, encoding, and
// counters on top.
//
// A value whose lifetime has passed is missing: Get doesn't return it, and
// CompareAndSwap treats it as absent.
type Store interface {
	// Get returns the key's value, or nil when it has none.
	Get(ctx context.Context, key string) ([]byte, error)
	// Put stores the value for ttl, replacing any value the key has.
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// CompareAndSwap stores value for ttl only when the key's value is old,
	// or when the key has no value and old is nil, and reports whether it
	// stored it. The check and the write are one step, so of several
	// callers that race, one wins.
	CompareAndSwap(ctx context.Context, key string, old, value []byte, ttl time.Duration) (bool, error)
	// Increment adds by to the key's integer value, keeping its lifetime,
	// and returns the new value. It reports false when the key has no value.
	Increment(ctx context.Context, key string, by int64) (int64, bool, error)
	// Forget removes the key.
	Forget(ctx context.Context, key string) error
	// Flush removes every value.
	Flush(ctx context.Context) error
	// AcquireLock takes the named lock for owner for ttl, unless another
	// owner holds it, and reports whether owner holds it now.
	AcquireLock(ctx context.Context, name, owner string, ttl time.Duration) (bool, error)
	// ReleaseLock releases the named lock when owner holds it, or whoever
	// holds it when owner is "", and reports whether it released it.
	ReleaseLock(ctx context.Context, name, owner string) (bool, error)
}

// A Cache reads and writes JSON values in a [Store], with a prefix in front
// of every key, so applications that share a store don't read each other's
// values. Its methods are safe for concurrent use.
type Cache struct {
	store  Store
	prefix string
}

// New returns a cache that keeps its values in store, with prefix in front
// of every key and lock name.
func New(store Store, prefix string) *Cache {
	return &Cache{store: store, prefix: prefix}
}

// Store returns the store the cache keeps its values in.
func (c *Cache) Store() Store {
	return c.store
}

// Get returns the key's value as a T. It reports false when the key has no
// value. A value that doesn't decode as a T is an error:
//
//	name, ok, err := r.Cache().Get[string](ctx, "user:42:name")
func (c *Cache) Get[T any](ctx context.Context, key string) (T, bool, error) {
	var value T
	raw, err := c.store.Get(ctx, c.prefix+key)
	if err != nil || raw == nil {
		return value, false, err
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, false, fmt.Errorf("cache: the value of %s isn't a %T: %w", key, value, err)
	}

	return value, true, nil
}

// Has reports whether the key has a value.
func (c *Cache) Has(ctx context.Context, key string) (bool, error) {
	raw, err := c.store.Get(ctx, c.prefix+key)

	return raw != nil, err
}

// Put stores the value for ttl. A ttl of zero or less removes the key.
func (c *Cache) Put(ctx context.Context, key string, value any, ttl time.Duration) error {
	if ttl <= 0 {
		return c.Forget(ctx, key)
	}
	raw, err := encode(key, value)
	if err != nil {
		return err
	}

	return c.store.Put(ctx, c.prefix+key, raw, ttl)
}

// Add stores the value for ttl only when the key has no value, and reports
// whether it stored it. When several requests race, exactly one of them
// adds the value.
func (c *Cache) Add(ctx context.Context, key string, value any, ttl time.Duration) (bool, error) {
	return c.CompareAndSwap(ctx, key, nil, value, ttl)
}

// CompareAndSwap stores value for ttl only when the key's value is old, or
// when the key has no value and old is nil, and reports whether it stored
// it. Values compare by their JSON.
func (c *Cache) CompareAndSwap(ctx context.Context, key string, old, value any, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, nil
	}
	var oldRaw []byte
	if old != nil {
		var err error
		if oldRaw, err = encode(key, old); err != nil {
			return false, err
		}
	}
	raw, err := encode(key, value)
	if err != nil {
		return false, err
	}

	return c.store.CompareAndSwap(ctx, c.prefix+key, oldRaw, raw, ttl)
}

// Increment adds by to the key's integer value, keeping its lifetime, and
// returns the new value. Pass a negative by to subtract. It reports false,
// and changes nothing, when the key has no value.
func (c *Cache) Increment(ctx context.Context, key string, by int64) (int64, bool, error) {
	return c.store.Increment(ctx, c.prefix+key, by)
}

// IncrementOrAdd adds by to the key's integer value, or stores by for ttl
// when the key has no value, and returns the new value. A ttl of zero or
// less stores nothing, as with [Cache.Put]. This counts a client's
// requests in the minute since its first one:
//
//	hits, err := r.Cache().IncrementOrAdd(ctx, "hits:"+r.IP(), 1, time.Minute)
func (c *Cache) IncrementOrAdd(ctx context.Context, key string, by int64, ttl time.Duration) (int64, error) {
	for {
		total, ok, err := c.Increment(ctx, key, by)
		if err != nil || ok {
			return total, err
		}
		added, err := c.Add(ctx, key, by, ttl)
		if err != nil || added || ttl <= 0 {
			return by, err
		}
		// Another caller added the key between the two steps, so it has a
		// value to increment now.
		if err := ctx.Err(); err != nil {
			return 0, err
		}
	}
}

// Remember returns the key's value, or calls fn, stores what it returns for
// ttl, and returns that. When fn fails, Remember returns its error and
// stores nothing. A stored value that doesn't decode as a T counts as
// missing, so a deploy that changes a cached type keeps working:
//
//	titles, err := r.Cache().Remember(ctx, "posts:titles", time.Hour, func(ctx context.Context) ([]string, error) {
//		var titles []string
//		err := r.DB().Table("posts").WhereNotNull("published_at").Pluck(ctx, "title", &titles)
//		return titles, err
//	})
//
// When several requests miss at once, each of them calls fn. When the work
// must happen once, take a [Lock].
func (c *Cache) Remember[T any](ctx context.Context, key string, ttl time.Duration, fn func(ctx context.Context) (T, error)) (T, error) {
	raw, err := c.store.Get(ctx, c.prefix+key)
	if err != nil {
		var zero T
		return zero, err
	}
	if raw != nil {
		var value T
		if json.Unmarshal(raw, &value) == nil {
			return value, nil
		}
	}

	value, err := fn(ctx)
	if err != nil {
		return value, err
	}

	return value, c.Put(ctx, key, value, ttl)
}

// Forget removes the key.
func (c *Cache) Forget(ctx context.Context, key string) error {
	return c.store.Forget(ctx, c.prefix+key)
}

// Flush removes every value in the store, whatever its prefix.
func (c *Cache) Flush(ctx context.Context) error {
	return c.store.Flush(ctx)
}

func encode(key string, value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("cache: encoding the value of %s: %w", key, err)
	}

	return raw, nil
}

// Lock returns the named lock, which is held for ttl once it's taken. A
// lock lets one process claim work that others must not do at the same
// time:
//
//	lock := r.Cache().Lock("reports", 10*time.Second)
//	ok, err := lock.Acquire(ctx)
//	if err != nil {
//		return web.Fail(err)
//	}
//	if ok {
//		defer lock.Release(ctx)
//		// ...
//	}
//
// Lock panics when ttl isn't positive.
func (c *Cache) Lock(name string, ttl time.Duration) *Lock {
	if ttl <= 0 {
		panic(fmt.Sprintf("cache: the lock %s needs a positive lifetime, but it was given %s", name, ttl))
	}

	return &Lock{cache: c, name: name, owner: rand.Text(), ttl: ttl}
}

// RestoreLock returns the named lock as owner holds it, so a process other
// than the one that took the lock can release it. Owner comes from
// [Lock.Owner].
func (c *Cache) RestoreLock(name, owner string) *Lock {
	return &Lock{cache: c, name: name, owner: owner}
}

// A Lock is a lock in a cache's store. Every process that uses a database
// store shares its locks. A memory store's locks cover one process, and a
// discard store's locks exclude nothing.
type Lock struct {
	cache *Cache
	name  string
	owner string
	ttl   time.Duration
}

// Owner returns the token that identifies this holder of the lock.
func (l *Lock) Owner() string {
	return l.owner
}

// Acquire takes the lock, unless someone else holds it, and reports
// whether it took it. Release a lock you take: it otherwise stays held
// until its lifetime runs out.
func (l *Lock) Acquire(ctx context.Context) (bool, error) {
	if l.ttl <= 0 {
		return false, fmt.Errorf("cache: the lock %s was restored, so it has no lifetime to be acquired for", l.name)
	}

	return l.cache.store.AcquireLock(ctx, l.cache.prefix+l.name, l.owner, l.ttl)
}

// Block waits up to wait for the lock, and takes it. When the lock isn't
// free in time, Block returns a [*LockTimeoutError], which responds with a
// 423.
func (l *Lock) Block(ctx context.Context, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		ok, err := l.Acquire(ctx)
		if err != nil || ok {
			return err
		}
		if !time.Now().Before(deadline) {
			return &LockTimeoutError{Name: l.name}
		}

		timer := time.NewTimer(min(250*time.Millisecond, time.Until(deadline)))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Release releases the lock when this owner holds it, and reports whether
// it did. It ignores ctx's cancellation, so a deferred Release still
// releases the lock after the client disconnects.
func (l *Lock) Release(ctx context.Context) (bool, error) {
	return l.cache.store.ReleaseLock(context.WithoutCancel(ctx), l.cache.prefix+l.name, l.owner)
}

// ForceRelease releases the lock, whoever holds it. Like [Lock.Release],
// it ignores ctx's cancellation.
func (l *Lock) ForceRelease(ctx context.Context) error {
	_, err := l.cache.store.ReleaseLock(context.WithoutCancel(ctx), l.cache.prefix+l.name, "")

	return err
}

// LockTimeoutError is the error of a [Lock.Block] that gave up waiting. It
// responds with a 423.
type LockTimeoutError struct {
	Name string
}

func (e *LockTimeoutError) Error() string {
	return "cache: the lock " + e.Name + " is held by someone else"
}

// StatusCode returns 423.
func (e *LockTimeoutError) StatusCode() int { return http.StatusLocked }

// ErrNotInteger is the error of incrementing a key whose value isn't an
// integer.
var ErrNotInteger = errors.New("cache: the value isn't an integer")

// incremented returns value, an encoded integer, plus by.
func incremented(value []byte, by int64) ([]byte, int64, error) {
	n, err := strconv.ParseInt(string(value), 10, 64)
	if err != nil {
		return nil, 0, ErrNotInteger
	}
	n += by

	return strconv.AppendInt(nil, n, 10), n, nil
}
