// Package uow provides an ambient PostgreSQL unit of work (V30):
// one transaction carried in context that cooperating stores join
// instead of beginning/committing their own, so a trading command
// (journal append + ledger holds/settlements + checkpoint/read-model
// writes) commits exactly once, atomically. Durability semantics are
// unchanged: same pool, same fsync/synchronous_commit settings, one
// commit instead of 3-7 (docs/engine-persistence.md V30).
//
// Only stores sharing the exact pool join. A nested Run for the same
// pool joins the ambient transaction; a nested Run for a different
// pool is refused rather than silently splitting atomicity.
package uow

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ctxKey struct{}

type state struct {
	pool       *pgxpool.Pool
	tx         pgx.Tx
	onCommit   []func()
	onRollback []func()
}

// Run executes fn inside one transaction on pool, or joins the
// ambient transaction when ctx already carries one for pool.
// On-commit callbacks run in registration order after a successful
// commit; on-rollback callbacks run in reverse order after rollback
// (including panic, which is re-raised).
func Run(ctx context.Context, pool *pgxpool.Pool, fn func(ctx context.Context) error) error {
	if st, ok := ctx.Value(ctxKey{}).(*state); ok {
		if st.pool != pool {
			return errors.New("uow: nested unit of work on a different pool")
		}
		return fn(ctx)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	st := &state{pool: pool, tx: tx}
	ctx = context.WithValue(ctx, ctxKey{}, st)
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback(ctx)
			st.runRollback()
			panic(r)
		}
	}()
	if err := fn(ctx); err != nil {
		_ = tx.Rollback(ctx)
		st.runRollback()
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		// Unknown outcome: the commit may or may not have landed.
		// Rollback callbacks must therefore only undo in-memory
		// effects that are also safe if the commit did land (the
		// trading store's eviction undo is: archive writes are
		// idempotent and the next compaction rebases).
		st.runRollback()
		return err
	}
	for _, cb := range st.onCommit {
		cb()
	}
	return nil
}

func (st *state) runRollback() {
	for i := len(st.onRollback) - 1; i >= 0; i-- {
		st.onRollback[i]()
	}
}

// Tx returns the ambient transaction when ctx carries one for pool.
func Tx(ctx context.Context, pool *pgxpool.Pool) (pgx.Tx, bool) {
	st, ok := ctx.Value(ctxKey{}).(*state)
	if !ok || st.pool != pool {
		return nil, false
	}
	return st.tx, true
}

// InUnitOfWork reports whether ctx carries an ambient transaction
// for pool.
func InUnitOfWork(ctx context.Context, pool *pgxpool.Pool) bool {
	_, ok := Tx(ctx, pool)
	return ok
}

// OnCommit registers cb to run after the ambient transaction
// commits. Returns false when ctx carries no ambient transaction
// for pool (caller should apply the effect itself after its own
// commit).
func OnCommit(ctx context.Context, pool *pgxpool.Pool, cb func()) bool {
	st, ok := ctx.Value(ctxKey{}).(*state)
	if !ok || st.pool != pool {
		return false
	}
	st.onCommit = append(st.onCommit, cb)
	return true
}

// OnRollback registers cb to run if the ambient transaction does
// not commit. Returns false when ctx carries no ambient
// transaction for pool.
func OnRollback(ctx context.Context, pool *pgxpool.Pool, cb func()) bool {
	st, ok := ctx.Value(ctxKey{}).(*state)
	if !ok || st.pool != pool {
		return false
	}
	st.onRollback = append(st.onRollback, cb)
	return true
}
