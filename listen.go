package laravel

import (
	"context"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/event"
)

// A Listener is one of the application's event listeners, which
// [Options.Listeners] lists. [Listen] and [ListenAtDispatch] make one:
//
//	var All = []laravel.Listener{
//		laravel.Listen(SendReceipt),
//	}
type Listener struct {
	bind func(app *App) event.Listener
}

// Listen returns a listener that calls handle with each event of type E
// that the application dispatches, such as:
//
//	func SendReceipt(ctx context.Context, app *laravel.App, e events.OrderPlaced) error {
//		// Email the receipt...
//	}
//
// When E is an interface, handle receives every event that implements it.
// An event dispatched inside a transaction waits for the commit, as
// [db.DB.Events] describes.
func Listen[E any](handle func(ctx context.Context, app *App, event E) error) Listener {
	return Listener{bind: func(app *App) event.Listener {
		return event.Listen(func(ctx context.Context, e E) error {
			return handle(ctx, app, e)
		})
	}}
}

// ListenAtDispatch returns a listener that runs as soon as its event is
// dispatched, inside the transaction it was dispatched in, rather than
// after the commit. tx is that transaction, so the listener's writes
// commit or roll back with it, and its error fails the dispatch. Outside a
// transaction, tx is the database the event was dispatched through:
//
//	func ReserveStock(ctx context.Context, app *laravel.App, tx *db.DB, e events.OrderPlaced) error {
//		return model.Create(ctx, tx, &models.Reservation{OrderID: e.OrderID})
//	}
func ListenAtDispatch[E any](handle func(ctx context.Context, app *App, tx *db.DB, event E) error) Listener {
	return Listener{bind: func(app *App) event.Listener {
		return event.ListenAtDispatch(func(ctx context.Context, conn event.Conn, e E) error {
			tx, ok := conn.(*db.DB)
			if !ok {
				tx = app.DB()
			}

			return handle(ctx, app, tx, e)
		})
	}}
}

// bind returns the listeners for app.
func bind(app *App, listeners []Listener) []event.Listener {
	bound := make([]event.Listener, len(listeners))
	for i, l := range listeners {
		bound[i] = l.bind(app)
	}

	return bound
}
