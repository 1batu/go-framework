package laravel

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/sqlite"
)

func insertUser(name string) func(ctx context.Context, app *App) error {
	return func(ctx context.Context, app *App) error {
		return db.Table("users").Insert(ctx, db.Values{"name": name})
	}
}

var userTable = db.Migration{Name: "2026_11_10_120000_create_users_table", Run: func(ctx context.Context, tx *db.DB) error {
	return tx.Schema().Create(ctx, "users", func(table *db.Blueprint) {
		table.ID()
		table.String("name").Unique()
	})
}}

// seedingApp returns an application rooted at dir with a users table and
// the seeders, on a SQLite database, with a reporting connection beside it.
func seedingApp(t *testing.T, dir string, env config.Environment, seeders []Seeder, packages ...Package) *App {
	t.Helper()

	cfg := config.Default()
	cfg.App.Env = env
	cfg.App.Key = crypt.GenerateKey(cfg.App.Cipher)
	cfg.App.BasePath = dir
	cfg.Database.URL = "sqlite:" + filepath.Join(dir, "database.sqlite")
	cfg.Database.Connections = map[string]config.Connection{"reporting": {URL: "sqlite:" + filepath.Join(dir, "reporting.sqlite")}}
	app, err := New(Options{Config: cfg, Drivers: []db.Driver{sqlite.Driver}, Migrations: []db.Migration{userTable}, Seeders: seeders, Packages: packages})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	return app
}

func userNames(t *testing.T, ctx context.Context) []string {
	t.Helper()

	var names []string
	if err := db.Table("users").OrderBy("id").Pluck(ctx, "name", &names); err != nil {
		t.Fatal(err)
	}

	return names
}

func TestDBSeedRunsTheSeedersInOrder(t *testing.T) {
	seeders := []Seeder{{Name: "admins", Run: insertUser("Taylor")}, {Name: "members", Run: insertUser("Abigail")}}
	app := seedingApp(t, t.TempDir(), config.Local, seeders)
	if _, _, err := runCommand(t, app, "migrate"); err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCommand(t, app, "db:seed")
	if want := "Seeding `admins`...\nSeeding `members`...\nDatabase seeded.\n"; err != nil || stderr != want {
		t.Errorf("db:seed printed %q with error %v, want %q", stderr, err, want)
	}
	if names := userNames(t, app.Context(t.Context())); strings.Join(names, ",") != "Taylor,Abigail" {
		t.Errorf("db:seed wrote the users %v, want Taylor then Abigail", names)
	}

	if _, _, err := runCommand(t, app, "db:seed", "members"); !db.IsUniqueViolation(err) {
		t.Errorf("db:seed members again returned %v, want the unique violation", err)
	}
	_, _, err = runCommand(t, app, "db:seed", "guests")
	if err == nil || err.Error() != "the application has no seeder named `guests`; its seeders are `admins`, `members`" {
		t.Errorf("db:seed guests failed with %v", err)
	}
}

func TestASeederThatFailsKeepsNothingTheRunWrote(t *testing.T) {
	failed := errors.New("the import feed is down")
	seeders := []Seeder{
		{Name: "admins", Run: insertUser("Taylor")},
		{Name: "imports", Run: func(ctx context.Context, app *App) error {
			if err := insertUser("Imported")(ctx, app); err != nil {
				return err
			}
			return failed
		}},
	}
	app := seedingApp(t, t.TempDir(), config.Local, seeders)
	if _, _, err := runCommand(t, app, "migrate"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := runCommand(t, app, "db:seed"); !errors.Is(err, failed) {
		t.Errorf("db:seed returned %v, want the seeder's error", err)
	}
	if names := userNames(t, app.Context(t.Context())); len(names) != 0 {
		t.Errorf("after a failed seeder, the users are %v, want none", names)
	}
}

func TestASeederReceivesTheApplication(t *testing.T) {
	var received *App
	seeders := []Seeder{{Name: "admins", Run: func(ctx context.Context, app *App) error {
		received = app

		return insertUser(config.From(ctx).App.Name)(ctx, app)
	}}}
	app := seedingApp(t, t.TempDir(), config.Local, seeders)
	if _, _, err := runCommand(t, app, "migrate", "--seed"); err != nil {
		t.Fatal(err)
	}

	if received != app {
		t.Errorf("the seeder received %p, want the application %p", received, app)
	}
	if names := userNames(t, app.Context(t.Context())); len(names) != 1 || names[0] != app.Config().App.Name {
		t.Errorf("the seeder wrote the users %v, want the application's name", names)
	}
}

func TestMigrateSeedsAfterMigrating(t *testing.T) {
	app := seedingApp(t, t.TempDir(), config.Local, []Seeder{{Name: "admins", Run: insertUser("Taylor")}})

	if _, stderr, err := runCommand(t, app, "migrate", "--seed"); err != nil || !strings.HasSuffix(stderr, "1 migration ran.\nSeeding `admins`...\nDatabase seeded.\n") {
		t.Errorf("migrate --seed printed %q with error %v", stderr, err)
	}
	// migrate:fresh drops the seeded rows, and --seed writes them again.
	if _, _, err := runCommand(t, app, "migrate:fresh", "--seed"); err != nil {
		t.Fatal(err)
	}
	if names := userNames(t, app.Context(t.Context())); strings.Join(names, ",") != "Taylor" {
		t.Errorf("after migrate:fresh --seed, the users are %v, want Taylor once", names)
	}

	// --database migrates and seeds the named connection only.
	if _, _, err := runCommand(t, app, "migrate", "--database", "reporting", "--seed"); err != nil {
		t.Fatal(err)
	}
	if names := userNames(t, db.Connection(app.Context(t.Context()), "reporting")); strings.Join(names, ",") != "Taylor" {
		t.Errorf("the reporting database's users are %v, want Taylor", names)
	}
	if _, _, err := runCommand(t, app, "db:seed", "--database", "reporting"); !db.IsUniqueViolation(err) {
		t.Errorf("db:seed --database reporting returned %v, want the unique violation of a second Taylor", err)
	}
}

func TestDBSeedAsksInProduction(t *testing.T) {
	app := seedingApp(t, t.TempDir(), config.Production, []Seeder{{Name: "admins", Run: insertUser("Taylor")}})
	if _, _, err := runCommand(t, app, "migrate", "--force"); err != nil {
		t.Fatal(err)
	}

	if _, stderr, err := answering(t, app, "n\n", "db:seed"); !errors.Is(err, errCancelled) || !strings.HasPrefix(stderr, "The application is in production.\n") {
		t.Errorf("declining printed %q and returned %v", stderr, err)
	}
	if names := userNames(t, app.Context(t.Context())); len(names) != 0 {
		t.Errorf("after declining, the users are %v, want none", names)
	}
	if _, _, err := runCommand(t, app, "db:seed", "--force"); err != nil || len(userNames(t, app.Context(t.Context()))) != 1 {
		t.Errorf("db:seed --force returned %v, want Taylor seeded", err)
	}
}

type seedingPackage []Seeder

func (p seedingPackage) Register(app *Registrar) error {
	app.Seeders(p...)

	return nil
}

func TestDBSeedRunsAPackagesSeedersFirstUnlessTheApplicationReplacesThem(t *testing.T) {
	billing := seedingPackage{{Name: "plans", Run: insertUser("Plan seeder")}, {Name: "admins", Run: insertUser("Package admin")}}
	app := seedingApp(t, t.TempDir(), config.Local, []Seeder{{Name: "admins", Run: insertUser("Taylor")}}, billing)
	if _, _, err := runCommand(t, app, "migrate"); err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCommand(t, app, "db:seed")
	if want := "Seeding `plans`...\nSeeding `admins`...\nDatabase seeded.\n"; err != nil || stderr != want {
		t.Errorf("db:seed printed %q with error %v, want %q", stderr, err, want)
	}
	if names := userNames(t, app.Context(t.Context())); strings.Join(names, ",") != "Plan seeder,Taylor" {
		t.Errorf("db:seed wrote the users %v, want the package's plans, then the application's admins", names)
	}
}
