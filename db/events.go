package db

import "github.com/laravel/go-framework/event"

// Events returns the application's event dispatcher, dispatching through
// d. Dispatch from tx.Events() inside a transaction, so that the listeners
// wait for the commit and a rollback discards the event:
//
//	err := r.DB().Transaction(ctx, func(tx *db.DB) error {
//		if err := model.Create(ctx, tx, &order); err != nil {
//			return err
//		}
//
//		return tx.Events().Dispatch(ctx, events.OrderPlaced{OrderID: order.ID})
//	})
//
// Model writes dispatch their events, such as model.Created, through the
// DB they're given. A DB from [DB.WithoutEvents], or one the application
// didn't open, dispatches to no listener.
func (d *DB) Events() *event.Dispatcher {
	return d.events.In(d)
}

// WithEvents returns a copy of d that dispatches to events. The
// application gives its databases its own dispatcher this way.
func (d *DB) WithEvents(events *event.Dispatcher) *DB {
	with := *d
	with.events = events

	return &with
}

// WithoutEvents returns a copy of d that dispatches no events, so model
// writes through it run no listeners, such as in a seeder that shouldn't
// send email:
//
//	err := model.Create(ctx, tx.WithoutEvents(), &user)
func (d *DB) WithoutEvents() *DB {
	return d.WithEvents(nil)
}
