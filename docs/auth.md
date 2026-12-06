# Phase 1 auth design

Realms: customer (`/api/v1/auth/*`, cookies `velix_session`/`velix_csrf`,
SameSite=Lax) and staff (`/staff/v1/auth/*`, cookies
`velix_staff_session`/`velix_staff_csrf`, Path=/staff, SameSite=Strict,
optional `VELIX_STAFF_HOSTS` Host allowlist). A session from one realm
never authenticates in the other.

Passwords: Argon2id PHC strings (m=64MiB, t=3, p=2 default), minimum 12
characters. Sessions/tokens/recovery codes: opaque random values, only
SHA-256 hashes stored. Verification/reset/invite tokens are single-use
with expiry (24h/1h/72h); password reset revokes all sessions.

Email delivery is an interface with an honest unavailable default: an
outbox intent (no raw token) is recorded and responses report
`email_delivery: "unavailable"`. Nothing claims an email was sent. A real
provider is an operator decision before any pilot.

MFA: TOTP (RFC 6238) with AES-256-GCM-encrypted secrets
(`VELIX_MFA_KEY`, base64 32 bytes; without it enrolment returns 503).
Recovery codes are shown once, hashed at rest, single-use. Staff MFA is
mandatory: staff sessions are restricted to me/logout/sessions/step-up/
MFA enrolment until TOTP is enabled, and staff MFA cannot be disabled
via the API. First staff account: `cmd/admin create-staff` against
PostgreSQL; further provisioning needs `staff.provision` + step-up.

CSRF: double-submit (`X-CSRF-Token` header vs session-stored hash) on all
cookie-auth mutations. Rate limits: login/step-up 10/15min per IP+email
(or UID), token issue 5/15min per IP (in-memory, per-process; Redis
backing is a multi-instance follow-up). Step-up (password or MFA)
gates sensitive actions for 10 minutes.

Persistence: `auth.Store` port with in-memory (sandbox dev/tests,
readiness reports `memory_dev_only`; refused for testnet) and PostgreSQL
implementations. Audit events are append-only in PostgreSQL.

Unverified customers may sign in (status `pending_verification`) so the
verification flow is reachable, but email verification must gate any
future financial capability (Phase 2+); no such capability exists yet.
