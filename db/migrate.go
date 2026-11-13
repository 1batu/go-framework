package db

import (
	"cmp"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// A Migration changes the database's schema once. The migrate command runs
// each migration that the database hasn't run, in name order, and records it
// in the migrations table:
//
//	var All = []db.Migration{
//		{Name: "2026_11_10_120000_create_posts_table", Run: createPostsTable},
//	}
//
//	func createPostsTable(ctx context.Context, tx *db.DB) error {
//		return tx.Schema().Create(ctx, "posts", func(table *db.Blueprint) {
//			table.ID()
//			table.String("title")
//			table.Timestamps()
//		})
//	}
type Migration struct {
	// Name identifies the migration in the migrations table. Names start
	// with the time the migration was made, so they sort in that order.
	Name string
	// Run makes the migration's changes. Its tx is a transaction that also
	// records the migration, so a migration that fails leaves neither its
	// changes nor its record behind. Its ctx is in tx, so queries and model
	// writes that run with ctx join it. MySQL and MariaDB commit a transaction
	// when a statement changes a table, though, so on those a failed
	// migration can leave its earlier changes.
	Run func(ctx context.Context, tx *DB) error
	// NoTransaction runs the migration on the connection pool instead, for
	// statements that can't run in a transaction, such as a PostgreSQL index
	// built concurrently. Each statement commits on its own, and the
	// migration is recorded once Run returns nil, so write it to run safely
	// twice.
	NoTransaction bool
}

// A Migrator runs migrations on a database. The migrate commands use one,
// and so may code of your own, such as a test helper:
//
//	ran, err := db.Migrator{DB: conn, Migrations: migrations.All}.Migrate(ctx)
type Migrator struct {
	// DB is the database to migrate. It must be a connection pool, not a
	// transaction.
	DB *DB
	// Migrations are the application's migrations, in any order.
	Migrations []Migration
	// Starting, when set, is called with each migration's name before it
	// runs.
	Starting func(name string)
}

// migrationsTable is the table that records which migrations have run.
const migrationsTable = "migrations"

// Migrate runs the migrations that haven't run, in name order, and returns
// how many ran. Those it runs share one batch number. It stops at the first
// migration that fails, and the ones before it stay applied.
//
// Migrate holds a lock for as long as it runs, so two servers deploying at
// once don't run the same migration: an advisory lock on PostgreSQL, a named
// lock on MySQL and MariaDB, and SQLite's write lock while each migration
// runs.
func (m Migrator) Migrate(ctx context.Context) (int, error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()

	return m.migrate(ctx)
}

// Fresh drops every table and view in the database, as
// [Schema.DropAllTables] does, then runs every migration.
func (m Migrator) Fresh(ctx context.Context) (int, error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return 0, err
	}
	defer unlock()

	if err := m.DB.Schema().DropAllTables(ctx); err != nil {
		return 0, err
	}

	return m.migrate(ctx)
}

func (m Migrator) migrate(ctx context.Context) (int, error) {
	if err := m.createTable(ctx); err != nil {
		return 0, err
	}
	ran, err := m.ran(ctx)
	if err != nil {
		return 0, err
	}

	batch := 1
	for _, record := range ran {
		batch = max(batch, record.Batch+1)
	}

	count := 0
	for _, migration := range m.sorted() {
		if _, done := ran[migration.Name]; done {
			continue
		}
		if m.Starting != nil {
			m.Starting(migration.Name)
		}

		switch err := m.run(ctx, migration, batch); {
		case errors.Is(err, errRanElsewhere):
		case err != nil:
			return count, fmt.Errorf("migration `%s` failed: %w", migration.Name, err)
		default:
			count++
		}
	}

	return count, nil
}

// errRanElsewhere is a migration that another process ran while this one
// waited for SQLite's write lock.
var errRanElsewhere = errors.New("db: the migration ran in another process")

// run runs one migration and records it with the batch number.
func (m Migrator) run(ctx context.Context, migration Migration, batch int) error {
	record := func(conn *DB) error {
		return Table(migrationsTable).On(conn).Insert(ctx, Values{"migration": migration.Name, "batch": batch})
	}

	if migration.NoTransaction {
		if err := migration.Run(m.DB.Context(ctx), m.DB); err != nil {
			return err
		}

		return record(m.DB)
	}

	transaction := m.DB.transaction
	if m.DB.dialect == SQLite {
		// SQLite's guide to schema changes turns foreign key checks off, so
		// rebuilding a table doesn't delete the rows that refer to it. The
		// checks run once, before the commit.
		transaction = func(ctx context.Context, fn func(tx *DB) error) error {
			return m.DB.sqliteWithoutForeignKeys(ctx, true, fn)
		}
	}

	return transaction(ctx, func(tx *DB) error {
		// On SQLite, the transaction's write lock is what keeps two
		// processes from running one migration, so the record is read again
		// under it.
		if done, err := Table(migrationsTable).On(tx).Where("migration", "=", migration.Name).Exists(ctx); err != nil || done {
			return cmp.Or(err, errRanElsewhere)
		}
		if err := migration.Run(tx.Context(ctx), tx); err != nil {
			return err
		}

		return record(tx)
	})
}

// createTable creates the migrations table, with Laravel's columns, when
// it doesn't exist.
func (m Migrator) createTable(ctx context.Context) error {
	return m.DB.transaction(ctx, func(tx *DB) error {
		exists, err := tx.Schema().HasTable(ctx, migrationsTable)
		if err != nil || exists {
			return err
		}

		return tx.Schema().Create(ctx, migrationsTable, func(table *Blueprint) {
			table.Increments("id")
			table.String("migration")
			table.Integer("batch")
		})
	})
}

type migrationRecord struct {
	Migration string
	Batch     int
}

// ran returns the migrations the database has run, by name.
func (m Migrator) ran(ctx context.Context) (map[string]migrationRecord, error) {
	var records []migrationRecord
	if err := Table(migrationsTable).On(m.DB).OrderBy("id").Get(ctx, &records); err != nil {
		return nil, err
	}

	ran := make(map[string]migrationRecord, len(records))
	for _, record := range records {
		ran[record.Migration] = record
	}

	return ran, nil
}

// sorted returns the migrations in name order.
func (m Migrator) sorted() []Migration {
	return slices.SortedFunc(slices.Values(m.Migrations), func(a, b Migration) int { return strings.Compare(a.Name, b.Name) })
}

// check reports a migration list that can't run: one without a name or a
// function, or two with one name.
func (m Migrator) check() error {
	seen := map[string]bool{}
	for _, migration := range m.Migrations {
		switch {
		case migration.Name == "":
			return errors.New("db: a migration has no name")
		case migration.Run == nil:
			return fmt.Errorf("db: the migration `%s` has no Run function", migration.Name)
		case seen[migration.Name]:
			return fmt.Errorf("db: two migrations are named `%s`", migration.Name)
		}
		seen[migration.Name] = true
	}

	return nil
}

// MigrationStatus is whether a migration has run.
type MigrationStatus struct {
	Name string
	// Batch is the batch the migration ran in, or 0 when it hasn't run.
	Batch int
	// Registered is false for a migration that the database has run but
	// Migrations doesn't list, such as one that was renamed.
	Registered bool
}

// Status returns every migration that Migrations lists or the database has
// run, in name order.
func (m Migrator) Status(ctx context.Context) ([]MigrationStatus, error) {
	if err := m.check(); err != nil {
		return nil, err
	}

	ran := map[string]migrationRecord{}
	exists, err := m.DB.Schema().HasTable(ctx, migrationsTable)
	if err != nil {
		return nil, err
	}
	if exists {
		if ran, err = m.ran(ctx); err != nil {
			return nil, err
		}
	}

	var statuses []MigrationStatus
	for _, migration := range m.Migrations {
		statuses = append(statuses, MigrationStatus{Name: migration.Name, Batch: ran[migration.Name].Batch, Registered: true})
		delete(ran, migration.Name)
	}
	for name, record := range ran {
		statuses = append(statuses, MigrationStatus{Name: name, Batch: record.Batch})
	}
	slices.SortFunc(statuses, func(a, b MigrationStatus) int { return strings.Compare(a.Name, b.Name) })

	return statuses, nil
}

// migrationLock is the PostgreSQL advisory lock that Migrate holds: laravel
// in ASCII.
const migrationLock = 0x6c61726176656c

// lock takes the migration lock on a connection of its own, and returns the
// function that releases it. SQLite has no lock that outlives a transaction,
// so there each migration's transaction holds the write lock instead.
func (m Migrator) lock(ctx context.Context) (unlock func(), err error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	d := m.DB
	switch {
	case d.err != nil:
		return nil, d.err
	case d.tx != nil:
		return nil, errors.New("db: migrations need a connection pool, but this DB is a transaction")
	}

	var acquire, release string
	switch d.dialect {
	case Postgres:
		acquire = fmt.Sprintf("select pg_advisory_lock(%d)", migrationLock)
		release = fmt.Sprintf("select pg_advisory_unlock(%d)", migrationLock)
	case MySQL, MariaDB:
		// A named lock is server-wide, so its name includes the database.
		name := "left(concat('laravel_migrations:', database()), 64)"
		acquire, release = "select get_lock("+name+", 86400)", "select release_lock("+name+")"
	default:
		return func() {}, nil
	}
	if d.pool.Stats().MaxOpenConnections == 1 {
		return nil, errors.New("db: migrations need two or more connections, one of them to hold the migration lock: set DB_MAX_CONNECTIONS to 2 or more")
	}

	conn, err := d.pool.Conn(ctx)
	if err != nil {
		return nil, d.wrap("connect", err)
	}

	// pg_advisory_lock waits as long as it takes, and get_lock returns 0
	// when its wait times out.
	acquired := int64(1)
	if d.dialect == Postgres {
		_, err = conn.ExecContext(ctx, acquire)
	} else {
		err = conn.QueryRowContext(ctx, acquire).Scan(&acquired)
	}
	if err != nil || acquired != 1 {
		_ = conn.Close()

		return nil, cmp.Or(d.wrap(acquire, err), errors.New("db: another migrate held the migration lock for a day"))
	}

	return func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), release); err != nil {
			// The lock stays with the connection, so the pool mustn't
			// keep it.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		_ = conn.Close()
	}, nil
}

// CreateDatabase creates the database that cfg.URL names on its server, for
// a new machine whose server doesn't have it yet. It connects with the URL's
// credentials to a database every server has, so the URL's user needs
// permission to create databases. SQLite creates its database file when it
// opens it, so CreateDatabase takes only PostgreSQL, MySQL, and MariaDB URLs.
func CreateDatabase(ctx context.Context, cfg Config, drivers ...Driver) error {
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return fmt.Errorf("db: the database URL isn't valid: %w", errors.Unwrap(err))
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		return errors.New("db: the database URL doesn't name a database to create")
	}

	server := *u
	switch strings.ToLower(u.Scheme) {
	case "postgres", "postgresql":
		server.Path = "/postgres"
	case "mysql", "mariadb":
		server.Path = "/"
	default:
		return fmt.Errorf("db: Laravel creates PostgreSQL, MySQL, and MariaDB databases, not %s ones", u.Scheme)
	}

	serverConfig := cfg
	serverConfig.URL = server.String()
	serverConfig.MaxConnections = 1
	conn, err := Open(serverConfig, drivers...)
	if err != nil {
		return err
	}
	defer conn.Close()

	_, err = conn.ExecContext(ctx, "create database "+conn.dialect.quotePart(name))
	if err != nil && reachable(ctx, cfg, drivers) {
		// Another process created it first.
		return nil
	}

	return err
}

func reachable(ctx context.Context, cfg Config, drivers []Driver) bool {
	conn, err := Open(cfg, drivers...)
	if err != nil {
		return false
	}
	defer conn.Close()

	_, err = conn.ExecContext(ctx, "select 1")

	return err == nil
}
