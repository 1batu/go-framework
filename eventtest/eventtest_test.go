package eventtest_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/event"
	"github.com/laravel/go-framework/eventtest"
)

type orderPlaced struct{ Total int }

type orderShipped struct{}

// recorder is a testing.TB that keeps the failures reported to it, to test
// assertions that should fail.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func dispatch(t *testing.T, options laravel.Options, events ...any) {
	t.Helper()

	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if err := event.Dispatch(app.Context(t.Context()), e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFailedAssertionsNameTheEvents(t *testing.T) {
	failing := &recorder{TB: t}
	options := laravel.Options{Env: config.NewEnv(nil)}
	fake := eventtest.New(failing)
	fake.Install(t, &options)
	dispatch(t, options, orderPlaced{Total: 2500}, orderPlaced{Total: 100})

	fake.AssertDispatched[orderShipped]()
	fake.AssertDispatched(func(e orderPlaced) bool { return e.Total == 7 })
	fake.AssertDispatchedTimes[orderPlaced](1)
	fake.AssertNotDispatched[orderPlaced]()
	fake.AssertNothingDispatched()

	want := []string{
		"eventtest: expected a eventtest_test.orderShipped to be dispatched, but it wasn't. Dispatched: [eventtest_test.orderPlaced eventtest_test.orderPlaced]",
		"eventtest: expected a eventtest_test.orderPlaced that matches, but none of the 2 dispatched matches",
		"eventtest: expected eventtest_test.orderPlaced to be dispatched 1 times, but it was dispatched 2",
		"eventtest: expected no eventtest_test.orderPlaced to be dispatched, but 2 were",
		"eventtest: expected no events to be dispatched. Dispatched: [eventtest_test.orderPlaced eventtest_test.orderPlaced]",
	}
	if diff := cmp.Diff(want, failing.failures); diff != "" {
		t.Errorf("failures (-want +got):\n%s", diff)
	}
}

func TestOnlyAndExceptLetOtherEventsRunTheirListeners(t *testing.T) {
	for _, test := range []struct {
		name   string
		option eventtest.Option
	}{
		{"only", eventtest.Only(orderPlaced{})},
		{"except", eventtest.Except(orderShipped{})},
	} {
		t.Run(test.name, func(t *testing.T) {
			ran := 0
			options := laravel.Options{Env: config.NewEnv(nil), Listeners: []laravel.Listener{
				laravel.Listen(func(context.Context, *laravel.App, orderPlaced) error { ran++; return nil }),
				laravel.Listen(func(context.Context, *laravel.App, orderShipped) error { ran += 10; return nil }),
			}}
			fake := eventtest.New(t, test.option)
			fake.Install(t, &options)
			dispatch(t, options, orderPlaced{Total: 1}, orderShipped{})

			fake.AssertDispatchedTimes[orderPlaced](1)
			fake.AssertNotDispatched[orderShipped]()
			if ran != 10 {
				t.Errorf("listeners ran %d, want only orderShipped's (10)", ran)
			}
		})
	}
}
