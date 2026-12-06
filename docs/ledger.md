# Velix ledger design (Phase 2)

Exact financial core only. No deposits, withdrawals, matching or trading
yet; readiness still reports `trade_ready: false`. The only credit path is
an internal sandbox journal gated by environment + service principal; it
is not a deposit path and has no HTTP endpoint.

## Assets/networks
Canonical assets ETH/BNB/TRX/SOL/TON/USDT. A network variant is identified
by (network, contract/mint/master, decimals), never symbol alone. All
variants start **disabled**. The pack supplies no contract addresses, so
USDT variants carry empty, unverified contract identity and cannot be
enabled (enforced in Go `assets.EnableCheck` and a DB CHECK) until pinned
from Custodium in Phase 3. BSC USDT is Binance-Peg, 18 decimals, not
Tether-native (disclosure in registry). Canonical USDT precision is 18 so
BSC is exact and 6-decimal variants convert losslessly upward; converting
back rejects nonrepresentable amounts. No BTC. Decimal parsing is exact:
excess precision, exponents and signs are rejected, never rounded.

## Ledger invariants
- Integer atomic units only: checked `big.Int` wrapper in Go,
  `NUMERIC(78,0)` in PostgreSQL, decimal strings in APIs. No float money.
- Every journal balances per asset or is rejected atomically (Go
  validation + deferred PostgreSQL constraint trigger).
- Journals/lines append-only (DB triggers); corrections are reversing
  journals. Reversal shortfall may debit an explicit deficit-receivable
  account only via the allow-deficit path.
- Accounts: user available/hold (credit-normal), custody asset
  (debit-normal), fee income, deficit receivable, adjustment clearing.
  Balances are a derived projection in normal-side terms; user
  available/hold never go negative.
- Deterministic account lock ordering (sorted account IDs) in both
  stores; PostgreSQL locks balance rows `FOR UPDATE`.
- Holds reserve/release/consume exactly with remaining tracking.
- Transfers debit gross, credit net, credit explicit fee income.
- Adjustments are maker/checker: finance operator proposes, finance
  approver (different principal) approves/rejects; CS holds neither
  permission. Proposal moves no funds.
- Idempotency keys replay the original journal; same key with a different
  payload hash is a conflict.
- Transactional outbox: `ledger.journal.posted` row in the same
  transaction as the journal; ordered at-least-once drain, handlers must
  be idempotent. Inbox dedup by (provider, event_id): same body =
  duplicate, different body = quarantined, never processed.
- Read models: customer own balances only (session UID), finance
  trial balance / journal lookup / reconciliation behind `finance.read`
  (CS denied). Reconciliation without external custody totals reports
  `unknown` (fail-closed), never `ok`. No generic journal/balance CRUD.

## Stores
`ledger.Store` port with memory (clone-on-transaction, serializable;
sandbox dev/tests) and PostgreSQL implementations with the same service
logic. Migration `0003_ledger.sql`. The PostgreSQL concurrent
conservation gate (`TestPostgresConcurrentConservation`) runs when
`VELIX_TEST_DATABASE_URL` is set (CI postgres service / compose); see
AGENTS.md for what was actually run locally.

## GUI gap
No balances UI yet: API-only this phase (`GET /api/v1/wallet/balances`,
public assets). Trader balances view is deferred until deposit/trading
phases give it real content; the shell must not show fake balances.
