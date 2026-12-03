package queue_test

import (
	"context"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/queue"
)

type noopJob struct{}

func (noopJob) Handle(context.Context) error { return nil }

func TestSizesAndClearDefaultToDefaultQueue(t *testing.T) {
	ctx := t.Context()
	conn, err := db.Open(db.Config{URL: "sqlite::memory:"}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := queue.CreateTables(conn.Context(ctx)); err != nil {
		t.Fatal(err)
	}

	q, err := queue.New(queue.Config{
		Default: "database",
		Connections: map[string]queue.Connection{
			"database": {Driver: queue.NewDatabaseDriver(conn, "jobs")},
		},
		Jobs: []any{noopJob{}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := q.Dispatch(ctx, noopJob{}); err != nil {
		t.Fatal(err)
	}

	sizes, ok, err := q.Sizes(ctx, "database", "")
	if err != nil || !ok || sizes.Pending != 1 {
		t.Fatalf("Sizes(database, \"\") = %+v, %t, %v; want Pending=1, true, nil", sizes, ok, err)
	}

	cleared, err := q.Clear(ctx, "database", "")
	if err != nil || cleared != 1 {
		t.Fatalf("Clear(database, \"\") = %d, %v; want 1, nil", cleared, err)
	}

	sizes, ok, err = q.Sizes(ctx, "database", "")
	if err != nil || !ok || sizes.Pending != 0 {
		t.Fatalf("Sizes(database, \"\") after Clear = %+v, %t, %v; want Pending=0, true, nil", sizes, ok, err)
	}
}
