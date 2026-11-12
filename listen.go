package laravel

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/event"
	"github.com/laravel/go-framework/queue"
)

// A Listener is one of the application's event listeners, which
// [Options.Listeners] lists. [Listen], [ListenAtDispatch], and
// [ListenQueued] make one:
//
//	var All = []laravel.Listener{
//		laravel.Listen(SendReceipt),
//	}
type Listener struct {
	bind func(app *App, l Listener) event.Listener

	// job is a value of a queued listener's job type, which the
	// application's queue must know. Nil means the listener isn't queued.
	job        any
	connection string
	delay      time.Duration
	// misused names the queue setting given to a listener that isn't
	// queued.
	misused string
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
	return Listener{bind: func(app *App, _ Listener) event.Listener {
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
	return Listener{bind: func(app *App, _ Listener) event.Listener {
		return event.ListenAtDispatch(func(ctx context.Context, conn event.Conn, e E) error {
			tx, ok := conn.(*db.DB)
			if !ok {
				tx = app.DB()
			}

			return handle(ctx, app, tx, e)
		})
	}}
}

// ListenQueued returns a listener that a queue worker runs, rather than
// the dispatch: each event of type E becomes the job that job returns,
// which the application's queue pushes. The job is an ordinary job, with a
// Handle method and, if it likes, JobOptions, Failed, Middleware,
// DebounceID, and JobName, as package queue describes:
//
//	type SendReceipt struct {
//		OrderID int64
//		Email   string
//	}
//
//	func QueueReceipt(e events.OrderPlaced) SendReceipt {
//		return SendReceipt{OrderID: e.OrderID, Email: e.Email}
//	}
//
//	func (j SendReceipt) Handle(ctx context.Context, app *laravel.App) error {
//		// Email the receipt...
//	}
//
//	var All = []laravel.Listener{
//		laravel.ListenQueued(QueueReceipt),
//	}
//
// The application adds the job's type to its queue's jobs. A job with a
// method ShouldQueue() bool that returns false isn't pushed. Pushing runs
// like any other listener: an event dispatched through tx.Events() pushes
// its job once the transaction commits, and a rollback drops it. The
// push's error, and on the sync connection the job's, is the listener's
// error.
func ListenQueued[E, J any](job func(event E) J) Listener {
	return Listener{
		job: *new(J),
		bind: func(app *App, l Listener) event.Listener {
			return event.Listen(func(ctx context.Context, e E) error {
				j := job(e)
				if skip, ok := any(j).(interface{ ShouldQueue() bool }); ok && !skip.ShouldQueue() {
					return nil
				}
				q := app.Queue()
				if l.connection != "" {
					q = q.Connection(l.connection)
				}
				if l.delay > 0 {
					q = q.Delay(l.delay)
				}
				_, err := q.Dispatch(ctx, j)

				return err
			})
		},
	}
}

// Connection returns a copy of a queued listener that pushes its jobs to
// the queue connection named name, in place of the default connection.
func (l Listener) Connection(name string) Listener {
	l.connection = name
	if l.job == nil {
		l.misused = "Connection"
	}

	return l
}

// Delay returns a copy of a queued listener whose jobs wait d before a
// worker may run them.
func (l Listener) Delay(d time.Duration) Listener {
	l.delay = d
	if l.job == nil {
		l.misused = "Delay"
	}

	return l
}

// bind returns the listeners for app.
func bind(app *App, listeners []Listener) []event.Listener {
	bound := make([]event.Listener, len(listeners))
	for i, l := range listeners {
		bound[i] = l.bind(app, l)
	}

	return bound
}

// queuedJobs returns a value of each queued listener's job type.
func queuedJobs(listeners []Listener) []any {
	var jobs []any
	for _, l := range listeners {
		if l.job != nil {
			jobs = append(jobs, l.job)
		}
	}

	return jobs
}

// checkListeners reports the queue settings of listeners that aren't
// queued, and the connections that the queue doesn't have.
func checkListeners(listeners []Listener, q *queue.Queue) error {
	var errs []error
	for _, l := range listeners {
		if l.misused != "" {
			errs = append(errs, fmt.Errorf("laravel: %s applies to a queued listener, but this listener isn't one: make it with laravel.ListenQueued", l.misused))
			continue
		}
		if l.connection == "" || q == nil {
			continue
		}
		if err := q.CheckConnection(l.connection); err != nil {
			errs = append(errs, fmt.Errorf("laravel: the queued listener %T can't push to the queue connection %q: %w", l.job, l.connection, err))
		}
	}

	return errors.Join(errs...)
}
