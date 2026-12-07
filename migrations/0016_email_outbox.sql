-- Velix email tranche: durable transactional email outbox. Payload
-- (recipient + params, may carry a one-time token) is AES-256-GCM
-- encrypted by the app; only the masked recipient is queryable. No
-- rows seeded; unconfigured SMTP means delivery unavailable.
BEGIN;

CREATE TABLE email_outbox (
    id               text PRIMARY KEY,
    idempotency_key  text NOT NULL UNIQUE,
    kind             text NOT NULL CHECK (kind IN
        ('verify_email','password_reset','staff_invite','security_alert',
         'withdrawal_notice','deposit_notice','ticket_reply')),
    locale           text NOT NULL,
    masked_recipient text NOT NULL,
    payload_enc      bytea,
    status           text NOT NULL CHECK (status IN
        ('pending','sending','retry','sent','dead')),
    attempts         integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at  timestamptz NOT NULL,
    last_error_class text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    sent_at          timestamptz,
    CHECK (status IN ('sent','dead') OR payload_enc IS NOT NULL)
);
CREATE INDEX email_outbox_due_idx
    ON email_outbox (status, next_attempt_at, created_at);

COMMIT;
