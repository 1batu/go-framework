// Package broadcasttest records an application's broadcasts in a test,
// instead of publishing them.
//
// Install a [Fake] on the test's client with [New], then assert on what it
// recorded:
//
//	func TestShippingAnOrderBroadcastsIt(t *testing.T) {
//		client := laraveltest.New(t, bootstrap.Options())
//		broadcasts := broadcasttest.New(client)
//
//		client.Post("/orders/42/ship", nil).AssertOK()
//
//		broadcasts.AssertBroadcastedWhere[events.OrderShipped](func(b broadcasttest.Broadcast) bool {
//			return b.Payload()["tracking_number"] == "TRACK-123"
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
	"github.com/laravel/go-framework/internal/fake"
)

// A Fake is a broadcast connection that records each broadcast in place of
// queueing or publishing it. Its assertions fail the test it was made for.
// It's safe for concurrent use.
type Fake struct {
	t          testing.TB
	mu         sync.Mutex
	broadcasts []Broadcast
}

// A Broadcast is a message the fake recorded. Queued reports whether a job
// would have published it, rather than the broadcaster at once, and the
// message's QueueConnection and Queue say where the job would have gone.
type Broadcast struct {
	broadcast.QueuedMessage
	Queued bool
}

// New returns a fake that fails t when an assertion fails.
func New(client interface{ Context() context.Context }) *Fake {
	f := &Fake{}
	f.t = fake.Install(client, "broadcasttest.New", "keep the fake that call returned, and assert on it", func(app interface{ Broadcast() *broadcast.Broadcaster }) bool {
		return app.Broadcast().Fake(f)
	})

	return f
}

// Publish records a message that would have been published at once.
func (f *Fake) Publish(_ context.Context, message broadcast.Message) error {
	f.record(Broadcast{QueuedMessage: broadcast.QueuedMessage{Message: message}})

	return nil
}

// RecordQueued records a message that would have been queued. Inside a
// transaction, that is once it commits.
func (f *Fake) RecordQueued(_ context.Context, message broadcast.QueuedMessage) error {
	f.record(Broadcast{QueuedMessage: message, Queued: true})

	return nil
}

func (f *Fake) record(b Broadcast) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.broadcasts = append(f.broadcasts, b)
}

// Broadcasts returns every recorded broadcast, oldest first.
func (f *Fake) Broadcasts() []Broadcast {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.broadcasts)
}

// Broadcasted returns the recorded broadcasts of events of type E, oldest
// first.
func (f *Fake) Broadcasted[E any]() []Broadcast {
	var of []Broadcast
	for _, b := range f.Broadcasts() {
		if _, ok := b.Event.(E); ok {
			of = append(of, b)
		}
	}

	return of
}

// Named returns the recorded messages that subscribers listen for as name,
// oldest first, from events and from [broadcast.Broadcaster.Send].
func (f *Fake) Named(name string) []Broadcast {
	var named []Broadcast
	for _, b := range f.Broadcasts() {
		if b.Name == name {
			named = append(named, b)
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
// type E matches, such as one queued on the broadcasts queue:
//
//	broadcasts.AssertBroadcastedWhere[events.OrderShipped](func(b broadcasttest.Broadcast) bool {
//		return b.Queued && b.Queue == "broadcasts"
//	})
func (f *Fake) AssertBroadcastedWhere[E any](match func(b Broadcast) bool) *Fake {
	f.t.Helper()
	broadcasts := f.Broadcasted[E]()
	if !slices.ContainsFunc(broadcasts, match) {
		payloads := make([]string, len(broadcasts))
		for i, b := range broadcasts {
			payloads[i] = string(b.Data)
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
	for _, b := range f.Broadcasts() {
		channels := make([]string, len(b.Channels))
		for i, channel := range b.Channels {
			channels[i] = channel.String()
		}
		lines = append(lines, fmt.Sprintf("%s on %s", b.Name, strings.Join(channels, ", ")))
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
