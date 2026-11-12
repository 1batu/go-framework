package laravel

import (
	"fmt"
	"log/slog"

	"github.com/laravel/go-framework/broadcast"
	"github.com/laravel/go-framework/config"
)

// newBroadcaster returns the broadcaster config.Broadcasting describes. The
// default connection must work when the application starts. Another
// connection that can't fails each broadcast through it.
func newBroadcaster(cfg *config.Config, logger *slog.Logger, fake broadcast.Connection) (*broadcast.Broadcaster, error) {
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

	return &broadcast.Broadcaster{Default: settings.Connection, Connections: connections, Fake: fake}, nil
}
