package laraveltest

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/webtest"
)

// An Option changes the application that [New] builds, before it is built.
type Option func(t testing.TB, options *laravel.Options)

// RefreshDatabase gives the client a database that the application's
// migrations built, inside a transaction that is never committed, so the
// test's writes disappear when it ends:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)
//
// The database is a test database beside the one DATABASE_URL names, in the
// process's environment or the .env file: postgres://127.0.0.1/laravel tests
// on laravel_test, which RefreshDatabase creates when it's missing, so the
// URL's user needs permission to create databases. A name that already ends
// in _test is used as it is, and so is a URL that options.Config sets. On
// SQLite, each client gets a new database in memory, and the migrations run
// for each client.
//
// The migrations run once per test binary, behind the lock that migrate
// takes, so packages that run their tests at once don't run them twice. The
// application's requests, r.DB(), and the client's database assertions all
// use the client's transaction, and a handler's Transaction is a savepoint
// in it. A statement that fails, such as an insert that breaks a unique
// index, fails alone, and the test's later statements run as they would
// outside a test.
//
// Rows the client writes aren't visible to other connections, including
// another client's in the same test. Tests that run in parallel each have a
// transaction of their own, so a test that inserts a unique value that a
// running test has already inserted waits for that test to end.
func RefreshDatabase(t testing.TB, options *laravel.Options) {
	t.Helper()

	cfg := *options.Config
	cfg.Database.URL = testDatabaseURL(t, options)
	options.Config = &cfg

	conn, err := db.Open(db.Config{URL: cfg.Database.URL, Logger: options.Logger, StatementSavepoints: true}, options.Drivers...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	migrator := db.Migrator{DB: conn, Migrations: options.Migrations}
	if conn.Dialect() == db.SQLite {
		err = migrate(context.Background(), migrator, cfg.Database.URL, options.Drivers)
	} else {
		err = migrateOnce(migrator, cfg.Database.URL, options.Drivers)
	}
	if err != nil {
		t.Fatalf("laraveltest: migrating the test database: %v", err)
	}

	// The transaction outlives the test's context, which ends before the
	// cleanup that rolls it back.
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	options.DB = tx
}

// testDatabaseURL returns the URL of the database that RefreshDatabase
// migrates.
func testDatabaseURL(t testing.TB, options *laravel.Options) string {
	t.Helper()

	given := options.Config.Database.URL
	if given == "" {
		given = config.ReadEnv(config.Root()).String("DATABASE_URL", "")
	}

	switch {
	case given == "":
		t.Fatal("laraveltest: RefreshDatabase needs a database: set DATABASE_URL, such as postgres://postgres@127.0.0.1/laravel, and tests use laravel_test")
	case strings.HasPrefix(strings.ToLower(given), "sqlite:"):
		return "sqlite::memory:"
	case options.Config.Database.URL != "":
		return given
	}

	u, err := url.Parse(given)
	if err != nil {
		t.Fatalf("laraveltest: DATABASE_URL isn't a URL: %v", err)
	}
	// Without a name, the server would pick a database, such as the
	// development one.
	switch name := strings.TrimPrefix(u.Path, "/"); {
	case name == "":
		t.Fatalf("laraveltest: DATABASE_URL names no database, so RefreshDatabase can't name a test database beside it: add one, such as postgres://postgres@127.0.0.1/laravel")
	case !strings.HasSuffix(name, "_test"):
		u.Path = "/" + name + "_test"
	}

	return u.String()
}

// migrated holds each test database's migration, which runs once per test
// binary. Tests in a binary share nothing else.
var migrated sync.Map

type migration struct {
	once sync.Once
	err  error
}

func migrateOnce(migrator db.Migrator, databaseURL string, drivers []db.Driver) error {
	value, _ := migrated.LoadOrStore(databaseURL, &migration{})
	m := value.(*migration)
	m.once.Do(func() { m.err = migrate(context.Background(), migrator, databaseURL, drivers) })

	return m.err
}

// migrate runs the pending migrations, creating the database first when it
// doesn't exist.
func migrate(ctx context.Context, migrator db.Migrator, databaseURL string, drivers []db.Driver) error {
	_, err := migrator.Migrate(ctx)
	if db.FailureOf(err) != db.MissingDatabase {
		return err
	}
	if err := db.CreateDatabase(ctx, db.Config{URL: databaseURL}, drivers...); err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx)

	return err
}

// A Client sends requests to an application under test, as a
// [webtest.Client] does, and checks what the application wrote to its
// database.
type Client struct {
	*webtest.Client

	t  testing.TB
	db *db.DB
}

// AssertDatabaseHas asserts that a row of the table has every one of the
// values. A nil value matches NULL. A failure shows the table's first five
// rows.
func (c *Client) AssertDatabaseHas(table string, values db.Values) *Client {
	c.t.Helper()

	if c.count(table, values) == 0 {
		c.t.Errorf("no row in %s has %s\n%s", table, describe(values), c.rows(table))
	}

	return c
}

// AssertDatabaseMissing asserts that no row of the table has every one of
// the values.
func (c *Client) AssertDatabaseMissing(table string, values db.Values) *Client {
	c.t.Helper()

	if n := c.count(table, values); n > 0 {
		c.t.Errorf("%d rows in %s have %s, want none\n%s", n, table, describe(values), c.rows(table))
	}

	return c
}

// AssertDatabaseCount asserts that the table has exactly count rows.
func (c *Client) AssertDatabaseCount(table string, count int64) *Client {
	c.t.Helper()

	if n := c.count(table, nil); n != count {
		c.t.Errorf("%s has %d rows, want %d", table, n, count)
	}

	return c
}

// DB returns the database that the client's requests use: with
// [RefreshDatabase], the client's transaction.
func (c *Client) DB() *db.DB {
	return c.db
}

func (c *Client) count(table string, values db.Values) int64 {
	c.t.Helper()

	query := c.db.Table(table)
	for column, value := range values {
		query = query.Where(column, "=", value)
	}
	n, err := query.Count(c.t.Context())
	if err != nil {
		c.t.Fatalf("counting the rows of %s: %v", table, err)
	}

	return n
}

// rows describes up to five of the table's rows, for a failure message.
func (c *Client) rows(table string) string {
	sql, args, err := c.db.Table(table).Limit(5).ToSQL()
	if err != nil {
		return ""
	}
	rows, err := c.db.QueryContext(c.t.Context(), sql, args...)
	if err != nil {
		return "the table couldn't be read: " + err.Error()
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return ""
	}
	var lines []string
	for rows.Next() {
		cells := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range cells {
			pointers[i] = &cells[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return ""
		}
		row := db.Values{}
		for i, column := range columns {
			row[column] = cells[i]
		}
		lines = append(lines, "  "+describe(row))
	}
	if len(lines) == 0 {
		return "the table is empty"
	}

	return "its first rows are:\n" + strings.Join(lines, "\n")
}

// describe writes values as column=value pairs in column order.
func describe(values db.Values) string {
	columns := slices.Sorted(maps.Keys(values))

	pairs := make([]string, len(columns))
	for i, column := range columns {
		value := values[column]
		switch v := value.(type) {
		case nil:
			value = "NULL"
		case []byte:
			value = string(v)
		}
		pairs[i] = fmt.Sprintf("%s=%v", column, value)
	}

	return strings.Join(pairs, " ")
}
