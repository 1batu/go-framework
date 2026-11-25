package cache

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"time"
)

// Lock returns the named lock, which is held for ttl once it's taken. A
// lock lets one process claim work that others must not do at the same
// time. Lock panics when ttl isn't positive.
func (c *Cache) Lock(name string, ttl time.Duration) *AtomicLock {
	if ttl <= 0 {
		panic(fmt.Sprintf("cache: the lock %s needs a positive lifetime, but it was given %s", name, ttl))
	}

	return &AtomicLock{cache: c, name: name, owner: rand.Text(), ttl: ttl}
}

// RestoreLock returns the named lock as owner holds it, so a process other
// than the one that took the lock can release it. Owner comes from
// [AtomicLock.Owner].
func (c *Cache) RestoreLock(name, owner string) *AtomicLock {
	return &AtomicLock{cache: c, name: name, owner: owner}
}

// An AtomicLock is a lock in a cache's store, from [Lock]. Every process that uses a database
// or Redis store shares its locks. A memory store's locks cover one
// process, and a discard store's locks exclude nothing.
type AtomicLock struct {
	cache *Cache
	name  string
	owner string
	ttl   time.Duration
}

// Owner returns the token that identifies this holder of the lock.
func (l *AtomicLock) Owner() string {
	return l.owner
}

// Acquire takes the lock, unless someone else holds it, and reports
// whether it took it. Release a lock you take: it otherwise stays held
// until its lifetime runs out.
func (l *AtomicLock) Acquire(ctx context.Context) (bool, error) {
	if l.ttl <= 0 {
		return false, fmt.Errorf("cache: the lock %s was restored, so it has no lifetime to be acquired for", l.name)
	}

	return l.cache.store.AcquireLock(ctx, l.cache.prefix+l.name, l.owner, l.ttl)
}

// Block waits up to wait for the lock, and takes it. When the lock isn't
// free in time, Block returns a [*LockTimeoutError], which responds with a
// 423.
func (l *AtomicLock) Block(ctx context.Context, wait time.Duration) error {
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

// Refresh extends the lock by its lifetime from now, for work that takes a
// short lock and keeps it while it makes progress. It reports false when
// someone else holds the lock. A lock that expired, and that nobody else
// took meanwhile, is taken again and reports true, so check the result
// before each step that the lock protects:
//
//	for _, month := range months {
//		if ok, err := lock.Refresh(ctx); err != nil || !ok {
//			return err
//		}
//		// Generate the month's report...
//	}
//
// A restored lock has no lifetime, so Refresh fails for it, as
// [AtomicLock.Acquire] does. Refresh a restored lock with
// [AtomicLock.RefreshFor].
func (l *AtomicLock) Refresh(ctx context.Context) (bool, error) {
	return l.Acquire(ctx)
}

// RefreshFor extends the lock to ttl from now, as [AtomicLock.Refresh]
// extends it by its own lifetime. A restored lock refreshes with it:
//
//	refreshed, err := cache.RestoreLock(ctx, "processing", owner).RefreshFor(ctx, time.Minute)
//
// RefreshFor panics when ttl isn't positive, as [Cache.Lock] does.
func (l *AtomicLock) RefreshFor(ctx context.Context, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		panic(fmt.Sprintf("cache: the lock %s needs a positive lifetime, but it was given %s", l.name, ttl))
	}

	return l.cache.store.AcquireLock(ctx, l.cache.prefix+l.name, l.owner, ttl)
}

// IsLocked reports whether anyone holds the lock.
func (l *AtomicLock) IsLocked(ctx context.Context) (bool, error) {
	owner, err := l.cache.store.LockOwner(ctx, l.cache.prefix+l.name)

	return owner != "", err
}

// IsOwned reports whether this owner holds the lock.
func (l *AtomicLock) IsOwned(ctx context.Context) (bool, error) {
	owner, err := l.cache.store.LockOwner(ctx, l.cache.prefix+l.name)

	return owner != "" && owner == l.owner, err
}

// Release releases the lock when this owner holds it, and reports whether
// it did. It ignores ctx's cancellation, so a deferred Release still
// releases the lock after the client disconnects.
func (l *AtomicLock) Release(ctx context.Context) (bool, error) {
	return l.cache.store.ReleaseLock(context.WithoutCancel(ctx), l.cache.prefix+l.name, l.owner)
}

// ForceRelease releases the lock, whoever holds it. Like [AtomicLock.Release],
// it ignores ctx's cancellation.
func (l *AtomicLock) ForceRelease(ctx context.Context) error {
	_, err := l.cache.store.ReleaseLock(context.WithoutCancel(ctx), l.cache.prefix+l.name, "")

	return err
}

// LockTimeoutError is the error of a [AtomicLock.Block] that gave up waiting. It
// responds with a 423.
type LockTimeoutError struct {
	Name string
}

func (e *LockTimeoutError) Error() string {
	return "cache: the lock " + e.Name + " is held by someone else"
}

// StatusCode returns 423.
func (e *LockTimeoutError) StatusCode() int { return http.StatusLocked }
