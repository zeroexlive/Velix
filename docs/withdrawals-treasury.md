# Withdrawals, treasury, reconciliation (Phase 5)

Sandbox/contract-double only. Withdrawals are **disabled by default**:
enabling requires `VELIX_WITHDRAWAL_NETWORKS=network:ASSET` (verified
identity only — USDT stays refused), Custodium configured, and a
treasury payout wallet per network (`VELIX_TREASURY_WALLETS`).
No real funds, mainnet, funded testnet or production signing.

## Withdrawal flow

1. Verified-active customer, step-up, rate limit (10/min).
2. Destination must be in the address book and past the 24h cooling
   period. Addresses are checksum-validated and stored canonical:
   EIP-55 (mixed-case enforced), Tron base58check, Solana 32-byte
   base58, TON friendly CRC16/raw. Custody-returned deposit addresses
   pass the same validators before activation. Memo/tag policy per
   network (TON comment ≤128, Solana/Tron ≤256, EVM memo refused rather
   than dropped); memo is bound into the address-book identity and the
   Custodium intent payload.
3. Exact decimal gross amount; fee from the approved versioned
   network-fee policy (maker-checker, flat + bps clamped min/max).
   No approved policy = fee estimate unavailable and requests refuse;
   no fee is ever invented. Estimate/actual/variance are snapshotted
   and reconciled against Custodium-reported actual fee. Min/max,
   daily velocity sum + count, freeze flag checks.
4. Gross held at request (`available -> hold`). Above the review
   threshold the withdrawal is `under_review`: finance operator reviews
   (maker), a different finance approver approves (checker), both with
   step-up. CS can only read redacted state.
5. Dispatch (worker or staff) presents the bound intent to Custodium
   `POST /api/v1/withdrawals` with `Idempotency-Key: velix-wd-<id>` and
   `external_reference` = Velix withdrawal id, from the treasury payout
   wallet. Custody asset identity is resolved by (network, contract,
   decimals) — never symbol alone — and must be withdrawal-enabled
   upstream.
6. Ambiguous outcome (timeout/transport/5xx) -> `unknown`, hold kept,
   reconciled by polling `GET /withdrawals/{id}` or list +
   external_reference. Never a blind retry with a new key; re-dispatch
   of the same intent replays upstream. Authoritative 4xx rejection ->
   `failed`, hold released exactly once.
7. Completion only after canonical re-fetch (poll or webhook +
   re-fetch): one balanced journal Dr user hold (gross) / Cr custody
   asset (net) / Cr fee income (fee). Upstream failed/rejected releases
   the hold exactly once. Cancel/reject only before dispatch.

States: requested, held, under_review, approved, dispatched, unknown,
completed, failed, rejected, cancelled. Audit events are append-only.

## Treasury

Hot/cold model: 20% hot target, refill alert below 10%, sweep alert
above 30% (alerts only, no automatic movement). Sweep jobs name source
wallet/network/asset only — there is no destination field in the API,
service type, or DB schema; Custodium resolves the registered
resolver/static destination and snapshots it. A destination field in a
sweep request is refused `422 destination_not_allowed`. Gas station is
Custodium-managed; Velix reports its status as `unknown` unless custody
reports otherwise (read-only awareness, no gas accounting journals yet).

## Reconciliation

Three-way per asset: ledger custody control vs custody-reported totals
(payout + deposit wallet balances, canonical-converted) vs
deposit-credited / withdrawal-completed / in-flight record sums.
Missing custody totals -> `unknown` (fail-closed). Breaks carry
severity (low/high/critical) and are never auto-adjusted; correction is
the existing maker-checker adjustment path. Daily snapshots are stored
(one per UTC day) and break alerts are audit events.

## Known gaps

- Funded testnet qualification, pooled-funding proof against live
  Custodium, and production signing remain gated (pack Phase 5 gate not
  met by sandbox/double evidence).
- Fee estimation is policy-based, not live network-condition based;
  gas expense journals are not implemented. Custodium memo field name
  is contract-double verified only, not live-verified.
- Live PostgreSQL/CI not run on the build cell (see AGENTS.md).
