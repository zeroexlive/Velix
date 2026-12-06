package withdrawals

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/zeroexlive/Velix/internal/assets"
	"github.com/zeroexlive/Velix/internal/custody"
	"github.com/zeroexlive/Velix/internal/deposits"
	"github.com/zeroexlive/Velix/internal/identity"
	"github.com/zeroexlive/Velix/internal/ledger"
	"github.com/zeroexlive/Velix/internal/rbac"
)

// TreasuryPolicy returns the hot/cold allocation model. It is disabled
// unless withdrawals are enabled with payout wallets configured; targets
// drive alerts only, never automatic movement.
func (s *Service) TreasuryPolicy() TreasuryPolicy {
	enabled := len(s.Enabled) > 0 && len(s.PayoutWallets) > 0
	gas := "unknown"
	note := "treasury movement disabled: no withdrawal networks/payout wallets configured"
	if enabled {
		note = "sandbox treasury: sweeps resolve destinations via Custodium resolver/static policy; gas station is Custodium-managed and read-only here"
	}
	return TreasuryPolicy{
		Enabled: enabled, HotTargetBps: 2000, RefillBelowBps: 1000,
		SweepAboveBps: 3000, PayoutWallets: s.PayoutWallets,
		GasStationStatus: gas, Note: note,
	}
}

// CreateSweepJob records and dispatches a consolidation job from a
// deposit wallet. There is no destination parameter by design.
func (s *Service) CreateSweepJob(ctx context.Context, actor identity.Principal, walletID, network, assetID string) (SweepJob, error) {
	if !rbac.Authorize(actor, rbac.PermPayoutReview) {
		return SweepJob{}, ErrForbidden
	}
	v, err := s.variant(network, assetID)
	if err != nil {
		return SweepJob{}, err
	}
	if strings.TrimSpace(walletID) == "" {
		return SweepJob{}, fmt.Errorf("%w: source wallet id required", ErrValidation)
	}
	custodyAssetID, err := s.custodyAssetID(ctx, v)
	if err != nil {
		return SweepJob{}, err
	}
	now := s.now()
	job := SweepJob{
		ID: newID("sweep_"), WalletID: walletID, Network: network,
		AssetID: assetID, Status: "requested", CreatedAt: now, UpdatedAt: now,
	}
	if err := s.Store.CreateSweepJob(ctx, job); err != nil {
		return SweepJob{}, err
	}
	up, err := s.Custody.CreateSweep(ctx, custody.SweepRequest{
		WalletID: walletID, Network: network, AssetID: custodyAssetID,
		ExternalReference: job.ID, IdempotencyKey: "velix-" + job.ID,
	})
	if err != nil {
		job.Status, job.Reason, job.UpdatedAt = "unknown", "sweep dispatch outcome unknown: "+err.Error(), s.now()
		_ = s.Store.UpdateSweepJob(ctx, job)
		s.audit(ctx, actor.ID, "treasury.sweep_unknown", job.ID, job.Reason)
		return job, nil
	}
	job.CustodyID, job.CustodyStatus, job.AmountAtomic = up.ID, up.Status, up.AmountAtomic
	job.Status, job.UpdatedAt = "dispatched", s.now()
	if up.Status == "completed" {
		job.Status = "completed"
	} else if up.Status == "failed" || up.Status == "rejected" {
		job.Status = "failed"
	}
	if err := s.Store.UpdateSweepJob(ctx, job); err != nil {
		return SweepJob{}, err
	}
	s.audit(ctx, actor.ID, "treasury.sweep", job.ID, network+":"+assetID)
	return job, nil
}

func (s *Service) ListSweepJobs(ctx context.Context, limit int) ([]SweepJob, error) {
	return s.Store.ListSweepJobs(ctx, limit)
}

// custodyReportedTotals sums custody-reported balances (canonical atomic
// per asset) across payout + deposit wallets. Any doubt returns
// ok=false so reconciliation fails closed as unknown.
func (s *Service) custodyReportedTotals(ctx context.Context) (map[string]*big.Int, map[string]*big.Int, bool) {
	wallets := map[string]bool{}
	for _, id := range s.PayoutWallets {
		wallets[id] = true
	}
	if s.Deposits != nil {
		ids, err := s.Deposits.ListWalletIDs(ctx)
		if err != nil {
			return nil, nil, false
		}
		for _, id := range ids {
			wallets[id] = true
		}
	}
	if len(wallets) == 0 {
		return nil, nil, false
	}
	hot := map[string]bool{}
	for _, id := range s.PayoutWallets {
		hot[id] = true
	}
	totals := map[string]*big.Int{}
	hotTotals := map[string]*big.Int{}
	for walletID := range wallets {
		balances, err := s.Custody.WalletBalances(ctx, walletID)
		if err != nil {
			return nil, nil, false
		}
		for _, b := range balances {
			network, ok := custody.VelixNetwork(b.Network)
			if !ok {
				return nil, nil, false
			}
			v, ok := assets.LookupVariant(network, b.Symbol)
			if !ok || v.Decimals != b.Decimals {
				return nil, nil, false
			}
			sum := big.NewInt(0)
			for _, raw := range b.Accounts {
				n, ok := new(big.Int).SetString(strings.TrimSpace(raw), 10)
				if !ok {
					return nil, nil, false
				}
				sum.Add(sum, n)
			}
			canonical, err := assets.NetworkToCanonical(v, sum)
			if err != nil {
				return nil, nil, false
			}
			if totals[b.Symbol] == nil {
				totals[b.Symbol] = big.NewInt(0)
			}
			totals[b.Symbol].Add(totals[b.Symbol], canonical)
			if hot[walletID] {
				if hotTotals[b.Symbol] == nil {
					hotTotals[b.Symbol] = big.NewInt(0)
				}
				hotTotals[b.Symbol].Add(hotTotals[b.Symbol], canonical)
			}
		}
	}
	return totals, hotTotals, true
}

// TreasuryStatus is the staff read model: policy + hot share + refill
// alert state. Unknown custody data is reported unknown, never green.
func (s *Service) TreasuryStatus(ctx context.Context) map[string]any {
	policy := s.TreasuryPolicy()
	out := map[string]any{
		"policy": policy, "status": "disabled",
		"gas_station_status": policy.GasStationStatus,
	}
	if !policy.Enabled {
		return out
	}
	totals, hot, ok := s.custodyReportedTotals(ctx)
	if !ok {
		out["status"] = "unknown"
		out["detail"] = "custody balances unavailable; fail-closed"
		return out
	}
	alerts := []string{}
	hotBps := map[string]int{}
	for assetID, total := range totals {
		if total.Sign() <= 0 {
			continue
		}
		h := hot[assetID]
		if h == nil {
			h = big.NewInt(0)
		}
		bps := int(new(big.Int).Div(new(big.Int).Mul(h, big.NewInt(10000)), total).Int64())
		hotBps[assetID] = bps
		if bps < policy.RefillBelowBps {
			alerts = append(alerts, assetID+": hot wallet below refill threshold")
		}
		if bps > policy.SweepAboveBps {
			alerts = append(alerts, assetID+": hot wallet above sweep threshold")
		}
	}
	sort.Strings(alerts)
	out["status"] = "ok"
	out["hot_bps"] = hotBps
	out["alerts"] = alerts
	return out
}

// Reconcile builds the three-way per-asset view. No auto-adjustment:
// breaks are reported with severity for maker-checker handling.
func (s *Service) Reconcile(ctx context.Context) ([]ReconRow, error) {
	ledgerRows, err := s.Ledger.Reconciliation(ctx, nil)
	if err != nil {
		return nil, err
	}
	reported, _, reportedOK := s.custodyReportedTotals(ctx)

	depositSums := map[string]*big.Int{}
	if s.Deposits != nil {
		all, err := s.Deposits.ListAllDeposits(ctx, 10000)
		if err != nil {
			return nil, err
		}
		for _, d := range all {
			if d.Status != deposits.DepositCredited {
				continue
			}
			n, ok := new(big.Int).SetString(d.CanonicalAmountAtomic, 10)
			if !ok {
				continue
			}
			if depositSums[d.AssetID] == nil {
				depositSums[d.AssetID] = big.NewInt(0)
			}
			depositSums[d.AssetID].Add(depositSums[d.AssetID], n)
		}
	}
	completedNet := map[string]*big.Int{}
	inFlightGross := map[string]*big.Int{}
	all, err := s.Store.ListAllWithdrawals(ctx, 10000)
	if err != nil {
		return nil, err
	}
	for _, w := range all {
		switch w.Status {
		case StatusCompleted:
			if n, ok := new(big.Int).SetString(w.NetAtomic, 10); ok {
				if completedNet[w.AssetID] == nil {
					completedNet[w.AssetID] = big.NewInt(0)
				}
				completedNet[w.AssetID].Add(completedNet[w.AssetID], n)
			}
		case StatusHeld, StatusUnderReview, StatusApproved, StatusDispatched, StatusUnknown:
			if n, ok := new(big.Int).SetString(w.GrossAtomic, 10); ok {
				if inFlightGross[w.AssetID] == nil {
					inFlightGross[w.AssetID] = big.NewInt(0)
				}
				inFlightGross[w.AssetID].Add(inFlightGross[w.AssetID], n)
			}
		}
	}

	byAsset := map[string]ledger.ReconciliationRow{}
	for _, r := range ledgerRows {
		byAsset[r.AssetID] = r
	}
	assetIDs := map[string]bool{}
	for id := range byAsset {
		assetIDs[id] = true
	}
	for id := range reported {
		assetIDs[id] = true
	}
	for id := range depositSums {
		assetIDs[id] = true
	}
	for id := range completedNet {
		assetIDs[id] = true
	}
	ids := make([]string, 0, len(assetIDs))
	for id := range assetIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	str := func(m map[string]*big.Int, id string) string {
		if v := m[id]; v != nil {
			return v.String()
		}
		return "0"
	}
	var out []ReconRow
	for _, id := range ids {
		lr := byAsset[id]
		row := ReconRow{
			AssetID:                    id,
			LedgerCustodyAtomic:        lr.CustodyControl.String(),
			UserLiabilitiesAtomic:      lr.UserLiabilities.String(),
			FeeIncomeAtomic:            lr.FeeIncome.String(),
			InternalUnexplainedAtomic:  lr.InternalUnexplained.String(),
			DepositsCreditedAtomic:     str(depositSums, id),
			WithdrawalsCompletedAtomic: str(completedNet, id),
			WithdrawalsInFlightAtomic:  str(inFlightGross, id),
		}
		switch {
		case !lr.InternalUnexplained.IsZero():
			row.Status, row.Severity = "break", "critical"
			row.Detail = "internal books do not balance"
		case !reportedOK:
			row.Status, row.Severity = "unknown", "unknown"
			row.Detail = "custody totals unavailable; fail-closed"
		default:
			rep := reported[id]
			if rep == nil {
				rep = big.NewInt(0)
			}
			repStr := rep.String()
			diff := new(big.Int).Sub(rep, lr.CustodyControl.Big())
			diffStr := diff.String()
			row.CustodyReportedAtomic = &repStr
			row.CustodyDiffAtomic = &diffStr
			if diff.Sign() == 0 {
				row.Status, row.Severity = "ok", "none"
			} else {
				row.Status = "break"
				// Severity by relative size: >=1% of custody control is
				// high; any unexplained diff is at least low.
				control := lr.CustodyControl.Big()
				abs := new(big.Int).Abs(diff)
				if control.Sign() == 0 || new(big.Int).Mul(abs, big.NewInt(100)).Cmp(control) >= 0 {
					row.Severity = "high"
				} else {
					row.Severity = "low"
				}
				row.Detail = "custody reported differs from ledger custody control"
			}
		}
		out = append(out, row)
	}
	if out == nil {
		out = []ReconRow{}
	}
	return out, nil
}

// SnapshotDaily stores today's reconciliation snapshot (idempotent per
// UTC day; re-running replaces the day's snapshot with fresher data).
func (s *Service) SnapshotDaily(ctx context.Context) (ReconSnapshot, error) {
	rows, err := s.Reconcile(ctx)
	if err != nil {
		return ReconSnapshot{}, err
	}
	now := s.now()
	snap := ReconSnapshot{
		ID: newID("recon_"), Day: now.Format("2006-01-02"),
		Rows: rows, CreatedAt: now,
	}
	if err := s.Store.SaveReconSnapshot(ctx, snap); err != nil {
		return ReconSnapshot{}, err
	}
	// Refill/break alerts as audit events (no automatic movement).
	for _, row := range rows {
		if row.Status == "break" {
			s.audit(ctx, "velix-reconcile", "reconciliation.break", row.AssetID,
				row.Severity+": "+row.Detail)
		}
	}
	return snap, nil
}

func (s *Service) LatestSnapshot(ctx context.Context) (ReconSnapshot, error) {
	return s.Store.LatestReconSnapshot(ctx)
}

func (s *Service) ListSnapshots(ctx context.Context, limit int) ([]ReconSnapshot, error) {
	return s.Store.ListReconSnapshots(ctx, limit)
}

// StaffList is the finance review queue / all-withdrawals read.
func (s *Service) StaffList(ctx context.Context, status string, limit int) ([]Withdrawal, error) {
	if status != "" {
		return s.Store.ListWithdrawalsByStatus(ctx, []Status{Status(status)}, limit)
	}
	return s.Store.ListAllWithdrawals(ctx, limit)
}

func (s *Service) StaffGet(ctx context.Context, id string) (Withdrawal, error) {
	return s.Store.WithdrawalByID(ctx, id)
}

func (s *Service) AuditTrail(ctx context.Context, targetID string, limit int) ([]AuditEvent, error) {
	return s.Store.ListAudit(ctx, targetID, limit)
}
