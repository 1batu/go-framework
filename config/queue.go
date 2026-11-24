package config

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"time"
)

// Queue holds the queue's settings: its connections, and where failed jobs
// and batches are kept.
type Queue struct {
	// Default names the connection that jobs go to unless their dispatch
	// names another, from QUEUE_CONNECTION. FromEnv defaults it to database
	// when DATABASE_URL is set, and to sync otherwise.
	Default string
	// Connections are the queue connections by name. FromEnv gives
	// database, redis, sqs, sync, and discard, and cloud on Laravel Cloud with
	// managed queues. Add your own, or connections with the same driver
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
	// Driver keeps the connection's jobs: database, redis, sqs, cloud,
	// sync, or discard. A connection of the same name in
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
	// SQS holds the sqs and cloud drivers' settings.
	SQS SQS
	// Cloud holds the cloud driver's settings.
	Cloud Cloud
}

// SQS describes the Amazon SQS queues behind an sqs or cloud connection.
// Each queue name is an SQS queue, whose URL is Prefix, the name, and
// Suffix, or, without a Prefix, the URL SQS has for that name. A name that
// is a URL is used as it is.
type SQS struct {
	// Region is the AWS region, from AWS_DEFAULT_REGION. Empty means the region
	// the AWS SDKs find: AWS_REGION, the AWS profile's region, or the EC2
	// instance's region, and otherwise us-east-1.
	Region string
	// Prefix is the start of every queue's URL, up to the queue's name,
	// such as https://sqs.us-east-1.amazonaws.com/123456789012, from
	// SQS_PREFIX. Empty means each URL is looked up by the queue's name.
	Prefix string
	// Suffix is appended to every queue's name, before .fifo on a FIFO
	// queue, such as -production, from SQS_SUFFIX.
	Suffix string
	// Endpoint is another SQS endpoint, such as a local emulator's, from
	// AWS_ENDPOINT_URL_SQS. Empty means AWS's endpoint for the region.
	Endpoint string
	// Credentials sign requests. Empty keys mean the default AWS
	// credential chain, such as a role.
	Credentials AWSCredentials
	// Overflow keeps payloads too large for an SQS message in the
	// application's cache, from SQS_OVERFLOW_ENABLED. Without it,
	// dispatching such a job fails. The cloud connection takes it from
	// Laravel Cloud's queue settings, or from CLOUD_QUEUE_OVERFLOW_ENABLED.
	Overflow bool
	// OverflowAlways keeps every payload in the cache, not only those too
	// large for SQS.
	OverflowAlways bool
	// OverflowStore names the cache store that keeps the payloads, from
	// SQS_OVERFLOW_STORE, or CLOUD_QUEUE_OVERFLOW_STORE on the cloud
	// connection. Empty means the application's cache.
	OverflowStore string
}

// Cloud describes Laravel Cloud's agent and event socket, which a cloud
// connection reports to.
type Cloud struct {
	// Agent is the Unix socket of Laravel Cloud's agent, which hands out
	// the jobs of a worker for a single queue. Empty means the worker
	// receives its jobs from SQS.
	Agent string
	// Events is the socket that receives each job's progress and the jobs
	// that fail for good, such as unix:///tmp/cloud-init.sock or
	// tcp://127.0.0.1:9000, from LARAVEL_CLOUD_LOG_SOCKET.
	Events string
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

	queue := Queue{
		Default: env.String("QUEUE_CONNECTION", fallback),
		Connections: map[string]QueueConnection{
			"database": {
				Driver:     "database",
				Connection: env.String("DB_QUEUE_CONNECTION", ""),
				Table:      env.String("DB_QUEUE_TABLE", "jobs"),
				Queue:      env.String("DB_QUEUE", "default"),
			},
			"sqs": {Driver: "sqs", Queue: env.String("SQS_QUEUE", "default"), SQS: sqsFromEnv(env)},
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
	if managed := env.String("LARAVEL_CLOUD_MANAGED_QUEUES_CONFIG", ""); managed != "" {
		// The description holds credentials, so the problem doesn't quote it.
		cloud, err := cloudFromJSON(managed)
		if err != nil {
			env.record("LARAVEL_CLOUD_MANAGED_QUEUES_CONFIG", errors.New("config: LARAVEL_CLOUD_MANAGED_QUEUES_CONFIG isn't Laravel Cloud's JSON description of managed queues"))
		} else {
			cloud.Cloud.Events = env.String("LARAVEL_CLOUD_LOG_SOCKET", cloud.Cloud.Events)
			if !cloud.SQS.Overflow && env.Bool("CLOUD_QUEUE_OVERFLOW_ENABLED", false) {
				cloud.SQS.Overflow = true
				cloud.SQS.OverflowAlways = env.Bool("CLOUD_QUEUE_OVERFLOW_ALWAYS", false)
				cloud.SQS.OverflowStore = env.String("CLOUD_QUEUE_OVERFLOW_STORE", "")
			}
			queue.Connections["cloud"] = cloud
		}
	}

	return queue
}

func sqsFromEnv(env *Env) SQS {
	return SQS{
		Region:   env.String("AWS_DEFAULT_REGION", ""),
		Prefix:   env.String("SQS_PREFIX", ""),
		Suffix:   env.String("SQS_SUFFIX", ""),
		Endpoint: env.String("AWS_ENDPOINT_URL_SQS", ""),
		Credentials: AWSCredentials{
			AccessKeyID:     env.String("AWS_ACCESS_KEY_ID", ""),
			SecretAccessKey: env.String("AWS_SECRET_ACCESS_KEY", ""),
			SessionToken:    env.String("AWS_SESSION_TOKEN", ""),
		},
		Overflow:      env.Bool("SQS_OVERFLOW_ENABLED", false),
		OverflowStore: env.String("SQS_OVERFLOW_STORE", ""),
	}
}

// cloudFromJSON reads Laravel Cloud's description of an application's
// managed queues into the cloud connection.
func cloudFromJSON(managed string) (QueueConnection, error) {
	var described struct {
		Connection struct {
			Region   string `json:"region"`
			Prefix   string `json:"prefix"`
			Suffix   string `json:"suffix"`
			Queue    string `json:"queue"`
			Key      string `json:"key"`
			Secret   string `json:"secret"`
			Token    string `json:"token"`
			Overflow struct {
				Enabled bool   `json:"enabled"`
				Always  bool   `json:"always"`
				Store   string `json:"store"`
			} `json:"overflow"`
		} `json:"connection"`
		Agent struct {
			Enabled bool   `json:"enabled"`
			Socket  string `json:"socket"`
		} `json:"agent"`
	}
	if err := json.Unmarshal([]byte(managed), &described); err != nil {
		return QueueConnection{}, err
	}
	c := described.Connection
	cloud := QueueConnection{
		Driver: "cloud",
		Queue:  cmp.Or(c.Queue, "default"),
		SQS: SQS{
			Region:         cmp.Or(c.Region, "us-east-1"),
			Prefix:         c.Prefix,
			Suffix:         c.Suffix,
			Overflow:       c.Overflow.Enabled,
			OverflowAlways: c.Overflow.Enabled && c.Overflow.Always,
			OverflowStore:  c.Overflow.Store,
		},
		Cloud: Cloud{Events: "unix:///tmp/cloud-init.sock"},
	}
	if c.Key != "" && c.Secret != "" {
		cloud.SQS.Credentials = AWSCredentials{AccessKeyID: c.Key, SecretAccessKey: c.Secret, SessionToken: c.Token}
	}
	if described.Agent.Enabled {
		cloud.Cloud.Agent = cmp.Or(described.Agent.Socket, "/tmp/cloud-agent.sock")
	}

	return cloud, nil
}
