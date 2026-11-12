package queue

import (
	"context"

	"github.com/laravel/go-framework/db"
)

// In returns a copy of the queue whose dispatches wait for conn's
// transaction to commit, so a worker never runs a job for rows that rolled
// back:
//
//	err := r.DB().Transaction(ctx, func(tx *db.DB) error {
//		if err := model.Create(ctx, tx, &podcast); err != nil {
//			return err
//		}
//
//		_, err := r.Queue().In(tx).Dispatch(ctx, jobs.ProcessPodcast{PodcastID: podcast.ID})
//		return err
//	})
//
// Dispatch, Bulk, and the Dispatch of chains and batches return their IDs
// at once, and push the jobs once the outermost transaction commits, as
// [db.DB.AfterCommit] holds work. A rollback drops them. An error from the
// push, or from a job on the sync connection, returns from the transaction
// as a *db.AfterCommitError. [Queue.DispatchSync] still runs its job at
// once, inside the transaction, and returns its error. Outside a
// transaction, the copy dispatches at once.
func (q *Queue) In(conn *db.DB) *Queue {
	copied := *q
	copied.tx = conn

	return &copied
}

// afterCommit runs fn once the transaction from [Queue.In] commits, or at
// once.
func (q *Queue) afterCommit(ctx context.Context, fn func(ctx context.Context) error) error {
	if q.tx == nil {
		return fn(ctx)
	}

	return q.tx.AfterCommit(ctx, fn)
}
