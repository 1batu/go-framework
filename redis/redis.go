// Package redis holds an application's Redis connections, and the Redis
// stores of the cache and sessions, through [github.com/redis/go-redis/v9].
//
// [Connection] returns the client of one of the application's connections,
// from the context of a request, job, command, or test:
//
//	views, err := redis.Connection(r, "default").Incr(r, "post:42:views").Result()
//
// The client runs every Redis command, pipeline, Lua script, and
// subscription.
package redis

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"

	goredis "github.com/redis/go-redis/v9"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/scope"
)

// Client is a go-redis client, which runs every Redis command, so code that
// keeps one needn't import go-redis as well.
type Client = goredis.Client

// Nil is the error of a command whose key has no value, such as a GET of a
// missing key. Check for it with errors.Is.
const Nil = goredis.Nil

// Connections are an application's Redis connections: a client for each
// connection in config.Redis.Connections, made the first time it's asked
// for. A client connects on its first command, so an application that
// runs none opens no connection. Its methods are safe for concurrent use.
type Connections struct {
	servers map[string]config.RedisConnection

	mu      sync.Mutex
	clients map[string]*Client
}

// New returns the connections to the servers in cfg.
func New(cfg config.Redis) *Connections {
	return &Connections{servers: maps.Clone(cfg.Connections), clients: map[string]*Client{}}
}

// Client returns the client of the connection named name. Every call for a
// name returns the same client, which keeps a pool of connections that its
// callers share. It fails when there's no connection named name, or when
// the connection's URL is invalid.
func (c *Connections) Client(name string) (*Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if client, ok := c.clients[name]; ok {
		return client, nil
	}
	server, ok := c.servers[name]
	if !ok {
		return nil, fmt.Errorf("redis: there is no connection named %q in config.Redis.Connections, which has %s", name, strings.Join(slices.Sorted(maps.Keys(c.servers)), ", "))
	}
	options, err := clientOptions(server)
	if err != nil {
		return nil, fmt.Errorf("redis: the connection %s: %w", name, err)
	}
	client := goredis.NewClient(options)
	c.clients[name] = client

	return client, nil
}

// application is what package redis reads from the application that a
// context carries.
type application interface {
	Redis() *Connections
}

// Connection returns the client of the application's Redis connection
// named name, one of the connections in config.Redis.Connections, such as
// default:
//
//	views, err := redis.Connection(r, "default").Incr(r, "post:42:views").Result()
//
// Every call for a name returns the same client, which connects on its
// first command. It panics when there's no connection named name, or when
// the connection's URL is invalid.
func Connection(ctx context.Context, name string) *Client {
	client, err := scope.Get[application](ctx, "redis.Connection").Redis().Client(name)
	if err != nil {
		panic(err)
	}

	return client
}

// Close closes the clients, and their connections. A later Client makes a
// new one.
func (c *Connections) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var errs []error
	for _, client := range c.clients {
		errs = append(errs, client.Close())
	}
	clear(c.clients)

	return errors.Join(errs...)
}

// clientOptions reads the server's URL, with its DB unless the URL names a
// database. A context that ends stops a command, so a worker told to stop
// stops waiting for a job, and a request whose client left stops waiting
// for Redis.
func clientOptions(server config.RedisConnection) (*goredis.Options, error) {
	options, err := goredis.ParseURL(server.URL)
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
