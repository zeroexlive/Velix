# Custody and deposits (Phase 3)

Sandbox/testnet only. No real funds, no mainnet, Custodium production
signing stays off. Funded testnet was not authorized or run in Phase 3;
verification is against the in-process contract double
(`internal/custody/contractdouble`, test/sandbox only, never imported by
`cmd/api`).

## Configuration (fail-closed)

Custody is disabled unless all four are set together:
`VELIX_CUSTODIUM_BASE_URL`, `VELIX_CUSTODIUM_API_KEY_ID`,
`VELIX_CUSTODIUM_API_SECRET`, `VELIX_CUSTODIUM_WEBHOOK_SECRET`.
Base URL must be HTTPS (plain HTTP only for a localhost contract double
in sandbox) with no embedded credentials; secrets need >=16 chars.
`VELIX_DEPOSIT_NETWORKS` is operator policy, comma-separated
`network:ASSET` (default empty = deposits disabled) and requires custody
configured. Registry variants stay disabled; a token variant whose
contract identity is unverified (all USDT today) is refused even if the
operator lists it.

## Flow

1. Verified active customer requests a deposit address
   (`POST /api/v1/wallet/deposit-addresses`). The opaque `vx_` UID is
   sent as `external_customer_id`; email/PII never leaves Velix.
   Custodium 409 (wallet unprovisioned) yields a `provisioning` record
   with backoff retry (30s doubling, capped ~15m) and HTTP 202 — never
   a fabricated address. The worker retries due jobs.
2. Webhooks (`POST /api/v1/webhooks/custodium`) verify
   `WaaS-Signature: t=,v1=` HMAC over `timestamp + "." + raw body`
   (5-minute window, constant-time, 1 MiB bound), header/body id+type
   match, then persist the inbox row (unique provider/environment/event
   + body hash) before ack. Identical duplicate acks `duplicate`;
   altered duplicate quarantines (409). Processing is async.
3. Credit happens only after canonical re-fetch of the wallet's deposit
   list: owner UID from the wallet, destination matches the verified
   active address record, variant operator-enabled and identity-checked,
   token contract matches the registry (native deposit carrying a
   contract is unsupported), positive integer atomic amount converted
   losslessly to canonical precision, upstream status `credited`, not
   held, confirmations met. Journal: Dr custody asset / Cr user
   available, idempotency key `deposit:<custody_deposit_id>:credit`.
   Dedup identity is the custody deposit id, never tx hash alone.
4. States: detected / confirming / held / credited / reversed /
   unsupported (recorded with reason, never dropped).
5. Polling reconciliation (`PollAll`, worker every 30s when custody is
   configured) catches missed events and reversals. Upstream
   `reorged_out` after credit reverses once via the ledger deficit
   path; if funds were spent, `freeze_required` is set (auth-account
   freeze wiring is a recorded gap).
6. Reads: customer own deposits/addresses only; CS redacted read
   (`support.case.read`), no credit-by-hand endpoint exists.
   `GET /api/v1/public/network-status`: `healthy` only when
   operator-enabled + identity-verified + live custody health ok;
   otherwise `disabled` or `unknown` (unknown is never green);
   withdrawals always `unavailable` in Phase 3.

## Known gaps

- No deposit UI in the trader shell yet (GUI gap; API only).
- Live Custodium, funded testnet, live PostgreSQL migration/store, and
  GitHub CI unrun. Deployed Custodium revision/OpenAPI digest unpinned.
- USDT contract identity/enablement unresolved (stays disabled).
- Failed custody events retry each worker tick without attempt cap.
- Address comparison is case-insensitive; per-chain normalization to
  confirm against live Custodium.
