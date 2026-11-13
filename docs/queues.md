# Queues

- [Introduction](#introduction)
    - [Connections and queues](#connections-and-queues)
- [Configuration](#configuration)
    - [Drivers](#drivers)
    - [The jobs table](#the-jobs-table)
    - [Redis](#redis)
    - [Amazon SQS](#amazon-sqs)
    - [Laravel Cloud](#laravel-cloud)
- [Creating jobs](#creating-jobs)
    - [Models in jobs](#models-in-jobs)
    - [Services in jobs](#services-in-jobs)
    - [Job names](#job-names)
    - [Debounced jobs](#debounced-jobs)
- [Dispatching jobs](#dispatching-jobs)
    - [Connections, queues, and delays](#connections-queues-and-delays)
    - [Running a job straight away](#running-a-job-straight-away)
    - [Dispatching jobs in bulk](#dispatching-jobs-in-bulk)
    - [Jobs and database transactions](#jobs-and-database-transactions)
- [Retries and timeouts](#job-options)
    - [Limiting errors](#limiting-errors)
- [Inside a job](#inside-a-job)
    - [Releasing, deleting, and failing](#releasing-deleting-and-failing)
    - [Handling failures](#handling-failures)
- [Job middleware](#job-middleware)
- [Job chains](#job-chains)
    - [Adding jobs to the chain](#adding-jobs-to-the-chain)
    - [Chain failures](#chain-failures)
- [Job batches](#job-batches)
    - [The batches tables](#the-batches-tables)
    - [Batch callbacks](#batch-callbacks)
    - [Chains and batches](#chains-and-batches)
    - [Adding jobs and cancelling batches](#adding-jobs-and-cancelling-batches)
    - [Inspecting batches](#inspecting-batches)
    - [Batch failures](#batch-failures)
    - [Pruning batches](#pruning-batches)
- [Running the worker](#running-the-worker)
    - [Worker options](#worker-options)
    - [Running workers in production](#running-workers-in-production)
    - [Restarting workers](#restarting-workers)
    - [Pausing queues](#pausing-queues)
    - [Counting jobs](#counting-jobs)
- [Failed jobs](#failed-jobs)
    - [Queue events](#queue-events)
- [Writing a driver](#writing-a-driver)
- [Testing](#testing)
    - [Faking the queue](#faking-the-queue)
    - [Testing a job](#testing-a-job)
    - [Testing chains and batches](#testing-chains-and-batches)
    - [Testing the worker](#testing-the-worker)

<a name="introduction"></a>
## Introduction

While building your web application, you may have work that takes too long to do while a user waits, such as transcoding an uploaded podcast or sending a batch of emails. Queues let you hand that work to a worker as a job, so your application responds right away and the worker does the work a moment later, in another process.

A job is a struct whose fields are the job's data, with a `Handle` method that does the work. Your handler dispatches the job with `r.Queue()`, and a worker that you start with `go run . queue:work` runs it. Laravel can keep queued jobs in your database, Redis, Amazon SQS, or Laravel Cloud's managed queues, and your jobs are the same code on each.

For quick work that you can afford to lose in a crash, [`r.Background`](context.md#background-work) runs it in the same process without a queue. Some features queue their work for you: [mail](mail.md#queueing-mail) and [notifications](notifications.md#queueing-notifications) send from a worker when you call `Queue` in place of `Send`, and a [queued listener](events.md#queued-listeners) runs an event's listener on the queue.

<a name="connections-and-queues"></a>
### Connections and queues

Before you dispatch a job, you need to know the difference between connections and queues. A connection is a backend that keeps jobs, such as your database or a Redis server. A queue is a named list of jobs on a connection, and a connection may have any number of them.

Every connection has a default queue, named `default`, and a job joins it unless you send the job to another queue. Separate queues let you prioritize work. For example, you may send urgent jobs to a `high` queue and have the worker run them first:

```shell
go run . queue:work --queue=high,default
```

<a name="configuration"></a>
## Configuration

`QUEUE_CONNECTION` in your `.env` file chooses the default connection. When `DATABASE_URL` is set, it defaults to `database`, so jobs go into a `jobs` table on your database. Without a database, it defaults to `sync`. These variables change the defaults:

| Variable | Sets | Default |
| --- | --- | --- |
| `QUEUE_CONNECTION` | The default connection | `database`, or `sync` without a database |
| `DB_QUEUE_CONNECTION`, `DB_QUEUE_TABLE`, `DB_QUEUE` | The `database` connection's [database connection](database.md), table, and default queue | The default database, `jobs`, and `default` |
| `DB_QUEUE_FAILED_CONNECTION`, `DB_QUEUE_FAILED_TABLE` | Where [failed jobs](#failed-jobs) are kept | The default database and `failed_jobs` |
| `REDIS_QUEUE_CONNECTION`, `REDIS_QUEUE` | The `redis` connection's [Redis connection](#redis) and default queue | `default` and `default` |
| `SQS_QUEUE` and the [SQS variables](#amazon-sqs) | The `sqs` connection's default queue and its SQS queues | `default` |

The connections live in `cfg.Queue.Connections`, in the configuration that `main` builds as [Your own settings](configuration.md#your-own-settings) shows. You may add your own, and several connections may use the same driver with different settings. This `reports` connection keeps its jobs in a `report_jobs` table on the `reporting` database connection:

```go
cfg.Queue.Connections["reports"] = config.QueueConnection{
	Driver:     "database",
	Connection: "reporting",
	Table:      "report_jobs",
	Queue:      "reports",
}
```

<a name="drivers"></a>
### Drivers

Each connection uses one of these drivers:

| Driver | Keeps jobs |
| --- | --- |
| `database` | In a [table](#the-jobs-table) on one of your database connections |
| `redis` | In [Redis](#redis) |
| `sqs` | In [Amazon SQS](#amazon-sqs) queues |
| `cloud` | In [Laravel Cloud](#laravel-cloud)'s managed queues, which Laravel Cloud configures |
| `sync` | Nowhere. Each job runs as soon as you dispatch it, in the same process, and the dispatch returns its error |
| `discard` | Nowhere. The driver discards each job |

The `sync` connection is handy in local development when you don't want to run a worker, and tests use it by default. To turn queued work off, set `QUEUE_CONNECTION=discard`.

<a name="the-jobs-table"></a>
<a name="the-failed-jobs-table"></a>
### The jobs table

The `database` driver keeps jobs in a `jobs` table, and moves the jobs that [fail for good](#failed-jobs) to a `failed_jobs` table, so you can retry them later. The skeleton's `create_jobs_table` migration creates both tables, so run your migrations before you dispatch jobs:

```shell
go run . migrate
```

If you change `DB_QUEUE_TABLE` or `DB_QUEUE_FAILED_TABLE`, change the table names in that migration too. If you'd rather not keep failed jobs at all, set `cfg.Queue.Failed.Discard = true`.

<a name="redis"></a>
### Redis

When your workers take thousands of jobs a minute, or you'd rather not have them poll your database, you may keep jobs in Redis. Set `QUEUE_CONNECTION=redis`.

The `redis` connection uses the `default` [Redis connection](redis.md#connections), which `REDIS_URL` and `REDIS_DB` set. It defaults to `redis://127.0.0.1:6379` and database 0.

To keep jobs on another Redis server, add a Redis connection in `cfg.Redis.Connections` and set `REDIS_QUEUE_CONNECTION` to its name:

```go
cfg.Redis.Connections["queues"] = config.RedisConnection{URL: env.String("REDIS_QUEUES_URL", "redis://queues.internal:6379")}
```

Laravel doesn't prefix the queue's keys, so applications that share a Redis server need different databases. Failed jobs and [batches](#job-batches) still go to your database, so keep the [jobs table migration](#the-jobs-table) if you use them.

<a name="blocking"></a>
#### Blocking

By default, a worker that finds no job waits for `--sleep` seconds before it checks again. With `BlockFor`, the worker instead waits on Redis for up to that long, and takes a job the moment it's pushed:

```go
redisQueue := cfg.Queue.Connections["redis"]
redisQueue.BlockFor = 5 * time.Second
cfg.Queue.Connections["redis"] = redisQueue
```

<a name="amazon-sqs"></a>
### Amazon SQS

If your application runs on AWS, you may keep jobs in [Amazon SQS](https://aws.amazon.com/sqs/) queues, so you have no queue server to run. Set `QUEUE_CONNECTION=sqs`. The `sqs` connection reads these variables:

| Variable | Sets | Default |
| --- | --- | --- |
| `AWS_DEFAULT_REGION` | The AWS region | The [region AWS finds](filesystem.md#aws-credentials), such as `AWS_REGION` |
| `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN` | An access key | The [default credential chain](filesystem.md#aws-credentials), such as the server's IAM role |
| `SQS_PREFIX` | The start of every queue's URL, such as `https://sqs.us-east-1.amazonaws.com/123456789012` | Look each queue's URL up by its name |
| `SQS_SUFFIX` | Appended to every queue's name, such as `-production` | None |
| `SQS_QUEUE` | The connection's default queue | `default` |
| `AWS_ENDPOINT_URL_SQS` | Another SQS endpoint, such as a local emulator's | AWS's endpoint for the region |
| `SQS_OVERFLOW_ENABLED` | Whether [payloads too large for SQS](#large-payloads) go into your cache | Off |

Each queue name is an SQS queue. With the prefix and suffix above, the queue `emails` is `https://sqs.us-east-1.amazonaws.com/123456789012/emails-production`. Laravel doesn't create SQS queues, so create them in AWS first. To have an idle worker wait for jobs on a long poll, set each queue's receive message wait time in AWS, up to 20 seconds.

Failed jobs from SQS go to the [`failed_jobs` table](#the-jobs-table), so keep that migration unless you discard failed jobs.

<a name="fifo-queues"></a>
#### FIFO queues

A queue whose name ends in `.fifo` is an SQS FIFO queue, which runs each message group's jobs one at a time, in the order you dispatched them. A suffix goes before `.fifo`, so `orders.fifo` becomes `orders-production.fifo`. Choose a job's group with `OnGroup`, or every job shares one group. This handler ships an order, and keeps each customer's orders in order:

```go
func Ship(r *web.Request) *web.Response {
	order, err := model.FromRoute[models.Order](r, "order")
	if err != nil {
		return web.Fail(err)
	}

	_, err = r.Queue().
		OnQueue("orders.fifo").
		OnGroup(fmt.Sprintf("customer-%d", order.CustomerID)).
		Dispatch(r.Context(), jobs.ShipOrder{OrderID: order.ID})
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

A FIFO queue drops a job whose deduplication ID matches another job's from the last five minutes. Each job gets a unique ID by default, so to keep a job from running twice, give it one with `DeduplicationID`:

```go
_, err := r.Queue().
	OnQueue("orders.fifo").
	DeduplicationID(fmt.Sprintf("ship-order-%d", order.ID)).
	Dispatch(r.Context(), jobs.ShipOrder{OrderID: order.ID})
```

A FIFO queue can't delay a job, so dispatch delayed jobs to a standard queue. Other drivers ignore the group and the deduplication ID.

<a name="large-payloads"></a>
#### Large payloads

An SQS message holds at most 1 MiB, and dispatching a larger job fails. To dispatch larger jobs, set `SQS_OVERFLOW_ENABLED=true`, and a payload too large for SQS goes into your application's [cache](cache.md) instead. Use a cache store that every process shares, such as `database`.

<a name="laravel-cloud"></a>
### Laravel Cloud

On [Laravel Cloud](https://cloud.laravel.com), an application with managed queues gets a `cloud` connection with no configuration. Set `QUEUE_CONNECTION=cloud` to use it for every job.

Managed queues are SQS queues, so they work as the [`sqs` driver](#amazon-sqs) describes, including [FIFO queues](#fifo-queues) and [large payloads](#large-payloads). The Laravel Cloud dashboard shows each job's progress, and keeps the jobs that fail for good instead of your `failed_jobs` table, so you retry and delete those jobs from the dashboard.

<a name="creating-jobs"></a>
## Creating jobs

A job is a struct with a method `Handle(ctx context.Context, app *laravel.App) error`. Put your jobs in the skeleton's `jobs` package, and list a value of each job type in `jobs.All`, so a worker can find a job's type when it runs. `make:job` writes a new job and adds it to the list:

```shell
go run . make:job ProcessPodcast
```

The examples on this page come from a podcast publishing app, which needs to process each uploaded podcast before it's published. This job does that work for a `models.Podcast`:

```go
// jobs/process_podcast.go
package jobs

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/model"

	"app/models"
)

type ProcessPodcast struct {
	PodcastID int64
}

func (j ProcessPodcast) Handle(ctx context.Context, app *laravel.App) error {
	podcast, err := model.Find[models.Podcast](ctx, app.DB(), j.PodcastID)
	if err != nil {
		return err
	}

	// Process the uploaded podcast...
	_ = podcast

	return nil
}
```

Then list it:

```go
// jobs/jobs.go
package jobs

var All = []any{
	ProcessPodcast{},
}
```

The queue stores the job's exported fields as JSON until a worker runs it, so a job carries plain data and [models](#models-in-jobs), not database connections or open files. Here, the job carries the podcast's ID and reads the podcast when it runs, so it sees the row as it is then, not as it was when you dispatched the job. A `json` tag renames a field, and `json:"-"` leaves one out.

`Handle` receives the `*laravel.App`, so it reaches the database, the cache, the queue, and your configuration as a command does.

<a name="models-in-jobs"></a>
### Models in jobs

A job's fields may hold [models](models.md). Tag a model field `queue:"model"`, and the queue stores only the model's ID. Before `Handle` runs, the worker reads the row again, so the job sees the row as it is then, not as it was when you dispatched the job:

```go
// jobs/send_welcome_email.go
package jobs

import (
	"context"

	laravel "github.com/laravel/go-framework"

	"app/models"
)

type SendWelcomeEmail struct {
	User models.User `queue:"model"`
}

func (j SendWelcomeEmail) Handle(ctx context.Context, app *laravel.App) error {
	// Send the welcome email to j.User.Email...

	return nil
}
```

Dispatch the job with a model you've saved, as in `jobs.SendWelcomeEmail{User: user}`. A model without an ID fails the dispatch. A `*models.User` field works the same way and may be nil, and a `[]models.User` field stores each user's ID. The worker reads the models without their relationships, so load the ones `Handle` needs, as in `model.Load(ctx, app.DB(), &j.User, "posts")`.

The worker reads the rows from the writer of your default database, so it finds a row you've just created even when you use [read replicas](database.md#read-and-write-connections). For a model that lives in [another database](database.md#using-more-than-one-database), name the connection in the tag. A connection that isn't in `config.Database.Connections` stops the application from starting:

```go
type SummarizeRegion struct {
	Region models.Region `queue:"model,connection=reporting"`
}
```

If a model's row is gone by the time the job runs, the job fails for good with a `*queue.MissingModelsError`, because a retry can't bring the row back, and its `Failed` method doesn't run. A slice field instead leaves out the models whose rows are gone, and the job runs with the rest. When a missing row means the work no longer matters, such as a welcome email for a user who has already deleted their account, set the `DeleteWhenMissingModels` option to delete the job instead:

```go
func (SendWelcomeEmail) JobOptions() queue.Options {
	return queue.Options{DeleteWhenMissingModels: true}
}
```

A [queued listener](events.md#queued-listeners)'s job holds models the same way, so a listener of `model.Created[models.User]` may put `e.Model` in a `queue:"model"` field.

<a name="services-in-jobs"></a>
### Services in jobs

A job's fields hold data and models, so a job that needs a service of your own, such as a payment provider's client, can't carry it. It reaches your application's [services](structure.md#the-services-directory) from `app` instead, with `services.From`:

```go
// jobs/charge_invoice.go
package jobs

import (
	"context"

	laravel "github.com/laravel/go-framework"

	"app/services"
)

type ChargeInvoice struct {
	InvoiceID int64
}

func (j ChargeInvoice) Handle(ctx context.Context, app *laravel.App) error {
	return services.From(app).Billing.Charge(ctx, j.InvoiceID)
}
```

The worker and the `sync` connection run the job with the application that dispatched it, so a test that passes [services with fakes in them](#testing-a-job) to `bootstrap.Options` gives its jobs those fakes. A job's `Failed` and `Middleware` methods, and a batch's callbacks, reach the services from `app` too.

<a name="job-names"></a>
### Job names

The queue stores each job under a name, and finds the job's type by that name when it runs. The name defaults to the type's package path and name, such as `app/jobs.ProcessPodcast`, so if you move or rename the type, the jobs already on the queue have no type to run. To keep a job's name stable, give it a `JobName` method:

```go
func (ProcessPodcast) JobName() string { return "podcasts.process" }
```

Jobs already on the queue keep the fields you dispatched them with. A field you add reads as its zero value from those jobs, so make the zero value mean what the old jobs meant. A model field you add needs a pointer or a slice, which reads as nil or empty from those jobs.

<a name="debounced-jobs"></a>
### Debounced jobs

Sometimes only the latest of many quick dispatches needs to run. For example, a post that's edited three times in a few seconds needs its search index updated once, not three times. Give the job a `DebounceFor` option, and a `DebounceID` method that says which dispatches replace each other:

```go
type UpdateSearchIndex struct {
	PostID int64
}

func (UpdateSearchIndex) JobOptions() queue.Options {
	return queue.Options{DebounceFor: 30 * time.Second}
}

func (j UpdateSearchIndex) DebounceID() string {
	return strconv.FormatInt(j.PostID, 10)
}

func (j UpdateSearchIndex) Handle(ctx context.Context, app *laravel.App) error {
	// Update the post's search index...

	return nil
}
```

Each dispatch waits 30 seconds before it may run. When a dispatch's turn comes, the worker removes it without running it if a later dispatch for the same post is waiting. Without `DebounceID`, every dispatch of the job replaces the ones before it.

A post that's edited all day would never have its index updated, because each edit replaces the waiting dispatch. To cap the wait, add `MaxWait: 2 * time.Minute`. Once the oldest waiting dispatch is 2 minutes old, the next dispatch runs without waiting.

The queue records each debounce ID's latest dispatch in your [cache](cache.md), so use a store that every process shares, such as `database`. The `sync` connection runs every dispatch straight away, so it doesn't debounce.

<a name="dispatching-jobs"></a>
## Dispatching jobs

Once you've written a job, dispatch it from the code that has the work to hand off. `r.Queue().Dispatch` pushes the job to the default connection. This handler creates a podcast, then queues it for processing:

```go
package podcasts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/jobs"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	podcast := models.Podcast{Title: r.String("title")}
	if err := model.Create(r.Context(), r.DB(), &podcast); err != nil {
		return web.Fail(err)
	}

	if _, err := r.Queue().Dispatch(r.Context(), jobs.ProcessPodcast{PodcastID: podcast.ID}); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/podcasts")
}
```

`Dispatch` returns the job's `queue.JobID`, the same ID that the [failed jobs](#failed-jobs) commands show. You may dispatch jobs from handlers, commands, and other jobs. Outside a request, use `app.Queue()`.

<a name="connections-queues-and-delays"></a>
### Connections, queues, and delays

You may choose a job's connection and queue, and delay it. Each method returns a copy of the queue, so chain them before `Dispatch`:

```go
_, err := r.Queue().
	Connection("reports").
	OnQueue("podcasts").
	Delay(10*time.Minute).
	Dispatch(r.Context(), jobs.ProcessPodcast{PodcastID: podcast.ID})
```

The `sync` connection runs jobs straight away, whatever their delay. To send every dispatch of a job to one queue, give the job a [`Queue` option](#job-options) instead, which `OnQueue` overrides. `Connection` panics on a name that isn't in `cfg.Queue.Connections`.

<a name="running-a-job-straight-away"></a>
### Running a job straight away

To run a job now, in the current process, call `DispatchSync`:

```go
err := r.Queue().DispatchSync(r.Context(), jobs.ProcessPodcast{PodcastID: podcast.ID})
```

The job runs as a worker would run it, through its middleware, and `DispatchSync` returns its error.

<a name="dispatching-jobs-in-bulk"></a>
### Dispatching jobs in bulk

To dispatch many jobs at once, pass them to `Bulk`, which pushes them in as few writes as it can rather than one for each job. This dispatches a job for each of a podcast's subscribers:

```go
var subscriberIDs []int64
err := r.DB().Table("subscribers").Where("podcast_id", "=", podcast.ID).Pluck(r.Context(), "id", &subscriberIDs)
if err != nil {
	return web.Fail(err)
}

notify := make([]any, len(subscriberIDs))
for i, id := range subscriberIDs {
	notify[i] = jobs.NotifySubscriber{PodcastID: podcast.ID, SubscriberID: id}
}

if _, err := r.Queue().OnQueue("notifications").Bulk(r.Context(), notify...); err != nil {
	return web.Fail(err)
}
```

`Bulk` returns the jobs' IDs in order. To track the jobs together, or to run code once they've all finished, use a [batch](#job-batches).

<a name="jobs-and-database-transactions"></a>
### Jobs and database transactions

A worker may run a job before the transaction that dispatched it commits, or after it rolls back. Then the job finds no podcast, or processes one that doesn't exist. Inside a [transaction](database.md#transactions), dispatch through `r.Queue().In(tx)`, and the queue pushes the job once the outermost transaction commits, and drops it on a rollback:

```go
err := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
	podcast := models.Podcast{Title: r.String("title")}
	if err := model.Create(r.Context(), tx, &podcast); err != nil {
		return err
	}

	_, err := r.Queue().In(tx).Dispatch(r.Context(), jobs.ProcessPodcast{PodcastID: podcast.ID})

	return err
})
```

`Bulk`, [chains](#job-chains), and [batches](#job-batches) wait for the commit too, but `DispatchSync` runs the job straight away, inside the transaction, and reads its [models](#models-in-jobs) through the transaction. When the push fails after the commit, `Transaction` returns the error in a `*db.AfterCommitError`, and the data stays committed, as for [work after the commit](database.md#after-commit-work). Outside a transaction, `In` dispatches straight away, so code that takes a `*db.DB` may always dispatch through it.

<a name="job-options"></a>
## Retries and timeouts

A job that fails, by returning an error or panicking, runs only once by default. A `JobOptions` method lets it try again, and limits how long it runs:

```go
func (ProcessPodcast) JobOptions() queue.Options {
	return queue.Options{
		Queue:   "podcasts",
		Tries:   3,
		Backoff: []time.Duration{10 * time.Second, time.Minute},
		Timeout: 2 * time.Minute,
	}
}
```

With these options, a job that keeps failing waits 10 seconds before its second run and a minute before its third, then fails for good. Each retry takes the next wait in `Backoff`, and the last one repeats.

| Option | Meaning | Default |
| --- | --- | --- |
| `Queue` | The queue the job joins, unless its dispatch names another | The connection's queue |
| `Tries` | How many times the job may run, releases included | `1` |
| `Backoff` | How long to wait before each retry | No wait |
| `Timeout` | How long one run may take | 60 seconds |
| `RetryFor` | How long after its dispatch the job may keep running again. Replaces `Tries` | No limit |
| `MaxErrors` | How many runs may fail. See [Limiting errors](#limiting-errors) | No limit besides `Tries` |
| `DebounceFor`, `MaxWait` | See [Debounced jobs](#debounced-jobs) | Not debounced |

A timeout ends the run's context and fails the run. Go can't stop a goroutine from outside, so pass `ctx` to the queries and requests your job makes, and they stop when it ends.

When a job fails for good, the worker moves it to the [failed jobs table](#failed-jobs), runs its [`Failed` method](#handling-failures), and logs the error.

<a name="limiting-errors"></a>
### Limiting errors

A job that [releases itself](#releasing-deleting-and-failing) often, such as one waiting on a rate limit, needs many runs, but should still give up if it keeps failing. Give it a `RetryFor`, so it may release itself for as long as that allows, and a `MaxErrors`, so it fails for good after that many errors:

```go
func (SyncContacts) JobOptions() queue.Options {
	return queue.Options{RetryFor: time.Hour, MaxErrors: 3}
}
```

The worker counts each job's errors in your [cache](cache.md), so use a store that all your workers share, such as `database`.

<a name="inside-a-job"></a>
## Inside a job

`queue.AttemptOf(ctx)` describes the current run. `Number()` counts the runs, starting at 1, and `ID()` is the ID that the dispatch returned:

```go
func (j ProcessPodcast) Handle(ctx context.Context, app *laravel.App) error {
	attempt := queue.AttemptOf(ctx)
	slog.InfoContext(ctx, "processing podcast", "id", attempt.ID(), "run", attempt.Number())

	// ...

	return nil
}
```

`Name()`, `Connection()`, and `Queue()` say which job is running and where it came from.

<a name="releasing-deleting-and-failing"></a>
### Releasing, deleting, and failing

A job may also decide what happens to it next, by returning one of the queue's errors. This job removes itself if its podcast was deleted, and puts itself back on the queue while the podcast's audio is still uploading:

```go
func (ProcessPodcast) JobOptions() queue.Options {
	return queue.Options{RetryFor: time.Hour}
}

func (j ProcessPodcast) Handle(ctx context.Context, app *laravel.App) error {
	podcast, err := model.Find[models.Podcast](ctx, app.DB(), j.PodcastID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return queue.Delete()
	case err != nil:
		return err
	case !podcast.Uploaded:
		return queue.Release(30 * time.Second)
	}

	// Process the uploaded podcast...

	return nil
}
```

- `queue.Release(delay)` puts the job back on its queue, to run again once the delay passes. The next run counts toward the job's `Tries`, so a job that releases itself often needs a `RetryFor` instead, as [Limiting errors](#limiting-errors) shows.
- `queue.Delete()` removes the job without running it again.
- `queue.Fail(err)` fails the job for good with `err`, without retrying it.

Any other error fails the run, and the worker retries the job if its options allow.

<a name="handling-failures"></a>
### Handling failures

When a job fails for good, you may want to tell the user or undo work the job had started. To do that, add a `Failed` method next to `Handle`. It receives the error. This job records the error on its podcast, so the app can show the podcast's owner what went wrong:

```go
func (j ProcessPodcast) Failed(ctx context.Context, app *laravel.App, err error) error {
	_, updateErr := app.DB().Table("podcasts").Where("id", "=", j.PodcastID).
		Update(ctx, db.Values{"failure": err.Error()})

	return updateErr
}
```

`Failed` receives a fresh copy of the job, read back from its stored data, so changes that `Handle` made to its own copy are gone. Its own error is logged.

<a name="job-middleware"></a>
## Job middleware

Some checks belong to many jobs, such as staying within your mail provider's sending limit, or skipping work for a user who never verified their email address. Rather than repeat the check in each `Handle`, you may write it once as job middleware, which wraps code around a job's `Handle`.

A `queue.Middleware` is a function that takes the run's context and `next`, the rest of the job. This middleware keeps the jobs that send mail to 14 a second, across every worker, by [rate limiting](rate-limiting.md#outside-a-request) them. A job over the limit goes back on the queue until the limit allows it:

```go
// jobs/middleware.go
package jobs

import (
	"context"
	"errors"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/rate"
)

func MailRateLimit(app *laravel.App) queue.Middleware {
	return func(ctx context.Context, next func(ctx context.Context) error) error {
		_, err := rate.Attempt(ctx, app.Cache(), "mail", rate.PerSecond(14))
		if tooMany, ok := errors.AsType[*rate.TooManyAttempts](err); ok {
			return queue.Release(tooMany.RetryAfter)
		}
		if err != nil {
			return err
		}

		return next(ctx)
	}
}
```

To give a job middleware, add a `Middleware` method that lists it. The middleware run in the order you list them, the first outermost, and the job's `Timeout` covers them with `Handle`:

```go
type SendNewsletter struct {
	UserID int64
}

func (SendNewsletter) Middleware(app *laravel.App) []queue.Middleware {
	return []queue.Middleware{SkipUnverifiedUsers, MailRateLimit(app)}
}
```

`Middleware` receives the application, as `Handle` does, so pass it to the middleware that need it. A middleware may also return `queue.Delete()` or `queue.Fail(err)` instead of calling `next`, and it may handle the error that `next` returns, such as by releasing the job instead of failing it.

<a name="job-chains"></a>
## Job chains

A chain is a list of jobs that run one after another. Each job is dispatched only after the one before it succeeds, so if one fails, the rest don't run. Pass the jobs to `Chain`, in order, and dispatch it:

```go
func Publish(r *web.Request) *web.Response {
	podcast, err := r.PathInt("podcast")
	if err != nil {
		return web.Fail(err)
	}
	id := int64(podcast)

	_, err = r.Queue().Chain(
		jobs.ProcessPodcast{PodcastID: id},
		jobs.OptimizePodcast{PodcastID: id},
		jobs.ReleasePodcast{PodcastID: id},
	).Dispatch(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`Then` adds jobs to the end, so you may build a chain in steps when you only know its jobs at runtime. Each job keeps its own [options](#job-options), so it's retried on its own before the chain continues. The queue's `Connection` and `OnQueue` apply to every job in the chain, and its `Delay` to the first.

Make each job in a chain safe to run twice. If a job succeeds but the worker can't dispatch the next one, the worker retries the job.

<a name="adding-jobs-to-the-chain"></a>
### Adding jobs to the chain

A running job may add jobs to its chain through its attempt. `PrependToChain` runs jobs next, and `AppendToChain` runs jobs at the end of the chain:

```go
func (j ProcessPodcast) Handle(ctx context.Context, app *laravel.App) error {
	// ...

	attempt := queue.AttemptOf(ctx)
	attempt.PrependToChain(TranscribePodcast{PodcastID: j.PodcastID})
	attempt.AppendToChain(NotifyHosts{PodcastID: j.PodcastID})

	return nil
}
```

The added jobs join the chain only if the job succeeds or deletes itself. A job that isn't in a chain may add jobs too, and they start a new chain.

<a name="callbacks"></a>
<a name="chain-failures"></a>
### Chain failures

When a job in a chain fails for good, the rest of the chain doesn't run. To respond, pass a callback to the chain's `Catch`. A callback is a struct, like a job, because the chain stores it until it's needed, and it has a `Catch` method. List it in `jobs.All` with your jobs:

```go
type PodcastFailed struct {
	PodcastID int64
}

func (c PodcastFailed) Catch(ctx context.Context, app *laravel.App, batch *queue.Batch, err error) error {
	_, updateErr := app.DB().Table("podcasts").Where("id", "=", c.PodcastID).
		Update(ctx, db.Values{"failure": err.Error()})

	return updateErr
}
```

```go
_, err := r.Queue().Chain(jobs.ProcessPodcast{PodcastID: id}, jobs.OptimizePodcast{PodcastID: id}).
	Catch(jobs.PodcastFailed{PodcastID: id}).
	Dispatch(r.Context())
```

A chain's callback receives a nil batch. The worker calls it once and logs its error without retrying it, so for work that must happen, or that takes a while, dispatch a job from the callback.

If you [retry the failed job](#failed-jobs) and the retry succeeds, the chain continues after it.

<a name="job-batches"></a>
## Job batches

Say a user uploads a CSV file of 300 contacts. You may split the import into jobs of 100 rows each, run them in parallel, and mark the import as complete once they've all run. A batch is a group of jobs like these, which run in parallel on your workers and which you track as one. When the batch's jobs have run, the worker calls the callbacks you gave the batch.

Pass the jobs to `Batch` and dispatch it. This handler starts the import, where `ImportCsv` is a job that imports a range of rows:

```go
func Start(r *web.Request) *web.Response {
	id, err := r.PathInt("import")
	if err != nil {
		return web.Fail(err)
	}
	importID := int64(id)

	batchID, err := r.Queue().Batch(
		jobs.ImportCsv{ImportID: importID, From: 1, To: 100},
		jobs.ImportCsv{ImportID: importID, From: 101, To: 200},
		jobs.ImportCsv{ImportID: importID, From: 201, To: 300},
	).
		Name("Import CSV").
		Then(jobs.ImportFinished{ImportID: importID}).
		Catch(jobs.ImportFinished{ImportID: importID}).
		Dispatch(r.Context())
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(fmt.Sprintf("/imports/%d/batches/%s", importID, batchID))
}
```

`Dispatch` stores the batch, dispatches every job, and returns the batch's `queue.BatchID`, which you may use to [check its progress](#inspecting-batches). The jobs may finish in any order. The queue's `Connection` and `OnQueue` apply to every job.

<a name="the-batches-tables"></a>
### The batches tables

Batches keep their progress in two tables on your default database, which the skeleton doesn't create. Before you dispatch a batch, run `go run . make:migration create_job_batches_tables`, which writes the [migration](migrations.md) and lists it in `migrations.All`, then fill it in to create both tables:

```go
// database/migrations/2026_11_12_000000_create_job_batches_tables.go
package migrations

import (
	"context"

	"github.com/laravel/go-framework/db"
)

func createJobBatchesTables(ctx context.Context, tx *db.DB) error {
	err := tx.Schema().Create(ctx, "job_batches", func(table *db.Blueprint) {
		table.String("id").Length(36).Primary()
		table.String("name").Nullable()
		table.Integer("total_jobs")
		table.Integer("pending_jobs")
		table.Integer("failed_jobs")
		table.LongText("options")
		table.BigInteger("created_at")
		table.BigInteger("cancelled_at").Nullable()
		table.BigInteger("finished_at").Nullable()
	})
	if err != nil {
		return err
	}

	return tx.Schema().Create(ctx, "job_batch_jobs", func(table *db.Blueprint) {
		table.String("batch_id").Length(36)
		table.String("job_id").Length(36)
		table.String("status").Length(16)
		table.Primary("batch_id", "job_id")
	})
}
```

<a name="batch-callbacks"></a>
### Batch callbacks

A batch takes [callbacks](#chain-failures) for three points. The worker calls each callback's method of the same name:

| Method | The worker calls it |
| --- | --- |
| `Then(ctx, app, batch *queue.Batch) error` | When every job has succeeded |
| `Catch(ctx, app, batch *queue.Batch, err error) error` | When the first job fails for good |
| `Finally(ctx, app, batch *queue.Batch) error` | When every job has run, whether it succeeded, failed, or was skipped |

This callback marks the app's import as complete, or records why it failed:

```go
type ImportFinished struct {
	ImportID int64
}

func (c ImportFinished) Then(ctx context.Context, app *laravel.App, batch *queue.Batch) error {
	_, err := app.DB().Table("imports").Where("id", "=", c.ImportID).Update(ctx, db.Values{"completed": true})

	return err
}

func (c ImportFinished) Catch(ctx context.Context, app *laravel.App, batch *queue.Batch, err error) error {
	_, updateErr := app.DB().Table("imports").Where("id", "=", c.ImportID).Update(ctx, db.Values{"failure": err.Error()})

	return updateErr
}
```

The batch shows its counts as they are when the worker calls the callback. You may call `Then`, `Catch`, and `Finally` more than once to add more callbacks.

<a name="chains-and-batches"></a>
### Chains and batches

A batch may hold [chains](#job-chains). Each chain's jobs run one after another, in parallel with the batch's other jobs:

```go
q := r.Queue()
_, err := q.Batch(
	q.Chain(jobs.ReleasePodcast{PodcastID: 1}, jobs.SendReleaseNotification{PodcastID: 1}),
	q.Chain(jobs.ReleasePodcast{PodcastID: 2}, jobs.SendReleaseNotification{PodcastID: 2}),
).Then(jobs.ReleaseFinished{}).Dispatch(r.Context())
```

A batch may also be a step of a chain. The chain continues when every job of the batch has run, unless the batch is cancelled:

```go
_, err := q.Chain(
	jobs.FlushPodcastCache{},
	q.Batch(jobs.ReleasePodcast{PodcastID: 1}, jobs.ReleasePodcast{PodcastID: 2}),
	q.Batch(jobs.SendReleaseNotification{PodcastID: 1}, jobs.SendReleaseNotification{PodcastID: 2}),
).Dispatch(r.Context())
```

<a name="adding-jobs-and-cancelling-batches"></a>
### Adding jobs and cancelling batches

A job of a batch may add jobs to its batch through its attempt. For a large import, the handler may dispatch a batch of one job that splits the file, rather than reading the file to build every job up front:

```go
func (j SplitImport) Handle(ctx context.Context, app *laravel.App) error {
	var total int64
	if err := app.DB().Table("imports").Where("id", "=", j.ImportID).Value(ctx, "total_rows", &total); err != nil {
		return err
	}

	attempt := queue.AttemptOf(ctx)
	for from := int64(1); from <= total; from += 100 {
		attempt.AddToBatch(ImportCsv{ImportID: j.ImportID, From: from, To: from + 99})
	}

	return nil
}
```

The batch waits for the added jobs before it finishes. To cancel the batch, call `attempt.CancelBatch()`: the worker skips the batch's jobs that haven't run yet, and its `Then` callbacks never run. Outside a job, call `app.Queue().CancelBatch(ctx, batchID)`.

<a name="inspecting-batches"></a>
### Inspecting batches

`FindBatch` reads a batch by its ID, so you may show its progress. It reports false when the batch doesn't exist:

```go
func Show(r *web.Request) *web.Response {
	batch, ok, err := r.Queue().FindBatch(r.Context(), queue.BatchID(r.PathValue("batch")))
	switch {
	case err != nil:
		return web.Fail(err)
	case !ok:
		return web.Abort(http.StatusNotFound)
	}

	return web.JSON(batch)
}
```

A `*queue.Batch` encodes as JSON. Its fields include `TotalJobs`, `PendingJobs`, and `FailedJobs`, and its methods include `Progress`, a percentage from 0 to 100, `Finished`, and `Cancelled`.

<a name="batch-failures"></a>
### Batch failures

When a job of a batch fails for good, the worker cancels the batch, calls its `Catch` callbacks, and skips the jobs that haven't run yet. To keep a batch running after a failure, call `AllowFailures`:

```go
_, err := r.Queue().Batch(importJobs...).AllowFailures().Catch(jobs.ImportFinished{ImportID: importID}).Dispatch(r.Context())
```

A batch that allows failures calls its `Catch` callbacks after its first failure, and calls its `Then` callbacks only once a retry of each failed job succeeds. To retry every failed job of a batch, pass the batch's ID to `queue:retry-batch`. A batch that doesn't allow failures was cancelled at its first failure, so it can't be retried this way:

```shell
go run . queue:retry-batch 01a1cd68-56b9-78a0-97cb-35ffb6a41b05
```

<a name="pruning-batches"></a>
### Pruning batches

The batches tables keep every batch until you delete it. `queue:prune-batches` deletes the batches that finished more than 24 hours ago, and `--hours` keeps them longer. [Schedule](scheduling.md) it to run daily, in `commands/schedule.go`:

```go
func Schedule(s *schedule.Schedule, app *laravel.App) {
	s.Command("queue:prune-batches --hours=48").Daily()
}
```

`--unfinished=N` also deletes unfinished batches created more than N hours ago, and `--cancelled=N` does the same for cancelled batches. Delete an unfinished batch only when you've given up on it, because its callbacks will never run.

<a name="running-the-worker"></a>
## Running the worker

The `queue:work` command starts a worker, which runs jobs as they become available:

```shell
go run . queue:work
```

The worker keeps running until you stop it. After each run of a job, it prints the job's name, how the run ended unless it succeeded, and how long it took:

```text
◆ jobs.ProcessPodcast  412.4ms
▲ jobs.SendInvoice retrying  18.2ms
  the payment service timed out
```

The worker runs the code it was built with, so restart it after you change your code. In development, the skeleton's `npm run dev` runs a worker alongside your application and restarts it when your code changes.

<a name="worker-options"></a>
### Worker options

By default, the worker works the default connection's queue. You may name another connection, or list the queues to work in priority order. With several queues, the worker takes a job from `default` only when `high` is empty:

```shell
go run . queue:work reports
go run . queue:work --queue=high,default
```

| Option | Meaning | Default |
| --- | --- | --- |
| `CONNECTION` | The connection to work | The default connection |
| `--queue=high,default` | The queues to work, in priority order | The connection's queue |
| `--concurrency=4` | How many jobs to run at the same time | `1` |
| `--sleep=3` | How many seconds to wait before checking again when no job is available | `3` |
| `--max-jobs=1000` | Stop after this many jobs | No limit |
| `--max-time=3600` | Stop after this many seconds | No limit |
| `--stop-when-empty` | Stop once the queues are empty | Off |

Each job runs in a goroutine of its own, so `--concurrency` suits jobs that wait on the network or the database. You may also run several workers, on one server or many, and only one worker takes each job.

<a name="running-workers-in-production"></a>
### Running workers in production

In production, run the worker under a process manager, such as systemd or Supervisor, that starts it again when it exits:

```ini
# /etc/systemd/system/app-worker.service
[Unit]
Description=Queue worker
After=network.target

[Service]
WorkingDirectory=/srv/app
ExecStart=/srv/app/app queue:work --concurrency=4
Restart=always
KillSignal=SIGTERM
TimeoutStopSec=150

[Install]
WantedBy=multi-user.target
```

On `SIGTERM`, the worker stops taking jobs and waits for its running jobs to finish. Set the process manager's stop timeout to more than twice your longest job's `Timeout`, so that a job that times out on its last try still has time to run its `Failed` method.

If a worker is killed, or its server shuts down, another worker takes its jobs about a minute later. The interrupted run counts as one of the job's tries.

<a name="restarting-workers"></a>
### Restarting workers

Workers keep running the code they started with, so restart them on each deploy. The `queue:restart` command tells every worker to finish its running jobs and exit, and your process manager then starts it again with the new code:

```shell
go run . queue:restart
```

The command reaches the workers through your [cache](cache.md), so use a store that every worker can reach, such as `database`.

<a name="pausing-queues"></a>
### Pausing queues

To stop workers from taking a queue's jobs without stopping the workers, such as during maintenance, pause the queue. Name the connection and the queue, or only the queue to use the default connection:

```shell
go run . queue:pause database:emails
go run . queue:pause emails
```

The workers finish the jobs they're running, then leave the paused queue's jobs waiting. To resume the queue, run `queue:continue`:

```shell
go run . queue:continue database:emails
```

`queue:pause --all` pauses every queue on every connection, and `queue:continue --all` resumes them. Like `queue:restart`, pauses reach the workers through your cache.

<a name="counting-jobs"></a>
### Counting jobs

To see how far behind your workers are, count a queue's jobs with `Sizes`, such as in a command that alerts you when a queue backs up:

```go
sizes, ok, err := app.Queue().Sizes(ctx, "database", "emails")
if err != nil {
	return err
}
if ok && sizes.Pending > 1000 {
	slog.WarnContext(ctx, "the emails queue is backing up", "pending", sizes.Pending, "running", sizes.Reserved)
}
```

`Pending` counts the jobs a worker can take now, `Delayed` the jobs waiting out a delay, and `Reserved` the jobs that workers are running. `ok` is false for a driver that can't count its jobs.

<a name="failed-jobs"></a>
## Failed jobs

Things don't always go as planned. When a job fails for good, the worker keeps it in the `failed_jobs` table. The `queue:failed` command lists those jobs, the most recent first:

```shell
go run . queue:failed
```

To run a failed job again, pass its ID to `queue:retry`, or pass `all` to retry every failed job. The job goes back onto its connection and queue with all its tries:

```shell
go run . queue:retry 01a1cd68-56b9-7d71-b378-e1ee2d238aa1
go run . queue:retry all
```

To delete a failed job, pass its ID to `queue:forget`. `queue:flush` deletes every failed job, or with `--hours=48`, only the jobs that failed more than 48 hours ago.

To delete the jobs waiting on a queue, use `queue:clear`, which takes a connection and a `--queue`:

```shell
go run . queue:clear database --queue=emails
```

<a name="queue-events"></a>
### Queue events

The worker dispatches a `queue.JobProcessed` [event](events.md) after each run of a job, with its `Outcome` and `Duration`, and a `queue.JobFailed` after a job fails for good, with its `Err`. Both hold the job's `ID`, `Name`, `Connection`, `Queue`, and `Attempt` in `Job`. Listen for them to report failures to a service of your own, or to record how long jobs take:

```go
func ReportFailedJob(ctx context.Context, app *laravel.App, e queue.JobFailed) error {
	slog.ErrorContext(ctx, "A job failed for good.", "job", e.Job.Name, "id", e.Job.ID, "error", e.Err)

	return nil
}
```

Register it in `listeners.All` with `laravel.Listen(ReportFailedJob)`. Nothing waits for these listeners, so the worker logs their errors. Jobs on the `sync` connection run without a worker, so they dispatch neither event.

<a name="writing-a-driver"></a>
## Writing a driver

A package may keep jobs somewhere else, such as Beanstalkd, by adding a driver. A driver implements `queue.Driver`, which pushes and reserves jobs, and its reserved jobs implement `queue.Reserved`. The worker handles retries, timeouts, and failed jobs, so a driver only stores jobs and hands them out, following the rules in the `queue.Driver` docs.

An application adds a connection with a driver of its own in `Options.QueueConnections`, and a package with `Registrar.QueueConnection`:

```go
func (p *Package) Register(app *laravel.Registrar) error {
	app.QueueConnection("beanstalkd", queue.Connection{
		Driver: beanstalkd.New(app.Env().String("BEANSTALKD_HOST", "127.0.0.1:11300")),
		Queue:  "default",
	})

	return nil
}
```

Set `QUEUE_CONNECTION=beanstalkd` to make it the default. A package's jobs go in `Registrar.Jobs`, alongside the application's `Options.Jobs`.

`queuetest.TestDriver` checks that a driver keeps the contract that the worker relies on. Run it against a real server in your driver's tests:

```go
func TestTheDriverKeepsTheContract(t *testing.T) {
	queuetest.TestDriver(t, beanstalkd.New("127.0.0.1:11300"))
}
```

<a name="testing"></a>
## Testing

When you test code that dispatches jobs, you'll usually check that it dispatched the right job without running the job, then test the job on its own.

Tests run every job on the `sync` connection, even a job, chain, or batch that names another connection, so a job that you don't fake runs as soon as it's dispatched. To [test against a real queue](#testing-the-worker), set `cfg.Queue.Default` in the test, and every job goes there instead.

<a name="faking-the-queue"></a>
### Faking the queue

`queuetest.New` returns a fake queue that records dispatched jobs without pushing or running them. Give it to `laraveltest.Fake` when you build the client, then make assertions on the fake:

```go
package podcasts_test

import (
	"net/url"
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/queuetest"

	"app/bootstrap"
	"app/jobs"
	"app/services"
)

func TestUploadingAPodcastQueuesItForProcessing(t *testing.T) {
	queued := queuetest.New(t)
	client := laraveltest.New(t, bootstrap.Options(services.Services{}), laraveltest.RefreshDatabase, laraveltest.Fake(queued))

	client.Post("/podcasts", url.Values{"title": {"Episode 1"}}).AssertRedirect("/podcasts")

	queued.AssertPushed(func(job queuetest.Job[jobs.ProcessPodcast]) bool {
		return job.Job.PodcastID == 1 && job.Queue == "default"
	})
	queued.AssertPushedTimes[jobs.ProcessPodcast](1)
}
```

The match function receives the job with its `ID`, `Connection`, `Queue`, and `Delay`, and sees the job's fields as a worker would after the queue stores them. The fake also has `AssertNotPushed`, `AssertNothingPushed()`, and `Pushed[T]()`, which returns the recorded jobs of a type.

To fake only some jobs, pass `queuetest.Only(jobs.ProcessPodcast{})`, or fake every job except some with `queuetest.Except(jobs.SendInvoice{})`. The others dispatch as usual.

<a name="testing-a-job"></a>
### Testing a job

To test a job's `Handle`, run one attempt with `queuetest.Attempt`, and assert how it ended. This test checks that the [`ProcessPodcast` job](#releasing-deleting-and-failing) waits for a podcast that's still uploading:

```go
func TestUploadingPodcastsAreReleased(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}), laraveltest.RefreshDatabase)
	podcast := models.Podcast{Title: "Episode 1"}
	if err := model.Create(t.Context(), client.App().DB(), &podcast); err != nil {
		t.Fatal(err)
	}

	queuetest.Attempt(t, client.App().Queue(), jobs.ProcessPodcast{PodcastID: podcast.ID}).
		AssertReleasedAfter(30 * time.Second)
}
```

The job runs through its [middleware](#job-middleware), as a worker would run it, and reaches the [services](#services-in-jobs) the test gave `bootstrap.Options`. To test a job that charges an invoice without charging anyone, pass a billing client that talks to a fake provider, as [Replacing dependencies](testing.md#replacing-dependencies) shows:

```go
client := laraveltest.New(t, bootstrap.Options(services.Services{Billing: fakeBilling}))

queuetest.Attempt(t, client.App().Queue(), jobs.ChargeInvoice{InvoiceID: 42}).AssertSucceeded()
```

`queuetest.Number(3)` sets the run's number. The result has `AssertSucceeded`, `AssertReleased`, `AssertReleasedAfter`, `AssertDeleted`, `AssertFailed`, and `AssertFailedWith(target)`, which checks the error with `errors.Is`. An attempt doesn't retry the job or run its `Failed` method.

<a name="testing-chains-and-batches"></a>
<a name="testing-chains"></a>
<a name="testing-batches"></a>
### Testing chains and batches

The fake records the first job of a chain, together with the rest of the chain. `AssertChained` takes the first job's type and a value of each chained job's type, in order:

```go
queued.AssertChained[jobs.ShipOrder](jobs.RecordShipment{}, jobs.UpdateInventory{})
```

A recorded job's `Chain` holds the chained jobs themselves, for checking their data. The fake records each batch without storing it or running its jobs. Assert on it with `AssertBatched`:

```go
queued.AssertBatched(func(batch queue.Batched) bool {
	return batch.Name == "Import CSV" && len(batch.Jobs) == 3
})
```

The batch also holds its `Then`, `Catch`, and `Finally` callbacks, and `AllowFailures`. `queued.AssertNothingBatched()` checks that no batch was dispatched. Test a callback by calling its method with `client.App()` and a `*queue.Batch` you build.

To test a job that adds jobs to its chain or batch, run it with `queuetest.Attempt`, with `queuetest.InBatch()` for a batch. The result's `Chained` and `AddedToBatch` list the jobs it added, without running them, and `AssertBatchCancelled` checks that it cancelled its batch.

<a name="testing-the-worker"></a>
### Testing the worker

To test jobs end to end, run your migrations in the test database, send jobs to the `database` connection, and run the worker until the queue is empty:

```go
func TestImportedPodcastsAreProcessed(t *testing.T) {
	options := bootstrap.Options(services.Services{})
	options.Config = laraveltest.Config()
	options.Config.Queue.Default = "database"
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

	if _, err := client.App().Queue().Dispatch(t.Context(), jobs.ProcessPodcast{PodcastID: 42}); err != nil {
		t.Fatal(err)
	}

	client.Command("queue:work --stop-when-empty").AssertSuccessful()
}
```
