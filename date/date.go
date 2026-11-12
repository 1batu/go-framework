// Package date describes times for people to read.
//
//	date.ForHumans(post.CreatedAt)  // 3 minutes ago, or in 2 hours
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

	amount, unit := largestUnit(d)
	if amount != 1 {
		unit += "s"
	}
	if future {
		return fmt.Sprintf("in %d %s", amount, unit)
	}

	return fmt.Sprintf("%d %s ago", amount, unit)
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
