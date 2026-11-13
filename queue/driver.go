package queue

import (
	"context"
	"time"
)

// Lease is how long a reservation lasts without being renewed. A job whose
// worker stopped renewing it, because the worker was killed or its server
// went down, is available to other workers once its reservation lapses.
const Lease = 60 * time.Second

// Heartbeat is how often a worker renews the reservation of a job it's
// running.
const Heartbeat = 15 * time.Second

// A Driver stores a connection's jobs and hands each one to one worker at a
// time. The framework's drivers keep jobs in a database table
// ([NewDatabaseDriver]), run them as they're dispatched (sync), or discard
// them. A driver of your own implements these methods, and its connection
// goes in laravel.Options.QueueConnections:
//
//	laravel.Options{
//		QueueConnections: map[string]queue.Connection{
//			"beanstalkd": {Driver: beanstalkd.New("127.0.0.1:11300"), Queue: "default"},
//		},
//	}
//
// A driver stores payloads as they are. The worker decides what happens to
// a job and asks the [Reserved] job to carry it out, so a driver handles no
// retries, timeouts, or failed jobs. A reservation lasts [Lease], and the
// worker renews it every [Heartbeat] while the job runs. A reservation that
// lapses makes the job available again, and the next reservation is another
// attempt.
//
// A driver may also implement [BulkPusher] and [Sizer], and its reserved
// jobs [Failer].
type Driver interface {
	// Push adds a job to queue, available once delay has passed.
	Push(ctx context.Context, queue string, payload []byte, delay time.Duration) error
	// Reserve reserves the next available job from the first of queues, in
	// order, that has one. It returns nil when none of them has a job. It
	// may wait for a job to arrive, as a long poll does, but returns when
	// ctx ends.
	Reserve(ctx context.Context, queues []string) (Reserved, error)
	// Clear deletes every job on queue, and returns how many there were.
	Clear(ctx context.Context, queue string) (int64, error)
}

// A BulkPusher is a [Driver] that stores many jobs in one round trip.
// Without it, a bulk dispatch pushes each job in turn.
type BulkPusher interface {
	// PushBulk adds the jobs to queue, available now, in order. The jobs
	// before one that fails may be stored.
	PushBulk(ctx context.Context, queue string, payloads [][]byte) error
}

// A Sizer is a [Driver] that counts a queue's jobs, for [Queue.Sizes].
type Sizer interface {
	Sizes(ctx context.Context, queue string) (Sizes, error)
}

// Sizes counts a queue's jobs by state.
type Sizes struct {
	// Pending counts the jobs a worker can take now, including jobs whose
	// reservation lapsed.
	Pending int64
	// Delayed counts the jobs waiting out a delay, from their dispatch or a
	// release.
	Delayed int64
	// Reserved counts the jobs that workers are running.
	Reserved int64
	// OldestPending is when the next pending job was dispatched, or the zero
	// time when the queue has none or the driver doesn't know.
	OldestPending time.Time
}

// Total counts every job on the queue.
func (s Sizes) Total() int64 {
	return s.Pending + s.Delayed + s.Reserved
}

// A Reserved job is one reservation of a job, which a worker runs and then
// settles. When the reservation lapsed and another worker took the job,
// Renew, Delete, and Release report false, and the worker leaves the job
// alone.
type Reserved interface {
	// Queue is the queue the job was reserved from.
	Queue() string
	// Payload is the job's payload, as it was pushed.
	Payload() []byte
	// Attempts counts the times the job has been reserved, this one
	// included, so it is the run's number, starting at 1. Releases,
	// retries, and reservations that lapsed all count.
	Attempts() int
	// Renew extends the reservation to [Lease] from now, and reports
	// whether the job is still this worker's.
	Renew(ctx context.Context) (bool, error)
	// Delete removes the job, and reports whether it was still this
	// worker's.
	Delete(ctx context.Context) (bool, error)
	// Release puts the job back on its queue, available after delay, with
	// its attempts, and reports whether it was still this worker's.
	Release(ctx context.Context, delay time.Duration) (bool, error)
}

// A Failer is a [Reserved] job whose backend keeps the jobs that fail for
// good itself, such as Laravel Cloud's dashboard. The worker calls Fail in
// place of Delete, and doesn't keep the job with the application's failed
// jobs.
type Failer interface {
	// Fail removes the job, which failed for good with err, keeps the
	// failure, and reports whether the job was still this worker's.
	Fail(ctx context.Context, err error) (bool, error)
}

// remove deletes a job that failed for good with err, and reports whether
// it was still this worker's, and whether its backend kept the failure.
func remove(ctx context.Context, job Reserved, err error) (held, kept bool, removeErr error) {
	if failer, ok := job.(Failer); ok {
		held, removeErr = failer.Fail(ctx, err)
		return held, true, removeErr
	}
	held, removeErr = job.Delete(ctx)

	return held, false, removeErr
}

// Unavailable returns a driver that fails each use with err, for a
// connection that's configured but can't take jobs, such as one whose
// driver's package the application doesn't install.
// [Queue.CheckConnection] reports err.
func Unavailable(err error) Driver {
	return unavailableDriver{err}
}

type unavailableDriver struct{ err error }

func (d unavailableDriver) Push(context.Context, string, []byte, time.Duration) error { return d.err }

func (d unavailableDriver) Reserve(context.Context, []string) (Reserved, error) { return nil, d.err }

func (d unavailableDriver) Clear(context.Context, string) (int64, error) { return 0, d.err }

// discardDriver keeps nothing.
type discardDriver struct{}

func (discardDriver) Push(context.Context, string, []byte, time.Duration) error { return nil }

func (discardDriver) Reserve(context.Context, []string) (Reserved, error) { return nil, nil }

func (discardDriver) Clear(context.Context, string) (int64, error) { return 0, nil }

// syncDriver marks a connection whose jobs run as they're dispatched. The
// queue runs them itself, so its methods are never called with a job.
type syncDriver struct{ discardDriver }
