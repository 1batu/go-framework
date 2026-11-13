package queue

import (
	"context"
	"time"

	"github.com/laravel/go-framework/internal/scope"
)

// From returns the queue of the application that ctx carries, for what the
// package's functions don't cover, such as reading a batch or counting a
// queue's jobs:
//
//	batch, ok, err := queue.From(r).FindBatch(r, id)
//
// It panics when ctx doesn't carry the application, such as
// context.Background().
func From(ctx context.Context) *Queue {
	return from(ctx, "queue.From")
}

// from returns the application's queue. function names the exported
// function that needed it, for the panic.
func from(ctx context.Context, function string) *Queue {
	return scope.Get[interface{ Queue() *Queue }](ctx, function).Queue()
}

// Dispatch pushes the job to its connection on the queue of the
// application that ctx carries, and returns its ID, as [Queue.Dispatch]
// does:
//
//	_, err := queue.Dispatch(r, jobs.ProcessPodcast{PodcastID: podcast.ID})
//
// When ctx is in a transaction, the job is pushed once the transaction
// commits, and dropped if it rolls back. It panics when ctx doesn't carry
// the application.
func Dispatch(ctx context.Context, job any) (JobID, error) {
	return from(ctx, "queue.Dispatch").Dispatch(ctx, job)
}

// DispatchSync runs the job now, in this process, as a worker of the
// application that ctx carries would run it, and returns its error.
func DispatchSync(ctx context.Context, job any) error {
	return from(ctx, "queue.DispatchSync").DispatchSync(ctx, job)
}

// Bulk dispatches the jobs on the queue of the application that ctx
// carries, as [Queue.Bulk] does.
func Bulk(ctx context.Context, jobs ...any) ([]JobID, error) {
	return from(ctx, "queue.Bulk").Bulk(ctx, jobs...)
}

// NewChain returns a chain of the jobs, in order. A step may also be a
// batch from [NewBatch], and the chain continues once every job of the batch has
// run:
//
//	_, err := queue.NewChain(
//		jobs.ProcessPodcast{PodcastID: id},
//		jobs.OptimizePodcast{PodcastID: id},
//		jobs.ReleasePodcast{PodcastID: id},
//	).Dispatch(ctx)
//
// The chain dispatches on the queue of the application that its Dispatch's
// ctx carries.
func NewChain(jobs ...any) *Chain {
	return (&PendingDispatch{}).Chain(jobs...)
}

// NewBatch returns a batch of the jobs. A job may also be a chain from
// [NewChain], whose jobs run one after another, in parallel with the batch's
// other jobs:
//
//	id, err := queue.NewBatch(
//		jobs.ImportCsv{ImportID: id, From: 1, To: 100},
//		jobs.ImportCsv{ImportID: id, From: 101, To: 200},
//	).Name("Import CSV").Then(jobs.ImportFinished{ImportID: id}).Dispatch(ctx)
//
// The batch dispatches on the queue of the application that its Dispatch's
// ctx carries. Batches keep their progress in the job_batches and
// job_batch_jobs tables, on the default database.
func NewBatch(jobs ...any) *PendingBatch {
	return (&PendingDispatch{}).Batch(jobs...)
}

// A PendingDispatch chooses where and when jobs go, for a dispatch on the
// queue of the application that its ctx carries. Start one with
// [OnConnection], [OnQueue], [Delay], [OnGroup], or [DeduplicationID],
// and chain the others:
//
//	_, err := queue.OnConnection("reports").OnQueue("podcasts").Delay(10*time.Minute).Dispatch(r, job)
//
// Each method that chooses returns a copy.
type PendingDispatch struct {
	settings
}

// OnConnection starts a dispatch to the connection named name. The
// dispatch panics when the application has no such connection.
func OnConnection(name string) *PendingDispatch {
	return (&PendingDispatch{}).OnConnection(name)
}

// OnQueue starts a dispatch to the queue named name, in place of the job's
// own queue and the connection's.
func OnQueue(name string) *PendingDispatch {
	return (&PendingDispatch{}).OnQueue(name)
}

// Delay starts a dispatch whose jobs wait d before they may run. The sync
// connection runs them straight away.
func Delay(d time.Duration) *PendingDispatch {
	return (&PendingDispatch{}).Delay(d)
}

// OnGroup starts a dispatch whose jobs join the message group named group
// on an SQS queue, as [Queue.OnGroup] describes.
func OnGroup(group string) *PendingDispatch {
	return (&PendingDispatch{}).OnGroup(group)
}

// DeduplicationID starts a dispatch whose job has the deduplication ID id
// on an SQS FIFO queue, as [Queue.DeduplicationID] describes.
func DeduplicationID(id string) *PendingDispatch {
	return (&PendingDispatch{}).DeduplicationID(id)
}

// OnConnection returns a copy of the dispatch that goes to the connection
// named name.
func (p *PendingDispatch) OnConnection(name string) *PendingDispatch {
	copied := *p
	copied.connection = name

	return &copied
}

// OnQueue returns a copy of the dispatch that goes to the queue named
// name.
func (p *PendingDispatch) OnQueue(name string) *PendingDispatch {
	copied := *p
	copied.queue = name

	return &copied
}

// Delay returns a copy of the dispatch whose jobs wait d before they may
// run.
func (p *PendingDispatch) Delay(d time.Duration) *PendingDispatch {
	copied := *p
	copied.delay = d

	return &copied
}

// OnGroup returns a copy of the dispatch whose jobs join the message group
// named group.
func (p *PendingDispatch) OnGroup(group string) *PendingDispatch {
	copied := *p
	copied.group = group

	return &copied
}

// DeduplicationID returns a copy of the dispatch whose job has the
// deduplication ID id.
func (p *PendingDispatch) DeduplicationID(id string) *PendingDispatch {
	copied := *p
	copied.deduplicationID = id

	return &copied
}

// Dispatch pushes the job as [Dispatch] does, where and when p chooses.
func (p *PendingDispatch) Dispatch(ctx context.Context, job any) (JobID, error) {
	return from(ctx, "queue.Dispatch").with(p.settings).Dispatch(ctx, job)
}

// Bulk dispatches the jobs as [Bulk] does, where and when p chooses.
func (p *PendingDispatch) Bulk(ctx context.Context, jobs ...any) ([]JobID, error) {
	return from(ctx, "queue.Bulk").with(p.settings).Bulk(ctx, jobs...)
}

// Chain returns a chain of the jobs, as [NewChain] does. p's connection and
// queue apply to every job in the chain, and its delay to the first.
func (p *PendingDispatch) Chain(jobs ...any) *Chain {
	return &Chain{q: &Queue{settings: p.settings}, steps: jobs}
}

// Batch returns a batch of the jobs, as [NewBatch] does, on p's connection
// and queue.
func (p *PendingDispatch) Batch(jobs ...any) *PendingBatch {
	return &PendingBatch{q: &Queue{settings: p.settings}, jobs: jobs}
}
