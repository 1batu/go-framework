package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
)

// A replay is a query's result, read ahead, that database/sql reads back as
// *sql.Rows or a *sql.Row through a connector of its own. A transaction's
// QueryContext and QueryRowContext return one, since rows that the
// database still sends hold the transaction's connection, and other work in
// the transaction can't wait for a caller to close them. A replay with an
// err fails to connect with it, for a *sql.Row that reports err.
type replay struct {
	sets []resultSet
	err  error
}

type resultSet struct {
	columns []string
	rows    [][]any
}

// read reads rows to the end, or only the first row when first is set,
// closes them, and returns their result sets.
func read(r *rows, first bool) (replay, error) {
	defer r.Close()

	var sets []resultSet
	for {
		columns, err := r.Columns()
		if err != nil {
			return replay{}, err
		}
		set := resultSet{columns: columns}
		for r.Next() {
			// Scanning into an any copies the bytes that the driver may
			// reuse for its next row.
			values := make([]any, len(columns))
			dests := make([]any, len(columns))
			for i := range values {
				dests[i] = &values[i]
			}
			if err := r.Scan(dests...); err != nil {
				return replay{}, err
			}
			set.rows = append(set.rows, values)
			if first {
				break
			}
		}
		if err := r.Err(); err != nil {
			return replay{}, err
		}
		sets = append(sets, set)
		if first || !r.NextResultSet() {
			break
		}
	}

	return replay{sets: sets}, r.Err()
}

// rows returns the replay as *sql.Rows.
func (r replay) rows(ctx context.Context) (*sql.Rows, error) {
	pool := sql.OpenDB(r)
	defer pool.Close()

	return pool.QueryContext(ctx, "")
}

// row returns the replay as a *sql.Row.
func (r replay) row(ctx context.Context) *sql.Row {
	pool := sql.OpenDB(r)
	defer pool.Close()

	return pool.QueryRowContext(ctx, "")
}

func (r replay) Connect(context.Context) (driver.Conn, error) {
	if r.err != nil {
		return nil, r.err
	}

	return r, nil
}

func (r replay) Driver() driver.Driver { return r }

func (r replay) Open(string) (driver.Conn, error) { return r.Connect(context.Background()) }

func (r replay) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &replayRows{sets: r.sets}, nil
}

var errReplay = errors.New("db: replayed rows run no statements")

func (replay) Prepare(string) (driver.Stmt, error) { return nil, errReplay }

func (replay) Begin() (driver.Tx, error) { return nil, errReplay }

func (replay) Close() error { return nil }

type replayRows struct {
	sets []resultSet
	next int
}

func (r *replayRows) Columns() []string { return r.sets[0].columns }

func (r *replayRows) Next(dest []driver.Value) error {
	if r.next == len(r.sets[0].rows) {
		return io.EOF
	}
	for i, value := range r.sets[0].rows[r.next] {
		dest[i] = value
	}
	r.next++

	return nil
}

func (r *replayRows) HasNextResultSet() bool { return len(r.sets) > 1 }

func (r *replayRows) NextResultSet() error {
	if len(r.sets) == 1 {
		return io.EOF
	}
	r.sets, r.next = r.sets[1:], 0

	return nil
}

func (r *replayRows) Close() error { return nil }
