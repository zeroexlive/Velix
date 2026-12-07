# Coverage tranche 1 — route-coverage closure

Counts are derived from the route registry
(`internal/routes/registry.json`: public 40, trader 40, admin 35,
CS 16) plus the implemented/partial/pending evidence below. The same
counts are served at `GET /api/v1/public/coverage`. Public concepts
were previously unscored; no public total is claimed here — this
tranche adds public help, incidents and coverage evidence only.
Launch gates stay BLOCKED / pilot NO-GO; markets, deposits,
withdrawals, copy and DCA stay disabled by default.

## Before → after

| Surface | Before | After |
| --- | --- | --- |
| Trader | 26 implemented / 8 partial / 6 pending (40) | 36 / 1 / 3 |
| Admin | 24 / 8 / 3 (35) | 32 / 2 / 1 |
| CS | 13 / 2 / 1 (16) | 16 / 0 / 0 |

## Trader reclassified

Implemented: `open-orders` (dedicated endpoint + panel),
`order-detail`, `deposit-detail`, `withdrawal-detail` (detail
selection in Coverage panel over existing own-object APIs),
`copy-detail` (subscription + local valuation + executions),
`lead-dashboard` (actual-fill stats only), `dca-detail` (plan +
runs), `help` (published knowledge base, locale fallback marked),
`transfers` (sandbox-only internal transfer by UID, step-up, exact
ledger, blacklist/policy checked, zero fee disclosed),
`account-closure` (eligibility blockers, step-up + CLOSE confirm,
API keys/sessions revoked, records retained), ticket `attachments`
(quarantined — malware scanning unavailable, download refused).

Still partial: `verification` — case records/status/restrictions
only; KYC provider/legal decision undecided, no identity approval.

Still pending: `reserve-inclusion` (requires Custodium reserve
evidence, external). `referral-dashboard` and `rewards` were later
implemented with commission policy default disabled/rate 0 (see
`docs/referral.md`).

## Admin reclassified

Implemented: `journals` (ledger journals browser), `reports`
(operations/trial-balance/reconciliation/journals builder, JSON/CSV,
reconciliation unknown without custody totals), `monitoring`
(in-process metrics, markets, incidents, gates; no pager),
`webhooks` (custody + ledger inbox metadata, bodies never exposed),
`custody-health` (Custodium health, unknown never green),
`blacklist` (manual maker-checker entries enforced at login,
withdrawal, transfer and closure), `incidents` (create/status,
public list), `policies` (enforceable maker-checker risk policies:
internal transfers, ticket attachments, attachment max bytes).

Still partial: `verification-queue` (records only, KYC undecided),
`gas` (Custodium gas status unknown without deployed custody).

`admin-growth` was later implemented (see `docs/referral.md`).

## CS reclassified

Implemented: `knowledge` (CS lead manages, agents read; published
articles serve public help), `sla` (operator policies + breach
computation from real tickets; no policy = not evaluated),
`cs-profile` (account, active sessions, locale update). CS remains
denied every admin/financial mutation (deny-matrix tested).

## Recorded gaps closed

- Copy loss-limit valuation: isolated subaccount valued as quote
  available+hold plus base available+hold at the **local last trade
  only**, floor-rounded; unavailable (never Ourbit/reference) when
  base is held without a local trade. Breach auto-pauses the
  subscription before the next copy child order and records the
  durable skip `loss_limit_auto_paused`.
- Market halt persistence: halt/resume are durable engine commands;
  replay and startup `LoadHalts` restore halted state, orders stay
  refused across restart, triggers process deterministically on
  resume.

## Honest limits

Attachments are quarantined because malware scanning is unavailable;
content is never served. Verification is records-only. Email remains
unavailable. USDT identity remains unverified/enable-refused. Live
PostgreSQL and GitHub CI were not run on the build cell; PostgreSQL
stores are compile-reviewed. New UI strings in 9 locales are
unreviewed. Migration `0011_coverage.sql` seeds no content.
