package broadcast

import (
	"context"

	"github.com/laravel/go-framework/internal/scope"
)

// From returns the broadcaster of the application that ctx carries, for
// what the package's functions don't cover, such as broadcasting an event
// without running its listeners:
//
//	err := broadcast.From(r).Event(r, events.OrderShipped{OrderID: 42})
//
// It panics when ctx doesn't carry the application, such as
// context.Background().
func From(ctx context.Context) *Broadcaster {
	return from(ctx, "broadcast.From")
}

// from returns the application's broadcaster. function names the exported
// function that needed it, for the panic.
func from(ctx context.Context, function string) *Broadcaster {
	return scope.Get[interface{ Broadcast() *Broadcaster }](ctx, function).Broadcast()
}

// Send queues a message that isn't an event on channel, through the
// broadcaster of the application that ctx carries, as [Broadcaster.Send]
// does:
//
//	err := broadcast.Send(ctx, broadcast.Private("exports.42"), "export.progress", map[string]any{"percent": 75})
//
// It panics when ctx doesn't carry the application.
func Send(ctx context.Context, channel Channel, name string, payload any) error {
	return from(ctx, "broadcast.Send").Send(ctx, channel, name, payload)
}

// SendNow publishes a message as [Send] does, but at once, without the
// queue, and returns the connection's error.
func SendNow(ctx context.Context, channel Channel, name string, payload any) error {
	return from(ctx, "broadcast.SendNow").SendNow(ctx, channel, name, payload)
}

// A PendingBroadcast chooses the connection that a broadcast publishes
// through, or the queue connection and queue of its job, for a broadcast
// through the application that its ctx carries. Start one with [Via],
// [OnConnection], or [OnQueue], and chain the others:
//
//	err := broadcast.OnQueue("exports").Send(ctx, broadcast.Private("exports.42"), "export.progress", progress)
//
// Each method that chooses returns a copy.
type PendingBroadcast struct {
	via, queueConnection, queue string
}

// Via starts a broadcast that publishes through the connection named name,
// as an event's BroadcastVia method does.
func Via(name string) *PendingBroadcast {
	return (&PendingBroadcast{}).Via(name)
}

// OnConnection starts a broadcast that's queued on the queue connection
// named name, unless an event's BroadcastQueue names another.
func OnConnection(name string) *PendingBroadcast {
	return (&PendingBroadcast{}).OnConnection(name)
}

// OnQueue starts a broadcast that's queued on the queue named name, unless
// an event's BroadcastQueue names another.
func OnQueue(name string) *PendingBroadcast {
	return (&PendingBroadcast{}).OnQueue(name)
}

// Via returns a copy of the broadcast that publishes through the
// connection named name.
func (p *PendingBroadcast) Via(name string) *PendingBroadcast {
	copied := *p
	copied.via = name

	return &copied
}

// OnConnection returns a copy of the broadcast that's queued on the queue
// connection named name.
func (p *PendingBroadcast) OnConnection(name string) *PendingBroadcast {
	copied := *p
	copied.queueConnection = name

	return &copied
}

// OnQueue returns a copy of the broadcast that's queued on the queue named
// name.
func (p *PendingBroadcast) OnQueue(name string) *PendingBroadcast {
	copied := *p
	copied.queue = name

	return &copied
}

// Event broadcasts event as [Broadcaster.Event] does, where p chooses,
// without running the event's listeners.
func (p *PendingBroadcast) Event(ctx context.Context, event Event) error {
	return p.on(from(ctx, "broadcast.PendingBroadcast.Event")).Event(ctx, event)
}

// Send queues a message as [Send] does, where p chooses.
func (p *PendingBroadcast) Send(ctx context.Context, channel Channel, name string, payload any) error {
	return p.on(from(ctx, "broadcast.Send")).Send(ctx, channel, name, payload)
}

// SendNow publishes a message as [SendNow] does, through the connection p
// chooses.
func (p *PendingBroadcast) SendNow(ctx context.Context, channel Channel, name string, payload any) error {
	return p.on(from(ctx, "broadcast.SendNow")).SendNow(ctx, channel, name, payload)
}

// on returns a copy of b with p's choices.
func (p *PendingBroadcast) on(b *Broadcaster) *Broadcaster {
	if p.via != "" {
		b = b.Connection(p.via)
	}
	if p.queueConnection != "" {
		b = b.OnConnection(p.queueConnection)
	}
	if p.queue != "" {
		b = b.OnQueue(p.queue)
	}

	return b
}
