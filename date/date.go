// Package date describes times for people to read.
//
//	date.ForHumans(post.CreatedAt)              // 3 minutes ago, or in 2 hours
//	date.DurationForHumans(incident.Duration()) // 4 minutes
//
// To format a time, use its Format method with a layout, as in
// post.CreatedAt.Format("January 2, 2006").
package date

import (
	"fmt"
	"time"
)

// ForHumans returns how long ago a time was, or how long until it comes:
// "just now", "3 minutes ago", "in 2 hours", "1 year ago". It measures
// from time.Now, so a test in a synctest bubble controls it.
func ForHumans(t time.Time) string {
	d := time.Until(t)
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
