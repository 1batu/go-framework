// Package postgres is Laravel's PostgreSQL driver, built on pgx. List it in
// an application's options to connect to postgres:// and postgresql:// URLs:
//
//	laravel.Options{
//		Drivers: []db.Driver{postgres.Driver},
//	}
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/laravel/go-framework/db"
)

// Driver opens PostgreSQL databases.
var Driver db.Driver = driver{}

type driver struct{}

func (driver) Schemes() []string {
	return []string{"postgres", "postgresql"}
}

// Open reads the URL as psql does. Sessions are in UTC unless the URL sets
// timezone, so CURRENT_TIMESTAMP is the time that Go reads back.
func (driver) Open(cfg db.Config) (*sql.DB, db.Dialect, error) {
	config, err := pgx.ParseConfig(cfg.URL)
	if err != nil {
		return nil, 0, err
	}
	if _, set := config.RuntimeParams["timezone"]; !set {
		config.RuntimeParams["timezone"] = "UTC"
	}
	pool := stdlib.OpenDB(*config, stdlib.OptionAfterConnect(encodeExactly))
	cfg.Apply(pool)

	return pool, db.Postgres, nil
}

// encodeExactly stops pgx from changing a value to fit a parameter's type.
// pgx writes a time to a timestamp as its wall clock in its own location,
// and truncates a float bound to an integer, as in votes < 12.5. Here the
// time is written in UTC, and the float is an error unless it's whole.
func encodeExactly(_ context.Context, conn *pgx.Conn) error {
	types := conn.TypeMap()
	for _, oid := range []uint32{pgtype.TimestampOID, pgtype.Int2OID, pgtype.Int4OID, pgtype.Int8OID} {
		t, _ := types.TypeForOID(oid)
		types.RegisterType(&pgtype.Type{Name: t.Name, OID: t.OID, Codec: exact{t.Codec}})
	}

	return nil
}

type exact struct{ pgtype.Codec }

func (c exact) PlanEncode(m *pgtype.Map, oid uint32, format int16, value any) pgtype.EncodePlan {
	plan := c.Codec.PlanEncode(m, oid, format, value)
	if plan == nil {
		return nil
	}

	switch value.(type) {
	case pgtype.TimestampValuer:
		return encodePlan(func(value any, buf []byte) ([]byte, error) {
			ts, err := value.(pgtype.TimestampValuer).TimestampValue()
			if err != nil {
				return nil, err
			}
			ts.Time = ts.Time.UTC()
			return plan.Encode(ts, buf)
		})
	case pgtype.Float64Valuer:
		return encodePlan(func(value any, buf []byte) ([]byte, error) {
			f, err := value.(pgtype.Float64Valuer).Float64Value()
			if err != nil {
				return nil, err
			}
			if f.Valid && f.Float64 != math.Trunc(f.Float64) {
				return nil, fmt.Errorf("db: PostgreSQL takes an integer here, but %v has a fraction", f.Float64)
			}
			return plan.Encode(value, buf)
		})
	}

	return plan
}

type encodePlan func(value any, buf []byte) ([]byte, error)

func (p encodePlan) Encode(value any, buf []byte) ([]byte, error) {
	return p(value, buf)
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
