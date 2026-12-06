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
