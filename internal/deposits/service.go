package deposits

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
)

type Service struct {
	Store   Store
	Ledger  *ledger.Service
	Custody custody.Port
	// Enabled is operator policy: "network:ASSET" entries allowed to
	// provision/credit in sandbox. Empty (default) disables deposits.
	Enabled map[string]bool
	// WebhookSecret + Environment bind webhook verification to one
	// endpoint/environment. Empty secret refuses webhooks.
	WebhookSecret string
	Environment   string // sandbox | testnet
	Now           func() time.Time

	mu sync.Mutex // serializes ingest/credit in-process; ledger idempotency is the durable guard
}

func NewService(store Store, led *ledger.Service, port custody.Port, enabled []string, webhookSecret, env string) *Service {
	m := map[string]bool{}
	for _, e := range enabled {
		m[e] = true
	}
	if port == nil {
		port = custody.Unavailable{}
	}
	return &Service{
		Store: store, Ledger: led, Custody: port, Enabled: m,
		WebhookSecret: webhookSecret, Environment: env,
		Now: func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

func workerPrincipal() identity.Principal {
	return identity.Principal{ID: "velix-custody-worker", Realm: identity.RealmService}
}

func (s *Service) variant(network, assetID string) (assets.NetworkAsset, error) {
	v, ok := assets.LookupVariant(network, assetID)
	if !ok {
		return v, fmt.Errorf("%w: %s:%s", ErrUnsupported, network, assetID)
	}
	if !s.Enabled[network+":"+assetID] {
		return v, fmt.Errorf("%w: %s:%s", ErrDisabled, network, assetID)
	}
	if err := assets.EnableCheck(v); err != nil {
		return v, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return v, nil
}

// RequestAddress returns the customer's deposit address record, creating a
// provisioning job and attempting Custodium find-or-create. A 409 leaves
// an honest provisioning record (no address) for the retry worker.
func (s *Service) RequestAddress(ctx context.Context, uid, network, assetID string) (AddressRecord, error) {
	if _, err := s.variant(network, assetID); err != nil {
		return AddressRecord{}, err
	}
	rec, err := s.Store.AddressByUIDNetwork(ctx, uid, network, assetID)
	if err == nil && rec.Status == AddressActive && rec.Address != "" {
		return rec, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return AddressRecord{}, err
	}
	if errors.Is(err, ErrNotFound) {
		rec = AddressRecord{
			ID: newID("daddr_"), OwnerUID: uid, Network: network, AssetID: assetID,
			Status: AddressProvisioning, CreatedAt: s.now(), UpdatedAt: s.now(),
		}
		if err := s.Store.UpsertAddress(ctx, rec); err != nil {
			return AddressRecord{}, err
		}
	}
	return s.attemptProvision(ctx, rec)
}

func (s *Service) attemptProvision(ctx context.Context, rec AddressRecord) (AddressRecord, error) {
	addr, err := s.Custody.EnsureDepositAddress(ctx, rec.OwnerUID, rec.Network)
	rec.Attempts++
	rec.UpdatedAt = s.now()
	if err != nil {
		rec.Status = AddressProvisioning
		rec.LastError = err.Error()
		// Bounded exponential backoff: 30s, 60s, 120s ... capped 15m.
		backoff := 30 * time.Second << min(rec.Attempts-1, 5)
		next := s.now().Add(backoff)
		rec.NextRetryAt = &next
		_ = s.Store.UpsertAddress(ctx, rec)
		if errors.Is(err, custody.ErrProvisioning) {
			return rec, nil // pending UX state, not a failure to hide
		}
		return rec, err
	}
	// Custody-returned deposit address must pass the same checksum
	// validators as withdrawal destinations before it is shown active.
	canonical, err := assets.NormalizeAddress(rec.Network, addr.Address)
	if err == nil {
		var memo string
		memo, err = assets.ValidateMemo(rec.Network, addr.Memo)
		if err == nil {
			rec.WalletID, rec.Address, rec.Memo = addr.WalletID, canonical, memo
		}
	}
	if err != nil {
		rec.Status = AddressProvisioning
		rec.LastError = "custody returned invalid deposit address/memo: " + err.Error()
		backoff := 30 * time.Second << min(rec.Attempts-1, 5)
		next := s.now().Add(backoff)
		rec.NextRetryAt = &next
		_ = s.Store.UpsertAddress(ctx, rec)
		return rec, fmt.Errorf("%w: %v", ErrValidation, err)
	}
	rec.Status, rec.LastError, rec.NextRetryAt = AddressActive, "", nil
	if err := s.Store.UpsertAddress(ctx, rec); err != nil {
		return AddressRecord{}, err
	}
	return rec, nil
}

// ProcessProvisioningJobs retries due provisioning jobs (worker tick).
func (s *Service) ProcessProvisioningJobs(ctx context.Context, limit int) (int, error) {
	due, err := s.Store.DueProvisioning(ctx, s.now(), limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, rec := range due {
		if _, err := s.variant(rec.Network, rec.AssetID); err != nil {
			continue
		}
		if _, err := s.attemptProvision(ctx, rec); err == nil {
			done++
		}
	}
	return done, nil
}

func (s *Service) ListAddresses(ctx context.Context, uid string) ([]AddressRecord, error) {
	return s.Store.ListAddresses(ctx, uid)
}

func (s *Service) ListDeposits(ctx context.Context, uid string) ([]Deposit, error) {
	return s.Store.ListDepositsByUID(ctx, uid)
}

// GetDeposit returns a deposit only to its owner (customer path).
func (s *Service) GetDeposit(ctx context.Context, uid, id string) (Deposit, error) {
	d, err := s.Store.DepositByID(ctx, id)
	if err != nil {
		return Deposit{}, err
	}
	if d.OwnerUID != uid {
		return Deposit{}, ErrNotFound // do not leak existence
	}
	return d, nil
}

// GetDepositStaff is the CS/finance read path (handler enforces RBAC and
// redaction; there is no credit-by-hand operation anywhere).
func (s *Service) GetDepositStaff(ctx context.Context, id string) (Deposit, error) {
	return s.Store.DepositByID(ctx, id)
}

// --- Webhook intake ---

type webhookEnvelope struct {
	ID   string         `json:"id"`
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

// ReceiveWebhook verifies, persists to the ledger inbox (unique
// provider/environment/event + body hash) BEFORE acknowledging, and queues
// async processing. Duplicate identical deliveries ack as duplicates;
// altered duplicates are quarantined by the inbox and rejected.
func (s *Service) ReceiveWebhook(ctx context.Context, eventID, eventType, signature string, body []byte) (string, error) {
	if len(body) > 1<<20 {
		return "", fmt.Errorf("%w: webhook body too large", ErrValidation)
	}
	if eventID == "" || eventType == "" {
		return "", fmt.Errorf("%w: event id/type headers required", ErrValidation)
	}
	if err := custody.VerifyWebhook(s.WebhookSecret, signature, body, s.now(), 5*time.Minute); err != nil {
		return "", err
	}
	var env webhookEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("%w: webhook body not JSON", ErrValidation)
	}
	if env.ID != eventID || env.Type != eventType {
		return "", fmt.Errorf("%w: webhook header/body id or type mismatch", ErrValidation)
	}
	provider := "custodium:" + s.Environment
	status, err := s.Ledger.ReceiveInbox(ctx, provider, eventID, body)
	if err != nil {
		return status, err // quarantined altered duplicate
	}
	if status == "accepted" {
		if err := s.Store.InsertCustodyEvent(ctx, CustodyEvent{
			EventID: eventID, EventType: eventType, Status: "pending",
			Body: append([]byte(nil), body...), CreatedAt: s.now(), UpdatedAt: s.now(),
		}); err != nil {
			return "", err
		}
	}
	return status, nil
}

// ProcessPendingEvents is the async worker: re-fetch canonical upstream
// state before any credit. Unknown event types are ignored explicitly
// (withdrawal/sweep events are Phase 5).
func (s *Service) ProcessPendingEvents(ctx context.Context, limit int) (int, error) {
	events, err := s.Store.PendingCustodyEvents(ctx, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, e := range events {
		// V22: every processing pass counts as an attempt (delivery
		// itself was attempt 1 at receipt).
		_ = s.Store.RecordCustodyEventAttempt(ctx, e.EventID)
		status, detail := "processed", ""
		if e.EventType != "deposit.credited" {
			status, detail = "ignored", "event type not handled by deposits (withdrawal/sweep routed separately)"
		} else if err := s.processDepositEvent(ctx, e); err != nil {
			status, detail = "failed", err.Error()
		}
		if err := s.Store.UpdateCustodyEvent(ctx, e.EventID, status, detail); err != nil {
			return done, err
		}
		if status == "processed" || status == "ignored" {
			done++
		}
	}
	return done, nil
}

// RetryEvent reprocesses one failed/pending custody event now via the
// same canonical re-fetch path (exactly-once credit keys unchanged).
// Processed/ignored events are refused: never reprocessed.
func (s *Service) RetryEvent(ctx context.Context, eventID string) (CustodyEvent, error) {
	e, err := s.Store.CustodyEventByID(ctx, eventID)
	if err != nil {
		return CustodyEvent{}, err
	}
	if e.Status != "failed" && e.Status != "pending" {
		return CustodyEvent{}, ErrState
	}
	// V22: a manual retry counts as an attempt.
	_ = s.Store.RecordCustodyEventAttempt(ctx, eventID)
	status, detail := "processed", ""
	if e.EventType != "deposit.credited" {
		status, detail = "ignored", "event type not handled by deposits (withdrawal/sweep routed separately)"
	} else if err := s.processDepositEvent(ctx, e); err != nil {
		status, detail = "failed", err.Error()
	}
	if err := s.Store.UpdateCustodyEvent(ctx, e.EventID, status, detail); err != nil {
		return CustodyEvent{}, err
	}
	e.Status, e.Detail, e.Body = status, detail, nil
	// Re-read so the returned event carries the counted attempt.
	if fresh, err := s.Store.CustodyEventByID(ctx, eventID); err == nil {
		fresh.Body = nil
		return fresh, nil
	}
	return e, nil
}

func (s *Service) processDepositEvent(ctx context.Context, e CustodyEvent) error {
	var env webhookEnvelope
	if err := json.Unmarshal(e.Body, &env); err != nil {
		return err
	}
	depositID, _ := env.Data["deposit_id"].(string)
	walletID, _ := env.Data["wallet_id"].(string)
	if depositID == "" || walletID == "" {
		return fmt.Errorf("%w: deposit event missing deposit_id/wallet_id", ErrValidation)
	}
	// Canonical re-fetch: never credit from the webhook payload alone.
	deposits, err := s.Custody.ListWalletDeposits(ctx, walletID)
	if err != nil {
		return err
	}
	for _, dep := range deposits {
		if dep.ID == depositID {
			_, err := s.IngestCanonical(ctx, dep)
			return err
		}
	}
	return fmt.Errorf("%w: canonical deposit %s not found upstream", ErrNotFound, depositID)
}

// PollAll reconciles every known wallet against Custodium, catching
// missed/out-of-order webhooks and reversals.
func (s *Service) PollAll(ctx context.Context) (int, error) {
	wallets, err := s.Store.ListWalletIDs(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, walletID := range wallets {
		deposits, err := s.Custody.ListWalletDeposits(ctx, walletID)
		if err != nil {
			return n, err
		}
		for _, dep := range deposits {
			if _, err := s.IngestCanonical(ctx, dep); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// IngestCanonical records one canonical upstream deposit and credits or
// reverses exactly once. It is the single credit path.
func (s *Service) IngestCanonical(ctx context.Context, up custody.Deposit) (Deposit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ingest(ctx, up)
}

func (s *Service) ingest(ctx context.Context, up custody.Deposit) (Deposit, error) {
	if up.ID == "" || up.WalletID == "" || up.TxHash == "" {
		return Deposit{}, fmt.Errorf("%w: canonical deposit missing id/wallet/tx", ErrValidation)
	}
	network, ok := custody.VelixNetwork(up.Network)
	if !ok {
		return Deposit{}, fmt.Errorf("%w: network %q", ErrUnsupported, up.Network)
	}
	// Owner from the verified wallet projection, never from payload PII.
	wallet, err := s.Custody.GetWallet(ctx, up.WalletID)
	if err != nil {
		return Deposit{}, err
	}
	uid := wallet.ExternalCustomerID
	if !strings.HasPrefix(uid, "vx_") || strings.Contains(uid, "@") {
		return Deposit{}, fmt.Errorf("%w: wallet owner is not an opaque vx_ UID", ErrUnsupported)
	}
	existing, err := s.Store.DepositByCustodyID(ctx, up.ID)
	found := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Deposit{}, err
	}
	rec := existing
	if !found {
		rec = Deposit{
			ID: newID("dep_"), CustodyDepositID: up.ID, CreatedAt: s.now(),
		}
	}
	rec.OwnerUID, rec.WalletID, rec.Network = uid, up.WalletID, network
	rec.AssetID, rec.Contract, rec.TxHash = up.AssetSymbol, up.ContractOrMintAddress, up.TxHash
	rec.FromAddress, rec.ToAddress = up.FromAddress, up.ToAddress
	rec.AmountAtomic = up.AmountAtomic
	if _, ok := new(big.Int).SetString(strings.TrimSpace(up.AmountAtomic), 10); !ok {
		rec.AmountAtomic = "0" // invalid upstream amount; status set below
	}
	rec.Confirmations, rec.ConfirmationsRequired = up.Confirmations, up.ConfirmationsRequired
	rec.BlockNumber = up.BlockNumber
	rec.Held = up.Held
	rec.UpdatedAt = s.now()

	// Reversal of an already-credited deposit.
	if up.Status == "reorged_out" {
		if rec.Status == DepositCredited && rec.JournalID != "" {
			// Freeze flag if the user already spent the funds (deficit).
			balances, _ := s.Ledger.UserBalances(ctx, uid)
			for _, b := range balances {
				if b.AssetID == rec.AssetID {
					canonical, _ := ledger.ParseAtomic(rec.CanonicalAmountAtomic)
					if b.Available.Cmp(canonical) < 0 {
						rec.FreezeRequired = true
					}
				}
			}
			journal, _, err := s.Ledger.ReverseDepositJournal(ctx, workerPrincipal(),
				rec.JournalID, "custody deposit reorged out: "+up.ID,
				"deposit:"+up.ID+":reverse")
			if err != nil {
				return Deposit{}, err
			}
			rec.ReversalJournalID = journal.ID
		}
		rec.Status = DepositReversed
		rec.Reason = "upstream reorged_out"
		if err := s.Store.UpsertDeposit(ctx, rec); err != nil {
			return Deposit{}, err
		}
		return rec, nil
	}
	if rec.Status == DepositCredited || rec.Status == DepositReversed {
		// Already settled locally; refresh confirmations only.
		if err := s.Store.UpsertDeposit(ctx, rec); err != nil {
			return Deposit{}, err
		}
		return rec, nil
	}

	// Identity + policy checks before any credit.
	variant, verr := s.variant(network, up.AssetSymbol)
	if verr != nil {
		rec.Status, rec.Reason = DepositUnsupported, verr.Error()
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	if variant.Kind == "token" && !strings.EqualFold(up.ContractOrMintAddress, variant.Contract) {
		rec.Status, rec.Reason = DepositUnsupported, "contract identity mismatch"
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	if variant.Kind == "native" && up.ContractOrMintAddress != "" {
		rec.Status, rec.Reason = DepositUnsupported, "native deposit with contract address"
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	// Destination must be the customer's verified active address.
	addr, err := s.Store.AddressByWallet(ctx, up.WalletID, network)
	if err != nil || addr.OwnerUID != uid || addr.Address == "" ||
		!strings.EqualFold(addr.Address, up.ToAddress) {
		rec.Status, rec.Reason = DepositUnsupported, "destination is not the verified deposit address"
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	amount, ok := new(big.Int).SetString(strings.TrimSpace(up.AmountAtomic), 10)
	if !ok || amount.Sign() <= 0 {
		rec.Status, rec.Reason = DepositUnsupported, "amount is not a positive integer"
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	canonical, err := assets.NetworkToCanonical(variant, amount)
	if err != nil {
		rec.Status, rec.Reason = DepositUnsupported, "amount not exactly representable: "+err.Error()
		_ = s.Store.UpsertDeposit(ctx, rec)
		return rec, nil
	}
	rec.CanonicalAmountAtomic = canonical.String()

	creditable := up.Status == "credited" && !up.Held &&
		(up.ConfirmationsRequired == 0 || up.Confirmations >= up.ConfirmationsRequired)
	if !creditable {
		switch {
		case up.Held:
			rec.Status, rec.Reason = DepositHeld, "held upstream"
		case up.Confirmations > 0:
			rec.Status, rec.Reason = DepositConfirming, "awaiting confirmations"
		default:
			rec.Status, rec.Reason = DepositDetected, "observed upstream"
		}
		if err := s.Store.UpsertDeposit(ctx, rec); err != nil {
			return Deposit{}, err
		}
		return rec, nil
	}
	canonicalAmount, err := ledger.FromBig(canonical)
	if err != nil {
		return Deposit{}, err
	}
	journal, _, err := s.Ledger.DepositCredit(ctx, workerPrincipal(), uid,
		up.AssetSymbol, canonicalAmount, "deposit:"+up.ID+":credit")
	if err != nil {
		return Deposit{}, err
	}
	rec.Status, rec.JournalID, rec.Reason = DepositCredited, journal.ID, ""
	if err := s.Store.UpsertDeposit(ctx, rec); err != nil {
		return Deposit{}, err
	}
	return rec, nil
}

// NetworkStatuses builds the public read model. Custody health is checked
// live; any doubt reports unknown/disabled, never healthy.
func (s *Service) NetworkStatuses(ctx context.Context) []NetworkStatus {
	healthOK := false
	if len(s.Enabled) > 0 {
		hctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		healthOK = s.Custody.Health(hctx) == nil
		cancel()
	}
	var out []NetworkStatus
	for _, v := range assets.Variants() {
		st := NetworkStatus{
			Network: v.Network, AssetID: v.AssetID,
			DepositStatus: "disabled", WithdrawalStatus: "unavailable",
			Disclosure: v.Disclosure, UpdatedAt: s.now().Format(time.RFC3339),
		}
		if s.Enabled[v.Network+":"+v.AssetID] {
			if assets.EnableCheck(v) != nil {
				st.DepositStatus = "unknown"
			} else if healthOK {
				st.DepositStatus = "healthy"
			} else {
				st.DepositStatus = "unknown"
			}
		}
		out = append(out, st)
	}
	return out
}
