package config

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
)

// Broadcasting holds the settings of broadcasting, which publishes events
// to browsers over WebSockets.
type Broadcasting struct {
	// Connection names the connection that broadcasts publish through, from
	// BROADCAST_CONNECTION: reverb, log, discard, or another of
	// Connections. Without it, broadcasts are discarded.
	Connection string
	// Connections are the connections, by name. FromEnv defines reverb, from
	// the REVERB_ variables, log, and discard. Add one to publish through a
	// second server:
	//
	//	cfg.Broadcasting.Connections["pusher"] = config.BroadcastConnection{
	//		Driver: "reverb",
	//		AppID:  env.String("PUSHER_APP_ID", ""),
	//		Key:    env.String("PUSHER_APP_KEY", ""),
	//		Secret: env.String("PUSHER_APP_SECRET", ""),
	//		URL:    "https://api-mt1.pusher.com",
	//	}
	Connections map[string]BroadcastConnection
	// QueueConnection names the queue connection that queued broadcasts
	// go to, from BROADCAST_QUEUE_CONNECTION. Empty means the default
	// queue connection.
	QueueConnection string
	// Queue names the queue that queued broadcasts join, from
	// BROADCAST_QUEUE. Empty means the queue connection's default queue.
	Queue string
}

// BroadcastConnection holds the settings of one broadcast connection.
type BroadcastConnection struct {
	// Driver is how the connection publishes: reverb, to a server that
	// speaks the Pusher HTTP API; log, to the application's log; or
	// discard, nowhere.
	Driver string
	// AppID is the reverb driver's application ID, from REVERB_APP_ID.
	AppID string
	// Key is the reverb driver's application key, from REVERB_APP_KEY.
	Key string
	// Secret is the reverb driver's application secret, from
	// REVERB_APP_SECRET. Keep it on the server.
	Secret string
	// URL is the reverb driver's server, such as http://localhost:8080,
	// from REVERB_SCHEME, REVERB_HOST, and REVERB_PORT.
	URL string
	// Timeout is how long each request to the server may take. Zero means
	// ten seconds.
	Timeout time.Duration
}

func broadcastingFromEnv(env *Env) Broadcasting {
	host := env.String("REVERB_HOST", "localhost")
	port := Value(env, "REVERB_PORT", 8080, parsePort)
	scheme := Value(env, "REVERB_SCHEME", "http", parseScheme)

	return Broadcasting{
		Connection: strings.ToLower(env.String("BROADCAST_CONNECTION", "discard")),
		Connections: map[string]BroadcastConnection{
			"reverb": {
				Driver: "reverb",
				AppID:  env.String("REVERB_APP_ID", ""),
				Key:    env.String("REVERB_APP_KEY", ""),
				Secret: env.String("REVERB_APP_SECRET", ""),
				URL:    scheme + "://" + net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)),
			},
			"log":     {Driver: "log"},
			"discard": {Driver: "discard"},
		},
		QueueConnection: env.String("BROADCAST_QUEUE_CONNECTION", ""),
		Queue:           env.String("BROADCAST_QUEUE", ""),
	}
}

func parseScheme(value string) (string, error) {
	switch scheme := strings.ToLower(value); scheme {
	case "http", "https":
		return scheme, nil
	}

	return "", errors.New("isn't http or https")
}
