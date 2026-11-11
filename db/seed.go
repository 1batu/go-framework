package db

import "context"

// A Seeder fills a database with rows to work with, such as a user to log
// in as, or the roles an application expects. The db:seed command runs an
// application's seeders, which the skeleton lists in database/seeders:
//
//	var All = []db.Seeder{
//		{Name: "roles", Run: roles},
//	}
//
//	func roles(ctx context.Context, tx *db.DB) error {
//		return tx.Table("roles").Insert(ctx, db.Values{"name": "admin"}, db.Values{"name": "editor"})
//	}
type Seeder struct {
	// Name is the name that db:seed takes to run only this seeder.
	Name string
	// Run writes the seeder's rows. Its tx is a transaction that every
	// seeder of the run shares, so when one fails, nothing the run wrote
	// is kept.
	Run func(ctx context.Context, tx *DB) error
}
