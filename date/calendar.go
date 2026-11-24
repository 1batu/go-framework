package date

import (
	"context"
	"time"
)

// IsPast reports whether t is before now.
func IsPast(ctx context.Context, t time.Time) bool {
	return t.Before(now(ctx))
}

// IsFuture reports whether t is after now.
func IsFuture(ctx context.Context, t time.Time) bool {
	return t.After(now(ctx))
}

// IsToday reports whether t is on today's date, in t's location. Just after
// midnight UTC it's still yesterday in Chicago, so to ask about a user's
// day, pass t.In(location) for the user's location. For a date that has no
// time, such as a date column, pass [ShiftTimezone](t, location) instead.
func IsToday(ctx context.Context, t time.Time) bool {
	return daysFromToday(ctx, t) == 0
}

// IsTomorrow reports whether t is on tomorrow's date, in t's location.
func IsTomorrow(ctx context.Context, t time.Time) bool {
	return daysFromToday(ctx, t) == 1
}

// IsYesterday reports whether t is on yesterday's date, in t's location.
func IsYesterday(ctx context.Context, t time.Time) bool {
	return daysFromToday(ctx, t) == -1
}

// ShiftTimezone returns t's date and clock time in loc, as if t had been
// written there. A date column, such as an invoice's due date, reads as
// midnight UTC, and t.In(loc) would move it to the evening before in
// America/Chicago. ShiftTimezone keeps it on its day, at midnight in loc, so
// the checks against today answer for a user in loc:
//
//	due := date.ShiftTimezone(invoice.DueOn, chicago)
//	if date.IsTomorrow(r, due) {
//		// ...
//	}
//
// A clock time that loc skips, such as at a daylight saving change, moves
// forward, as with [time.Date].
func ShiftTimezone(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
}

// daysFromToday returns how many dates t is after today, in t's location.
func daysFromToday(ctx context.Context, t time.Time) int {
	return datesBetween(now(ctx).In(t.Location()), t)
}

// IsWeekend reports whether t is on a Saturday or a Sunday.
func IsWeekend(t time.Time) bool {
	return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday
}

// IsWeekday reports whether t is on a day from Monday to Friday.
func IsWeekday(t time.Time) bool {
	return !IsWeekend(t)
}

// IsSameDay reports whether a and b are on the same date, in a's location.
func IsSameDay(a, b time.Time) bool {
	return datesBetween(a, b.In(a.Location())) == 0
}

// IsBetween reports whether t is from start to end, including both.
func IsBetween(t, start, end time.Time) bool {
	return !t.Before(start) && !t.After(end)
}

// StartOfDay returns midnight at the start of t's date, in t's location.
func StartOfDay(t time.Time) time.Time {
	year, month, day := t.Date()

	return time.Date(year, month, day, 0, 0, 0, 0, t.Location())
}

// EndOfDay returns the last nanosecond of t's date, in t's location, so
// StartOfDay and EndOfDay bound a day, as in a query for today's orders.
func EndOfDay(t time.Time) time.Time {
	year, month, day := t.Date()

	return time.Date(year, month, day, 23, 59, 59, 999_999_999, t.Location())
}

// StartOfWeek returns midnight at the start of the Monday of t's week.
func StartOfWeek(t time.Time) time.Time {
	year, month, day := t.Date()
	sinceMonday := (int(t.Weekday()) + 6) % 7

	return time.Date(year, month, day-sinceMonday, 0, 0, 0, 0, t.Location())
}

// FirstOfMonth returns midnight at the start of the first day of t's month.
func FirstOfMonth(t time.Time) time.Time {
	year, month, _ := t.Date()

	return time.Date(year, month, 1, 0, 0, 0, 0, t.Location())
}

// LastOfMonth returns the last nanosecond of the last day of t's month, so
// FirstOfMonth and LastOfMonth bound a month.
func LastOfMonth(t time.Time) time.Time {
	year, month, _ := t.Date()

	return EndOfDay(time.Date(year, month+1, 0, 0, 0, 0, 0, t.Location()))
}

// AddMonths returns t moved by months calendar months, keeping its time of
// day and location, or moved back for a negative count. A day that the
// month doesn't have becomes its last day, so a month after January 31 is
// February 28, or the 29th in a leap year, where t.AddDate(0, 1, 0) would
// overflow into March:
//
//	renewsAt := date.AddMonths(subscription.StartedAt, 1)
func AddMonths(t time.Time, months int) time.Time {
	year, month, day := t.Date()
	hour, minute, second := t.Clock()
	first := time.Date(year, month+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()

	return time.Date(first.Year(), first.Month(), min(day, last), hour, minute, second, t.Nanosecond(), t.Location())
}

// AddYears returns t moved by years calendar years, as [AddMonths] moves
// it, so a year after February 29 is February 28.
func AddYears(t time.Time, years int) time.Time {
	return AddMonths(t, 12*years)
}

// DiffInDays returns the whole days from a to b, negative when b is
// earlier. Days follow the calendar in a's location, so a day ends at the
// same time on the next date, and a 23-hour day across a daylight saving
// change counts as one. For an exact length of time, use b.Sub(a).
func DiffInDays(a, b time.Time) int {
	b = b.In(a.Location())
	days := datesBetween(a, b)
	switch {
	case days > 0 && clock(b) < clock(a):
		days--
	case days < 0 && clock(b) > clock(a):
		days++
	}

	return days
}

// DiffInMonths returns the whole months from a to b, negative when b is
// earlier. A month ends on the same day and time of the next month, so
// January 31 to February 28 is no whole month, and January 15 to March 14
// is one.
func DiffInMonths(a, b time.Time) int {
	b = b.In(a.Location())
	yearA, monthA, dayA := a.Date()
	yearB, monthB, dayB := b.Date()
	months := (yearB-yearA)*12 + int(monthB-monthA)

	earlierInMonth := dayB < dayA || dayB == dayA && clock(b) < clock(a)
	laterInMonth := dayB > dayA || dayB == dayA && clock(b) > clock(a)
	switch {
	case months > 0 && earlierInMonth:
		months--
	case months < 0 && laterInMonth:
		months++
	}

	return months
}

// datesBetween returns how many dates b's date is after a's, each in its
// own location.
func datesBetween(a, b time.Time) int {
	civil := func(t time.Time) time.Time {
		year, month, day := t.Date()

		return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	}

	return int((civil(b).Unix() - civil(a).Unix()) / (24 * 60 * 60))
}

// clock returns the time of day on t's wall clock.
func clock(t time.Time) time.Duration {
	hour, minute, second := t.Clock()

	return time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute +
		time.Duration(second)*time.Second + time.Duration(t.Nanosecond())
}
