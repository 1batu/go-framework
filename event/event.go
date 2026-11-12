// Package event dispatches an application's events to the listeners that
// react to them.
//
// An event is a value of any type, such as an OrderPlaced struct, and a
// listener is a function that takes one:
//
//	events := event.New([]event.Listener{
//		event.Listen(func(ctx context.Context, e OrderPlaced) error {
//			slog.InfoContext(ctx, "Order placed.", "order", e.OrderID)
//			return nil
//		}),
//	}, nil)
//
//	err := events.Dispatch(ctx, OrderPlaced{OrderID: 42})
//
// An application's listeners take the application too, and are listed
// with laravel.Listen in Options.Listeners. Handlers dispatch with
// r.Events(), and code inside a transaction with tx.Events(), whose
// listeners wait for the commit.
package event

import (
	"context"
	"errors"
	"reflect"
	"sync"
)

// A Listener reacts to the events of one type. [Listen] and
// [ListenAtDispatch] make one.
//
// A listener whose event type is an interface receives every event that
// implements it, so a listener of any receives every event.
type Listener struct {
	event           reflect.Type
	handle          func(ctx context.Context, conn Conn, event any) error
	atDispatch      bool
	continueOnError bool
}

// Listen returns a listener that calls handle with each event of type E.
// Inside a transaction, it runs once the transaction commits.
func Listen[E any](handle func(ctx context.Context, event E) error) Listener {
	return Listener{
		event: reflect.TypeFor[E](),
		handle: func(ctx context.Context, _ Conn, event any) error {
			return handle(ctx, event.(E))
		},
	}
}

// ListenAtDispatch returns a listener that calls handle with each event of
// type E as soon as it's dispatched, inside the transaction it's dispatched
// in, rather than after the commit. conn is that transaction, or the
// connection a [Dispatcher] from [Dispatcher.In] dispatches through, or nil
// for one that dispatches through none. Its error fails the dispatch, so
// returning it from the transaction rolls the transaction back.
func ListenAtDispatch[E any](handle func(ctx context.Context, conn Conn, event E) error) Listener {
	return Listener{
		event: reflect.TypeFor[E](),
		handle: func(ctx context.Context, conn Conn, event any) error {
			return handle(ctx, conn, event.(E))
		},
		atDispatch: true,
	}
}

// ContinueOnError returns a copy of l whose error doesn't stop the
// listeners after it. Dispatch runs them, then returns l's error joined
// with theirs. Laravel's broadcasting listener uses it, so a failed
// broadcast doesn't skip the work that other listeners do.
func (l Listener) ContinueOnError() Listener {
	l.continueOnError = true

	return l
}

// receives reports whether the listener receives events of type t.
func (l Listener) receives(t reflect.Type) bool {
	if l.event.Kind() == reflect.Interface {
		return t.Implements(l.event)
	}

	return t == l.event
}

// A Conn is the database connection or transaction that a [Dispatcher]
// dispatches through. *db.DB is one.
type Conn interface {
	// InTransaction reports whether the connection is a transaction.
	InTransaction() bool
	// AfterCommit runs fn once the transaction commits, or at once outside
	// a transaction.
	AfterCommit(ctx context.Context, fn func(ctx context.Context) error) error
}

// A Fake takes the place of the listeners of the events it records, in
// tests. eventtest.Fake returns one.
type Fake interface {
	// Records reports whether the fake records events of this one's type.
	// Events it doesn't record run their listeners.
	Records(event any) bool
	// Record records an event.
	Record(event any)
}

// A Dispatcher runs the listeners of each event it dispatches. A nil
// *Dispatcher dispatches every event to no listener.
type Dispatcher struct {
	*listeners
	conn Conn
}

type listeners struct {
	all  []Listener
	fake Fake
	// byType holds each event type's listeners, in registration order,
	// once an event of the type has been dispatched.
	byType sync.Map
}

// New returns a dispatcher with these listeners. A non-nil fake records
// the events it selects in place of running their listeners.
func New(all []Listener, fake Fake) *Dispatcher {
	return &Dispatcher{listeners: &listeners{all: all, fake: fake}}
}

// In returns a dispatcher with d's listeners that dispatches through conn,
// such as a transaction, so that its listeners wait for the commit. tx.Events()
// returns d.In(tx) for the application's dispatcher.
func (d *Dispatcher) In(conn Conn) *Dispatcher {
	if d == nil {
		return nil
	}

	return &Dispatcher{listeners: d.listeners, conn: conn}
}

// Dispatch runs the listeners of event, one after another in the order
// they were registered, and returns the first one's error, which stops the
// listeners after it, unless the failed listener is from
// [Listener.ContinueOnError]. Listeners run in the caller's goroutine with
// ctx.
//
// Inside a transaction, which a dispatcher from tx.Events() is, Dispatch
// runs the listeners from [ListenAtDispatch] and holds the others until
// the outermost transaction commits. A rollback discards them. The held
// listeners' error returns from the transaction as a *db.AfterCommitError,
// and the data stays committed.
func (d *Dispatcher) Dispatch(ctx context.Context, event any) error {
	if d == nil {
		return nil
	}
	if event == nil {
		panic("event: Dispatch needs an event, such as OrderPlaced{OrderID: 42}, but got nil")
	}

	inTransaction := d.conn != nil && d.conn.InTransaction()
	if d.fake != nil && d.fake.Records(event) {
		if inTransaction {
			return d.conn.AfterCommit(ctx, func(context.Context) error {
				d.fake.Record(event)
				return nil
			})
		}
		d.fake.Record(event)

		return nil
	}

	listeners := d.of(reflect.TypeOf(event))
	if !inTransaction {
		return d.run(ctx, listeners, event)
	}

	var atDispatch, afterCommit []Listener
	for _, l := range listeners {
		if l.atDispatch {
			atDispatch = append(atDispatch, l)
		} else {
			afterCommit = append(afterCommit, l)
		}
	}
	if err := d.run(ctx, atDispatch, event); err != nil {
		return err
	}
	if len(afterCommit) == 0 {
		return nil
	}

	return d.conn.AfterCommit(ctx, func(ctx context.Context) error {
		return d.run(ctx, afterCommit, event)
	})
}

// HasListeners reports whether dispatching event would reach a listener,
// or a fake that records it.
func (d *Dispatcher) HasListeners(event any) bool {
	if d == nil {
		return false
	}

	return (d.fake != nil && d.fake.Records(event)) || len(d.of(reflect.TypeOf(event))) > 0
}

func (d *Dispatcher) run(ctx context.Context, listeners []Listener, event any) error {
	var errs []error
	for _, l := range listeners {
		if err := l.handle(ctx, d.conn, event); err != nil {
			errs = append(errs, err)
			if !l.continueOnError {
				break
			}
		}
	}
	if len(errs) == 1 {
		return errs[0]
	}

	return errors.Join(errs...)
}

// of returns the listeners of events of type t.
func (l *listeners) of(t reflect.Type) []Listener {
	if cached, ok := l.byType.Load(t); ok {
		return cached.([]Listener)
	}

	var matching []Listener
	for _, listener := range l.all {
		if listener.receives(t) {
			matching = append(matching, listener)
		}
	}
	l.byType.Store(t, matching)

	return matching
}
