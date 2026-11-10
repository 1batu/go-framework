package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
// run twice, such as sending an email, out of fn.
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
		tx := &DB{pool: d.pool, dialect: d.dialect, driver: d.driver, logger: d.logger, tx: d.tx, depth: d.depth + 1, statementSavepoints: d.statementSavepoints}
		if _, err := d.ExecContext(ctx, "savepoint "+tx.savepoint()); err != nil {
			return nil, err
		}

		return tx, nil
	}

	sqlTx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return nil, d.finish(ctx, "begin", time.Now(), err)
	}

	return &DB{pool: d.pool, dialect: d.dialect, driver: d.driver, logger: d.logger, tx: sqlTx, depth: 1, statementSavepoints: d.statementSavepoints}, nil
}

// Commit commits a transaction from [DB.Begin], or releases a savepoint.
func (d *DB) Commit(ctx context.Context) error {
	switch {
	case d.tx == nil:
		return errors.New("db: Commit needs a transaction, but this DB is a connection pool")
	case d.depth > 1:
		_, err := d.ExecContext(ctx, "release savepoint "+d.savepoint())
		return err
	}

	return d.finish(ctx, "commit", time.Now(), d.tx.Commit())
}

// Rollback rolls back a transaction from [DB.Begin], or the writes since a
// savepoint began. Rolling back a transaction that has ended does nothing.
func (d *DB) Rollback(ctx context.Context) error {
	switch {
	case d.tx == nil:
		return errors.New("db: Rollback needs a transaction, but this DB is a connection pool")
	case d.depth > 1:
		_, err := d.ExecContext(ctx, "rollback to savepoint "+d.savepoint())
		return err
	}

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
