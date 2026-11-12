package laravel

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
)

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

// seeders returns the packages' seeders, then the application's, leaving
// out a package's seeder that one of the application's replaces.
func seeders(packages, own []db.Seeder) []db.Seeder {
	kept := slices.DeleteFunc(slices.Clone(packages), func(seeder db.Seeder) bool {
		return slices.ContainsFunc(own, func(mine db.Seeder) bool { return mine.Name == seeder.Name })
	})

	return slices.Concat(kept, own)
}

// seeder returns the seeder called name, alone in a list. A name that isn't
// a seeder's is an error, since it comes from the command line.
func (a *App) seeder(name string) ([]db.Seeder, error) {
	names := make([]string, len(a.seeders))
	for i, seeder := range a.seeders {
		if seeder.Name == name {
			return []db.Seeder{seeder}, nil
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
func (a *App) runSeeders(ctx context.Context, c *console.Console, conn *db.DB, seeders []db.Seeder) error {
	if len(seeders) == 0 {
		c.Info("No seeders found.")

		return nil
	}

	err := conn.Transaction(ctx, func(tx *db.DB) error {
		for _, seeder := range seeders {
			c.Step("Seeding `" + seeder.Name + "`...")
			if err := seeder.Run(ctx, tx); err != nil {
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
