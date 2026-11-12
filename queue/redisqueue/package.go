package redisqueue

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/redis/go-redis/v9"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/queue"
)

// Package adds a queue connection for each connection in
// config.Queue.Connections whose Driver is redis. Each one opens a client
// to the server in config.Redis.Connections that its Connection names,
// such as default, which REDIS_URL and REDIS_DB set.
type Package struct{}

func (Package) Register(app *laravel.Registrar) error {
	cfg := app.Config()
	var errs []error
	for name, c := range cfg.Queue.Connections {
		if c.Driver != "redis" {
			continue
		}
		server, ok := cfg.Redis.Connections[c.Connection]
		if !ok {
			errs = append(errs, fmt.Errorf("the queue connection %s uses the Redis connection %q, which isn't in config.Redis.Connections", name, c.Connection))
			continue
		}
		options, err := clientOptions(server)
		if err != nil {
			errs = append(errs, fmt.Errorf("the Redis connection %s: %w", c.Connection, err))
			continue
		}
		app.QueueConnection(name, queue.Connection{Driver: New(redis.NewClient(options), c.BlockFor), Queue: c.Queue})
	}

	return errors.Join(errs...)
}

// clientOptions reads the server's URL, with its DB unless the URL names a
// database. A context that ends stops a command, so a worker told to stop
// stops waiting for a job.
func clientOptions(server config.RedisConnection) (*redis.Options, error) {
	options, err := redis.ParseURL(server.URL)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(server.URL)
	if !u.Query().Has("db") && (u.Scheme == "unix" || strings.Trim(u.Path, "/") == "") {
		options.DB = server.DB
	}
	options.ContextTimeoutEnabled = true

	return options, nil
}
