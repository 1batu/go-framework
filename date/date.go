// Package date answers calendar questions about times, and describes them
// for people to read.
//
//	date.ForHumans(ctx, post.CreatedAt)          // 3 minutes ago, or in 2 hours
//	date.DurationForHumans(incident.Duration())  // 4 minutes
//	date.IsPast(ctx, trialEndsAt)                // true once the trial is over
//	date.IsWeekend(order.PlacedAt)               // true on a Saturday or a Sunday
//	date.StartOfDay(t), date.EndOfDay(t)         // the day's first and last moments
//	date.DiffInDays(user.CreatedAt, trialEndsAt) // 30
//
// The functions that compare a time with now take a context, and read the
// application's clock from it. Calendar questions, such as which day a time
// is on, are answered in the time's own location.
//
// To format a time, use its Format method with a layout, as in
// post.CreatedAt.Format("January 2, 2006"). For arithmetic, use its Add
// and AddDate methods.
package date

import (
	"context"
	"fmt"
	"time"
)

// now returns the current time on the application's clock.
func now(ctx context.Context) time.Time {
	return time.Now()
}

// ForHumans returns how long ago a time was, or how long until it comes,
// measured from now: "just now", "3 minutes ago", "in 2 hours", "1 year
// ago".
func ForHumans(ctx context.Context, t time.Time) string {
	d := t.Sub(now(ctx))
	future := d > 0
	if !future {
		d = -d
	}
	if d < time.Second {
		return "just now"
	}

	if future {
		return "in " + DurationForHumans(d)
	}

	return DurationForHumans(d) + " ago"
}

// DurationForHumans describes a length of time in its largest whole unit:
// "less than a second", "45 seconds", "4 minutes", "1 hour", "2 weeks".
// A negative duration reads as its length.
func DurationForHumans(d time.Duration) string {
	d = d.Abs()
	if d < time.Second {
		return "less than a second"
	}

	amount, unit := largestUnit(d)
	if amount != 1 {
		unit += "s"
	}

	return fmt.Sprintf("%d %s", amount, unit)
}

func largestUnit(d time.Duration) (int64, string) {
	const day = 24 * time.Hour
	for _, u := range []struct {
		size time.Duration
		name string
	}{
		{365 * day, "year"}, {30 * day, "month"}, {7 * day, "week"}, {day, "day"},
		{time.Hour, "hour"}, {time.Minute, "minute"},
	} {
		if d >= u.size {
			return int64(d / u.size), u.name
		}
	}

	return int64(d / time.Second), "second"
}
