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
Partial 8 — verification-queue (status view only, no
KYC flow), gas (read-only unknown status), journals (journal lookup
API, no browser UI), reports (reconciliation/finance reads, no report
builder), policies (risk-limits read, no policy editor), monitoring
(readyz/metrics, no dashboard), webhooks (inbox exists, no admin UI),
custody-health (readiness component only). Pending 3 — blacklist,
incidents, admin-growth.

CS (16 concepts): implemented 13 — cs-login, cs-overview, lookup,
cs-user, cs-deposit, cs-withdrawal, cs-order, cs-queue, cs-ticket,
cs-new, escalations, macros, cs-strategy (Phase 8 redacted counts-only
read; CS still denied every strategy/financial mutation). Partial 2 —
sla (counts/avg first-reply, no SLA policy engine), cs-profile (staff
me/sessions only). Pending 1 — knowledge (announcements are admin
content, no KB).

Trader coverage after Phase 8: 26/40 implemented, 8 partial,
6 pending (see docs/trader.md).

## Next

Phase 9: DR/security/legal/pilot decision. External gates (independent
security review, legal/compliance, funded testnet qualification, real
restore drill, written sign-off) must not be simulated. Production
gate unchanged.
