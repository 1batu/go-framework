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

// An Option changes the application that [New] builds, such as
// [RefreshDatabase], or puts a fake in place of one of its services, such
// as a queuetest.Fake:
//
//	queued := queuetest.New(t)
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase, queued)
type Option interface {
	// Install changes the options that New builds the application from.
	Install(t testing.TB, options *laravel.Options)
}

// OptionFunc adapts a function to an [Option].
type OptionFunc func(t testing.TB, options *laravel.Options)

// Install calls f.
func (f OptionFunc) Install(t testing.TB, options *laravel.Options) {
	f(t, options)
}

// afterBuild is an [Option] that also changes the application once New
// has built it, as [FakeFeature] does to pin a flag.
type afterBuild interface {
	built(client *Client)
}

// RefreshDatabase gives the client a database that the application's
// migrations built, inside a transaction that is never committed, so the
// test's writes disappear when it ends:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase)
//
// The database is a numbered copy of a test database beside the one
// DATABASE_URL names, in the process's environment or the .env file:
// postgres://127.0.0.1/laravel tests on laravel_test_1. Each test binary
// claims a copy that no other running binary holds, so packages that run
// their tests at once each have their own, and RefreshDatabase creates the
// copies it needs, so the URL's user needs permission to create databases.
// The first test of a binary rebuilds its copy with every migration, so an
// edited migration applies on the next run.
//
// A URL that options.Config sets is used as it is, without copies: its
// migrations run once per test binary, and only the pending ones. On SQLite,
// each client gets a new database in memory, and the migrations run for
// each client.
//
// The application's requests, r.DB(), and the client's database assertions
// all use the client's transaction, and a handler's Transaction is a
// savepoint in it. A statement that fails, such as an insert that breaks a
// unique index, fails alone, and the test's later statements run as they
// would outside a test.
//
// Rows the client writes aren't visible to other connections, including
// another client's in the same test. Tests that run in parallel each have a
// transaction of their own, so a test that inserts a unique value that a
// running test has already inserted waits for that test to end.
var RefreshDatabase OptionFunc = refreshDatabase

func refreshDatabase(t testing.TB, options *laravel.Options) {
	t.Helper()

	databaseURL, given := testDatabaseURL(t, options)
	// The migrations include the packages', which the application adds
	// itself once it is built.
	migrations, err := laravel.Migrations(*options)
	if err != nil {
		t.Fatal(err)
	}
	withPackages := *options
	withPackages.Migrations = migrations

	sqlite := strings.HasPrefix(databaseURL, "sqlite:")
	switch {
	case sqlite:
		// An in-memory database lives as long as its pool, so the client's
		// own pool migrates it below.
	case given:
		err = migrateOnce(databaseURL, &withPackages)
	default:
		databaseURL, err = claimCopy(databaseURL, &withPackages)
	}
	if err != nil {
		t.Fatalf("laraveltest: migrating the test database: %v", err)
	}

	cfg := *options.Config
	cfg.Database.URL = databaseURL
	options.Config = &cfg

	conn, err := db.Open(db.Config{URL: databaseURL, Logger: options.Logger, StatementSavepoints: true}, options.Drivers...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if sqlite {
		if _, err := (db.Migrator{DB: conn, Migrations: migrations}).Migrate(context.Background()); err != nil {
			t.Fatalf("laraveltest: migrating the test database: %v", err)
		}
	}

	// The transaction outlives the test's context, which ends before the
	// cleanup that rolls it back.
	tx, err := conn.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	// The test never commits, so the application's own transactions,
	// which are savepoints, count as committed once they're released.
	options.DB = tx.AsCommitted()
}

// testDatabaseURL returns the URL of the test database, and whether
// options.Config gave it.
func testDatabaseURL(t testing.TB, options *laravel.Options) (string, bool) {
	t.Helper()

	given := options.Config.Database.URL
	if given == "" {
		given = config.ReadEnv(config.Root()).String("DATABASE_URL", "")
	}

	switch {
	case given == "":
		t.Fatal("laraveltest: RefreshDatabase needs a database: set DATABASE_URL, such as postgres://postgres@127.0.0.1/laravel, and tests use laravel_test_1")
	case strings.HasPrefix(strings.ToLower(given), "sqlite:"):
		return "sqlite::memory:", false
	case options.Config.Database.URL != "":
		return given, true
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

	return u.String(), false
}

// prepared holds each test database's setup, which runs once per test
// binary. Tests in a binary share nothing else.
var prepared sync.Map

type setup struct {
	once sync.Once
	// url is the copy of the test database that the binary claimed.
	url string
	// holder keeps the claimed copy's lock until the binary exits.
	holder *db.DB
	err    error
}

func once(key string, run func(s *setup)) *setup {
	value, _ := prepared.LoadOrStore(key, &setup{})
	s := value.(*setup)
	s.once.Do(func() {
		setups <- func() { run(s) }
		<-setupDone
	})

	return s
}

// setups runs each binary's setup on a goroutine that init starts, outside
// any synctest bubble. The first test to need a database may run in a
// bubble, and a pool opened in a bubble belongs to it: the pool that holds
// the claimed copy outlives the test, and the bubble would deadlock waiting
// for its goroutines. Both channels are made outside the bubbles too, which
// lets a bubbled test send on them.
var (
	setups    = make(chan func())
	setupDone = make(chan struct{})
)

func init() {
	go func() {
		for run := range setups {
			run()
			setupDone <- struct{}{}
		}
	}()
}

// migrateOnce runs the pending migrations on the database at databaseURL
// the first time a test of the binary needs it.
func migrateOnce(databaseURL string, options *laravel.Options) error {
	return once(databaseURL, func(s *setup) {
		conn, err := db.Open(db.Config{URL: databaseURL}, options.Drivers...)
		if err != nil {
			s.err = err
			return
		}
		defer conn.Close()
		s.err = migrate(context.Background(), db.Migrator{DB: conn, Migrations: options.Migrations}, databaseURL, options.Drivers)
	}).err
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

// maxCopies is the most copies of a test database that RefreshDatabase
// tries, more than the packages go test runs at once on most machines.
const maxCopies = 64

// claimCopy returns the URL of the copy of the test database at base that
// this binary holds, claiming and rebuilding one the first time.
func claimCopy(base string, options *laravel.Options) (string, error) {
	s := once(base, func(s *setup) {
		ctx := context.Background()
		for n := 1; n <= maxCopies; n++ {
			copyURL := numbered(base, n)
			holder, err := hold(ctx, copyURL, options.Drivers)
			if db.FailureOf(err) == db.MissingDatabase {
				if err := db.CreateDatabase(ctx, db.Config{URL: copyURL}, options.Drivers...); err != nil {
					s.err = err
					return
				}
				holder, err = hold(ctx, copyURL, options.Drivers)
			}
			if err != nil {
				s.err = err
				return
			}
			if holder == nil {
				continue
			}

			s.url, s.holder, s.err = copyURL, holder, rebuild(ctx, copyURL, options)
			return
		}
		s.err = fmt.Errorf("other test binaries hold every copy of the test database, up to %s", numbered(base, maxCopies))
	})

	return s.url, s.err
}

// numbered returns the URL of the nth copy of the database at base, such as
// laravel_test_1.
func numbered(base string, n int) string {
	u, _ := url.Parse(base)
	u.Path = fmt.Sprintf("%s_%d", u.Path, n)

	return u.String()
}

// hold takes the lock that marks a copy as claimed, on a connection that
// stays open until the binary exits, when the server releases the lock. It
// returns nil when another binary holds the copy.
func hold(ctx context.Context, copyURL string, drivers []db.Driver) (*db.DB, error) {
	holder, err := db.Open(db.Config{URL: copyURL, MaxConnections: 1}, drivers...)
	if err != nil {
		return nil, err
	}

	var claimed bool
	switch holder.Dialect() {
	case db.Postgres:
		// Advisory locks belong to the database they're taken in.
		err = holder.SelectOne(ctx, &claimed, fmt.Sprintf("select pg_try_advisory_lock(%d)", copyLock))
	default:
		// Named locks are server-wide, so the name includes the database.
		err = holder.SelectOne(ctx, &claimed, "select get_lock(left(concat('laraveltest:', database()), 64), 0) = 1")
	}
	if err != nil || !claimed {
		_ = holder.Close()
		return nil, err
	}

	return holder, nil
}

// copyLock is the advisory lock that marks a copy as claimed: "laratest" in
// ASCII.
const copyLock = 0x6c61726174657374

// rebuild drops every table of the copy and runs every migration.
func rebuild(ctx context.Context, copyURL string, options *laravel.Options) error {
	conn, err := db.Open(db.Config{URL: copyURL}, options.Drivers...)
	if err != nil {
		return err
	}
	defer conn.Close()

	_, err = db.Migrator{DB: conn, Migrations: options.Migrations}.Fresh(ctx)

	return err
}

// A Client sends requests to an application under test, as a
// [webtest.Client] does, runs its commands, and checks what the application
// wrote to its database.
type Client struct {
	*webtest.Client

	t        testing.TB
	db       *db.DB
	cfg      *config.Config
	sessions sessionMiddleware
	app      *laravel.App
}

// App returns the application under test, for code that takes it, such
// as an event listener:
//
//	err := listeners.SendReceipt(t.Context(), client.App(), events.OrderPlaced{OrderID: 42})
func (c *Client) App() *laravel.App {
	return c.app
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
func (c *Client) AssertDatabaseCount(table string, count int) *Client {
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

func (c *Client) count(table string, values db.Values) int {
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
