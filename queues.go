package laravel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/queue/sqsqueue"
)

// newQueue builds the application's queue from config.Queue: a database
// connection keeps its jobs on its database connection, and failed jobs
// and batches go to the database. Options.QueueConnections and the
// packages' connections add their own.
func newQueue(cfg *config.Config, conn *db.DB, connections map[string]*db.DB, appCache *cache.Cache, logger *slog.Logger, app *App, jobs []any, packages map[string]queue.Connection, options Options) (*queue.Queue, error) {
	hasDB := options.DB != nil || cfg.Database.URL != ""
	database := func(variable, name string) (*db.DB, error) {
		if name == "" {
			return conn, nil
		}
		if named, ok := connections[name]; ok {
			return named, nil
		}

		return conn, fmt.Errorf("laravel: %s is set to %q, which isn't a connection in config.Database.Connections", variable, name)
	}

	sqsOptions := sqsqueue.Options{Cache: appCache, Logger: logger}
	var errs []error
	queueConnections := map[string]queue.Connection{}
	for name, c := range cfg.Queue.Connections {
		switch c.Driver {
		case "database":
			jobsDB, err := database(fmt.Sprintf("the %s queue connection's Connection", name), c.Connection)
			errs = append(errs, err)
			queueConnections[name] = queue.Connection{Driver: queue.NewDatabaseDriver(jobsDB, c.Table), Queue: c.Queue}
		case "sqs":
			queueConnections[name] = queue.Connection{Driver: sqsqueue.New(c.SQS, sqsOptions), Queue: c.Queue}
		case "cloud":
			queueConnections[name] = queue.Connection{Driver: sqsqueue.NewCloud(c.SQS, c.Cloud, sqsOptions), Queue: c.Queue}
		case "sync":
			queueConnections[name] = queue.Connection{Driver: queue.SyncDriver, Queue: c.Queue}
		case "discard":
			queueConnections[name] = queue.Connection{Driver: queue.DiscardDriver, Queue: c.Queue}
		default:
			if _, ok := options.QueueConnections[name]; ok {
				continue
			}
			if _, ok := packages[name]; ok {
				continue
			}
			if c.Driver == "redis" {
				missing := fmt.Errorf("laravel: the queue connection %s has the redis driver, which needs redisqueue.Package{} in Options.Packages", name)
				queueConnections[name] = queue.Connection{Driver: queue.Unavailable(missing), Queue: c.Queue}
				continue
			}
			errs = append(errs, fmt.Errorf("laravel: the queue connection %s has the driver %q, which isn't a queue driver: use database, sqs, sync, or discard, or set Options.QueueConnections[%q] to a driver of your own", name, c.Driver, name))
		}
	}
	maps.Copy(queueConnections, packages)
	maps.Copy(queueConnections, options.QueueConnections)

	if c, ok := cfg.Queue.Connections[cfg.Queue.Default]; ok && c.Driver == "database" && !hasDB {
		errs = append(errs, errors.New("laravel: QUEUE_CONNECTION is set to database, but the application has no database: set DATABASE_URL, or use QUEUE_CONNECTION=sync"))
	}

	queueCfg := queue.Config{
		Default:     cfg.Queue.Default,
		Connections: queueConnections,
		Testing:     cfg.App.Env == config.Testing,
		Jobs:        jobs,
		App:         app,
		Cache:       appCache,
		Fake:        options.QueueFake,
		Logger:      logger,
		// The worker's JobProcessed and JobFailed reach the application's
		// listeners. Nothing waits for them, so their error is logged.
		Events: func(ctx context.Context, e any) {
			if err := app.Events().Dispatch(ctx, e); err != nil {
				logger.ErrorContext(ctx, err.Error(), "event", fmt.Sprintf("%T", e))
			}
		},
	}
	if hasDB {
		if !cfg.Queue.Failed.Discard {
			failedDB, err := database("DB_QUEUE_FAILED_CONNECTION", cfg.Queue.Failed.Connection)
			errs = append(errs, err)
			queueCfg.Failed = queue.NewFailedJobs(failedDB, cfg.Queue.Failed.Table)
		}
		batchesDB, err := database("the job batches' Connection", cfg.Queue.Batches.Connection)
		errs = append(errs, err)
		queueCfg.Batches = queue.NewBatchStore(batchesDB, cfg.Queue.Batches.Table, cfg.Queue.Batches.JobsTable)
	}

	q, err := queue.New(queueCfg)
	if _, ok := queueConnections[cfg.Queue.Default]; ok {
		errs = append(errs, q.CheckConnection(cfg.Queue.Default))
	}

	return q, errors.Join(append(errs, err)...)
}

// checkQueueConnections fails when BROADCAST_QUEUE_CONNECTION or
// MAIL_QUEUE_CONNECTION names a queue connection that can't take jobs,
// such as one the queue doesn't have, or a redis connection without
// redisqueue.Package{}.
func checkQueueConnections(cfg *config.Config, q *queue.Queue) error {
	if q == nil {
		return nil
	}
	var errs []error
	for _, setting := range []struct{ name, connection, what string }{
		{"BROADCAST_QUEUE_CONNECTION", cfg.Broadcasting.QueueConnection, "broadcasts"},
		{"MAIL_QUEUE_CONNECTION", cfg.Mail.QueueConnection, "email"},
	} {
		if setting.connection == "" {
			continue
		}
		if err := q.CheckConnection(setting.connection); err != nil {
			errs = append(errs, fmt.Errorf("laravel: %s is set to %q, so %s can't be queued: %w", setting.name, setting.connection, setting.what, err))
		}
	}

	return errors.Join(errs...)
}
