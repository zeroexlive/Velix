package deposits

import (
	"context"
	"time"
)

// Store is the deposits persistence port (memory + PostgreSQL, same
// semantics). Deposit identity is custody_deposit_id (unique).
type Store interface {
	Ping(ctx context.Context) error
	UpsertAddress(ctx context.Context, a AddressRecord) error
	AddressByUIDNetwork(ctx context.Context, uid, network, assetID string) (AddressRecord, error)
	AddressByWallet(ctx context.Context, walletID, network string) (AddressRecord, error)
	ListAddresses(ctx context.Context, uid string) ([]AddressRecord, error)
	DueProvisioning(ctx context.Context, now time.Time, limit int) ([]AddressRecord, error)

	UpsertDeposit(ctx context.Context, d Deposit) error
	DepositByCustodyID(ctx context.Context, custodyID string) (Deposit, error)
	DepositByID(ctx context.Context, id string) (Deposit, error)
	ListDepositsByUID(ctx context.Context, uid string) ([]Deposit, error)
	ListWalletIDs(ctx context.Context) ([]string, error)
	ListAllDeposits(ctx context.Context, limit int) ([]Deposit, error)

	InsertCustodyEvent(ctx context.Context, e CustodyEvent) error
	PendingCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error)
	ListCustodyEvents(ctx context.Context, limit int) ([]CustodyEvent, error)
	UpdateCustodyEvent(ctx context.Context, eventID, status, detail string) error
	CustodyEventByID(ctx context.Context, eventID string) (CustodyEvent, error)
	// RecordCustodyEventAttempt counts one processing pass over the event
	// (ProcessPendingEvents / RetryEvent); see CustodyEvent.Attempts.
	RecordCustodyEventAttempt(ctx context.Context, eventID string) error
}
