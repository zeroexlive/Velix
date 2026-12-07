# Phase 9 — DR / security / legal / pilot decision

Status: **NO-GO**. Every external launch gate is BLOCKED with zero
external evidence. Production remains refused in code
(`internal/config`), markets/deposits/withdrawals/strategies remain
disabled by default, and `trade_ready=false`. This phase builds the
machinery and evidence package; it does not simulate, self-certify or
mark passed any external gate.

## Launch-gate registry (v1)

Implemented in `internal/launchgate` with migration
`0010_launch_gates.sql` (no seeded evidence). Admin read:
`GET /staff/v1/admin/launch-gates` (`launchgate.read`); evidence
submission (`launchgate.evidence.propose`, step-up) and review
(`launchgate.evidence.approve`, step-up) are maker-checker — the
submitter can never review their own evidence. CS has no launch-gate
permission. Evidence requires a named approver, organisation, date and
reference. Only **approved external** evidence satisfies a gate;
`synthetic`, `tabletop` and `internal` evidence is recorded and
labelled and can never satisfy an external gate (tested). Even if all
gates one day show approved external evidence, this build still refuses
production — enabling it requires a future code change after written
sign-off, not a database record.

| Gate | Owner role | Status | Evidence |
|---|---|---|---|
| independent_security_review | security_admin | BLOCKED | none |
| penetration_test | security_admin | BLOCKED | none |
| custody_reconciliation_evidence | finance_approver | BLOCKED | none |
| legal_compliance_approval | platform_owner | BLOCKED | none (drafts only) |
| funded_testnet_qualification | admin_operations | BLOCKED | none (not run/authorized) |
| dr_drill_real_infra | admin_operations | BLOCKED | synthetic drill only |
| key_ceremony_ops_readiness | security_admin | BLOCKED | none |
| written_launch_signoff | platform_owner | BLOCKED | none |

## Disaster recovery

Policy targets (pack): RPO ≤ 5 min, RTO ≤ 60 min — targets only, not
advertised or evidenced. Procedures: `scripts/backup-restore-dry-run.sh`
(plan/tooling check, touches no database) and
`scripts/synthetic-restore-drill.sh` (checksum-verified restore of
synthetic fixture state, labelled synthetic; run 2026-12-07, passed as
a synthetic exercise only). A real drill needs production-like
infrastructure, a throwaway PostgreSQL restore, migration checksum
verification, command-log replay and full restore reconciliation —
none of that has run; `dr_drill_real_infra` stays BLOCKED. Incident
tabletop records belong in the evidence ledger as `kind=tabletop`.
Data export: own-account statement/trades CSV exists (Phase 6);
account erasure procedure: freeze account, settle/return balances via
maker-checker journals, revoke sessions/API keys, delete profile PII
while retaining append-only financial/audit records required for
reconciliation — procedure documented, not executed against real data
(there is none).

## Security hardening pass (2026-12-07)

- Go modules inventoried (`go list -m all`): pgx v5.13.0,
  golang.org/x/crypto v0.60.0 and transitive deps; SBOM generated at
  `docs/sbom.cdx.json` (CycloneDX 1.5, 127 Go+npm components) via
  `scripts/generate-sbom.py`.
- `npm audit` could NOT run: the package registry policy denied the
  audit endpoint (403 policy_denied). Recorded as unrun, not clean.
- `govulncheck` not installed on the cell; not run. Dependency
  vulnerability status is therefore **unknown**, not verified clean.
- Secrets scan of repo source (key/secret/password/token assignment
  patterns): no credential values found outside tests/placeholders.
- Headers/CORS/rate limits reviewed: CSP `default-src 'none'`,
  frame-ancestors none, nosniff, no-referrer, no-store; no permissive
  CORS (same-origin cookie auth + CSRF double-submit); per-route
  limiters (orders 60/min, MM 600/min, withdrawals 10/min, WS
  subscription/message caps). No change needed; findings recorded here.
- Threat model updated (`docs/threat-model.md`, Phase 9 section).
- Reviewer RFP/scope package: `docs/reviewer-rfp.md` — prepared,
  **unsent**. No reviewer has been engaged.

## Legal/compliance package

`docs/legal-drafts.md` contains terms/risk/privacy **drafts marked
DRAFT — not legal advice, not approved, not published**. Jurisdiction
checklist and the KYC/AML decision record live there too: the KYC/AML
decision is **undecided**, which keeps `legal_compliance_approval`
BLOCKED. Optional fiat/AML vendor decisions require owner/legal
approval per the pack.

## Pilot readiness

Sandbox pilot runbook: run only with sandbox config, disabled-by-default
features explicitly enabled per-feature in sandbox, two legitimate
funded sandbox accounts, kill switches verified by tests (market halt,
strategy halt, MM cancel-all, withdrawal freeze), readiness/status
honest (`trade_ready=false`, `launch_gates=blocked`,
`pilot_decision=no_go`). Pilot limits: no real funds, no mainnet, no
public signup, no performance claims. Decision memo template with
NO-GO default: `docs/legal-drafts.md` §5.

## What remains external after Phase 9

Independent security review, penetration test, custody reconciliation
evidence against a deployed Custodium revision, legal/compliance
approval incl. KYC/AML decision and final documents, funded testnet
qualification, real-infra DR drill, key ceremony/ops readiness with
pager wiring, email delivery provider, live PostgreSQL/CI verification,
USDT contract identity pinning, and written launch sign-off. None of
these can be completed inside this repository.
