// Package querylog marks the queries that the framework runs over and over
// to wait for work, such as a queue worker's poll, so the debug log leaves
// them out and shows the queries that do work.
package querylog

import "context"

type quietKey struct{}

// Quiet returns a copy of ctx whose queries the debug log leaves out. Query
// listeners and tracing still see them.
func Quiet(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietKey{}, true)
}

// IsQuiet reports whether ctx came from [Quiet].
func IsQuiet(ctx context.Context) bool {
	quiet, _ := ctx.Value(quietKey{}).(bool)

	return quiet
}
