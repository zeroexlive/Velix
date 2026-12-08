# Admin & CS surfaces (Phase 7)

Sandbox only. Markets, deposits and withdrawals remain disabled by
default; readiness `trade_ready: false`. No fake users, metrics or
tickets: aggregates come from real stores and empty systems report
honest zeros / `unknown` reconciliation.

## Admin (`/staff/v1/admin`, default-deny RBAC, step-up on mutations)

- Operations overview: user counts by status, orders/trades,
  deposits/withdrawals/tickets by status, three-way reconciliation,
  market states, component states.
- Users: search/list/detail, freeze/unfreeze (reason + step-up +
  audit; freeze restricts the account, freezes withdrawals and
  revokes sessions), session revoke. No balance editing — adjustments
  remain maker-checker (`finance.journal.propose/approve`).
- Markets/assets/fees: config reads (tick/lot, fee schedule version,
  asset/network registry, USDT identity unverified), halt/resume
  (emergency permissions + step-up + audit). Resume returns a market
  to its configured status; enabling stays operator sandbox config.
- Surveillance: orders, trades (local fills only), deposits.
- Staff/roles: staff list, role catalogue with permissions (including
  never-granted `balance.direct_update`, `secrets.reveal`,
  `custody.sign`), role assignment with separation of duties (nobody
  changes their own roles; only a platform owner grants
  `platform_owner`; target sessions revoked).
- Audit search over the append-only audit trail (actor/action/query).
- Risk limits read: withdrawal policies, address-book cooling,
  allowlist requirement, treasury policy. Policy changes are operator
  config + maker-checker approval, not a UI toggle.
- Content: announcements draft/publish/archive with per-locale
  title/body (`content.manage` + step-up); public read serves
  published only with honest `locale_fallback_en` marking.

## CS (`/staff/v1/cs`) and customer tickets

- Ticket lifecycle: open → assigned → waiting_customer /
  waiting_internal → resolved → closed/reopened. Customer create/
  list/view/reply in the trader shell (own-object only; other
  customers' tickets are 404). CS queue, case workspace, assign,
  customer-visible reply, internal note (stored `visibility=internal`,
  excluded at the store level from customer reads), status,
  escalation to admin/finance/security, freeze-request (escalation
  only — security/admin decide; CS cannot freeze directly).
- Redacted lookup by UID/email/ticket/deposit/withdrawal/order id:
  masked email/UID/addresses, no secrets. Customer overview is
  redacted read-only.
- Macros (canned responses): CS lead manages, agents read. Catalogue
  starts empty — no seeded fixture text.
- CS overview/SLA: queue counts and average first-reply computed from
  real tickets only.
- CS denied by RBAC: finance reads/mutations, payout review/approve,
  journal propose/approve, treasury, market halt, user freeze,
  content, staff provisioning, audit. Verified by deny-matrix tests.
- Attachments: out of scope this phase (not implemented, not faked).

## Route coverage

Admin (35 concepts): implemented 24 — admin-login, admin-overview,
users, user-detail, admin-markets, assets, fee-tiers, admin-orders,
admin-trades, admin-deposits, admin-withdrawals, approval-detail,
treasury, sweeps, reconciliation, adjustments, staff, roles, audit,
content, and Phase 8 market-maker, admin-copy, admin-dca,
admin-strategy-runs (strategy overview/leaders/subscriptions/plans/
runs, MM programmes + kill switch, strategy halt/resume; granular
strategy.manage / strategy.halt / marketmaker.manage permissions).
Tranche 1 added journals browser, report builder, monitoring
dashboard, webhook inbox UI, custody-health dashboard, manual
blacklist, incidents and enforceable maker-checker policies. V16
added the dedicated gas station (`GET /staff/v1/admin/gas`, per
native network with policy thresholds/top-ups; balances unknown,
top-ups unavailable without deployed custody).

CS (16 concepts): implemented 16 after tranche 1 — cs-login,
cs-overview, lookup, cs-user, cs-deposit, cs-withdrawal, cs-order,
cs-queue, cs-ticket, cs-new, escalations, macros, cs-strategy
(redacted counts-only read), knowledge, sla, cs-profile.

Coverage after referral/affiliate (see `docs/referral.md`) and V16
(see `docs/coverage-tranche1.md`): admin 34/35 implemented
(admin-growth: policy/affiliate/payout maker-checker, accrual from
actual fee entries, abuse flags; gas: dedicated endpoint + policy
thresholds/top-ups, balances unknown, top-ups unavailable without
deployed custody), 1 partial (verification-queue records-only KYC
undecided), 0 pending; CS 16/16 implemented (knowledge, sla,
cs-profile; CS still denied every admin/financial mutation, referral
counts redacted only); trader 38/40, 1 partial, 1 pending.

## Next

External gates only: independent review/pentest, legal/KYC-AML
decision, funded testnet, real DR drill, key ceremony, written
sign-off. Production gate unchanged, pilot NO-GO.
