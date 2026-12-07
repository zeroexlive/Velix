# Custodium contract pinning notes (Phase 0)

Pack baseline: Custodium `12a5a87` (audited 2026-12-06). Local checkout
checked read-only on 2026-12-07: HEAD `31ad5ea` (Phase 13 merge) with a
dirty working tree from concurrent Phase 14 work. Therefore the deployed
revision/OpenAPI digest is **not pinned** yet; Phase 3 must pin the exact
revision and run contract tests before any integration code is trusted.
Custodium was not edited by this work.

Contract facts carried from the pack (to re-verify against pinned source):
- HMAC: LF-joined uppercase METHOD, exact path+query, Unix seconds, nonce,
  lowercase hex SHA256(raw body), no trailing newline; headers
  `X-Api-Key-Id`, `X-Signature`, `X-Timestamp`, `X-Nonce`. Older seven-line
  design in Custodium docs must not be implemented.
- Routes under `/api/v1`: `POST/GET /deposit-addresses` (409 while
  provisioning), wallet deposits/addresses/balances,
  `GET /transactions/lookup`, `POST/GET /withdrawals` (idempotency key,
  integer amount string), `POST /sweeps` (no destination field; resolver or
  static policy registered out-of-band).
- Webhooks: `X-WaaS-Event-Id/Type`, `WaaS-Signature: t=…,v1=…` over
  `timestamp + '.' + raw body`; persist validated inbox before 2xx; dedup
  deposits independently of event ID; re-fetch canonical resource before
  crediting.
- Custodium production signing stays disabled; Velix config refuses it.

Phase 1 code: `internal/custody.Port` interface + refusing implementation.
No Custodium call is made.

## Phase 3 pinning (2026-12-07, read-only)

Local Custodium checkout observed clean at
`31d5ff5536f927267efb06250cfed57ddfe24f47` (differs from pack baseline
`12a5a87`). This pins source for contract tests only; the **deployed**
revision/OpenAPI digest remains unproven. Custodium was not edited/run.

Verified from source/docs:
- HMAC canonical string + headers as above; published test vectors in
  `docs/api/hmac-test-vectors.md` are asserted verbatim in
  `internal/custody/client_test.go` (request + webhook vectors).
- `POST /api/v1/deposit-addresses` (`addresses:write`): find-or-create
  UID wallet from `external_customer_id`+`network`; 200 existing / 201
  created; honest 409 while wallet unprovisioned (wallet row survives).
- `GET /api/v1/wallets/{id}` (`wallets:read`); Velix never exposes key
  generation refs.
- `GET /api/v1/wallets/{id}/deposits` (`wallets:read`, not
  `deposits:read`): `{deposits:[...]}` newest first. Fields include id,
  network, tx_hash, asset symbol, contract_or_mint_address, integer
  amount string, from/to, status, held, confirmations(+required).
- `GET /api/v1/transactions/lookup?network=&hash=`
  (`transactions:read`): support read model only, never credit source.
- `GET /api/v1/assets`: paginated `{items,total}`; no explicit machine
  scope check observed on list/get (discrepancy noted).
- Health `/healthz`+`/readyz` live outside `/api/v1`; reachability only.
- Webhook events: deposit.credited, withdrawal.completed/failed,
  sweep.completed/failed. No reorg/provisioning webhook assumed.
  `deposit.credited` payload `to_address` may be an object, not a
  string — Velix never credits from payload fields; canonical re-fetch
  is mandatory. Secret rotation replaces immediately (old secret fails).
- Testnet slugs: ethereum-sepolia, bsc-testnet, tron-nile,
  solana-devnet, ton-testnet. No mainnet mode exists in Velix.

Discrepancies/gaps:
- Deposit list has no occurrence/transfer index, asset id, decimals,
  wallet id, external customer id, or created_at. Dedup identity is
  therefore the custody deposit `id`; network+tx is insufficient.
- Custodium seed contains verified USDT contract identities, but Velix
  registry intentionally stays disabled/unverified pending listing and
  operator decision. Phase 3 does not enable USDT.

## Phase 5 pinning (2026-12-07, read-only)

Local Custodium checkout observed at
`a0899039af6e3ed7ddedf023c84d37cb36207b59` (Phase 17 local commit;
deployed revision/OpenAPI digest still unproven). Custodium was not
edited/run.

Verified from source/docs:
- `POST /api/v1/withdrawals` (`withdrawals:write`): body wallet_id,
  network slug, asset_id (custody UUID), destination_address, integer
  amount string (base units), external_reference; `Idempotency-Key`
  header required, same key+body replays, different body 409.
  Statuses: pending_policy, approved, signing, broadcast, confirming,
  completed, failed, rejected. Approve/reject/refund are dashboard-only.
- `GET /api/v1/withdrawals[/{id}]` (`withdrawals:read`): tenant-scoped,
  list capped at 200 newest first; serializer exposes asset identity,
  bound-intent hash, fee fields, chain_tx_hash.
- `POST /api/v1/sweeps` (`sweeps:write`): wallet/network/asset scope
  only; any destination field rejected 422 `destination_not_allowed`;
  resolver/static destination snapshotted upstream.
- `GET /api/v1/wallets/{id}/balances` (`wallets:read`): per-asset
  account-type integer-string balances + available/reserved/pending.
- Webhooks withdrawal.completed/failed, sweep.completed/failed carry
  ids for canonical re-fetch; Velix never settles from payload alone.

Gaps: pooled payout-wallet funding proof against live Custodium,
funded testnet qualification, and deployed-revision pinning remain
open; Velix dispatch therefore stays sandbox/double-gated.

## Observability/session tranche contract check (2026-12-07)

- Deposit confirmations: the pinned deposit serializer does carry
  `confirmations`, `confirmations_required` and `block_number`
  (already in `internal/custody.Deposit`); Velix now persists
  `block_number` (migration 0020) alongside confirmations and surfaces
  confirmations/block/tx-hash/from/to in the deposit detail GUI and
  CS redacted read. Fields the serializer still does not carry:
  occurrence/transfer index, asset id, decimals, wallet id, external
  customer id, created_at (unchanged from Phase 3 notes).
- Gas station: no gas balance, threshold, top-up or gas-station
  endpoint/field exists in the pinned Custodium contract surface
  Velix uses (deposit-addresses, wallets/deposits/balances,
  transactions/lookup, assets, withdrawals, sweeps, health).
  Wallet balances are per-asset account balances, not a gas-station
  native balance/threshold read model. `gas_station_status`
  therefore stays `unknown` — never derived or faked — until
  Custodium exposes a real field and it is pinned here.
