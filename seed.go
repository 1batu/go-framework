package laravel

import (
	"context"
	"fmt"
	"strings"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/internal/console"
)

// seed runs the seeder called name, or every seeder when name is empty, on
// the connection called database, or the default database when it's empty.
func (a *App) seed(ctx context.Context, out *console.Output, database, name string, force bool) error {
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
	if err := a.confirmInProduction(ctx, out, force); err != nil {
		return err
	}

	return a.runSeeders(ctx, out, target.conn, seeders)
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
func (a *App) runSeeders(ctx context.Context, out *console.Output, conn *db.DB, seeders []db.Seeder) error {
	if len(seeders) == 0 {
		out.Info("No seeders found.")

		return nil
	}

	err := conn.Transaction(ctx, func(tx *db.DB) error {
		for _, seeder := range seeders {
			out.Step("Seeding `" + seeder.Name + "`...")
			if err := seeder.Run(ctx, tx); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return err
	}
	out.Success("Database seeded.")

	return nil
}
