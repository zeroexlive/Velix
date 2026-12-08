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

## V16 — route-coverage closure (2026-12-08, branch `v16-route-coverage`)

Audit first, against the running app and the code — not the docs.
The task brief quoted the tranche-1 snapshot (trader 36/1/3, admin
32/2/1), but the referral/affiliate work after tranche 1 had already
closed `referral-dashboard`, `rewards` and `admin-growth`, so the
true before-state, as served live by `GET /api/v1/public/coverage`
on main `8283c45`, was trader 38/1/1, admin 33/2/0, CS 16/0/0,
public 35/5/0. The ROADMAP table still showed the tranche-1
numbers — stale, fixed here.

### Audit table (before V16 → after V16)

| Surface / route | Before | After | Evidence / blocker |
| --- | --- | --- | --- |
| Trader `verification` | partial | partial (unchanged) | Records-only; KYC provider/legal decision undecided (`docs/legal-drafts.md` §5). Pack action "Submit information" had an API (`POST /api/v1/account/verification/cases`) but no UI form — **form added in the trader verification tab** (document type + reference, creates a records-only case). "View requirements" is the undecided notice itself; no document list is invented. |
| Trader `reserve-inclusion` | pending | pending (unchanged) | Needs Custodium reserve evidence (external gate). Public page returns `evidence_unavailable`; no proof is shown or faked. |
| Admin `verification-queue` | partial | partial (unchanged) | Records-only; same KYC blocker as trader verification. API + UI exist. |
| Admin `gas` | partial | **implemented** | Was: tab reused `custody-health`, no threshold/amount/top-up surface (`docs/gui-parity.md`, `docs/design-fidelity.md`). Now: dedicated `GET /staff/v1/admin/gas` (`admin.custody.read`; CS denied) with one row per native network (ethereum/bsc/tron/solana/ton) — deposit/withdrawal status from real network statuses, threshold + top-up amount from approved maker-checker policy (`gas_threshold_atomic_<network>`, `gas_topup_atomic_<network>`, non-negative atomic int < 10^36, unknown network rejected), native balance `unknown`, top-up `unavailable`. Thresholds are operator policy only: nothing executes and no balance is known without deployed Custodium custody, and a threshold is never treated as breached while the balance is unknown. Gas tab rewritten on the new endpoint with a "Request policy change" form (network + threshold/top-up + amount + reason → `POST /staff/v1/admin/policies`, maker-checker + step-up). |
| Public `terms` / `privacy` / `risk-disclosure` | partial | partial (unchanged) | Draft only; legal approval blocked. Draft summaries already served (`handlePublicLegal`, `status: draft_not_approved`); the fuller outlines in `docs/legal-drafts.md` say they "must not be published", so nothing more is served. |
| Public `reserves` | partial | partial (unchanged) | No custody reserve evidence (external gate). |
| Public `download` | partial | partial (unchanged) | No native release published; no signed build exists to list. |

### Counts after V16

| Surface | Implemented | Partial | Pending | Total |
| --- | ---: | ---: | ---: | ---: |
| Trader | 38 | 1 | 1 | 40 |
| Admin | 34 | 1 | 0 | 35 |
| CS | 16 | 0 | 0 | 16 |
| Public | 35 | 5 | 0 | 40 |

Everything left open needs an external decision or evidence
(KYC/AML provider + legal, Custodium reserve evidence, legal
approval of the drafts, signed native builds). No further route
can be closed from inside the repo without faking one of those.
OpenAPI is now v1.12.0-sandbox, 257 paths (new `/staff/v1/admin/gas`).
