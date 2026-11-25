package db

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/laravel/go-framework/internal/scope"
)

// now returns the current time for the queries that ctx runs.
func now(ctx context.Context) time.Time {
	return scope.Now(ctx)
}

// A clock is a value that a relative date condition, such as
// [Query.WherePast], binds in place of the current time or today's date,
// which the query reads from its context when it runs.
type clock struct {
	today bool
}

// clocked returns args with each clock replaced by the time it stands
// for: now, or today's date in UTC.
func clocked(ctx context.Context, args []any) []any {
	var out []any
	for i, arg := range args {
		c, ok := arg.(clock)
		if !ok {
			continue
		}
		if out == nil {
			out = slices.Clone(args)
		}
		if c.today {
			out[i] = now(ctx).UTC().Format(time.DateOnly)
		} else {
			out[i] = now(ctx).UTC()
		}
	}
	if out == nil {
		return args
	}

	return out
}

// bound returns the values a statement binds, with each clock replaced by
// its time, each time truncated to the connection's precision, each
// encrypted value encrypted, each value with text methods written as its
// text, and, on SQLite, each time written as text.
func (d *DB) bound(ctx context.Context, args []any) ([]any, error) {
	args = truncated(clocked(ctx, args), d.precision)
	if d.dialect == SQLite {
		args = sqliteTimes(args)
	}
	args, err := d.encrypt(args)
	if err != nil {
		return nil, err
	}

	return texts(args)
}

// truncated returns args with each time truncated to precision, so the
// database stores it as written rather than rounding it, which could move
// a time written now into the future.
func truncated(args []any, precision time.Duration) []any {
	if precision <= time.Nanosecond {
		return args
	}
	var out []any
	for i, arg := range args {
		var t any
		switch v := arg.(type) {
		case time.Time:
			t = v.Truncate(precision)
		case *time.Time:
			if v == nil {
				continue
			}
			t = v.Truncate(precision)
		case sql.NullTime:
			v.Time = v.Time.Truncate(precision)
			t = v
		default:
			continue
		}
		if out == nil {
			out = slices.Clone(args)
		}
		out[i] = t
	}
	if out == nil {
		return args
	}

	return out
}

// sqliteTimes returns args with each time written in UTC without a zone, as
// SQLite's CURRENT_TIMESTAMP and hand-written SQL write it. SQLite compares
// times as text, so a zone suffix, such as the driver's +00:00, made equal
// times unequal and sorted them apart.
func sqliteTimes(args []any) []any {
	var out []any
	for i, arg := range args {
		var t time.Time
		switch v := arg.(type) {
		case time.Time:
			t = v
		case *time.Time:
			if v == nil {
				continue
			}
			t = *v
		case sql.NullTime:
			if !v.Valid {
				continue
			}
			t = v.Time
		default:
			continue
		}
		if out == nil {
			out = slices.Clone(args)
		}
		out[i] = t.UTC().Format("2006-01-02 15:04:05.999999999")
	}
	if out == nil {
		return args
	}

	return out
}
