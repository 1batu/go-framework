package db

import (
	"context"
	"slices"
	"strings"
)

// A SchemaBuilder creates, changes, and drops tables, writing each
// database's SQL from one description. [Schema] returns the one for ctx's
// connection, which in a migration is the migration's transaction:
//
//	err := db.Schema(ctx).Create(ctx, "flights", func(table *db.Blueprint) {
//		table.ID()
//		table.String("name")
//		table.String("airline")
//		table.Timestamps()
//	})
//
// The function passed to [SchemaBuilder.Create] and [SchemaBuilder.Alter] only describes
// the change. A mistake in the description, such as a foreign key without a
// table, returns an error before any SQL runs.
type SchemaBuilder struct {
	db *DB
}

// Schema returns the schema builder for the connection that ctx's queries
// run on: the open transaction, such as a migration's, or else the
// application's database. It panics when ctx carries neither.
func Schema(ctx context.Context) *SchemaBuilder {
	return connection(ctx, "db.Schema").Schema()
}

// Schema returns the schema builder for the database, or for the
// transaction d is, for code that holds a connection.
func (d *DB) Schema() *SchemaBuilder {
	return &SchemaBuilder{db: d}
}

// Create creates a table with the columns, indexes, and foreign keys that
// define adds to its blueprint.
func (s *SchemaBuilder) Create(ctx context.Context, table string, define func(table *Blueprint)) error {
	b, err := s.blueprint(table, true, define)
	if err != nil {
		return err
	}

	statements, err := b.createSQL()
	if err != nil {
		return err
	}

	return s.run(ctx, statements)
}

// Alter changes a table. Columns that define adds to the blueprint are added
// to the table, unless they end with [Column.Change], and the blueprint's
// drop and rename methods change what the table has:
//
//	err := db.Schema(ctx).Alter(ctx, "users", func(table *db.Blueprint) {
//		table.Integer("votes").Default(0)
//		table.RenameColumn("bio", "about")
//		table.DropColumn("legacy_flags")
//	})
//
// SQLite adds a nullable column, renames a column, and adds or drops an index
// in place. For any other change, such as changing or dropping a column or
// adding a foreign key, Alter rebuilds the table with its rows, indexes, and
// triggers. A rebuild needs SQLite's foreign key checks off, or it would
// delete or orphan the rows of tables that refer to it. Migrations turn them
// off and check every reference before they commit, and Alter turns them off
// itself on the pool. In a transaction with the checks on, Alter refuses to
// rebuild a table that another table refers to.
func (s *SchemaBuilder) Alter(ctx context.Context, table string, define func(table *Blueprint)) error {
	b, err := s.blueprint(table, false, define)
	if err != nil {
		return err
	}
	if s.db.dialect == SQLite {
		return s.alterSQLite(ctx, b)
	}

	var statements []string
	for _, command := range b.commands {
		more, err := b.alterSQL(command)
		if err != nil {
			return err
		}
		statements = append(statements, more...)
	}

	return s.run(ctx, statements)
}

func (s *SchemaBuilder) blueprint(table string, creating bool, define func(table *Blueprint)) (*Blueprint, error) {
	if s.db.err != nil {
		return nil, s.db.err
	}

	b := &Blueprint{table: table, dialect: s.db.dialect, creating: creating, timePrecision: s.db.digits}
	define(b)

	return b, b.finish()
}

// run runs DDL statements as written, since a default or a comment may hold
// a question mark.
func (s *SchemaBuilder) run(ctx context.Context, statements []string) error {
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}

	return nil
}

// Rename gives a table a new name. Its indexes and foreign keys keep the
// names they had, such as posts_user_id_foreign.
func (s *SchemaBuilder) Rename(ctx context.Context, from, to string) error {
	statement := "alter table " + s.db.quote(from) + " rename to " + s.db.quote(to)
	if s.db.dialect == MySQL || s.db.dialect == MariaDB {
		statement = "rename table " + s.db.quote(from) + " to " + s.db.quote(to)
	}

	return s.run(ctx, []string{statement})
}

// Drop drops a table and its rows. It fails when the table doesn't exist.
func (s *SchemaBuilder) Drop(ctx context.Context, table string) error {
	return s.run(ctx, []string{"drop table " + s.db.quote(table)})
}

// DropIfExists drops a table and its rows, if the table exists.
func (s *SchemaBuilder) DropIfExists(ctx context.Context, table string) error {
	return s.run(ctx, []string{"drop table if exists " + s.db.quote(table)})
}

// HasTable reports whether the table exists.
func (s *SchemaBuilder) HasTable(ctx context.Context, table string) (bool, error) {
	query := map[Dialect]string{
		Postgres: "select count(*) from information_schema.tables where table_schema = current_schema() and table_name = ? and table_type = 'BASE TABLE'",
		MySQL:    "select count(*) from information_schema.tables where table_schema = database() and table_name = ? and table_type = 'BASE TABLE'",
		SQLite:   "select count(*) from sqlite_master where type = 'table' and name = ?",
	}[s.dialect()]

	return s.exists(ctx, query, table)
}

// HasColumn reports whether the table has the column.
func (s *SchemaBuilder) HasColumn(ctx context.Context, table, column string) (bool, error) {
	query := map[Dialect]string{
		Postgres: "select count(*) from information_schema.columns where table_schema = current_schema() and table_name = ? and column_name = ?",
		MySQL:    "select count(*) from information_schema.columns where table_schema = database() and table_name = ? and column_name = ?",
		SQLite:   "select count(*) from pragma_table_xinfo(?) where name = ?",
	}[s.dialect()]

	return s.exists(ctx, query, table, column)
}

// HasColumns reports whether the table has every one of the columns,
// ignoring case.
func (s *SchemaBuilder) HasColumns(ctx context.Context, table string, columns ...string) (bool, error) {
	existing, err := s.Columns(ctx, table)
	if err != nil {
		return false, err
	}

	return !slices.ContainsFunc(columns, func(column string) bool {
		return !slices.ContainsFunc(existing, func(c ColumnInfo) bool { return strings.EqualFold(c.Name, column) })
	}), nil
}

// HasView reports whether the database has the view, ignoring case.
func (s *SchemaBuilder) HasView(ctx context.Context, view string) (bool, error) {
	views, err := s.Views(ctx)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(views, func(v ViewInfo) bool { return strings.EqualFold(v.Name, view) }), nil
}

// EnsureVectorExtension installs the pgvector extension on PostgreSQL if
// the database doesn't have it, so the schema can hold [Blueprint.Vector]
// columns. MariaDB has vectors built in, so there it does nothing.
// Installing an extension needs a role that may create it.
func (s *SchemaBuilder) EnsureVectorExtension(ctx context.Context) error {
	switch s.db.dialect {
	case Postgres:
		_, err := s.db.Exec(ctx, "create extension if not exists vector")
		return err
	case MariaDB:
		return nil
	}

	return vectorError(s.db.dialect)
}

// dialect returns MySQL for MariaDB, whose catalog queries are the same.
func (s *SchemaBuilder) dialect() Dialect {
	if s.db.dialect == MariaDB {
		return MySQL
	}

	return s.db.dialect
}

func (s *SchemaBuilder) exists(ctx context.Context, query string, args ...any) (bool, error) {
	var count int64
	if err := s.db.SelectOne(ctx, &count, query, args...); err != nil {
		return false, err
	}

	return count > 0, nil
}

// WithoutForeignKeyConstraints runs fn in a transaction with foreign key
// checks off, so a seeder or a command may truncate or fill tables in any
// order. The checks come back on when the transaction ends, even when fn
// fails:
//
//	err := db.From(ctx).Schema().WithoutForeignKeyConstraints(ctx, func(ctx context.Context) error {
//		if _, err := db.Table("posts").Delete(ctx); err != nil {
//			return err
//		}
//		_, err := db.Table("users").Delete(ctx)
//		return err
//	})
//
// Leave every reference valid by the time fn returns on PostgreSQL and
// SQLite. SQLite checks every reference before the commit. PostgreSQL can't
// turn checks off, so it delays the checks of foreign keys made
// [ForeignKey.Deferrable] until fn returns, and checks the others at once.
// On SQLite, the checks stay on inside a transaction already under way,
// since a transaction can't change them.
//
// fn's ctx is in the transaction, as [Transaction] gives it.
func (s *SchemaBuilder) WithoutForeignKeyConstraints(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.withoutForeignKeys(ctx, func(tx *DB) error { return fn(tx.Context(ctx)) })
}

// withoutForeignKeys runs fn as [SchemaBuilder.WithoutForeignKeyConstraints]
// does, with the transaction.
func (s *SchemaBuilder) withoutForeignKeys(ctx context.Context, fn func(tx *DB) error) error {
	switch s.dialect() {
	case SQLite:
		return s.db.sqliteWithoutForeignKeys(ctx, true, fn)
	case Postgres:
		return s.db.transaction(ctx, func(tx *DB) error {
			if _, err := tx.ExecContext(ctx, "set constraints all deferred"); err != nil {
				return err
			}
			if err := fn(tx); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "set constraints all immediate")
			return err
		})
	}

	// The setting is per connection, so it changes on the transaction's.
	return s.db.transaction(ctx, func(tx *DB) error {
		if _, err := tx.ExecContext(ctx, "set foreign_key_checks = 0"); err != nil {
			return err
		}
		defer func() { _, _ = tx.ExecContext(context.WithoutCancel(ctx), "set foreign_key_checks = 1") }()

		return fn(tx)
	})
}

// DropAllTables drops every table and view in the database, with their
// rows, whichever application created them. On PostgreSQL it drops those in
// the current schema.
func (s *SchemaBuilder) DropAllTables(ctx context.Context) error {
	switch s.dialect() {
	case Postgres:
		var views, tables []string
		if err := s.db.Select(ctx, &views, "select table_name from information_schema.views where table_schema = current_schema()"); err != nil {
			return err
		}
		if err := s.db.Select(ctx, &tables, "select tablename from pg_catalog.pg_tables where schemaname = current_schema()"); err != nil {
			return err
		}

		var statements []string
		if len(views) > 0 {
			statements = append(statements, "drop view if exists "+s.db.quoteAll(views)+" cascade")
		}
		if len(tables) > 0 {
			statements = append(statements, "drop table if exists "+s.db.quoteAll(tables)+" cascade")
		}

		return s.run(ctx, statements)
	case MySQL:
		var objects []struct {
			Name string `db:"name"`
			Kind string `db:"kind"`
		}
		err := s.db.Select(ctx, &objects, "select table_name as name, table_type as kind from information_schema.tables where table_schema = database()")
		if err != nil || len(objects) == 0 {
			return err
		}

		var views, tables []string
		for _, object := range objects {
			if strings.EqualFold(object.Kind, "VIEW") {
				views = append(views, object.Name)
			} else {
				tables = append(tables, object.Name)
			}
		}

		return s.withoutForeignKeys(ctx, func(tx *DB) error {
			var statements []string
			if len(views) > 0 {
				statements = append(statements, "drop view if exists "+tx.quoteAll(views))
			}
			if len(tables) > 0 {
				statements = append(statements, "drop table if exists "+tx.quoteAll(tables))
			}

			return tx.Schema().run(ctx, statements)
		})
	}

	return s.db.sqliteWithoutForeignKeys(ctx, false, func(tx *DB) error {
		var objects []struct {
			Name string `db:"name"`
			Kind string `db:"type"`
		}
		err := tx.Select(ctx, &objects, "select name, type from sqlite_master where type in ('table', 'view') and name not like 'sqlite\\_%' escape '\\' order by type = 'table'")
		if err != nil {
			return err
		}

		var statements []string
		for _, object := range objects {
			statements = append(statements, "drop "+object.Kind+" if exists "+tx.quote(object.Name))
		}

		return tx.Schema().run(ctx, statements)
	})
}
