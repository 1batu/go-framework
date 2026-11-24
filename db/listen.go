package db

import (
	"context"
	"time"
)

// An ExecutedQuery is a query that ran without an error, as a [Listener]
// sees it.
type ExecutedQuery struct {
	// SQL is the query as the database received it, with the dialect's
	// placeholders. It leaves out the values bound to them, so passwords
	// and tokens stay out of what a listener logs.
	SQL string
	// Duration is how long the query took, until its first row for a
	// select.
	Duration time.Duration
	// Dialect is the SQL the connection speaks.
	Dialect Dialect
	// Connection is the name of the connection that ran the query, such as
	// "default" for the application's default database or "reporting" for
	// a named one. It's empty for a connection whose [Config] has no Name.
	Connection string
}

// A Listener is called after each query that runs without an error, with
// the context that ran it, such as to log slow queries:
//
//	func(ctx context.Context, q db.ExecutedQuery) {
//		if q.Duration > 500*time.Millisecond {
//			slog.WarnContext(ctx, "slow query", "sql", q.SQL, "duration", q.Duration)
//		}
//	}
//
// It runs before the query returns, so keep it fast.
type Listener func(ctx context.Context, q ExecutedQuery)

// listen calls the connection's listener for a query that started at
// start.
func (d *DB) listen(ctx context.Context, query string, start time.Time) {
	if d.listener != nil {
		d.listener(ctx, ExecutedQuery{SQL: query, Duration: time.Since(start), Dialect: d.dialect, Connection: d.name})
	}
}
