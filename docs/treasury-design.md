# Treasury design (Phase 3 design; Phase 5 sandbox execution)

Phase 5 implemented the sandbox execution of this design; see
`docs/withdrawals-treasury.md`. Withdrawals/sweeps remain disabled by
default and gated on operator policy + treasury payout wallets.

## Design

- **Payout wallet**: a dedicated Custodium UID wallet per network,
  funded from pooled deposit wallets via resolver-based sweeps to a
  static, immutable destination snapshot. Sweep requests never carry a
  caller-supplied destination.
- **Gas**: native-asset gas station accounting per network; gas spend
  is a ledger expense journal (Dr fee/gas expense, Cr custody native),
  never netted silently against user balances.
- **Sweep accounting**: Dr custody payout wallet / Cr custody deposit
  wallet per asset, idempotent by sweep id; in-flight sweeps are a
  distinct custody sub-account so reconciliation never double-counts.
- **Pooled-funding proof requirement**: before any payout is signed,
  Phase 5 must prove on-ledger that pooled custody assets >= user
  liabilities + in-flight withdrawals + fees for the asset, with the
  proof snapshot stored alongside the withdrawal intent. No proof, no
  signing (fail-closed).
- **Withdrawal flow (Phase 5)**: request -> holds (available->hold) ->
  policy review (limits, allowlist, step-up, MFA) -> maker/checker
  approval -> bound intent to Custodium -> broadcast/confirm ->
  settle hold against custody debit + fee income; failure releases the
  hold exactly once. Ambiguous broadcast reconciles by lookup, never
  blind retry.

## Phase 5 gates

Funded testnet qualification per chain, independent security review,
Custodium production-signing decision (separate written sign-off),
pooled-funding proof implementation, address allowlist + cooling-off,
fee estimation bounds, and reconciliation runbook. Until then:
withdrawal status is `unavailable` everywhere.
