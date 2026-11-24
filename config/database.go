package config

import (
	"errors"
	"strconv"
	"time"
)

// Database holds the database connection's settings.
type Database struct {
	// URL names the database, from DATABASE_URL, such as
	// postgres://postgres@127.0.0.1/laravel. Its scheme picks the driver.
	// Empty means the application has no database.
	URL string
	// MaxConnections is the most connections the pool opens at once, from
	// DB_MAX_CONNECTIONS.
	MaxConnections int
	// ReadHosts are read replicas of the database, from DB_READ_HOSTS, such
	// as replica-1:5432,replica-2:5432. Selects outside a transaction go to
	// one of them, and every other statement goes to URL's host. Each
	// replica connects with URL's credentials, database, and options. Empty
	// sends every query to URL.
	ReadHosts []string
	// Sticky sends a request's or command's reads to URL's host once it has
	// written, from DB_STICKY, so it reads its own writes while the
	// replicas catch up.
	Sticky bool
	// TimePrecision is how finely the database keeps times, from
	// DB_TIME_PRECISION's fractional digits of seconds, from 0 to 6, such
	// as 0 for time.Second. Queries truncate the times they write to it,
	// and the schema builder's time columns keep as many digits. Zero means
	// time.Microsecond.
	TimePrecision time.Duration
	// MaxLifetime is how long a connection stays open before the pool
	// replaces it. Zero keeps connections open while they're in use.
	MaxLifetime time.Duration
	// Default names the connection in Connections that is the default
	// database, from DB_CONNECTION, in place of URL and the settings
	// beside it. Empty means URL's database.
	Default string
	// Connections are the application's other databases, by name, which
	// db.Connection(ctx, name) runs queries on. FromEnv leaves it empty, so
	// the application fills it from the variables it chooses:
	//
	//	cfg.Database.Connections = map[string]config.Connection{
	//		"reporting": {URL: env.String("REPORTING_DATABASE_URL", "")},
	//	}
	Connections map[string]Connection
}

// Connection holds the settings of a named database connection.
type Connection struct {
	// URL names the database, as [Database.URL] does. Empty makes every
	// query on the connection fail with an error that says so.
	URL string
	// MaxConnections is the most connections the pool opens at once. Zero
	// means 10.
	MaxConnections int
	// ReadHosts, Sticky, TimePrecision, and MaxLifetime are as they are
	// for [Database].
	ReadHosts     []string
	Sticky        bool
	TimePrecision time.Duration
	MaxLifetime   time.Duration
}

func databaseFromEnv(env *Env) Database {
	return Database{
		Default:        env.String("DB_CONNECTION", ""),
		URL:            env.String("DATABASE_URL", ""),
		MaxConnections: Value(env, "DB_MAX_CONNECTIONS", 10, parseCount),
		ReadHosts:      env.List("DB_READ_HOSTS"),
		Sticky:         env.Bool("DB_STICKY", false),
		TimePrecision:  Value(env, "DB_TIME_PRECISION", time.Microsecond, parseTimePrecision),
	}
}

// parseTimePrecision reads fractional digits of seconds, such as 3 for
// time.Millisecond.
func parseTimePrecision(value string) (time.Duration, error) {
	digits, err := strconv.Atoi(value)
	if err != nil || digits < 0 || digits > 6 {
		return 0, errors.New("isn't a number of fractional digits from 0 to 6")
	}
	precision := time.Second
	for range digits {
		precision /= 10
	}

	return precision, nil
}
