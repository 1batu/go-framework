package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Transaction runs fn in a transaction. It commits when fn returns nil and
// rolls back when fn returns an error or panics. Pass tx, not d, to the
// queries that belong to the transaction.
//
// Inside another transaction, Transaction is a savepoint: when fn fails,
// only its writes roll back, and the outer transaction carries on.
func (d *DB) Transaction(ctx context.Context, fn func(tx *DB) error) (err error) {
	tx, err := d.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			_ = tx.Rollback(ctx)
			panic(recovered)
		}
	}()

	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback(ctx))
	}

	return tx.Commit(ctx)
}

// TransactionWithAttempts runs fn as [DB.Transaction] does, and runs it
// again when the database cancels it to break a deadlock or a lock wait, up
// to attempts times in all. Other errors don't retry. Keep work that can't
// run twice, such as sending an email, out of fn, or hold it with
// [DB.AfterCommit]: a failed attempt discards it, and once the transaction
// commits, an error from the held work doesn't retry.
//
// Inside another transaction, fn runs once, as a savepoint, and a deadlock
// returns to the outer transaction: MySQL rolls back the whole transaction
// on a deadlock, so only the outermost one can run again.
func (d *DB) TransactionWithAttempts(ctx context.Context, attempts int, fn func(tx *DB) error) error {
	if d.tx != nil {
		attempts = 1
	}
	var err error
	for range max(attempts, 1) {
		err = d.Transaction(ctx, fn)
		// Work after the commit can fail with a deadlock of its own, but
		// the transaction has committed, so it mustn't run again.
		if _, committed := errors.AsType[*AfterCommitError](err); committed {
			return err
		}
		if failure := FailureOf(err); failure != Deadlock && failure != LockTimeout {
			return err
		}
		if ctx.Err() != nil {
			return err
		}
	}

	return err
}

// Begin starts a transaction for code that commits or rolls back itself.
// Most code should use [DB.Transaction], which does both. On a transaction,
// Begin starts a savepoint.
func (d *DB) Begin(ctx context.Context) (*DB, error) {
	if d.err != nil {
		return nil, d.err
	}

	if d.tx != nil {
		tx := &DB{pool: d.pool, dialect: d.dialect, driver: d.driver, logger: d.logger, tx: d.tx, depth: d.depth + 1, statementSavepoints: d.statementSavepoints, frame: &frame{parent: d.frame}, events: d.events, encrypter: d.encrypter, morphs: d.morphs}
		if _, err := d.ExecContext(ctx, "savepoint "+tx.savepoint()); err != nil {
			return nil, err
		}

		return tx, nil
	}

	// A transaction runs on the writer, and may write.
	d.wrote(ctx)
	sqlTx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, d.finish(ctx, "begin", time.Now(), err)
	}

	return &DB{pool: d.pool, dialect: d.dialect, driver: d.driver, logger: d.logger, tx: sqlTx, depth: 1, statementSavepoints: d.statementSavepoints, frame: &frame{}, events: d.events, encrypter: d.encrypter, morphs: d.morphs}, nil
}

// Commit commits a transaction from [DB.Begin], or releases a savepoint.
// Once the outermost transaction commits, Commit runs the work that
// [DB.AfterCommit] holds, and returns its error as an [*AfterCommitError].
func (d *DB) Commit(ctx context.Context) error {
	switch {
	case d.tx == nil:
		return errors.New("db: Commit needs a transaction, but this DB is a connection pool")
	case d.depth > 1:
		if _, err := d.ExecContext(ctx, "release savepoint "+d.savepoint()); err != nil {
			return err
		}
	default:
		if err := d.finish(ctx, "commit", time.Now(), d.tx.Commit()); err != nil {
			return err
		}
	}

	return d.frame.commit()
}

// Rollback rolls back a transaction from [DB.Begin], or the writes since a
// savepoint began. Rolling back a transaction that has ended does nothing.
func (d *DB) Rollback(ctx context.Context) error {
	switch {
	case d.tx == nil:
		return errors.New("db: Rollback needs a transaction, but this DB is a connection pool")
	case d.depth > 1:
		d.frame.rollBack()
		_, err := d.ExecContext(ctx, "rollback to savepoint "+d.savepoint())
		return err
	}

	d.frame.rollBack()
	if err := d.tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return d.finish(ctx, "rollback", time.Now(), err)
	}

	return nil
}

func (d *DB) savepoint() string {
	return fmt.Sprintf("laravel_%d", d.depth)
}

// guard sets the savepoint that keeps a statement's failure to that
// statement, when d has StatementSavepoints. A savepoint fails when the
// transaction is aborted, so the last statement failed: rolling back to the
// savepoint before it ends the aborted state. The last statement's error may
// arrive only as its rows are read, which is why the check runs before the
// next statement rather than after each one.
func (d *DB) guard(ctx context.Context) {
	if !d.statementSavepoints {
		return
	}
	if _, err := d.tx.ExecContext(ctx, "savepoint laravel_statement"); err != nil {
		_, _ = d.tx.ExecContext(ctx, "rollback to savepoint laravel_statement")
	}
}

// AfterCommit runs fn once d's transaction commits, such as to send an
// email only for an order that was saved:
//
//	err := conn.Transaction(ctx, func(tx *db.DB) error {
//		if err := model.Create(ctx, tx, &order); err != nil {
//			return err
//		}
//
//		return tx.AfterCommit(ctx, func(ctx context.Context) error {
//			return receipts.Send(ctx, order)
//		})
//	})
//
// Inside a savepoint, fn waits for the outermost transaction, and a
// rollback of the savepoint or the transaction discards it. Outside a
// transaction, AfterCommit runs fn at once and returns its error. Held
// functions run with the ctx given to AfterCommit, in the order they were
// registered, once the commit has succeeded. The first one to fail stops
// the rest, and [DB.Commit] and [DB.Transaction] return its error in an
// [*AfterCommitError], with the data committed.
//
// AfterCommit fails on a transaction that has rolled back.
func (d *DB) AfterCommit(ctx context.Context, fn func(ctx context.Context) error) error {
	now, err := d.frame.hold(work{ctx: ctx, fn: fn})
	if err != nil || !now {
		return err
	}

	return fn(ctx)
}

// AsCommitted returns a copy of the transaction for which [DB.AfterCommit]
// doesn't wait: it runs functions at once, and those registered in a
// savepoint that the copy begins run when the savepoint is released. The
// copy is for a transaction that a test rolls back, so that the code under
// test, which runs in savepoints of it, sees its own commits.
// laraveltest.RefreshDatabase gives the application its test transaction
// this way.
func (d *DB) AsCommitted() *DB {
	committed := *d
	committed.frame = nil

	return &committed
}

// An AfterCommitError is the error of a function that [DB.AfterCommit]
// held until a commit. The transaction's data is committed, so running the
// transaction again would write it twice.
type AfterCommitError struct {
	Err error
}

func (e *AfterCommitError) Error() string {
	return "db: the transaction committed, but work that waited for the commit failed: " + e.Err.Error()
}

func (e *AfterCommitError) Unwrap() error {
	return e.Err
}

// A frame is a transaction's or a savepoint's work waiting for the commit.
// A savepoint's frame hands its work to its parent when it's released.
type frame struct {
	parent *frame

	mu    sync.Mutex
	state frameState
	work  []work
}

type frameState int

const (
	pending frameState = iota
	released
	committed
	rolledBack
)

type work struct {
	ctx context.Context
	fn  func(ctx context.Context) error
}

// hold keeps w until the commit. It reports whether w should run now,
// because no transaction waits, or the transaction has committed.
func (f *frame) hold(w work) (now bool, err error) {
	if f == nil {
		return true, nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.state {
	case pending:
		f.work = append(f.work, w)
		return false, nil
	case released:
		return f.parent.hold(w)
	case committed:
		return true, nil
	}

	return false, errors.New("db: AfterCommit needs a transaction that hasn't rolled back")
}

// commit ends the frame's transaction or savepoint. The outermost one runs
// its work, and a savepoint hands it to its parent.
func (f *frame) commit() error {
	if f == nil {
		return nil
	}

	f.mu.Lock()
	held := f.work
	f.work = nil
	f.state = committed
	if f.parent != nil {
		f.state = released
	}
	f.mu.Unlock()

	for _, w := range held {
		now, err := f.parent.hold(w)
		if err == nil && now {
			err = w.fn(w.ctx)
		}
		if err != nil {
			return &AfterCommitError{Err: err}
		}
	}

	return nil
}

// rollBack discards the frame's work, unless it has already ended.
func (f *frame) rollBack() {
	if f == nil {
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == pending {
		f.state = rolledBack
		f.work = nil
	}
}
