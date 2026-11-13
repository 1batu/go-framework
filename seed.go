package laravel

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/factory"
)

// A Seeder fills a database with rows to work with, such as a user to log
// in as, or the roles an application expects. The db:seed command runs an
// application's seeders, which the skeleton lists in database/seeders:
//
//	var All = []laravel.Seeder{
//		{Name: "users", Run: users},
//	}
//
//	func users(ctx context.Context, app *laravel.App) error {
//		password, err := app.Hasher().Make("password")
//		if err != nil {
//			return err
//		}
//
//		return db.Table("users").Insert(ctx, db.Values{"email": "taylor@laravel.com", "password": password})
//	}
type Seeder struct {
	// Name is the name that db:seed takes to run only this seeder.
	Name string
	// Run writes the seeder's rows through ctx, which is in a transaction
	// that every seeder of the run shares, so when one fails, nothing the
	// run wrote is kept. Queries, models, and factories that run with ctx
	// join it, and its factories share one faker. The app reaches the
	// application's other services, such as its hasher and storage.
	Run func(ctx context.Context, app *App) error
}

type dbSeedCommand struct {
	force    bool
	database string
}

func (*dbSeedCommand) Name() string        { return "db:seed" }
func (*dbSeedCommand) Description() string { return "Seed the database with rows" }

func (*dbSeedCommand) Arguments() []Argument {
	return []Argument{{Name: "SEEDER", Description: "The seeder to run; omit it to run every seeder"}}
}

func (s *dbSeedCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&s.force, "force", false, "Run without asking in production")
	flags.StringVar(&s.database, "database", "", "Seed the connection with this `name`, instead of the default database")
}

func (s *dbSeedCommand) Run(ctx context.Context, app *App, c *console.Console) error {
	name := ""
	if len(c.Args) > 0 {
		name = c.Args[0]
	}

	return app.seed(ctx, c, s.database, name, s.force)
}

// seed runs the seeder called name, or every seeder when name is empty, on
// the connection called database, or the default database when it's empty.
func (a *App) seed(ctx context.Context, c *console.Console, database, name string, force bool) error {
	target, err := a.migrationTarget(database)
	if err != nil {
		return err
	}
	seeders := a.seeders
	if name != "" {
		if seeders, err = a.seeder(name); err != nil {
			return err
		}
	}
	if err := a.confirmInProduction(ctx, c, force); err != nil {
		return err
	}

	return a.runSeeders(ctx, c, target.conn, seeders)
}

// Seed runs the seeders called names, in order, or every seeder when names
// is empty, as db:seed does, with ctx, so they write their rows in the
// transaction that ctx is in, if any. laraveltest's client.Seed seeds a
// test's transaction with it:
//
//	err := app.Seed(ctx, "roles", "products")
func (a *App) Seed(ctx context.Context, names ...string) error {
	seeders := a.seeders
	if len(names) > 0 {
		seeders = nil
		for _, name := range names {
			named, err := a.seeder(name)
			if err != nil {
				return err
			}
			seeders = append(seeders, named...)
		}
	}
	ctx = seeding(ctx)
	for _, seeder := range seeders {
		if err := seeder.Run(ctx, a); err != nil {
			return fmt.Errorf("seeding `%s`: %w", seeder.Name, err)
		}
	}

	return nil
}

// seeders returns the packages' seeders, then the application's, leaving
// out a package's seeder that one of the application's replaces.
func seeders(packages, own []Seeder) []Seeder {
	kept := slices.DeleteFunc(slices.Clone(packages), func(seeder Seeder) bool {
		return slices.ContainsFunc(own, func(mine Seeder) bool { return mine.Name == seeder.Name })
	})

	return slices.Concat(kept, own)
}

// seeder returns the seeder called name, alone in a list. A name that isn't
// a seeder's is an error, since it comes from the command line.
func (a *App) seeder(name string) ([]Seeder, error) {
	names := make([]string, len(a.seeders))
	for i, seeder := range a.seeders {
		if seeder.Name == name {
			return []Seeder{seeder}, nil
		}
		names[i] = seeder.Name
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("the application has no seeder named `%s`; add it to Options.Seeders", name)
	}

	return nil, fmt.Errorf("the application has no seeder named `%s`; its seeders are `%s`", name, strings.Join(names, "`, `"))
}

// runSeeders runs the seeders in order, in one transaction, so that when
// one fails, nothing the run wrote is kept.
func (a *App) runSeeders(ctx context.Context, c *console.Console, conn *db.DB, seeders []Seeder) error {
	if len(seeders) == 0 {
		c.Info("No seeders found.")

		return nil
	}

	err := db.Transaction(conn.Context(seeding(ctx)), func(ctx context.Context) error {
		for _, seeder := range seeders {
			c.Step("Seeding `" + seeder.Name + "`...")
			if err := seeder.Run(ctx, a); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	c.Success("Database seeded.")

	return nil
}

// seeding returns ctx with a faker that the run's factories share, unless
// ctx has one, such as a test's.
func seeding(ctx context.Context) context.Context {
	return factory.WithFaker(ctx, factory.FakerOf(ctx))
}
