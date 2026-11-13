package notification

import (
	"context"
	"time"

	"github.com/laravel/go-framework/internal/scope"
)

// from returns the notifier of the application that ctx carries. function
// names the exported function that needed it, for the panic.
func from(ctx context.Context, function string) *Notifier {
	return scope.Get[interface{ Notifier() *Notifier }](ctx, function).Notifier()
}

// Send delivers notification to each notifiable through the notifier of
// the application that ctx carries, as [Notifier.Send] does:
//
//	err := notification.Send(r, notifications.InvoicePaid{Invoice: invoice}, customer)
//
// It panics when ctx doesn't carry the application, such as
// context.Background().
func Send[N any](ctx context.Context, notification Notification[N], notifiables ...N) error {
	return from(ctx, "notification.Send").Send(ctx, notification, notifiables...)
}

// Queue queues notification for each notifiable through the notifier of
// the application that ctx carries, as [Notifier.Queue] does:
//
//	err := notification.Queue(r, notifications.InvoicePaid{Invoice: invoice}, customer)
//
// It panics when ctx doesn't carry the application.
func Queue[N any](ctx context.Context, notification Notification[N], notifiables ...N) error {
	return from(ctx, "notification.Queue").Queue(ctx, notification, notifiables...)
}

// A PendingNotification chooses where and when the jobs of a queued
// notification go, for a notification through the application that its ctx
// carries. Start one with [OnConnection], [OnQueue], or [Delay], and chain
// the others:
//
//	err := notification.OnQueue("notifications").Delay(10*time.Minute).Queue(r, notifications.InvoicePaid{Invoice: invoice}, customer)
//
// Each method that chooses returns a copy.
type PendingNotification struct {
	connection, queue string
	delay             time.Duration
}

// OnConnection starts a notification whose jobs go to the queue connection
// named name.
func OnConnection(name string) *PendingNotification {
	return (&PendingNotification{}).OnConnection(name)
}

// OnQueue starts a notification whose jobs go to the queue named name.
func OnQueue(name string) *PendingNotification {
	return (&PendingNotification{}).OnQueue(name)
}

// Delay starts a notification whose jobs wait d before a worker may send
// them.
func Delay(d time.Duration) *PendingNotification {
	return (&PendingNotification{}).Delay(d)
}

// OnConnection returns a copy of the notification whose jobs go to the
// queue connection named name.
func (p *PendingNotification) OnConnection(name string) *PendingNotification {
	copied := *p
	copied.connection = name

	return &copied
}

// OnQueue returns a copy of the notification whose jobs go to the queue
// named name.
func (p *PendingNotification) OnQueue(name string) *PendingNotification {
	copied := *p
	copied.queue = name

	return &copied
}

// Delay returns a copy of the notification whose jobs wait d before a
// worker may send them.
func (p *PendingNotification) Delay(d time.Duration) *PendingNotification {
	copied := *p
	copied.delay = d

	return &copied
}

// Queue queues notification as [Queue] does, where and when p chooses.
func (p *PendingNotification) Queue[N any](ctx context.Context, notification Notification[N], notifiables ...N) error {
	n := from(ctx, "notification.Queue")
	if p.connection != "" {
		n = n.OnConnection(p.connection)
	}
	if p.queue != "" {
		n = n.OnQueue(p.queue)
	}
	if p.delay != 0 {
		n = n.Delay(p.delay)
	}

	return n.Queue(ctx, notification, notifiables...)
}
