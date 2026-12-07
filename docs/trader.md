# Trader surface (Phase 6)

Sandbox only. Markets, deposits and withdrawals remain disabled by
default; readiness `trade_ready: false`. No fake balances, prices,
volume or notification success. Email delivery is honestly unavailable
(preference records intent only).

## WebSocket

Stdlib RFC 6455 implementation (no new dependency), SSE kept.

- Public `GET /api/v1/ws/public`: topics `ticker:SYM`, `depth:SYM`,
  `trades:SYM`, `candles:SYM` (local fills only). Snapshot with `seq`
  on subscribe, `update` on seq change, `resync` returns missed events
  (`EventsAfter`) plus a fresh snapshot.
- Private `GET /api/v1/ws/private`: customer session cookie auth,
  origin check, topics `orders`, `fills`, `balances`, `deposits`,
  `withdrawals`, `notifications`, scoped to the session UID.
- Limits: 20 subscriptions/connection, 60 inbound messages/min, 64 KiB
  messages, bounded outbound queue (slow consumers disconnected with
  1013), ping 30 s, read deadline 75 s. Private topics on the public
  endpoint are denied; staff events are never streamed.

## Private API and API keys

Overview, profile (locale), history (orders/trades/deposits/
withdrawals with filters + cursor pagination), statement (own ledger
journal lines, exact atomic amounts, CSV export), PnL report
(average-cost, fees included, from actual local fills only; valuation
only from the local last trade, otherwise `unavailable_no_local_last_trade`;
reference prices are never used), trades CSV.

API keys: `X-Velix-Api-Key` header, scopes `read` / `trade` (trade
implies read), optional IP/CIDR allowlist, SHA-256 hash at rest, secret
shown once, step-up to create/revoke, last-used recorded. Keys can use
scoped private reads and order place/cancel/replace. Keys can never
withdraw, manage keys, or change security settings.

Security: password change (step-up, revokes other sessions), MFA
enrol/confirm/disable (existing), sessions list/revoke (existing),
own login history (success/failure recorded for existing accounts),
security summary.

## Notifications

In-app only, generated from real events: ledger outbox consumer maps
journal operations (`trade_settlement` → order_filled,
`deposit_credit` → deposit_credited, `withdrawal_settle` →
withdrawal_state, adjustment/reversal/transfer/sandbox_credit →
balance_changed) with dedup keys; withdrawal state transitions and
security events (password change, API key create/revoke) notify
directly. Preferences gate categories; security notifications always
record. Read/unread + mark-all-read. Email channel reports
`email_delivery: unavailable`.

## Trader route coverage (40 concepts)

After coverage tranche 1 (see `docs/coverage-tranche1.md`):
implemented 36, partial 1, pending 3.

Implemented (38): the Phase 8 list (26) plus open-orders,
order-detail, deposit-detail, withdrawal-detail, copy-detail,
lead-dashboard, dca-detail, help (published knowledge base),
transfers (sandbox-only internal transfer by UID),
account-closure (eligibility blockers, records retained),
referral-dashboard (code/link, masked referrals, verify-by-UID API)
and rewards (commission accrued/paid from actual fees, policy default
disabled rate 0; see `docs/referral.md`). Ticket attachments are
quarantined (malware scanning unavailable).

Partial (1): verification — case records only, KYC undecided.

Pending (1): reserve-inclusion (external Custodium reserve evidence).

Trader UI: navigation tabs plus the Coverage panel across the
implemented surfaces, wired to the real APIs, honest
empty/disabled states, strings in 9 locales (unreviewed), RTL via
locale direction (fa/ar).
