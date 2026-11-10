// Package postgres is Laravel's PostgreSQL driver, built on pgx. List it in
// an application's options to connect to postgres:// and postgresql:// URLs:
//
//	laravel.Options{
//		Drivers: []db.Driver{postgres.Driver},
//	}
package postgres

import (
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/laravel/go-framework/db"
)

// Driver opens PostgreSQL databases.
var Driver db.Driver = driver{}

type driver struct{}

func (driver) Schemes() []string {
	return []string{"postgres", "postgresql"}
}

func (driver) Open(cfg db.Config) (*sql.DB, db.Dialect, error) {
	config, err := pgx.ParseConfig(cfg.URL)
	if err != nil {
		return nil, 0, err
	}
	pool := stdlib.OpenDB(*config)
	cfg.Apply(pool)

	return pool, db.Postgres, nil
}

func (driver) Failure(err error) db.Failure {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return db.OtherFailure
	}

	switch pgErr.Code {
	case "23505":
		return db.UniqueViolation
	case "23503":
		return db.ForeignKeyViolation
	case "40P01", "40001":
		return db.Deadlock
	case "55P03":
		return db.LockTimeout
	case "3D000":
		return db.MissingDatabase
	}

	return db.OtherFailure
}
