package withdrawals

import (
	"context"
	"time"
)

// Store is the withdrawals/treasury persistence port (memory +
// PostgreSQL, same semantics).
type Store interface {
	Ping(ctx context.Context) error

	CreateWithdrawal(ctx context.Context, w Withdrawal) error
	UpdateWithdrawal(ctx context.Context, w Withdrawal) error
	WithdrawalByID(ctx context.Context, id string) (Withdrawal, error)
	WithdrawalByIdempotencyKey(ctx context.Context, uid, key string) (Withdrawal, error)
	WithdrawalByCustodyID(ctx context.Context, custodyID string) (Withdrawal, error)
	WithdrawalByExternalRef(ctx context.Context, ref string) (Withdrawal, error)
	ListWithdrawalsByUID(ctx context.Context, uid string) ([]Withdrawal, error)
	ListWithdrawalsByStatus(ctx context.Context, statuses []Status, limit int) ([]Withdrawal, error)
	ListAllWithdrawals(ctx context.Context, limit int) ([]Withdrawal, error)

	CreateAddressBookEntry(ctx context.Context, e AddressBookEntry) error
	ListAddressBook(ctx context.Context, uid string) ([]AddressBookEntry, error)
	DeleteAddressBookEntry(ctx context.Context, uid, id string) error
	UpdateAddressBookLabel(ctx context.Context, uid, id, label string) error
	AddressBookLookup(ctx context.Context, uid, network, assetID, address, memo string) (AddressBookEntry, error)

	SetFreeze(ctx context.Context, f Freeze) error
	ClearFreeze(ctx context.Context, uid string) error
	FreezeFor(ctx context.Context, uid string) (Freeze, error)

	AppendAudit(ctx context.Context, e AuditEvent) error
	ListAudit(ctx context.Context, targetID string, limit int) ([]AuditEvent, error)

	CreateSweepJob(ctx context.Context, j SweepJob) error
	UpdateSweepJob(ctx context.Context, j SweepJob) error
	SweepJobByID(ctx context.Context, id string) (SweepJob, error)
	ListSweepJobs(ctx context.Context, limit int) ([]SweepJob, error)

	SaveReconSnapshot(ctx context.Context, s ReconSnapshot) error
	LatestReconSnapshot(ctx context.Context) (ReconSnapshot, error)
	ListReconSnapshots(ctx context.Context, limit int) ([]ReconSnapshot, error)

	CreateFeePolicy(ctx context.Context, p NetworkFeePolicy) error
	UpdateFeePolicy(ctx context.Context, p NetworkFeePolicy) error
	FeePolicyByID(ctx context.Context, id string) (NetworkFeePolicy, error)
	ListFeePolicies(ctx context.Context, network, assetID string) ([]NetworkFeePolicy, error)
	ActiveFeePolicy(ctx context.Context, network, assetID string) (NetworkFeePolicy, error)

	// Custody webhook event linkage (shared custody_events table).
	InsertCustodyEvent(ctx context.Context, eventID, eventType string, body []byte, now time.Time) error
	PendingCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error)
	UpdateCustodyEvent(ctx context.Context, eventID, status, detail string) error
	CustodyEventByID(ctx context.Context, eventID string) (CustodyEvent, error)
	// RecordCustodyEventAttempt counts one processing pass over the event.
	RecordCustodyEventAttempt(ctx context.Context, eventID string) error
}

type CustodyEvent struct {
	EventID   string
	EventType string
	Status    string
	Detail    string
	Body      []byte
	CreatedAt time.Time
	UpdatedAt time.Time
	// Attempts counts deliveries + processing passes, as in
	// deposits.CustodyEvent (1 on receipt, +1 per processing pass).
	Attempts      int
	LastAttemptAt *time.Time
}
