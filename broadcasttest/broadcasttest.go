// Package broadcasttest records an application's broadcasts in a test,
// instead of publishing them.
//
// Give the application a [Fake] as its broadcast connection, then assert on
// what it recorded:
//
//	func TestShippingAnOrderBroadcastsIt(t *testing.T) {
//		broadcasts := broadcasttest.New(t)
//		options := bootstrap.Options()
//		options.Broadcast = broadcasts
//		client := laraveltest.New(t, options)
//
//		client.Post("/orders/42/ship", nil).AssertOK()
//
//		broadcasts.AssertBroadcastedWhere[events.OrderShipped](func(m broadcast.Message) bool {
//			return m.Payload()["tracking_number"] == "TRACK-123"
//		})
//	}
package broadcasttest

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/laravel/go-framework/broadcast"
)

// A Fake is a broadcast connection that records each message it's given,
// and publishes nothing. Its assertions fail the test it was made for. It's
// safe for concurrent use.
type Fake struct {
	t        testing.TB
	mu       sync.Mutex
	messages []broadcast.Message
}

// New returns a fake that fails t when an assertion fails.
func New(t testing.TB) *Fake {
	return &Fake{t: t}
}

// Publish records the message.
func (f *Fake) Publish(_ context.Context, message broadcast.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages = append(f.messages, message)

	return nil
}

// Broadcasts returns every recorded message, oldest first.
func (f *Fake) Broadcasts() []broadcast.Message {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.messages)
}

// Broadcasted returns the recorded broadcasts of events of type E, oldest
// first.
func (f *Fake) Broadcasted[E any]() []broadcast.Message {
	var of []broadcast.Message
	for _, message := range f.Broadcasts() {
		if _, ok := message.Event.(E); ok {
			of = append(of, message)
		}
	}

	return of
}

// Named returns the recorded messages that subscribers listen for as name,
// oldest first, from events and from [broadcast.Broadcaster.Send].
func (f *Fake) Named(name string) []broadcast.Message {
	var named []broadcast.Message
	for _, message := range f.Broadcasts() {
		if message.Name == name {
			named = append(named, message)
		}
	}

	return named
}

// AssertBroadcasted fails the test unless an event of type E was
// broadcast.
func (f *Fake) AssertBroadcasted[E any]() *Fake {
	f.t.Helper()
	if len(f.Broadcasted[E]()) == 0 {
		f.t.Errorf("%s wasn't broadcast; the broadcasts were: %s", eventType[E](), f.recorded())
	}

	return f
}

// AssertBroadcastedWhere fails the test unless a broadcast of an event of
// type E matches.
func (f *Fake) AssertBroadcastedWhere[E any](match func(m broadcast.Message) bool) *Fake {
	f.t.Helper()
	broadcasts := f.Broadcasted[E]()
	if !slices.ContainsFunc(broadcasts, match) {
		payloads := make([]string, len(broadcasts))
		for i, message := range broadcasts {
			payloads[i] = string(message.Data)
		}
		f.t.Errorf("no broadcast of %s matches; its payloads were: %s", eventType[E](), listed(payloads))
	}

	return f
}

// AssertBroadcastedTimes fails the test unless events of type E were
// broadcast exactly times times.
func (f *Fake) AssertBroadcastedTimes[E any](times int) *Fake {
	f.t.Helper()
	if count := len(f.Broadcasted[E]()); count != times {
		f.t.Errorf("%s was broadcast %d times, not %d; the broadcasts were: %s", eventType[E](), count, times, f.recorded())
	}

	return f
}

// AssertNotBroadcasted fails the test if an event of type E was broadcast.
func (f *Fake) AssertNotBroadcasted[E any]() *Fake {
	f.t.Helper()
	if count := len(f.Broadcasted[E]()); count > 0 {
		f.t.Errorf("%s was broadcast %d times; the broadcasts were: %s", eventType[E](), count, f.recorded())
	}

	return f
}

// AssertNothingBroadcasted fails the test if anything was broadcast, an
// event or a message.
func (f *Fake) AssertNothingBroadcasted() *Fake {
	f.t.Helper()
	if len(f.Broadcasts()) > 0 {
		f.t.Errorf("nothing should have been broadcast, but these were: %s", f.recorded())
	}

	return f
}

func (f *Fake) recorded() string {
	var lines []string
	for _, message := range f.Broadcasts() {
		channels := make([]string, len(message.Channels))
		for i, channel := range message.Channels {
			channels[i] = channel.String()
		}
		lines = append(lines, fmt.Sprintf("%s on %s", message.Name, strings.Join(channels, ", ")))
	}

	return listed(lines)
}

func listed(lines []string) string {
	if len(lines) == 0 {
		return "none"
	}

	return "\n\t" + strings.Join(lines, "\n\t")
}

func eventType[E any]() string {
	return reflect.TypeFor[E]().String()
}
