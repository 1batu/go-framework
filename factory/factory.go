// Package factory makes models with fake values, for tests and seeders.
//
// A factory is a plain function that returns a model with a value in each
// column, and a state is a plain function that changes one. The skeleton
// keeps them in database/factories:
//
//	func User(fake *factory.Faker) models.User {
//		return models.User{
//			Name:            fake.Name(),
//			Email:           fake.Unique().Email(),
//			EmailVerifiedAt: new(time.Now()),
//			Password:        fake.Password(),
//		}
//	}
//
//	func Unverified(user *models.User) {
//		user.EmailVerifiedAt = nil
//	}
//
// [Create] and [CreateMany] insert the models with model.Create, so hooks,
// events, and timestamps work as they do in a handler. A test creates them
// with laraveltest's client.Create instead, which fails the test on an
// error, and a seeder passes its transaction and a [Faker] that hashes
// passwords with the application's hasher:
//
//	fake := &factory.Faker{Hasher: app.Hasher()}
//	users, err := factory.CreateMany(ctx, tx, fake, 50, factories.User, factories.Unverified)
package factory

import (
	"context"
	"sync/atomic"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
)

// Make returns the model that definition builds, with each of states
// applied in order, without inserting it.
func Make[M any](fake *Faker, definition func(fake *Faker) M, states ...func(m *M)) M {
	m := definition(fake)
	for _, state := range states {
		state(&m)
	}

	return m
}

// Create inserts the model that [Make] returns, as model.Create does, and
// returns it with its ID, timestamps, and database defaults.
func Create[M any](ctx context.Context, conn *db.DB, fake *Faker, definition func(fake *Faker) M, states ...func(m *M)) (M, error) {
	m := Make(fake, definition, states...)
	if err := model.Create(ctx, conn, &m); err != nil {
		var zero M

		return zero, err
	}

	return m, nil
}

// CreateMany inserts count models, each one built as [Make] builds it, in
// one transaction, as model.CreateMany does. When an insert fails, none of
// them stay.
func CreateMany[M any](ctx context.Context, conn *db.DB, fake *Faker, count int, definition func(fake *Faker) M, states ...func(m *M)) ([]M, error) {
	models := make([]M, count)
	for i := range models {
		models[i] = Make(fake, definition, states...)
	}
	if err := model.CreateMany(ctx, conn, models); err != nil {
		return nil, err
	}

	return models, nil
}

// Sequence returns a state that calls state with each model and its index,
// counting from 0, to vary a column from one model to the next:
//
//	everyOther := factory.Sequence(func(user *models.User, i int) {
//		if i%2 == 1 {
//			factories.Unverified(user)
//		}
//	})
//	users, err := factory.CreateMany(ctx, tx, fake, 10, factories.User, everyOther)
//
// The index counts every model the returned state changes, so a sequence
// passed to two calls carries on counting in the second.
func Sequence[M any](state func(m *M, i int)) func(m *M) {
	var next atomic.Int64

	return func(m *M) {
		state(m, int(next.Add(1)-1))
	}
}
