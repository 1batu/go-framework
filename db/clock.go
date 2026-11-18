package db

import (
	"context"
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
