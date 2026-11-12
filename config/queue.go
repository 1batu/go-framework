package config

import "time"

// Queue holds the queue's settings: its connections, and where failed jobs
// and batches are kept.
type Queue struct {
	// Default names the connection that jobs go to unless their dispatch
	// names another, from QUEUE_CONNECTION. FromEnv defaults it to database
	// when DATABASE_URL is set, and to sync otherwise.
	Default string
	// Connections are the queue connections by name. FromEnv gives database,
	// sync, and discard. Add your own, or connections with the same driver
	// and other settings:
	//
	//	cfg.Queue.Connections["reports"] = config.QueueConnection{
	//		Driver: "database", Connection: "reporting", Table: "report_jobs", Queue: "reports",
	//	}
	Connections map[string]QueueConnection
	// Failed says where jobs that fail for good are kept.
	Failed FailedJobs
	// Batches says where job batches keep their progress.
	Batches JobBatches
}

// A QueueConnection is a backend that keeps jobs, and the queue its jobs
// join by default.
type QueueConnection struct {
	// Driver keeps the connection's jobs: database, redis, sync, or
	// discard. The redis driver needs redisqueue.Package in
	// laravel.Options.Packages. A connection of the same name in
	// laravel.Options.QueueConnections replaces this one, with a driver of
	// its own.
	Driver string
	// Connection names the database connection of the database driver in
	// [Database.Connections], where empty means the default database, or
	// the Redis connection of the redis driver in [Redis.Connections].
	Connection string
	// Table is the database driver's table.
	Table string
	// Queue is the queue that jobs join unless they name another.
	Queue string
	// BlockFor is how long a worker on the redis driver waits for a job to
	// be pushed when none is available, so it takes the job as soon as
	// it's pushed. Zero returns straight away, and the worker sleeps
	// between polls.
	BlockFor time.Duration
}

// FailedJobs says where jobs that fail for good are kept, so that
// queue:retry may run them again.
type FailedJobs struct {
	// Discard keeps no failed jobs.
	Discard bool
	// Connection names the database connection in [Database.Connections],
	// from DB_QUEUE_FAILED_CONNECTION. Empty means the default database.
	Connection string
	// Table is the table, from DB_QUEUE_FAILED_TABLE.
	Table string
}

// JobBatches says where job batches keep their progress.
type JobBatches struct {
	// Connection names the database connection in [Database.Connections].
	// Empty means the default database.
	Connection string
	// Table holds each batch, and JobsTable each of its jobs.
	Table, JobsTable string
}

func queueFromEnv(env *Env) Queue {
	fallback := "sync"
	if env.String("DATABASE_URL", "") != "" {
		fallback = "database"
	}

	return Queue{
		Default: env.String("QUEUE_CONNECTION", fallback),
		Connections: map[string]QueueConnection{
			"database": {
				Driver:     "database",
				Connection: env.String("DB_QUEUE_CONNECTION", ""),
				Table:      env.String("DB_QUEUE_TABLE", "jobs"),
				Queue:      env.String("DB_QUEUE", "default"),
			},
			"redis": {
				Driver:     "redis",
				Connection: env.String("REDIS_QUEUE_CONNECTION", "default"),
				Queue:      env.String("REDIS_QUEUE", "default"),
			},
			"sync":    {Driver: "sync", Queue: "default"},
			"discard": {Driver: "discard", Queue: "default"},
		},
		Failed: FailedJobs{
			Connection: env.String("DB_QUEUE_FAILED_CONNECTION", ""),
			Table:      env.String("DB_QUEUE_FAILED_TABLE", "failed_jobs"),
		},
		Batches: JobBatches{Table: "job_batches", JobsTable: "job_batch_jobs"},
	}
}
