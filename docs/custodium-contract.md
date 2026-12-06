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
