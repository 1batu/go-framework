package laravel

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/laravel/go-framework/broadcast"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/queue"
)

// newBroadcaster returns the broadcaster config.Broadcasting describes. The
// default connection must work when the application starts. Another
// connection that can't fails each broadcast through it. Queued broadcasts
// go to the application's queue.
func newBroadcaster(cfg *config.Config, logger *slog.Logger, app *App, fake broadcast.Connection) (*broadcast.Broadcaster, error) {
	settings := cfg.Broadcasting
	connections := map[string]broadcast.Connection{}
	for name, connection := range settings.Connections {
		switch connection.Driver {
		case "reverb":
			connections[name] = &broadcast.Reverb{
				AppID:   connection.AppID,
				Key:     connection.Key,
				Secret:  connection.Secret,
				URL:     connection.URL,
				Timeout: connection.Timeout,
			}
		case "log":
			connections[name] = broadcast.Log{Logger: logger}
		case "discard":
			connections[name] = broadcast.Discard{}
		default:
			return nil, fmt.Errorf("laravel: the broadcast connection %s has the driver %q, which isn't one: use reverb, log, or discard", name, connection.Driver)
		}
	}

	def, ok := connections[settings.Connection]
	if !ok {
		return nil, fmt.Errorf("laravel: BROADCAST_CONNECTION is set to %q, which isn't a broadcast connection: use reverb, log, or discard, or add it to config.Broadcasting.Connections", settings.Connection)
	}
	if reverb, ok := def.(*broadcast.Reverb); ok {
		if err := reverb.Validate(); err != nil {
			return nil, fmt.Errorf("laravel: BROADCAST_CONNECTION is set to %s: %w", settings.Connection, err)
		}
	}

	return &broadcast.Broadcaster{
		Default:         settings.Connection,
		Connections:     connections,
		Fake:            fake,
		Enqueue:         app.queueBroadcast,
		QueueConnection: settings.QueueConnection,
		Queue:           settings.Queue,
	}, nil
}

// checkBroadcastQueue fails when BROADCAST_QUEUE_CONNECTION names a queue
// connection that the queue doesn't have.
func checkBroadcastQueue(cfg *config.Config, q *queue.Queue) error {
	name := cfg.Broadcasting.QueueConnection
	if name == "" || q == nil {
		return nil
	}
	if _, ok := q.QueueOf(name); !ok {
		return fmt.Errorf("laravel: BROADCAST_QUEUE_CONNECTION is set to %q, which isn't a queue connection, so broadcasts can't be queued: add it to config.Queue.Connections", name)
	}

	return nil
}

// queueBroadcast dispatches a job that publishes the message.
func (a *App) queueBroadcast(ctx context.Context, message broadcast.QueuedMessage) error {
	q := a.Queue()
	if message.QueueConnection != "" {
		q = q.Connection(message.QueueConnection)
	}
	if message.Queue != "" {
		q = q.OnQueue(message.Queue)
	}
	_, err := q.Dispatch(ctx, deliverBroadcast{Message: message.Message})

	return err
}

// deliverBroadcast is the job that publishes a queued broadcast. It holds
// the channels, name, payload, and socket that the dispatch prepared, so
// every try publishes the same message, with the worker's credentials.
type deliverBroadcast struct {
	Message broadcast.Message `json:"message"`
}

func (deliverBroadcast) JobName() string { return "laravel.broadcast.deliver" }

func (deliverBroadcast) JobOptions() queue.Options {
	return queue.Options{Tries: 3, Backoff: []time.Duration{time.Second, 5 * time.Second}}
}

func (j deliverBroadcast) Handle(ctx context.Context, app *App) error {
	return app.Broadcast().Publish(ctx, j.Message)
}
