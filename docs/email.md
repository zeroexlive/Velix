# Email delivery (fail-closed)

Default: **unavailable**. With no SMTP environment set, token endpoints
report `email_delivery=unavailable`, readiness reports
`email_delivery=unavailable`, and nothing is claimed sent — exactly the
Phase 1 behaviour.

## Enabling (operator decision; no provider is bundled)

All-or-nothing environment configuration:

| Variable | Meaning |
|---|---|
| `VELIX_SMTP_HOST` | SMTP host |
| `VELIX_SMTP_PORT` | optional; default 587 (starttls), 465 (tls), 25 (none) |
| `VELIX_SMTP_TLS` | `starttls` (default), `tls` (implicit), `none` (localhost sandbox only, refused otherwise) |
| `VELIX_SMTP_FROM` | From address |
| `VELIX_SMTP_USERNAME` / `VELIX_SMTP_PASSWORD` | optional, must be set together |
| `VELIX_EMAIL_OUTBOX_KEY` | base64 32-byte AES key encrypting outbox payloads (required with SMTP) |
| `VELIX_PUBLIC_BASE_URL` | optional; token links in mail |
| `VELIX_EMAIL_DELIVERY` | optional; `smtp` or `unavailable`, must not conflict |

Secrets come only from env: never in the repo, logs (redacted), or API
responses.

## Outbox

Transactional mail (verify, password reset, staff invite, security
alerts, deposit/withdrawal notices, ticket replies — notice only, ticket
bodies are never copied) is enqueued durably (`email_outbox`, migration
0016) with an idempotency key. Recipient + params (which may carry the
existing hashed single-use token's raw value for delivery) are
AES-256-GCM encrypted at rest; only a masked recipient is queryable.
Payloads are wiped on sent/dead. A worker drains due rows only when
SMTP is configured; failures retry with backoff (1m/5m/25m/2h) and
dead-letter after 5 attempts. Only a classified error
(`smtp_auth`/`smtp_rejected`/`tls`/`network`/`decrypt`) is stored —
raw SMTP errors, bodies and tokens are never logged or returned.

Token endpoints report `queued` when enqueued — never `sent` before
delivery. Templates exist for all 9 locales (unreviewed), plain-text +
HTML, RTL for fa/ar, no tracking pixels or external assets.

Admin delivery health: `GET /staff/v1/admin/email/health`
(`admin.email.read`; CS denied) returns counts and masked recent rows.

Live SMTP provider choice and credentials remain Lucas's config
decision; no live provider was tested in this tranche (fake SMTP only).
