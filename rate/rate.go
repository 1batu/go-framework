// Package rate limits how often something may happen, such as how many
// messages a user may send a minute or how many times someone may guess a
// password.
//
// [Attempt] counts an attempt for a key and reports whether it was within a
// [Limit]. [Check], [Hit], and [Clear] split that into steps, for counting
// only some attempts. Counts live in a cache, so every server that shares
// the cache's store shares them. Each function counts in the cache of the
// application that its context carries:
//
//	if _, err := rate.Attempt(r, "messages:"+userID, rate.PerMinute(5)); err != nil {
//		return web.Fail(err)
//	}
//
// A limit allows its attempts all at once, then gives them back one at a
// time: a limit of 60 a minute allows a burst of 60, then one more each
// second. Over time a key averages the limit, but within one span it may use
// the burst and the attempts it gets back meanwhile. A key that uses up
// PerHour(1) gets its next attempt exactly an hour later. An attempt over
// the limit doesn't count, so retrying doesn't make the wait longer.
//
// To limit the requests to a route, use the middleware.Throttle middleware.
package rate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/web"
)

// A Limit is a number of attempts within a span of time.
type Limit struct {
	max  int
	span time.Duration
}

// PerSecond allows max attempts a second.
func PerSecond(max int) Limit { return Per(max, time.Second) }

// PerMinute allows max attempts a minute.
func PerMinute(max int) Limit { return Per(max, time.Minute) }

// PerHour allows max attempts an hour.
func PerHour(max int) Limit { return Per(max, time.Hour) }

// PerDay allows max attempts a day.
func PerDay(max int) Limit { return Per(max, 24*time.Hour) }

// Per allows max attempts within span, such as Per(100, 5*time.Minute). It
// panics when max is less than one or span is shorter than a millisecond.
func Per(max int, span time.Duration) Limit {
	if max < 1 {
		panic(fmt.Sprintf("rate: a limit must allow at least one attempt, but it was given %d", max))
	}
	if span < time.Millisecond {
		panic(fmt.Sprintf("rate: a limit's span must be at least a millisecond, but it was given %s", span))
	}

	return Limit{max: max, span: span.Truncate(time.Millisecond)}
}

// String returns the limit as max/span, such as 60/1m0s.
func (l Limit) String() string {
	return strconv.Itoa(l.max) + "/" + l.span.String()
}

// interval is how long the limit takes to give one attempt back.
func (l Limit) interval() time.Duration {
	return max(l.span/time.Duration(l.max), 1)
}

// A Quota is what's left of a limit after an attempt.
type Quota struct {
	// Limit is the number of attempts the limit allows.
	Limit int
	// Remaining is how many more attempts are allowed right now.
	Remaining int
}

// TooManyAttempts is the error of an attempt over its limit. It responds
// with a 429, with a Retry-After header that says how many seconds the
// client must wait.
type TooManyAttempts struct {
	// Limit is the number of attempts the limit allows.
	Limit int
	// RetryAfter is how long until the next attempt is allowed.
	RetryAfter time.Duration

	// refused is when the limit refused the attempt, on the application's
	// clock, or zero for time.Now.
	refused time.Time
}

func (e *TooManyAttempts) Error() string {
	return "Too Many Attempts."
}

// StatusCode returns 429.
func (e *TooManyAttempts) StatusCode() int { return http.StatusTooManyRequests }

// On returns the error as a validation error on a form's field, so a form
// that's over its limit sends the visitor back with their input instead of
// to a 429 page. :seconds in message becomes the wait in whole seconds,
// rounded up:
//
//	_, err := rate.Attempt(r, key, rate.PerMinute(3))
//	if tooMany, ok := errors.AsType[*rate.TooManyAttempts](err); ok {
//		return web.Fail(tooMany.On("body", "You're commenting too often. Try again in :seconds seconds."))
//	}
func (e *TooManyAttempts) On(field, message string) *web.InputError {
	message = strings.ReplaceAll(message, ":seconds", strconv.FormatInt(e.seconds(), 10))

	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}

// seconds returns the wait in whole seconds, rounded up and at least 1.
func (e *TooManyAttempts) seconds() int64 {
	return int64(max((e.RetryAfter+time.Second-1)/time.Second, 1))
}

// Header returns the response's rate limit headers: Retry-After, in whole
// seconds and at least 1, and X-RateLimit-Limit, X-RateLimit-Remaining, and
// X-RateLimit-Reset, the Unix time when the next attempt is allowed.
func (e *TooManyAttempts) Header() http.Header {
	seconds := e.seconds()
	refused := e.refused
	if refused.IsZero() {
		refused = time.Now()
	}
	reset := refused.Unix() + seconds

	return http.Header{
		"Retry-After":           {strconv.FormatInt(seconds, 10)},
		"X-Ratelimit-Limit":     {strconv.Itoa(e.Limit)},
		"X-Ratelimit-Remaining": {"0"},
		"X-Ratelimit-Reset":     {strconv.FormatInt(reset, 10)},
	}
}

// Attempt counts an attempt for key when it's within limit. It returns the
// quota that's left, or a [*TooManyAttempts] when the attempt is over the
// limit. Pass that to web.Fail, and the client gets a 429.
//
// With more limits, the attempt must be within every one, such as
// PerMinute(10) and PerDay(100), and it counts against all of them or none.
// The quota is the one with the fewest attempts left. The same key with
// different limits has separate counts.
func Attempt(ctx context.Context, key string, limit Limit, more ...Limit) (Quota, error) {
	c := cacheOf(ctx, "rate.Attempt")
	var counted []bucket
	var fewest Quota
	for i, l := range append([]Limit{limit}, more...) {
		b := newBucket(key, l)
		quota, err := b.take(ctx, c, ifAllowed)
		if err != nil {
			// Give back what the earlier limits counted. Their counts are
			// a cache's, so a failure to give one back only leaves it a
			// little lower until it refills.
			for _, earlier := range counted {
				_ = earlier.giveBack(context.WithoutCancel(ctx), c)
			}
			return Quota{}, err
		}
		counted = append(counted, b)
		if i == 0 || quota.Remaining < fewest.Remaining {
			fewest = quota
		}
	}

	return fewest, nil
}

// Check reports whether an attempt for key would be within limit, without
// counting one. Count it afterward with [Hit].
func Check(ctx context.Context, key string, limit Limit) (Quota, error) {
	return newBucket(key, limit).take(ctx, cacheOf(ctx, "rate.Check"), never)
}

// Hit counts an attempt for key, even when it's over limit.
func Hit(ctx context.Context, key string, limit Limit) error {
	_, err := newBucket(key, limit).take(ctx, cacheOf(ctx, "rate.Hit"), always)
	if _, over := err.(*TooManyAttempts); over {
		return nil
	}

	return err
}

// Clear forgets key's attempts within limit.
func Clear(ctx context.Context, key string, limit Limit) error {
	return cacheOf(ctx, "rate.Clear").Forget(ctx, newBucket(key, limit).key)
}

// application is what package rate reads from the application that a
// context carries.
type application interface {
	Cache() *cache.Cache
}

// cacheOf returns the cache of the application that ctx carries. function
// names the exported function that needed it, for the panic.
func cacheOf(ctx context.Context, function string) *cache.Cache {
	return scope.Get[application](ctx, function).Cache()
}

// tries is how many times a count is tried when other attempts keep
// changing it at the same moment.
const tries = 100

type take int

const (
	ifAllowed take = iota
	never
	always
)

// A bucket is a key's count within one limit. The cache holds the time at
// which the bucket is full again, in Unix nanoseconds: each attempt moves
// it an interval later, and an attempt is allowed while that time is at
// most a span away.
type bucket struct {
	key   string
	limit Limit
}

func newBucket(key string, limit Limit) bucket {
	hash := sha256.Sum256([]byte(key))

	return bucket{
		key:   fmt.Sprintf("rate_limit:%s:%d/%d", hex.EncodeToString(hash[:16]), limit.max, limit.span.Milliseconds()),
		limit: limit,
	}
}

func (b bucket) take(ctx context.Context, c *cache.Cache, take take) (Quota, error) {
	for lost := range tries {
		now := scope.Now(ctx).UnixNano()
		stored, found, err := c.Get[int64](ctx, b.key)
		if err != nil {
			return Quota{}, err
		}
		if !found {
			stored = 0
		}

		full, wait := b.decide(stored, now)
		allowed := wait == 0
		if take == never || take == ifAllowed && !allowed {
			return b.result(stored, now, wait)
		}

		var old any
		if found {
			old = stored
		}
		swapped, err := c.CompareAndSwap(ctx, b.key, old, full, lifetime(full, now))
		if err != nil {
			return Quota{}, err
		}
		if swapped {
			return b.result(full, now, wait)
		}
		if err := backOff(ctx, lost); err != nil {
			return Quota{}, err
		}
	}

	return Quota{}, b.contended()
}

// giveBack returns one attempt, for an attempt that a later limit refused.
func (b bucket) giveBack(ctx context.Context, c *cache.Cache) error {
	for lost := range tries {
		now := scope.Now(ctx).UnixNano()
		stored, found, err := c.Get[int64](ctx, b.key)
		if err != nil || !found {
			return err
		}

		full := max(stored-int64(b.limit.interval()), now)
		swapped, err := c.CompareAndSwap(ctx, b.key, stored, full, lifetime(full, now))
		if err != nil || swapped {
			return err
		}
		if err := backOff(ctx, lost); err != nil {
			return err
		}
	}

	return b.contended()
}

// decide returns when the bucket is full again after one more attempt, and
// how long the attempt must wait, which is zero when it's allowed.
func (b bucket) decide(stored, now int64) (full int64, wait time.Duration) {
	full = max(stored, now) + int64(b.limit.interval())
	latest := now + int64(b.limit.span)
	if full <= latest {
		return full, 0
	}

	return full, time.Duration(full - latest)
}

func (b bucket) result(stored, now int64, wait time.Duration) (Quota, error) {
	if wait > 0 {
		return Quota{}, &TooManyAttempts{Limit: b.limit.max, RetryAfter: wait, refused: time.Unix(0, now)}
	}

	used := max(stored-now, 0)
	left := (int64(b.limit.span) - used) / int64(b.limit.interval())

	return Quota{Limit: b.limit.max, Remaining: int(min(max(left, 0), int64(b.limit.max)))}, nil
}

func (b bucket) contended() error {
	return fmt.Errorf("rate: the count %s kept changing while it was counted", b.key)
}

// lifetime keeps a bucket in the cache until it's full again, when a
// missing bucket means the same.
func lifetime(full, now int64) time.Duration {
	return max(time.Duration(full-now), time.Millisecond)
}

// backOff waits a random time that grows with each lost race, so attempts
// that collide spread out.
func backOff(ctx context.Context, lost int) error {
	longest := time.Duration(1<<min(lost, 6)) * time.Millisecond
	timer := time.NewTimer(rand.N(longest))
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
