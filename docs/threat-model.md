# Threat model outline (Phase 0)

Assets: customer funds (custody), exchange ledger integrity, staff
privileges, customer PII, API credentials, audit trail, market integrity.

Actors: external attacker, malicious/compromised customer, malicious or
compromised staff (CS/admin/finance), compromised provider credentials,
supply-chain attacker.

Key threats and Phase 1 controls (later phases add the rest):
- Privilege escalation across realms → separate customer/staff identity
  tables and realms; default-deny RBAC with deny-matrix tests; CS denied
  financial mutations; ADMIN granular, not omnipotent.
- Insider self-approval → separation of duties (`rbac.CanApprove`): maker
  never approves own intent, including platform owner.
- Direct balance manipulation / secret reveal → permissions exist in the
  catalogue and are granted to no role; deny tests prove it.
- Fake success / synthetic data presented as real → readiness reports
  `trade_ready:false`; custody port refuses; no sample data imported.
- Production enablement by config accident → config fail-closed refusals.
- Audit tampering → append-only `audit_events` trigger; external immutable
  export is a later phase.
- Locale-based confusion → locale is presentation only; canonical IDs,
  amounts, enums and signing bytes are locale-independent.

Open for later phases: auth/MFA/session hardening, CSRF/CSP for the web
apps, rate limiting, HMAC API keys, webhook verification, reorg/duplicate
credit handling, split-brain matching, DDoS, pentest (OWASP ASVS 5.0),
legal/KYC-AML per jurisdiction. No production claim is made.

## Phase 9 update (2026-12-07)

Controls now in place across phases 1-8: auth/MFA/CSRF/rate limits,
webhook verification + inbox dedup/quarantine, deterministic matching
with fencing/replay, maker-checker finance and launch-gate evidence,
CS financial-mutation denial, kill switches (market/strategy/MM),
security headers with restrictive CSP, no permissive CORS.
Launch-gate threat: self-certification — mitigated by external-only
gate satisfaction, maker-checker evidence review, and production
refused in code regardless of evidence records.
Still open: independent security review + pentest (gates BLOCKED),
dependency vulnerability status unknown (npm audit registry-blocked,
govulncheck unrun), DDoS/load evidence, browser/a11y suite, legal/
KYC-AML decision. No production claim is made; pilot decision NO-GO.
