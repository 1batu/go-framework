package rule

import (
	"time"
	_ "time/tzdata" // Timezone works on servers without a zoneinfo database.

	"github.com/laravel/go-framework/validation"
)

var (
	// Date passes a real calendar date, such as 2026-02-28.
	Date validation.Rule = check{name: "date", passes: func(f validation.Field) bool {
		_, err := time.Parse(time.DateOnly, f.String())
		return err == nil
	}}
	// DateTime passes a timestamp with a UTC offset, such as
	// 2026-02-28T09:30:00Z, which is how a time.Time field reads JSON.
	DateTime validation.Rule = check{name: "date", passes: func(f validation.Field) bool {
		_, err := time.Parse(time.RFC3339, f.String())
		return err == nil
	}}
	// Timezone passes a time zone name, such as America/Chicago.
	Timezone validation.Rule = check{name: "timezone", passes: func(f validation.Field) bool {
		name := f.String()
		if name == "" || name == "Local" {
			return false
		}
		_, err := time.LoadLocation(name)
		return err == nil
	}}
)

// DateFormat passes text in one of the layouts, written as for
// [time.Parse], such as "02/01/2006".
func DateFormat(layouts ...string) validation.Rule {
	return check{
		name: "date_format",
		passes: func(f validation.Field) bool {
			_, ok := parseTime(f.String(), layouts)
			return ok
		},
		replace: fixed(map[string]string{"format": layouts[0]}),
	}
}

// After passes a date or time after another field's.
func After(other string) validation.Rule {
	return dated("after", other, func(t, limit time.Time) bool { return t.After(limit) })
}

// AfterOrEqual passes a date or time on or after another field's.
func AfterOrEqual(other string) validation.Rule {
	return dated("after_or_equal", other, func(t, limit time.Time) bool { return !t.Before(limit) })
}

// Before passes a date or time before another field's.
func Before(other string) validation.Rule {
	return dated("before", other, func(t, limit time.Time) bool { return t.Before(limit) })
}

// BeforeOrEqual passes a date or time on or before another field's.
func BeforeOrEqual(other string) validation.Rule {
	return dated("before_or_equal", other, func(t, limit time.Time) bool { return !t.After(limit) })
}

// DateEquals passes the same date or time as another field's.
func DateEquals(other string) validation.Rule {
	return dated("date_equals", other, func(t, limit time.Time) bool { return t.Equal(limit) })
}

// The layouts that date comparisons read: a timestamp, a date, and what a
// datetime-local input sends.
var timeLayouts = []string{time.RFC3339Nano, time.DateOnly, "2006-01-02T15:04", "2006-01-02T15:04:05", time.DateTime}

func dated(name, other string, passes func(t, limit time.Time) bool) validation.Rule {
	return check{
		name: name,
		passes: func(f validation.Field) bool {
			t, ok := parseTime(f.String(), timeLayouts)
			limit, limitOK := parseTime(f.Other(other).String(), timeLayouts)
			return ok && limitOK && passes(t, limit)
		},
		replace: func(f validation.Field) map[string]string {
			return map[string]string{"date": f.Other(other).Label()}
		},
	}
}

func parseTime(text string, layouts []string) (time.Time, bool) {
	for _, layout := range layouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}
