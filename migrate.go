package laravel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/internal/console"
)

// errCancelled is a command that someone declined at its prompt. It exits
// with status 1 and prints nothing more.
var errCancelled = errors.New("laravel: the command was cancelled")

// migrationsDir is where make:migration writes migrations, relative to the
// application's base path.
var migrationsDir = filepath.Join("database", "migrations")

// A migrationTarget is the database that a migrate command runs on: the
// default database, or the connection that --database names.
type migrationTarget struct {
	conn *db.DB
	url  string
}

// migrationTarget returns the connection called name, or the default
// database when name is empty. A name that isn't a connection is an error,
// since it comes from the command line.
func (a *App) migrationTarget(name string) (migrationTarget, error) {
	if name == "" {
		return migrationTarget{a.DB(), a.Config().Database.URL}, nil
	}
	connection, ok := a.Config().Database.Connections[name]
	if !ok {
		names := slices.Sorted(maps.Keys(a.Config().Database.Connections))
		if len(names) == 0 {
			return migrationTarget{}, fmt.Errorf("the application has no database connection named `%s`; add it to config.Database.Connections", name)
		}

		return migrationTarget{}, fmt.Errorf("the application has no database connection named `%s`; its connections are `%s`", name, strings.Join(names, "`, `"))
	}

	return migrationTarget{a.Connection(name), connection.URL}, nil
}

// migrate runs the pending migrations, or with fresh, drops every table and
// runs every migration, on the connection called database, or the default
// database when it's empty.
func (a *App) migrate(ctx context.Context, out *console.Output, database string, force, fresh, seed bool) error {
	target, err := a.migrationTarget(database)
	if err != nil {
		return err
	}
	if err := a.confirmInProduction(ctx, out, force); err != nil {
		return err
	}
	if err := a.createMissingDatabase(ctx, out, target, force); err != nil {
		return err
	}

	migrator := db.Migrator{
		DB:         target.conn,
		Migrations: a.migrations,
		Starting:   func(name string) { out.Step("Migrating `" + name + "`...") },
	}

	var ran int
	if fresh {
		out.Step("Dropping all tables...")
		ran, err = migrator.Fresh(ctx)
	} else {
		ran, err = migrator.Migrate(ctx)
	}

	switch {
	case err != nil:
		return err
	case ran == 0:
		out.Info("No pending migrations found.")
	case ran == 1:
		out.Success("1 migration ran.")
	default:
		out.Success(strconv.Itoa(ran) + " migrations ran.")
	}
	if seed {
		return a.runSeeders(ctx, out, target.conn, a.seeders)
	}

	return nil
}

// confirmInProduction asks before a command changes a production database,
// unless it was given --force.
func (a *App) confirmInProduction(ctx context.Context, out *console.Output, force bool) error {
	if force || a.Config().App.Env != config.Production {
		return nil
	}

	out.Warn("The application is in production.")
	confirmed, err := out.Confirm(ctx, "Are you sure you want to run this command?", false)
	if err != nil {
		return err
	}
	if !confirmed {
		out.Info("Command cancelled.")

		return errCancelled
	}

	return nil
}

// createMissingDatabase offers to create the target's database when its
// server doesn't have it, as on a new machine. --force creates it without
// asking.
func (a *App) createMissingDatabase(ctx context.Context, out *console.Output, target migrationTarget, force bool) error {
	if _, err := target.conn.Exec(ctx, "select 1"); db.FailureOf(err) != db.MissingDatabase {
		// migrate reports any other failure when it connects.
		return nil
	}

	name := databaseName(target.url)
	if !force {
		if out.Input == nil {
			return fmt.Errorf("database `%s` doesn't exist; use `--force` to create it", name)
		}
		out.Warn("The database `" + name + "` doesn't exist.")
		create, err := out.Confirm(ctx, "Would you like to create it?", true)
		if err != nil {
			return err
		}
		if !create {
			out.Info("Command cancelled.")

			return errCancelled
		}
	}

	if err := db.CreateDatabase(ctx, db.Config{URL: target.url}, a.drivers...); err != nil {
		return err
	}
	out.Success("Database `" + name + "` created.")

	return nil
}

// databaseName returns the name of the database that a URL names.
func databaseName(databaseURL string) string {
	if u, err := url.Parse(databaseURL); err == nil {
		return strings.TrimPrefix(u.Path, "/")
	}

	return databaseURL
}

// migrationStatus lists each migration and whether it has run, then warns
// about migration files that the application doesn't list.
func (a *App) migrationStatus(ctx context.Context, out *console.Output, database string) error {
	target, err := a.migrationTarget(database)
	if err != nil {
		return err
	}
	statuses, err := db.Migrator{DB: target.conn, Migrations: a.migrations}.Status(ctx)
	if db.FailureOf(err) == db.MissingDatabase {
		return fmt.Errorf("database `%s` doesn't exist; run `migrate` to create it", databaseName(target.url))
	}
	if err != nil {
		return err
	}

	latest := ""
	for _, status := range statuses {
		if status.Batch > 0 {
			latest = max(latest, status.Name)
		}
	}

	rows := make([][]string, len(statuses))
	for i, status := range statuses {
		batch, label, tone := "", "Ran", console.Success
		switch {
		case status.Batch > 0 && !status.Registered:
			label, tone = "Ran, not registered", console.Warning
		case status.Batch == 0 && status.Name < latest:
			label, tone = "Pending, out of order", console.Warning
		case status.Batch == 0:
			label, tone = "Pending", console.Warning
		}
		if status.Batch > 0 {
			batch = strconv.Itoa(status.Batch)
		}
		// The status is the last column, so its colors don't move the
		// columns before it.
		rows[i] = []string{status.Name, batch, tone.Paint(label, out.Stdout)}
	}

	if len(rows) == 0 {
		out.Info("No migrations found.")
	} else {
		columns := []console.Column{{Header: "Migration", Tone: console.Default}, {Header: "Batch", Tone: console.Default}, {Header: "Status", Tone: console.Default}}
		if err := out.Listing(columns, rows); err != nil {
			return err
		}
	}

	for _, name := range a.unlistedMigrations() {
		out.Warn("The migration in `" + filepath.ToSlash(filepath.Join(migrationsDir, name+".go")) + "` isn't in `All`, so `migrate` doesn't run it.")
	}

	return nil
}

// migrationFile matches the name of a file that make:migration writes.
var migrationFile = regexp.MustCompile(`^\d{4}_\d{2}_\d{2}_\d{6}_\w+\.go$`)

// unlistedMigrations returns the migrations in the application's migrations
// directory that it doesn't list. A server that has only the binary has no
// directory, and so none.
func (a *App) unlistedMigrations() []string {
	entries, err := os.ReadDir(filepath.Join(a.Config().App.BasePath, migrationsDir))
	if err != nil {
		return nil
	}

	var unlisted []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".go")
		listed := slices.ContainsFunc(a.migrations, func(m db.Migration) bool { return m.Name == name })
		if migrationFile.MatchString(entry.Name()) && !strings.HasSuffix(name, "_test") && !listed {
			unlisted = append(unlisted, name)
		}
	}

	return unlisted
}

// makeMigration writes a migration to the migrations directory and adds it
// to the All list in its migrations.go.
func (a *App) makeMigration(out *console.Output, name, create, table string) error {
	name = snakeCase(name)
	function := camelCase(name)
	if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(name) || token.IsKeyword(function) {
		return fmt.Errorf("migration name `%s` needs to start with a letter and have only letters, digits, and underscores", name)
	}
	if strings.HasSuffix(name, "_test") {
		return fmt.Errorf("migration name `%s` can't end in `_test`, since Go builds a file whose name ends in `_test.go` only for tests", name)
	}

	dir := filepath.Join(a.Config().App.BasePath, migrationsDir)
	existing, _ := filepath.Glob(filepath.Join(dir, "*_"+name+".go"))
	if len(existing) > 0 {
		return fmt.Errorf("a migration named `%s` already exists in `%s`", name, filepath.ToSlash(filepath.Join(migrationsDir, filepath.Base(existing[0]))))
	}

	migration := time.Now().UTC().Format("2006_01_02_150405") + "_" + name
	list, err := listMigration(filepath.Join(dir, "migrations.go"), migration, function)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, migration+".go")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = file.Write(migrationStub(list.pkg, function, name, create, table))
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := os.WriteFile(list.path, list.contents, 0o644); err != nil {
		return err
	}

	out.Success("Migration created at `" + filepath.ToSlash(filepath.Join(migrationsDir, migration+".go")) + "`.")

	return nil
}

// A migrationList is migrations.go with a migration added to All.
type migrationList struct {
	path, pkg string
	contents  []byte
}

// listMigration returns migrations.go with the migration added to the end
// of All, or a new migrations.go when there's none.
func listMigration(path, migration, function string) (migrationList, error) {
	entry := fmt.Sprintf("{Name: %q, Run: %s},", migration, function)
	source, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		contents := "// Package migrations holds the application's database migrations.\n" +
			"// make:migration writes each one and adds it to All.\n" +
			"package migrations\n\n" +
			"import \"github.com/laravel/go-framework/db\"\n\n" +
			"// All are the application's migrations, which migrate runs in name order.\n" +
			"var All = []db.Migration{\n\t" + entry + "\n}\n"

		return migrationList{path: path, pkg: "migrations", contents: []byte(contents)}, nil
	}
	if err != nil {
		return migrationList{}, err
	}

	display := filepath.ToSlash(filepath.Join(migrationsDir, "migrations.go"))
	parsed, err := parser.ParseFile(token.NewFileSet(), path, source, parser.ParseComments)
	if err != nil {
		return migrationList{}, fmt.Errorf("`%s` can't be read: %w", display, err)
	}

	list := allList(parsed)
	if list == nil {
		return migrationList{}, fmt.Errorf("`%s` has no `All` list to add the migration to", display)
	}

	at := int(list.Rbrace - parsed.FileStart)
	if source[at-1] != '\n' {
		entry = "\n" + entry
	}
	edited := slices.Concat(source[:at], []byte(entry+"\n"), source[at:])
	contents, err := format.Source(edited)
	if err != nil {
		return migrationList{}, fmt.Errorf("`%s` can't be formatted: %w", display, err)
	}

	return migrationList{path: path, pkg: parsed.Name.Name, contents: contents}, nil
}

// allList returns the list that var All is set to.
func allList(file *ast.File) *ast.CompositeLit {
	for _, decl := range file.Decls {
		decl, ok := decl.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR {
			continue
		}
		for _, spec := range decl.Specs {
			spec := spec.(*ast.ValueSpec)
			for i, name := range spec.Names {
				if name.Name != "All" || i >= len(spec.Values) {
					continue
				}
				if list, ok := spec.Values[i].(*ast.CompositeLit); ok {
					return list
				}
			}
		}
	}

	return nil
}

// migrationStub returns a new migration's source. Its name says what it
// starts with: create_posts_table starts by creating posts, and
// add_slug_to_posts_table starts by changing posts. --create and --table
// name the table instead.
func migrationStub(pkg, function, name, create, table string) []byte {
	if create == "" && table == "" {
		if match := regexp.MustCompile(`^create_(\w+?)(_table)?$`).FindStringSubmatch(name); match != nil {
			create = match[1]
		} else if match := regexp.MustCompile(`^.+_(?:to|from|in)_(\w+?)(_table)?$`).FindStringSubmatch(name); match != nil {
			table = match[1]
		}
	}

	body := "return nil"
	switch {
	case create != "":
		body = fmt.Sprintf("return tx.Schema().Create(ctx, %q, func(table *db.Blueprint) {\ntable.ID()\ntable.Timestamps()\n})", create)
	case table != "":
		body = fmt.Sprintf("return tx.Schema().Alter(ctx, %q, func(table *db.Blueprint) {\n})", table)
	}

	var source bytes.Buffer
	fmt.Fprintf(&source, "package %s\n\nimport (\n\"context\"\n\n\"github.com/laravel/go-framework/db\"\n)\n\n", pkg)
	fmt.Fprintf(&source, "func %s(ctx context.Context, tx *db.DB) error {\n%s\n}\n", function, body)
	formatted, err := format.Source(source.Bytes())
	if err != nil {
		panic("laravel: the migration stub doesn't parse: " + err.Error())
	}

	return formatted
}

// snakeCase returns a name in snake case, so CreatePostsTable and
// create-posts-table are create_posts_table.
func snakeCase(name string) string {
	name = strings.NewReplacer("-", "_", " ", "_").Replace(strings.TrimSpace(name))

	return db.ColumnName(name)
}

// camelCase returns a snake case name in camel case, as a Go function's name:
// create_posts_table is createPostsTable.
func camelCase(name string) string {
	var b strings.Builder
	upper := false
	for _, r := range name {
		switch {
		case r == '_':
			upper = b.Len() > 0
		case upper:
			b.WriteRune(unicode.ToUpper(r))
			upper = false
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}
