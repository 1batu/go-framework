package date

import (
	"context"
	"time"
	// Locations such as America/Chicago load on servers without a zoneinfo
	// database, such as a container built from scratch.
	_ "time/tzdata"

	"github.com/laravel/go-framework/internal/scope"
)

// Now returns the current time on the clock of the application that ctx
// carries. It's time.Now, unless a test has moved the application's time
// with laraveltest's Travel or Freeze. Laravel reads the time this way for
// sessions, cache expiry, signed URLs, rate limits, delayed jobs, and model
// timestamps, so read it the same way in your code, and tests can move it
// instead of waiting:
//
//	if post.PublishAt.After(date.Now(r)) {
//		return web.Abort(http.StatusNotFound)
//	}
//
// It panics when ctx doesn't carry the application.
func Now(ctx context.Context) time.Time {
	return scope.ClockOf(ctx, "date.Now").Now()
}

// Today returns the start of the current day, midnight in the location of
// [Now]'s time, which is the server's, usually UTC. For a user's day, use
// [TodayIn]: Today(ctx).In(loc) is the evening before in a location west
// of UTC.
func Today(ctx context.Context) time.Time {
	return StartOfDay(Now(ctx))
}

// TodayIn returns the start of the current day in loc, such as a user's
// time zone, as a time in loc:
//
//	today := date.TodayIn(r, user.Location())
//
// It panics when ctx doesn't carry the application.
func TodayIn(ctx context.Context, loc *time.Location) time.Time {
	return StartOfDay(Now(ctx).In(loc))
}
