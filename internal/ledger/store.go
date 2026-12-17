package ledger

import (
	"context"
	"time"
)

// Tx is one atomic ledger transaction. Implementations must apply all
// writes or none. Account rows/balances are locked in deterministic
// (sorted account ID) order by the service to avoid deadlocks.
type Tx interface {
	Idempotency(ctx context.Context, key string) (payloadHash, journalID string, found bool, err error)
	PutIdempotency(ctx context.Context, key, payloadHash, journalID string) error
	EnsureAccounts(ctx context.Context, accounts []Account) error
	// BalanceForUpdate returns the current normal-side balance, locking
	// the balance row (PostgreSQL) for the transaction.
	BalanceForUpdate(ctx context.Context, accountID string) (Amount, error)
	SetBalance(ctx context.Context, accountID string, balance Amount) error
	InsertJournal(ctx context.Context, j Journal) error
	JournalByID(ctx context.Context, id string) (Journal, error)
	InsertOutbox(ctx context.Context, e OutboxEvent) error

	CreateHold(ctx context.Context, h Hold) error
	HoldByID(ctx context.Context, id string) (Hold, error)
	HoldByJournal(ctx context.Context, journalID string) (Hold, error)
	UpdateHold(ctx context.Context, h Hold) error

	CreateAdjustment(ctx context.Context, a Adjustment) error
	AdjustmentByID(ctx context.Context, id string) (Adjustment, error)
	AdjustmentByKey(ctx context.Context, key string) (Adjustment, error)
	UpdateAdjustment(ctx context.Context, a Adjustment) error

	InboxByID(ctx context.Context, provider, eventID string) (bodyHash, status string, found bool, err error)
	InsertInbox(ctx context.Context, provider, eventID, bodyHash, status string, body []byte) error
	// RecordInboxDelivery counts one more ReceiveInbox delivery for an
	// already-accepted event id (duplicate or altered).
	RecordInboxDelivery(ctx context.Context, provider, eventID string) error
	InsertQuarantine(ctx context.Context, provider, eventID, bodyHash string, body []byte) error
}

// Store is the ledger persistence port (memory + PostgreSQL, same
// semantics).
type Store interface {
	Ping(ctx context.Context) error
	WithTx(ctx context.Context, fn func(Tx) error) error
	// InUnitOfWork reports whether ctx carries an ambient unit of
	// work (V30) that WithTx would join instead of beginning and
	// committing its own transaction. Inside one, a failed post
	// aborts the whole unit of work; the caller rolls back.
	InUnitOfWork(ctx context.Context) bool
	ListAccountBalances(ctx context.Context) ([]AccountBalance, error)
	JournalByID(ctx context.Context, id string) (Journal, error)
	// ListJournals returns journals touching the given user owner's
	// accounts, newest first, with all lines (service filters to own).
	ListJournals(ctx context.Context, ownerUID string, limit int) ([]Journal, error)
	ListAllJournals(ctx context.Context, operation string, limit int) ([]Journal, error)
	ListInbox(ctx context.Context, limit int) ([]InboxRecord, error)
	// ListAdjustments returns maker-checker adjustments newest first,
	// optionally filtered by status (proposed|approved|rejected).
	ListAdjustments(ctx context.Context, status string, limit int) ([]Adjustment, error)
	// ReleaseQuarantine marks one quarantined altered duplicate as
	// discarded by an operator (never processed). ErrNotFound if no
	// matching quarantined row; ErrAdjustmentState if already released.
	ReleaseQuarantine(ctx context.Context, provider, eventID, bodyHash, actor, reason string, now time.Time) (InboxRecord, error)
	OutboxPending(ctx context.Context, limit int) ([]OutboxEvent, error)
	MarkOutboxPublished(ctx context.Context, id string, now time.Time) error
}
