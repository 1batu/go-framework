package notification

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"reflect"
)

// A Channel is a way to deliver notifications that a package adds, such as
// Discord. Build one with [NewChannel], and register it with the
// application's NotificationChannels option or a package's Registrar.
type Channel struct {
	name       string
	message    reflect.Type
	notifiable reflect.Type
	// route returns the notifiable's route, or nil when it has none, and
	// false when its type can't receive the channel...
	route    func(notifiable any) (any, bool)
	send     func(ctx context.Context, route, message any) error
	validate func(message any) error
	// encode stores a route and a message for a queued delivery, and
	// deliver sends what encode stored.
	encode  func(route, message any) ([]byte, error)
	deliver func(ctx context.Context, data []byte) error
	// connection and queue are where the channel's queued deliveries go
	// when the notification doesn't name others.
	connection, queue string
}

// stored is a queued delivery's route and message.
type stored[R, M any] struct {
	Route   R `json:"route"`
	Message M `json:"message"`
}

// NewChannel returns a channel named name, which sends messages of type M
// to routes of type R:
//
//	func NewChannel(client *http.Client) notification.Channel {
//		return notification.NewChannel("discord", Notifiable.DiscordWebhookURL, func(ctx context.Context, webhookURL string, message Message) error {
//			// Post the message to the webhook...
//		})
//	}
//
// N is what a notifiable implements to receive the channel, usually an
// interface of the package's own, such as discord.Notifiable. route returns
// where one notifiable receives the channel, and its zero value skips the
// channel for that notifiable. [Routes] gives the route of an on-demand
// notifiable instead.
//
// send delivers one message and returns once the provider accepts it. When
// M has a Validate() error method, each message is validated as the
// notification builds it, so a message the provider would refuse fails in
// the code that sends it and in its tests, before anything is sent.
//
// A queued notification stores each route and message as JSON, so R and M
// must encode to JSON and decode back, and name must stay the same while
// deliveries wait in the queue, since the worker finds the channel by it.
func NewChannel[N any, R comparable, M any](name string, route func(notifiable N) R, send func(ctx context.Context, route R, message M) error) Channel {
	var zero R

	return Channel{
		name:       name,
		message:    reflect.TypeFor[M](),
		notifiable: reflect.TypeFor[N](),
		route: func(notifiable any) (any, bool) {
			var r R
			switch to := notifiable.(type) {
			case Routes:
				value, ok := to[name]
				if !ok {
					return nil, true
				}
				if r, ok = value.(R); !ok {
					panic(fmt.Sprintf("notification: the %s route in notification.Routes is a %T, but the channel takes a %s", name, value, reflect.TypeFor[R]()))
				}
			case N:
				r = route(to)
			default:
				return nil, false
			}
			if r == zero {
				return nil, true
			}

			return r, true
		},
		send: func(ctx context.Context, r, message any) error {
			return send(ctx, r.(R), message.(M))
		},
		validate: func(message any) error {
			if v, ok := message.(interface{ Validate() error }); ok {
				return v.Validate()
			}

			return nil
		},
		encode: func(r, message any) ([]byte, error) {
			return json.Marshal(stored[R, M]{Route: r.(R), Message: message.(M)})
		},
		deliver: func(ctx context.Context, data []byte) error {
			var s stored[R, M]
			if err := json.Unmarshal(data, &s); err != nil {
				return fmt.Errorf("notification: the queued %s message doesn't decode: %w", name, err)
			}

			return send(ctx, s.Route, s.Message)
		},
	}
}

// Name returns the channel's name, such as "discord".
func (c Channel) Name() string {
	return c.name
}

// OnConnection returns a copy of the channel whose queued deliveries go to
// the queue connection named name, unless the notification names another
// with [Notifier.OnConnection], such as a connection that a package's own
// environment variable picks:
//
//	channel := discord.NewChannel(client).OnConnection(env.String("DISCORD_QUEUE_CONNECTION", ""))
//
// An empty name keeps the queue's default connection.
func (c Channel) OnConnection(name string) Channel {
	c.connection = name

	return c
}

// OnQueue returns a copy of the channel whose queued deliveries go to the
// queue named name, unless the notification names another with
// [Notifier.OnQueue]. An empty name keeps the connection's default queue.
func (c Channel) OnQueue(name string) Channel {
	c.queue = name

	return c
}

// routeOf returns the notifiable's route on the channel, or nil when it has
// none. It panics when the notifiable's type can't receive the channel,
// since the notification built a message it can never deliver.
func (c Channel) routeOf(notifiable any) any {
	route, ok := c.route(notifiable)
	if !ok {
		panic(fmt.Sprintf("notification: %T can't receive the %s channel: implement %s", notifiable, c.name, c.notifiable))
	}

	return route
}
