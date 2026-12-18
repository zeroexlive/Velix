package ledger

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/rbac"
)

type Service struct {
	Store Store
	// SandboxCredit enables the internal sandbox credit journal. It must
	// only be set in sandbox environment; it is not a deposit path.
	SandboxCredit bool
	Now           func() time.Time
}

func NewService(store Store, sandboxCredit bool) *Service {
	return &Service{Store: store, SandboxCredit: sandboxCredit, Now: func() time.Time { return time.Now().UTC() }}
}

func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

func payloadHash(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:])
}

func validateUID(uid string) error {
	if !strings.HasPrefix(uid, "vx_") || strings.Contains(uid, "@") || len(uid) < 8 {
		return fmt.Errorf("%w: owner must be opaque vx_ UID", ErrValidation)
	}
	return nil
}

func validateAmount(a Amount) error {
	if a.Sign() <= 0 {
		return fmt.Errorf("%w: amount must be positive", ErrValidation)
	}
	_, err := FromBig(a.Big())
	return err
}

func validateAsset(assetID string) error {
	if _, ok := assets.Lookup(assetID); !ok {
		return fmt.Errorf("%w: %s", assets.ErrUnknownAsset, assetID)
	}
	return nil
}

func validateKey(key string) error {
	if len(strings.TrimSpace(key)) < 8 || len(key) > 200 {
		return fmt.Errorf("%w: idempotency key required (8-200 chars)", ErrValidation)
	}
	return nil
}

// validateLines enforces per-asset balance and line sanity.
func validateLines(lines []Line) error {
	if len(lines) < 2 {
		return fmt.Errorf("%w: at least two lines", ErrValidation)
	}
	debits := map[string]Amount{}
	credits := map[string]Amount{}
	for _, l := range lines {
		if err := validateAsset(l.Account.AssetID); err != nil {
			return err
		}
		if err := validateAmount(l.Amount); err != nil {
			return err
		}
		switch l.Side {
		case Debit:
			debits[l.Account.AssetID] = debits[l.Account.AssetID].Add(l.Amount)
		case Credit:
			credits[l.Account.AssetID] = credits[l.Account.AssetID].Add(l.Amount)
		default:
			return fmt.Errorf("%w: invalid side %q", ErrValidation, l.Side)
		}
	}
	for assetID, d := range debits {
		if d.Cmp(credits[assetID]) != 0 {
			return fmt.Errorf("%w: asset %s debit %s != credit %s", ErrUnbalanced, assetID, d, credits[assetID])
		}
	}
	for assetID, c := range credits {
		if c.Cmp(debits[assetID]) != 0 {
			return fmt.Errorf("%w: asset %s", ErrUnbalanced, assetID)
		}
	}
	return nil
}

type postRequest struct {
	operation  string
	key        string
	hash       string
	actorID    string
	reason     string
	reversalOf string
	lines      []Line
	mutate     func(ctx context.Context, tx Tx, journalID string) error
}

// post is the single journal-posting path: idempotency, deterministic
// account locking, nonnegative enforcement, balanced validation, outbox
// in the same transaction.
func (s *Service) post(ctx context.Context, req postRequest) (Journal, bool, error) {
	if err := validateKey(req.key); err != nil {
		return Journal{}, false, err
	}
	if err := validateLines(req.lines); err != nil {
		return Journal{}, false, err
	}
	journal := Journal{
		ID: newID("jrn_"), Operation: req.operation, IdempotencyKey: req.key,
		ActorID: req.actorID, Reason: req.reason, ReversalOf: req.reversalOf,
		CreatedAt: s.Now(), Lines: req.lines,
	}
	replayed := false
	err := s.Store.WithTx(ctx, func(tx Tx) error {
		hash, existingID, found, err := tx.Idempotency(ctx, req.key)
		if err != nil {
			return err
		}
		if found {
			if hash != req.hash {
				return ErrIdempotencyConflict
			}
			j, err := tx.JournalByID(ctx, existingID)
			if err != nil {
				return err
			}
			journal = j
			replayed = true
			return nil
		}
		// Deterministic lock order: sorted unique account IDs.
		byID := map[string]Account{}
		for _, l := range req.lines {
			byID[l.Account.ID] = l.Account
		}
		ids := make([]string, 0, len(byID))
		for id := range byID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		accounts := make([]Account, 0, len(ids))
		for _, id := range ids {
			accounts = append(accounts, byID[id])
		}
		if err := tx.EnsureAccounts(ctx, accounts); err != nil {
			return err
		}
		// V30: batched balance lock/read when the store supports
		// it (PostgreSQL: one statement, sorted lock order);
		// per-row fallback otherwise (memory store).
		balances := map[string]Amount{}
		if bt, ok := tx.(interface {
			BalancesForUpdate(ctx context.Context, accountIDs []string) (map[string]Amount, error)
		}); ok {
			var err error
			balances, err = bt.BalancesForUpdate(ctx, ids)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if _, ok := balances[id]; !ok {
					return ErrNotFound
				}
			}
		} else {
			for _, id := range ids {
				b, err := tx.BalanceForUpdate(ctx, id)
				if err != nil {
					return err
				}
				balances[id] = b
			}
		}
		for _, l := range req.lines {
			delta := l.Amount
			if l.Side != l.Account.NormalSide {
				delta = delta.Neg()
			}
			balances[l.Account.ID] = balances[l.Account.ID].Add(delta)
		}
		for _, id := range ids {
			acc := byID[id]
			if !acc.AllowNegative && balances[id].Sign() < 0 {
				return fmt.Errorf("%w: account %s", ErrInsufficientFunds, id)
			}
			if _, err := FromBig(balances[id].Big()); err != nil {
				return err
			}
		}
		if err := tx.InsertJournal(ctx, journal); err != nil {
			return err
		}
		if bt, ok := tx.(interface {
			SetBalances(ctx context.Context, balances map[string]Amount) error
		}); ok {
			if err := bt.SetBalances(ctx, balances); err != nil {
				return err
			}
		} else {
			for _, id := range ids {
				if err := tx.SetBalance(ctx, id, balances[id]); err != nil {
					return err
				}
			}
		}
		payload, _ := json.Marshal(map[string]any{
			"journal_id": journal.ID, "operation": journal.Operation,
			"lines": len(journal.Lines),
		})
		if err := tx.InsertOutbox(ctx, OutboxEvent{
			ID: newID("evt_"), Topic: "ledger.journal.posted",
			AggregateID: journal.ID, Payload: string(payload), CreatedAt: s.Now(),
		}); err != nil {
			return err
		}
		if req.mutate != nil {
			if err := req.mutate(ctx, tx, journal.ID); err != nil {
				return err
			}
		}
		return tx.PutIdempotency(ctx, req.key, req.hash, journal.ID)
	})
	if err != nil {
		if s.Store.InUnitOfWork(ctx) {
			// V30: inside an ambient unit of work the transaction
			// may be aborted and the whole command rolls back;
			// there is no winner to replay against. Surface the
			// error; the caller aborts the unit of work.
			return Journal{}, false, err
		}
		// Concurrent duplicate submission: the winner may have committed
		// after our idempotency check (unique-key violation on insert).
		// Re-check once and replay/conflict instead of surfacing raw DB error.
		var existing Journal
		found := false
		_ = s.Store.WithTx(ctx, func(tx Tx) error {
			hash, existingID, ok, e := tx.Idempotency(ctx, req.key)
			if e != nil || !ok {
				return e
			}
			if hash != req.hash {
				return ErrIdempotencyConflict
			}
			existing, e = tx.JournalByID(ctx, existingID)
			found = e == nil
			return e
		})
		if found {
			return existing, true, nil
		}
		return Journal{}, false, err
	}
	return journal, replayed, nil
}

func requireService(actor identity.Principal) error {
	if actor.Validate() != nil || actor.Realm != identity.RealmService {
		return ErrForbidden
	}
	return nil
}

// SandboxCreditJournal credits a user from the custody-asset control
// account. SANDBOX/INTERNAL ONLY: gated by Service.SandboxCredit and a
// service principal. This is not a deposit path and must never be wired
// to a public endpoint or presented as a real deposit.
func (s *Service) SandboxCreditJournal(ctx context.Context, actor identity.Principal, uid, assetID string, amount Amount, key string) (Journal, bool, error) {
	if !s.SandboxCredit {
		return Journal{}, false, ErrSandboxOnly
	}
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	if err := validateUID(uid); err != nil {
		return Journal{}, false, err
	}
	return s.post(ctx, postRequest{
		operation: "sandbox_credit", key: key, actorID: actor.ID,
		hash: payloadHash("sandbox_credit", uid, assetID, amount.String()),
		lines: []Line{
			{Account: CustodyAsset(assetID), Side: Debit, Amount: amount},
			{Account: UserAvailable(uid, assetID), Side: Credit, Amount: amount},
		},
	})
}

// DepositCredit posts a verified custody deposit: Dr custody-asset
// control / Cr user available. Service-principal only; the deposits
// service must have re-fetched the canonical upstream deposit and checked
// asset/network identity, amount precision and ownership first. The
// idempotency key is the stable deposit identity, so duplicate webhooks
// and polling can never double-credit.
func (s *Service) DepositCredit(ctx context.Context, actor identity.Principal, uid, assetID string, amount Amount, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	if err := validateUID(uid); err != nil {
		return Journal{}, false, err
	}
	return s.post(ctx, postRequest{
		operation: "deposit_credit", key: key, actorID: actor.ID,
		hash: payloadHash("deposit_credit", uid, assetID, amount.String()),
		lines: []Line{
			{Account: CustodyAsset(assetID), Side: Debit, Amount: amount},
			{Account: UserAvailable(uid, assetID), Side: Credit, Amount: amount},
		},
	})
}

// Transfer moves available balance between users, with an explicit fee
// credited to fee income (fee may be zero; gross is debited from sender).
func (s *Service) Transfer(ctx context.Context, actor identity.Principal, fromUID, toUID, assetID string, gross, fee Amount, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	if err := validateUID(fromUID); err != nil {
		return Journal{}, false, err
	}
	if err := validateUID(toUID); err != nil {
		return Journal{}, false, err
	}
	if fromUID == toUID {
		return Journal{}, false, fmt.Errorf("%w: self transfer", ErrValidation)
	}
	if fee.Sign() < 0 || fee.Cmp(gross) >= 0 {
		return Journal{}, false, fmt.Errorf("%w: fee must be >=0 and < gross", ErrValidation)
	}
	lines := []Line{
		{Account: UserAvailable(fromUID, assetID), Side: Debit, Amount: gross},
		{Account: UserAvailable(toUID, assetID), Side: Credit, Amount: gross.Sub(fee)},
	}
	if fee.Sign() > 0 {
		lines = append(lines, Line{Account: FeeIncome(assetID), Side: Credit, Amount: fee})
	}
	return s.post(ctx, postRequest{
		operation: "transfer", key: key, actorID: actor.ID,
		hash:  payloadHash("transfer", fromUID, toUID, assetID, gross.String(), fee.String()),
		lines: lines,
	})
}

// ReferralPayout pays accrued referral commission from fee income to
// the referrer's available balance: Dr fee income / Cr user available.
// Service-principal only; the referral service enforces maker-checker
// and accrued-commission coverage before calling. Fee income is
// nonnegative, so a payout can never exceed fees actually collected.
func (s *Service) ReferralPayout(ctx context.Context, actor identity.Principal, uid, assetID string, amount Amount, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	if err := validateUID(uid); err != nil {
		return Journal{}, false, err
	}
	if amount.Sign() <= 0 {
		return Journal{}, false, fmt.Errorf("%w: payout amount must be positive", ErrValidation)
	}
	// V34: collected fees may sit in the legacy account and/or
	// per-symbol settlement accounts. Allocate the debit
	// deterministically (legacy first, then per-symbol in
	// account-ID order, each up to its balance) in one balanced
	// journal. Payouts are rare maker-checker operations; touching
	// several fee rows here does not re-serialize settlement. A
	// concurrent payout can make this snapshot stale — the posting
	// path still enforces nonnegative balances atomically, so an
	// over-allocation fails instead of overdrawing. Insufficient
	// total falls through to the single legacy debit, which fails
	// nonnegative exactly as pre-V34.
	lines := []Line{{Account: FeeIncome(assetID), Side: Debit, Amount: amount}}
	if all, err := s.Store.ListAccountBalances(ctx); err == nil {
		var feeAccounts []AccountBalance
		for _, ab := range all {
			if ab.Account.Kind == KindFeeIncome && ab.Account.AssetID == assetID && ab.Balance.Sign() > 0 {
				feeAccounts = append(feeAccounts, ab)
			}
		}
		sort.Slice(feeAccounts, func(i, j int) bool {
			legacyI := feeAccounts[i].Account.OwnerID == "velix"
			legacyJ := feeAccounts[j].Account.OwnerID == "velix"
			if legacyI != legacyJ {
				return legacyI
			}
			return feeAccounts[i].Account.ID < feeAccounts[j].Account.ID
		})
		remaining := amount
		var allocated []Line
		for _, ab := range feeAccounts {
			if remaining.Sign() == 0 {
				break
			}
			take := ab.Balance
			if take.Cmp(remaining) > 0 {
				take = remaining
			}
			allocated = append(allocated, Line{Account: ab.Account, Side: Debit, Amount: take})
			remaining = remaining.Sub(take)
		}
		if remaining.Sign() == 0 && len(allocated) > 0 {
			lines = allocated
		}
	}
	lines = append(lines, Line{Account: UserAvailable(uid, assetID), Side: Credit, Amount: amount})
	return s.post(ctx, postRequest{
		operation: "referral_payout", key: key, actorID: actor.ID,
		hash:  payloadHash("referral_payout", uid, assetID, amount.String()),
		lines: lines,
	})
}

// PlaceHold reserves available balance into the user's hold account.
func (s *Service) PlaceHold(ctx context.Context, actor identity.Principal, uid, assetID string, amount Amount, purpose, key string) (Hold, bool, error) {
	if err := requireService(actor); err != nil {
		return Hold{}, false, err
	}
	if err := validateUID(uid); err != nil {
		return Hold{}, false, err
	}
	if strings.TrimSpace(purpose) == "" {
		return Hold{}, false, fmt.Errorf("%w: hold purpose required", ErrValidation)
	}
	hold := Hold{
		ID: newID("hold_"), OwnerUID: uid, AssetID: assetID, Amount: amount,
		Remaining: amount, Purpose: purpose, Status: HoldActive,
		CreatedAt: s.Now(), UpdatedAt: s.Now(),
	}
	journal, replayed, err := s.post(ctx, postRequest{
		operation: "hold_place", key: key, actorID: actor.ID,
		hash: payloadHash("hold_place", uid, assetID, amount.String(), purpose),
		lines: []Line{
			{Account: UserAvailable(uid, assetID), Side: Debit, Amount: amount},
			{Account: UserHold(uid, assetID), Side: Credit, Amount: amount},
		},
		mutate: func(ctx context.Context, tx Tx, journalID string) error {
			hold.JournalID = journalID
			return tx.CreateHold(ctx, hold)
		},
	})
	if err != nil {
		return Hold{}, false, err
	}
	if replayed {
		var existing Hold
		err := s.Store.WithTx(ctx, func(tx Tx) error {
			var err error
			existing, err = tx.HoldByJournal(ctx, journal.ID)
			return err
		})
		if err != nil {
			return Hold{}, false, err
		}
		return existing, true, nil
	}
	hold.JournalID = journal.ID
	return hold, false, nil
}

func (s *Service) settleHold(ctx context.Context, actor identity.Principal, holdID string, amount Amount, dest Account, operation, key string) (Hold, bool, error) {
	if err := requireService(actor); err != nil {
		return Hold{}, false, err
	}
	if err := validateAmount(amount); err != nil {
		return Hold{}, false, err
	}
	var result Hold
	// Read hold first to build lines; state is re-checked inside the
	// posting transaction via mutate (remaining/status), and balance
	// nonnegative enforcement prevents over-settlement racing.
	var hold Hold
	if err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		hold, err = tx.HoldByID(ctx, holdID)
		return err
	}); err != nil {
		return Hold{}, false, err
	}
	if dest.AssetID != hold.AssetID {
		return Hold{}, false, fmt.Errorf("%w: destination asset mismatch", ErrValidation)
	}
	journal, replayed, err := s.post(ctx, postRequest{
		operation: operation, key: key, actorID: actor.ID,
		hash: payloadHash(operation, holdID, amount.String(), dest.ID),
		lines: []Line{
			{Account: UserHold(hold.OwnerUID, hold.AssetID), Side: Debit, Amount: amount},
			{Account: dest, Side: Credit, Amount: amount},
		},
		mutate: func(ctx context.Context, tx Tx, journalID string) error {
			cur, err := tx.HoldByID(ctx, holdID)
			if err != nil {
				return err
			}
			if cur.Status == HoldReleased || cur.Status == HoldConsumed {
				return ErrHoldState
			}
			if amount.Cmp(cur.Remaining) > 0 {
				return fmt.Errorf("%w: settle exceeds remaining hold", ErrHoldState)
			}
			cur.Remaining = cur.Remaining.Sub(amount)
			cur.UpdatedAt = s.Now()
			if cur.Remaining.IsZero() {
				if operation == "hold_release" {
					cur.Status = HoldReleased
				} else {
					cur.Status = HoldConsumed
				}
			} else {
				cur.Status = HoldPartial
			}
			result = cur
			return tx.UpdateHold(ctx, cur)
		},
	})
	_ = journal
	if err != nil {
		return Hold{}, false, err
	}
	if replayed {
		if err := s.Store.WithTx(ctx, func(tx Tx) error {
			var err error
			result, err = tx.HoldByID(ctx, holdID)
			return err
		}); err != nil {
			return Hold{}, false, err
		}
	}
	return result, replayed, nil
}

// ReleaseHold returns held funds to available (exact remaining tracked).
func (s *Service) ReleaseHold(ctx context.Context, actor identity.Principal, holdID string, amount Amount, key string) (Hold, bool, error) {
	var hold Hold
	if err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		hold, err = tx.HoldByID(ctx, holdID)
		return err
	}); err != nil {
		return Hold{}, false, err
	}
	return s.settleHold(ctx, actor, holdID, amount, UserAvailable(hold.OwnerUID, hold.AssetID), "hold_release", key)
}

// ConsumeHold settles held funds to a destination account (e.g. fee
// income or a counterparty available account in later phases).
func (s *Service) ConsumeHold(ctx context.Context, actor identity.Principal, holdID string, amount Amount, dest Account, key string) (Hold, bool, error) {
	return s.settleHold(ctx, actor, holdID, amount, dest, "hold_consume", key)
}

// ProposeAdjustment records a maker proposal; no journal is posted.
func (s *Service) ProposeAdjustment(ctx context.Context, maker identity.Principal, uid, assetID, direction string, amount Amount, reason, key string) (Adjustment, bool, error) {
	if !rbac.Authorize(maker, rbac.PermJournalPropose) {
		return Adjustment{}, false, ErrForbidden
	}
	if err := validateUID(uid); err != nil {
		return Adjustment{}, false, err
	}
	if err := validateAsset(assetID); err != nil {
		return Adjustment{}, false, err
	}
	if err := validateAmount(amount); err != nil {
		return Adjustment{}, false, err
	}
	if direction != "credit" && direction != "debit" {
		return Adjustment{}, false, fmt.Errorf("%w: direction credit|debit", ErrValidation)
	}
	if strings.TrimSpace(reason) == "" {
		return Adjustment{}, false, fmt.Errorf("%w: adjustment reason required", ErrValidation)
	}
	if err := validateKey(key); err != nil {
		return Adjustment{}, false, err
	}
	hash := payloadHash("adjustment", maker.ID, uid, assetID, direction, amount.String(), reason)
	adj := Adjustment{
		ID: newID("adj_"), IdempotencyKey: key, PayloadHash: hash, MakerID: maker.ID,
		OwnerUID: uid, AssetID: assetID, Direction: direction, Amount: amount,
		Reason: reason, Status: AdjustmentProposed, CreatedAt: s.Now(), UpdatedAt: s.Now(),
	}
	replayed := false
	err := s.Store.WithTx(ctx, func(tx Tx) error {
		existing, err := tx.AdjustmentByKey(ctx, key)
		if err == nil {
			if existing.PayloadHash != hash {
				return ErrIdempotencyConflict
			}
			adj = existing
			replayed = true
			return nil
		}
		if err != ErrNotFound {
			return err
		}
		return tx.CreateAdjustment(ctx, adj)
	})
	return adj, replayed, err
}

// ApproveAdjustment posts the adjustment journal. Checker must hold
// finance.journal.approve and differ from the maker (separation of
// duties). CS holds neither permission.
func (s *Service) ApproveAdjustment(ctx context.Context, approver identity.Principal, adjustmentID, key string) (Adjustment, bool, error) {
	var adj Adjustment
	if err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		adj, err = tx.AdjustmentByID(ctx, adjustmentID)
		return err
	}); err != nil {
		return Adjustment{}, false, err
	}
	if !rbac.CanApprove(adj.MakerID, approver, rbac.PermJournalApprove) {
		return Adjustment{}, false, ErrForbidden
	}
	if adj.Status == AdjustmentApproved {
		return adj, true, nil
	}
	if adj.Status != AdjustmentProposed {
		return Adjustment{}, false, ErrAdjustmentState
	}
	var lines []Line
	if adj.Direction == "credit" {
		lines = []Line{
			{Account: AdjustmentClearing(adj.AssetID), Side: Debit, Amount: adj.Amount},
			{Account: UserAvailable(adj.OwnerUID, adj.AssetID), Side: Credit, Amount: adj.Amount},
		}
	} else {
		lines = []Line{
			{Account: UserAvailable(adj.OwnerUID, adj.AssetID), Side: Debit, Amount: adj.Amount},
			{Account: AdjustmentClearing(adj.AssetID), Side: Credit, Amount: adj.Amount},
		}
	}
	journal, replayed, err := s.post(ctx, postRequest{
		operation: "adjustment", key: key, actorID: approver.ID, reason: adj.Reason,
		hash:  payloadHash("adjustment_approve", adjustmentID),
		lines: lines,
		mutate: func(ctx context.Context, tx Tx, journalID string) error {
			cur, err := tx.AdjustmentByID(ctx, adjustmentID)
			if err != nil {
				return err
			}
			if cur.Status != AdjustmentProposed {
				return ErrAdjustmentState
			}
			cur.Status = AdjustmentApproved
			cur.ApproverID = approver.ID
			cur.JournalID = journalID
			cur.UpdatedAt = s.Now()
			adj = cur
			return tx.UpdateAdjustment(ctx, cur)
		},
	})
	if err != nil {
		return Adjustment{}, false, err
	}
	if replayed {
		_ = s.Store.WithTx(ctx, func(tx Tx) error {
			var err error
			adj, err = tx.AdjustmentByID(ctx, adjustmentID)
			return err
		})
	} else {
		adj.JournalID = journal.ID
	}
	return adj, replayed, nil
}

func (s *Service) RejectAdjustment(ctx context.Context, approver identity.Principal, adjustmentID string) (Adjustment, error) {
	var adj Adjustment
	err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		adj, err = tx.AdjustmentByID(ctx, adjustmentID)
		if err != nil {
			return err
		}
		if !rbac.CanApprove(adj.MakerID, approver, rbac.PermJournalApprove) {
			return ErrForbidden
		}
		if adj.Status != AdjustmentProposed {
			return ErrAdjustmentState
		}
		adj.Status = AdjustmentRejected
		adj.ApproverID = approver.ID
		adj.UpdatedAt = s.Now()
		return tx.UpdateAdjustment(ctx, adj)
	})
	return adj, err
}

// ReverseJournal posts the exact opposite of an existing journal.
// If a user-available debit would go negative and allowDeficit is set, the
// shortfall is debited to the user's deficit-receivable account instead
// (explicit reorg/clawback path); otherwise it is rejected.
func (s *Service) ReverseJournal(ctx context.Context, approver identity.Principal, journalID, reason string, allowDeficit bool, key string) (Journal, bool, error) {
	if !rbac.Authorize(approver, rbac.PermJournalApprove) {
		return Journal{}, false, ErrForbidden
	}
	return s.reverse(ctx, approver.ID, journalID, reason, allowDeficit, key)
}

// ReverseDepositJournal is the system reversal for a reorged-out custody
// deposit (service principal only, deficit path always explicit).
func (s *Service) ReverseDepositJournal(ctx context.Context, actor identity.Principal, journalID, reason, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	return s.reverse(ctx, actor.ID, journalID, reason, true, key)
}

func (s *Service) reverse(ctx context.Context, actorID, journalID, reason string, allowDeficit bool, key string) (Journal, bool, error) {
	if strings.TrimSpace(reason) == "" {
		return Journal{}, false, fmt.Errorf("%w: reversal reason required", ErrValidation)
	}
	orig, err := s.Store.JournalByID(ctx, journalID)
	if err != nil {
		return Journal{}, false, err
	}
	balances, err := s.Store.ListAccountBalances(ctx)
	if err != nil {
		return Journal{}, false, err
	}
	balByID := map[string]Amount{}
	for _, b := range balances {
		balByID[b.Account.ID] = b.Balance
	}
	var lines []Line
	for _, l := range orig.Lines {
		opp := Debit
		if l.Side == Debit {
			opp = Credit
		}
		if allowDeficit && opp == Debit && l.Account.Kind == KindUserAvailable {
			avail := balByID[l.Account.ID]
			if avail.Cmp(l.Amount) < 0 {
				if avail.Sign() > 0 {
					lines = append(lines, Line{Account: l.Account, Side: Debit, Amount: avail})
				}
				short := l.Amount.Sub(avail)
				if avail.Sign() < 0 {
					short = l.Amount
				}
				lines = append(lines, Line{
					Account: DeficitReceivable(l.Account.OwnerID, l.Account.AssetID),
					Side:    Debit, Amount: short,
				})
				continue
			}
		}
		lines = append(lines, Line{Account: l.Account, Side: opp, Amount: l.Amount})
	}
	return s.post(ctx, postRequest{
		operation: "reversal", key: key, actorID: actorID, reason: reason,
		reversalOf: journalID,
		hash:       payloadHash("reversal", journalID, reason, fmt.Sprint(allowDeficit)),
		lines:      lines,
	})
}

// --- Read models ---

func (s *Service) UserBalances(ctx context.Context, uid string) ([]UserBalance, error) {
	if err := validateUID(uid); err != nil {
		return nil, err
	}
	all, err := s.Store.ListAccountBalances(ctx)
	if err != nil {
		return nil, err
	}
	byAsset := map[string]*UserBalance{}
	for _, ab := range all {
		if ab.Account.OwnerID != uid || ab.Account.OwnerType != "user" {
			continue
		}
		ub, ok := byAsset[ab.Account.AssetID]
		if !ok {
			a, _ := assets.Lookup(ab.Account.AssetID)
			ub = &UserBalance{AssetID: ab.Account.AssetID, Available: Zero(), Hold: Zero(), Decimals: a.Decimals}
			byAsset[ab.Account.AssetID] = ub
		}
		switch ab.Account.Kind {
		case KindUserAvailable:
			ub.Available = ab.Balance
		case KindUserHold:
			ub.Hold = ab.Balance
		}
	}
	out := make([]UserBalance, 0, len(byAsset))
	for _, ub := range byAsset {
		out = append(out, *ub)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssetID < out[j].AssetID })
	return out, nil
}

func (s *Service) TrialBalance(ctx context.Context) ([]TrialBalanceRow, error) {
	all, err := s.Store.ListAccountBalances(ctx)
	if err != nil {
		return nil, err
	}
	rows := map[string]*TrialBalanceRow{}
	for _, ab := range all {
		row, ok := rows[ab.Account.AssetID]
		if !ok {
			row = &TrialBalanceRow{AssetID: ab.Account.AssetID, DebitTotal: Zero(), CreditTotal: Zero()}
			rows[ab.Account.AssetID] = row
		}
		row.AccountCount++
		// Normal-side balance contributes to its normal side total;
		// negative allow-negative balances contribute opposite.
		if ab.Account.NormalSide == Debit {
			row.DebitTotal = row.DebitTotal.Add(ab.Balance)
		} else {
			row.CreditTotal = row.CreditTotal.Add(ab.Balance)
		}
	}
	out := make([]TrialBalanceRow, 0, len(rows))
	for _, row := range rows {
		row.Balanced = row.DebitTotal.Cmp(row.CreditTotal) == 0
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssetID < out[j].AssetID })
	return out, nil
}

func (s *Service) JournalByID(ctx context.Context, id string) (Journal, error) {
	return s.Store.JournalByID(ctx, id)
}

// ListAllJournals is the admin journal browser read (finance.read gated
// by handlers; CS never reaches it).
func (s *Service) ListAllJournals(ctx context.Context, operation string, limit int) ([]Journal, error) {
	out, err := s.Store.ListAllJournals(ctx, operation, limit)
	if out == nil {
		out = []Journal{}
	}
	return out, err
}

// ListAdjustments is the finance adjustment browser (handler gates
// finance.read; CS never reaches it). Status filter is validated.
func (s *Service) ListAdjustments(ctx context.Context, status string, limit int) ([]Adjustment, error) {
	switch status {
	case "", "proposed", "approved", "rejected":
	default:
		return nil, ErrValidation
	}
	out, err := s.Store.ListAdjustments(ctx, status, limit)
	if out == nil {
		out = []Adjustment{}
	}
	return out, err
}

// ReleaseQuarantine discards one quarantined altered duplicate with an
// operator reason. The altered body is never processed; the original
// accepted event and its exactly-once processing are untouched.
func (s *Service) ReleaseQuarantine(ctx context.Context, provider, eventID, bodyHash, actor, reason string) (InboxRecord, error) {
	if provider == "" || eventID == "" || bodyHash == "" || actor == "" || len(reason) < 3 {
		return InboxRecord{}, ErrValidation
	}
	return s.Store.ReleaseQuarantine(ctx, provider, eventID, bodyHash, actor, reason, s.Now().UTC())
}

func (s *Service) ListInbox(ctx context.Context, limit int) ([]InboxRecord, error) {
	out, err := s.Store.ListInbox(ctx, limit)
	if out == nil {
		out = []InboxRecord{}
	}
	return out, err
}

// StatementEntry is one own-account journal line for statements/exports.
// DeltaAtomic is signed in normal-side terms for the user's account
// (positive = balance increased). Other parties' lines are never exposed.
type StatementEntry struct {
	JournalID   string    `json:"journal_id"`
	Operation   string    `json:"operation"`
	AssetID     string    `json:"asset_id"`
	AccountKind string    `json:"account_kind"`
	Side        Side      `json:"side"`
	Amount      Amount    `json:"amount_atomic"`
	Delta       Amount    `json:"delta_atomic"`
	Decimals    int       `json:"decimals"`
	CreatedAt   time.Time `json:"created_at"`
}

// UserStatement returns own journal lines in [from, to), newest first.
// Zero from/to means unbounded.
func (s *Service) UserStatement(ctx context.Context, uid string, from, to time.Time, limit int) ([]StatementEntry, error) {
	if err := validateUID(uid); err != nil {
		return nil, err
	}
	journals, err := s.Store.ListJournals(ctx, uid, 1000)
	if err != nil {
		return nil, err
	}
	var out []StatementEntry
	for _, j := range journals {
		if !from.IsZero() && j.CreatedAt.Before(from) {
			continue
		}
		if !to.IsZero() && !j.CreatedAt.Before(to) {
			continue
		}
		for _, l := range j.Lines {
			if l.Account.OwnerType != "user" || l.Account.OwnerID != uid {
				continue
			}
			delta := l.Amount
			if l.Side != l.Account.NormalSide {
				delta = delta.Neg()
			}
			a, _ := assets.Lookup(l.Account.AssetID)
			out = append(out, StatementEntry{
				JournalID: j.ID, Operation: j.Operation,
				AssetID: l.Account.AssetID, AccountKind: string(l.Account.Kind),
				Side: l.Side, Amount: l.Amount, Delta: delta,
				Decimals: a.Decimals, CreatedAt: j.CreatedAt,
			})
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Reconciliation compares internal control totals and, when provided,
// external custody totals. Missing external data is "unknown"
// (fail-closed), never "ok".
func (s *Service) Reconciliation(ctx context.Context, external map[string]Amount) ([]ReconciliationRow, error) {
	all, err := s.Store.ListAccountBalances(ctx)
	if err != nil {
		return nil, err
	}
	rows := map[string]*ReconciliationRow{}
	get := func(assetID string) *ReconciliationRow {
		row, ok := rows[assetID]
		if !ok {
			row = &ReconciliationRow{AssetID: assetID, UserLiabilities: Zero(), CustodyControl: Zero(),
				FeeIncome: Zero(), Deficit: Zero(), AdjustmentClearing: Zero(), InternalUnexplained: Zero()}
			rows[assetID] = row
		}
		return row
	}
	for _, ab := range all {
		row := get(ab.Account.AssetID)
		switch ab.Account.Kind {
		case KindUserAvailable, KindUserHold:
			row.UserLiabilities = row.UserLiabilities.Add(ab.Balance)
		case KindCustodyAsset:
			row.CustodyControl = row.CustodyControl.Add(ab.Balance)
		case KindFeeIncome:
			row.FeeIncome = row.FeeIncome.Add(ab.Balance)
		case KindDeficitReceivable:
			row.Deficit = row.Deficit.Add(ab.Balance)
		case KindAdjustmentClearing:
			row.AdjustmentClearing = row.AdjustmentClearing.Add(ab.Balance)
		}
	}
	out := make([]ReconciliationRow, 0, len(rows))
	for _, row := range rows {
		row.InternalUnexplained = row.CustodyControl.Add(row.Deficit).Add(row.AdjustmentClearing).
			Sub(row.UserLiabilities).Sub(row.FeeIncome)
		if external == nil {
			row.Status = "unknown"
		} else if ext, ok := external[row.AssetID]; ok {
			diff := ext.Sub(row.CustodyControl)
			row.ExternalCustody = &ext
			row.ExternalDiff = &diff
			if diff.IsZero() && row.InternalUnexplained.IsZero() {
				row.Status = "ok"
			} else {
				row.Status = "mismatch"
			}
		} else {
			row.Status = "unknown"
		}
		if !row.InternalUnexplained.IsZero() && row.Status == "ok" {
			row.Status = "mismatch"
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AssetID < out[j].AssetID })
	return out, nil
}

// --- Inbox / outbox ---

// ReceiveInbox deduplicates provider events. Same ID + same body =
// duplicate (safe to ack, do not reprocess). Same ID + different body =
// quarantined and ErrInboxAltered; never processed.
func (s *Service) ReceiveInbox(ctx context.Context, provider, eventID string, body []byte) (string, error) {
	if strings.TrimSpace(provider) == "" || strings.TrimSpace(eventID) == "" {
		return "", fmt.Errorf("%w: provider and event id required", ErrValidation)
	}
	if len(body) > 1<<20 {
		return "", fmt.Errorf("%w: inbox body too large", ErrValidation)
	}
	hash := payloadHash(string(body))
	status := ""
	err := s.Store.WithTx(ctx, func(tx Tx) error {
		existingHash, _, found, err := tx.InboxByID(ctx, provider, eventID)
		if err != nil {
			return err
		}
		if found {
			// V22: every re-delivery counts, identical or altered.
			_ = tx.RecordInboxDelivery(ctx, provider, eventID)
			if existingHash == hash {
				status = "duplicate"
				return nil
			}
			status = "quarantined"
			return tx.InsertQuarantine(ctx, provider, eventID, hash, body)
		}
		status = "accepted"
		return tx.InsertInbox(ctx, provider, eventID, hash, "accepted", body)
	})
	if err != nil {
		return "", err
	}
	if status == "quarantined" {
		return status, ErrInboxAltered
	}
	return status, nil
}

// DrainOutbox delivers pending events in sequence order (at-least-once;
// handlers must be idempotent, e.g. via ReceiveInbox-style dedup). Stops
// at the first handler error to preserve ordering / surface gaps.
func (s *Service) DrainOutbox(ctx context.Context, limit int, handler func(OutboxEvent) error) (int, error) {
	events, err := s.Store.OutboxPending(ctx, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, e := range events {
		if err := handler(e); err != nil {
			return done, err
		}
		if err := s.Store.MarkOutboxPublished(ctx, e.ID, s.Now()); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// TradeSettlement is one matched fill's ledger legs. BuyerHoldDebit is the
// amount removed from the buyer's quote hold (limit-price notional, which
// may exceed the executed QuoteAmount; the difference is price improvement
// credited back to buyer available in the same journal). SellerHoldDebit
// is the base quantity removed from the seller's base hold. Fees are taken
// in the received asset: buyer pays BaseFee from base received, seller
// pays QuoteFee from quote received.
type TradeSettlement struct {
	// Symbol scopes the settlement fee-income accounts (V34,
	// FeeIncomeForSymbol). Required: empty is a validation error,
	// never a silent fallback to the shared legacy fee row.
	Symbol                string
	BuyerUID, SellerUID   string
	BaseAsset, QuoteAsset string
	BaseAmount            Amount // base quantity executed
	QuoteAmount           Amount // quote notional executed
	BuyerHoldID           string
	SellerHoldID          string
	BuyerHoldDebit        Amount // >= QuoteAmount
	SellerHoldDebit       Amount // == BaseAmount
	BaseFee, QuoteFee     Amount // >= 0, < received amount
}

// SettleTrade posts one balanced journal for a fill across both assets and
// updates both hold records in the same transaction. Idempotent by key
// (the deterministic trade id): replay never double-settles. Service
// principal only (matching engine).
func (s *Service) SettleTrade(ctx context.Context, actor identity.Principal, st TradeSettlement, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	for _, uid := range []string{st.BuyerUID, st.SellerUID} {
		if err := validateUID(uid); err != nil {
			return Journal{}, false, err
		}
	}
	if st.BuyerUID == st.SellerUID {
		return Journal{}, false, fmt.Errorf("%w: self trade settlement", ErrValidation)
	}
	if strings.TrimSpace(st.Symbol) == "" {
		return Journal{}, false, fmt.Errorf("%w: settlement symbol required", ErrValidation)
	}
	if err := validateAmount(st.BaseAmount); err != nil {
		return Journal{}, false, err
	}
	if err := validateAmount(st.QuoteAmount); err != nil {
		return Journal{}, false, err
	}
	if st.BuyerHoldDebit.Cmp(st.QuoteAmount) < 0 || st.SellerHoldDebit.Cmp(st.BaseAmount) != 0 {
		return Journal{}, false, fmt.Errorf("%w: hold debit mismatch", ErrValidation)
	}
	if st.BaseFee.Sign() < 0 || st.BaseFee.Cmp(st.BaseAmount) >= 0 ||
		st.QuoteFee.Sign() < 0 || st.QuoteFee.Cmp(st.QuoteAmount) >= 0 {
		return Journal{}, false, fmt.Errorf("%w: fee out of range", ErrValidation)
	}
	lines := []Line{
		{Account: UserHold(st.BuyerUID, st.QuoteAsset), Side: Debit, Amount: st.BuyerHoldDebit},
		{Account: UserAvailable(st.SellerUID, st.QuoteAsset), Side: Credit, Amount: st.QuoteAmount.Sub(st.QuoteFee)},
		{Account: UserHold(st.SellerUID, st.BaseAsset), Side: Debit, Amount: st.SellerHoldDebit},
		{Account: UserAvailable(st.BuyerUID, st.BaseAsset), Side: Credit, Amount: st.BaseAmount.Sub(st.BaseFee)},
	}
	if st.QuoteFee.Sign() > 0 {
		lines = append(lines, Line{Account: FeeIncomeForSymbol(st.Symbol, st.QuoteAsset), Side: Credit, Amount: st.QuoteFee})
	}
	if improvement := st.BuyerHoldDebit.Sub(st.QuoteAmount); improvement.Sign() > 0 {
		lines = append(lines, Line{Account: UserAvailable(st.BuyerUID, st.QuoteAsset), Side: Credit, Amount: improvement})
	}
	if st.BaseFee.Sign() > 0 {
		lines = append(lines, Line{Account: FeeIncomeForSymbol(st.Symbol, st.BaseAsset), Side: Credit, Amount: st.BaseFee})
	}
	return s.post(ctx, postRequest{
		operation: "trade_settlement", key: key, actorID: actor.ID,
		// Hash deliberately excludes Symbol (V34): replaying a
		// pre-V34 settlement journal during command-log recovery
		// must return the original journal, not an idempotency
		// conflict. Symbol is determined by the trade's market.
		hash: payloadHash("trade_settlement", st.BuyerUID, st.SellerUID, st.BaseAsset, st.QuoteAsset,
			st.BaseAmount.String(), st.QuoteAmount.String(), st.BuyerHoldID, st.SellerHoldID,
			st.BuyerHoldDebit.String(), st.SellerHoldDebit.String(), st.BaseFee.String(), st.QuoteFee.String()),
		lines: lines,
		mutate: func(ctx context.Context, tx Tx, journalID string) error {
			for _, hd := range []struct {
				id, uid, asset string
				amount         Amount
			}{
				{st.BuyerHoldID, st.BuyerUID, st.QuoteAsset, st.BuyerHoldDebit},
				{st.SellerHoldID, st.SellerUID, st.BaseAsset, st.SellerHoldDebit},
			} {
				hold, err := tx.HoldByID(ctx, hd.id)
				if err != nil {
					return err
				}
				if hold.OwnerUID != hd.uid || hold.AssetID != hd.asset {
					return fmt.Errorf("%w: hold owner/asset mismatch", ErrValidation)
				}
				if hold.Status == HoldReleased || hold.Status == HoldConsumed {
					return ErrHoldState
				}
				if hd.amount.Cmp(hold.Remaining) > 0 {
					return fmt.Errorf("%w: settlement exceeds remaining hold", ErrHoldState)
				}
				hold.Remaining = hold.Remaining.Sub(hd.amount)
				hold.UpdatedAt = s.Now()
				if hold.Remaining.IsZero() {
					hold.Status = HoldConsumed
				} else {
					hold.Status = HoldPartial
				}
				if err := tx.UpdateHold(ctx, hold); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

// HoldByID exposes a hold record (service/internal use).
func (s *Service) HoldByID(ctx context.Context, holdID string) (Hold, error) {
	var hold Hold
	err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		hold, err = tx.HoldByID(ctx, holdID)
		return err
	})
	return hold, err
}

// SettleWithdrawal posts the confirmed-payout journal for a withdrawal
// hold in one balanced transaction: Dr user hold (gross), Cr custody
// asset control (net paid out on chain), Cr fee income (explicit user
// fee). The hold record is consumed exactly; replay by idempotency key
// never double-settles. Service principal only (withdrawal worker, after
// canonical upstream completion is verified — never on timeout).
func (s *Service) SettleWithdrawal(ctx context.Context, actor identity.Principal, holdID string, gross, fee Amount, key string) (Journal, bool, error) {
	if err := requireService(actor); err != nil {
		return Journal{}, false, err
	}
	if err := validateAmount(gross); err != nil {
		return Journal{}, false, err
	}
	if fee.Sign() < 0 || fee.Cmp(gross) >= 0 {
		return Journal{}, false, fmt.Errorf("%w: withdrawal fee must be >=0 and < gross", ErrValidation)
	}
	var hold Hold
	if err := s.Store.WithTx(ctx, func(tx Tx) error {
		var err error
		hold, err = tx.HoldByID(ctx, holdID)
		return err
	}); err != nil {
		return Journal{}, false, err
	}
	lines := []Line{
		{Account: UserHold(hold.OwnerUID, hold.AssetID), Side: Debit, Amount: gross},
		{Account: CustodyAsset(hold.AssetID), Side: Credit, Amount: gross.Sub(fee)},
	}
	if fee.Sign() > 0 {
		lines = append(lines, Line{Account: FeeIncome(hold.AssetID), Side: Credit, Amount: fee})
	}
	return s.post(ctx, postRequest{
		operation: "withdrawal_settle", key: key, actorID: actor.ID,
		hash:  payloadHash("withdrawal_settle", holdID, gross.String(), fee.String()),
		lines: lines,
		mutate: func(ctx context.Context, tx Tx, journalID string) error {
			cur, err := tx.HoldByID(ctx, holdID)
			if err != nil {
				return err
			}
			if cur.Status == HoldReleased || cur.Status == HoldConsumed {
				return ErrHoldState
			}
			if gross.Cmp(cur.Remaining) > 0 {
				return fmt.Errorf("%w: settle exceeds remaining hold", ErrHoldState)
			}
			cur.Remaining = cur.Remaining.Sub(gross)
			cur.UpdatedAt = s.Now()
			if cur.Remaining.IsZero() {
				cur.Status = HoldConsumed
			} else {
				cur.Status = HoldPartial
			}
			return tx.UpdateHold(ctx, cur)
		},
	})
}
