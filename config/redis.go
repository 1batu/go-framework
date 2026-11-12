package config

// Redis holds the Redis connections that the parts of an application using
// Redis reach by name: the application's own code, the cache's redis store,
// the redis session driver, and the queue's redis driver.
type Redis struct {
	// Connections are the Redis connections by name. FromEnv gives
	// default, from REDIS_URL and REDIS_DB, and cache, which the cache's
	// redis store uses, from REDIS_URL and REDIS_CACHE_DB. Add your own:
	//
	//	cfg.Redis.Connections["queues"] = config.RedisConnection{URL: "redis://queues.internal:6379"}
	Connections map[string]RedisConnection
}

// A RedisConnection is a Redis server, and the database on it.
type RedisConnection struct {
	// URL is the server, such as redis://user:secret@redis.internal:6379,
	// rediss:// for TLS, or unix:///run/redis.sock. Its query may set the
	// client's options, such as ?read_timeout=10s&pool_size=20.
	URL string
	// DB is the database number. A database in the URL, such as the 2 in
	// redis://redis.internal:6379/2, wins over it.
	DB int
}

func redisFromEnv(env *Env) Redis {
	url := env.String("REDIS_URL", "redis://127.0.0.1:6379")

	return Redis{
		Connections: map[string]RedisConnection{
			"default": {URL: url, DB: env.Int("REDIS_DB", 0)},
			"cache":   {URL: url, DB: env.Int("REDIS_CACHE_DB", 1)},
		},
	}
}
