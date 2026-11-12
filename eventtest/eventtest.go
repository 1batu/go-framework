// Package eventtest records the events an application dispatches, in
// place of running their listeners, so a test can check that the code it
// exercises dispatched the right ones:
//
//	func TestPlacingAnOrder(t *testing.T) {
//		options := bootstrap.Options()
//		fake := eventtest.Fake(t, &options)
//		client := laraveltest.New(t, options)
//
//		client.Post("/orders", url.Values{"total": {"2500"}}).AssertRedirect("/orders")
//
//		eventtest.AssertDispatched(fake, func(e events.OrderPlaced) bool {
//			return e.Total == 2500
//		})
//	}
package eventtest

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"

	laravel "github.com/laravel/go-framework"
)

// A Recorder holds the events an application dispatched. [Fake] returns
// one.
type Recorder struct {
	t      testing.TB
	only   []reflect.Type
	except []reflect.Type

	mu     sync.Mutex
	events []any
}

// An Option selects the events a [Recorder] records.
type Option func(r *Recorder)

// Only records only events of the types of these, such as
// eventtest.Only(events.OrderPlaced{}). Other events run their listeners,
// and the recorder doesn't record them.
func Only(events ...any) Option {
	return func(r *Recorder) {
		r.only = append(r.only, types(events)...)
	}
}

// Except records every event but those of the types of these, which run
// their listeners.
func Except(events ...any) Option {
	return func(r *Recorder) {
		r.except = append(r.except, types(events)...)
	}
}

// Fake makes the application that options describe record its events in
// place of running their listeners, and returns the recorder that holds
// them. It records model events too, such as model.Created. Inside a
// transaction, it records an event when the transaction commits, and not
// at all when it rolls back.
func Fake(t testing.TB, options *laravel.Options, with ...Option) *Recorder {
	r := &Recorder{t: t}
	for _, option := range with {
		option(r)
	}
	options.EventFake = r

	return r
}

// Records reports whether r records events of this one's type.
func (r *Recorder) Records(event any) bool {
	t := reflect.TypeOf(event)

	return (len(r.only) == 0 || slices.Contains(r.only, t)) && !slices.Contains(r.except, t)
}

// Record records an event.
func (r *Recorder) Record(event any) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.events = append(r.events, event)
}

// Dispatched returns the recorded events of type E, in the order they were
// dispatched. When E is an interface, they're the events that implement
// it.
func Dispatched[E any](r *Recorder) []E {
	var dispatched []E
	for _, event := range r.recorded() {
		if e, ok := event.(E); ok {
			dispatched = append(dispatched, e)
		}
	}

	return dispatched
}

// AssertDispatched asserts that an event of type E was dispatched, and
// that every match, when there are any, accepts it:
//
//	eventtest.AssertDispatched[events.OrderPlaced](fake)
//	eventtest.AssertDispatched(fake, func(e events.OrderPlaced) bool { return e.Total == 2500 })
func AssertDispatched[E any](r *Recorder, match ...func(E) bool) {
	r.t.Helper()

	dispatched := Dispatched[E](r)
	if len(matching(dispatched, match)) > 0 {
		return
	}
	if len(match) > 0 && len(dispatched) > 0 {
		r.t.Errorf("eventtest: expected a %s that matches, but none of the %d dispatched matches", name[E](), len(dispatched))
		return
	}
	r.t.Errorf("eventtest: expected a %s to be dispatched, but it wasn't. Dispatched: %s", name[E](), r.names())
}

// AssertDispatchedTimes asserts that events of type E were dispatched
// times times.
func AssertDispatchedTimes[E any](r *Recorder, times int) {
	r.t.Helper()

	if dispatched := len(Dispatched[E](r)); dispatched != times {
		r.t.Errorf("eventtest: expected %s to be dispatched %d times, but it was dispatched %d", name[E](), times, dispatched)
	}
}

// AssertNotDispatched asserts that no event of type E was dispatched, or,
// with match, that none was that every match accepts.
func AssertNotDispatched[E any](r *Recorder, match ...func(E) bool) {
	r.t.Helper()

	if found := len(matching(Dispatched[E](r), match)); found > 0 {
		r.t.Errorf("eventtest: expected no %s to be dispatched, but %d were", name[E](), found)
	}
}

// AssertNothingDispatched asserts that r recorded no events.
func (r *Recorder) AssertNothingDispatched() {
	r.t.Helper()

	if len(r.recorded()) > 0 {
		r.t.Errorf("eventtest: expected no events to be dispatched. Dispatched: %s", r.names())
	}
}

func (r *Recorder) recorded() []any {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.events)
}

func (r *Recorder) names() string {
	events := r.recorded()
	if len(events) == 0 {
		return "nothing"
	}
	names := make([]string, len(events))
	for i, event := range events {
		names[i] = fmt.Sprintf("%T", event)
	}

	return fmt.Sprint(names)
}

func matching[E any](events []E, match []func(E) bool) []E {
	return slices.DeleteFunc(events, func(e E) bool {
		return slices.ContainsFunc(match, func(m func(E) bool) bool { return !m(e) })
	})
}

func name[E any]() string {
	return reflect.TypeFor[E]().String()
}

func types(events []any) []reflect.Type {
	t := make([]reflect.Type, len(events))
	for i, event := range events {
		t[i] = reflect.TypeOf(event)
	}

	return t
}
