package httpclient

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/internal/scope"
)

// retry is how often a client tries a request, and how long it waits
// between attempts.
type retry struct {
	times int
	waits []time.Duration
}

// wait returns how long to wait after this attempt, from 1: each wait in
// turn, then the last again.
func (r retry) wait(attempt int) time.Duration {
	if len(r.waits) == 0 {
		return 0
	}

	return r.waits[min(attempt, len(r.waits))-1]
}

// retryAfter returns how long a 429 or 503 response asks clients to wait
// before trying again, from its Retry-After header: a number of seconds,
// or an HTTP date read against the application's clock.
func retryAfter(ctx context.Context, failed *StatusError) (time.Duration, bool) {
	if failed == nil || failed.Response.Status != http.StatusTooManyRequests && failed.Response.Status != http.StatusServiceUnavailable {
		return 0, false
	}

	value := strings.TrimSpace(failed.Response.Header.Get("Retry-After"))
	if seconds, err := strconv.ParseUint(value, 10, 64); err == nil {
		return time.Duration(min(seconds, math.MaxInt64/uint64(time.Second))) * time.Second, true
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}

	return max(date.Sub(now(ctx)), 0), true
}

// now returns the current time of the application that ctx carries.
func now(ctx context.Context) time.Time {
	return scope.Now(ctx)
}
