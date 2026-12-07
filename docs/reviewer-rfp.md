# Independent reviewer RFP / scope package — PREPARED, UNSENT

No reviewer has been engaged and this package has not been sent to
anyone. Sending it, and any resulting report, are external steps that
would be recorded as gate evidence only with a named approver,
organisation, date and verifiable reference.

## Scope requested

1. Application security review + penetration test (OWASP ASVS-aligned)
   of the Velix Go API, Vue frontends, WebSocket/SSE, API keys, staff
   realm/MFA, RBAC/SoD and CS denial invariants.
2. Financial-integrity review: exact ledger, holds, matching
   determinism/replay, settlement, copy/DCA allocation isolation,
   reconciliation fail-closed behaviour.
3. Custody integration review: Custodium HMAC adapter, webhook
   verification/inbox, deposit crediting, withdrawal bound intents,
   sweep destination rules (jointly with Custodium's own review status;
   production signing there is also off pending review).
4. Infrastructure/DR review: backup/restore, failover fencing,
   RPO/RTO evidence on production-like infrastructure.

## Evidence available to reviewers

Source at the Phase 9 commit, `AGENTS.md` phase evidence,
`docs/threat-model.md`, `docs/phase9-launch-gates.md`, SBOM
(`docs/sbom.cdx.json`), OpenAPI, test suites. Known gaps are listed in
AGENTS.md and must be in scope, not hidden: live PostgreSQL/CI unrun,
email unavailable, USDT identity unverified, npm audit/govulncheck
unrun, browser/a11y suite incomplete.

## Acceptance

No production release on unresolved critical/high findings. Reports
must name the reviewed revision; evidence records reference the report
id. Synthetic/tabletop exercises by the Velix team do not substitute.
