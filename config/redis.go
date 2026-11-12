package config

// Redis holds the Redis connections that the parts of an application using
// Redis, such as the queue's redis driver, reach by name.
type Redis struct {
	// Connections are the Redis connections by name. FromEnv gives default,
	// from REDIS_URL and REDIS_DB. Add your own:
	//
	//	cfg.Redis.Connections["queues"] = config.RedisConnection{URL: "redis://queues.internal:6379"}
	Connections map[string]RedisConnection
}

// A RedisConnection is a Redis server, and the database on it.
type RedisConnection struct {
	// URL is the server, such as redis://user:secret@redis.internal:6379,
	// rediss:// for TLS, or unix:///run/redis.sock.
	URL string
	// DB is the database number. A database in the URL, such as the 2 in
	// redis://redis.internal:6379/2, wins over it.
	DB int
}

func redisFromEnv(env *Env) Redis {
	return Redis{
		Connections: map[string]RedisConnection{
			"default": {URL: env.String("REDIS_URL", "redis://127.0.0.1:6379"), DB: env.Int("REDIS_DB", 0)},
		},
	}
}
