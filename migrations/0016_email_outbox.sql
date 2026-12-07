-- Velix email tranche: durable transactional email outbox. Payload
-- (recipient + params, may carry a one-time token) is AES-256-GCM
-- encrypted by the app; only the masked recipient is queryable. No
-- rows seeded; unconfigured SMTP means delivery unavailable.
--
-- V13 note (2026-12-08): migration 0002 created a Phase 1 table also
-- named email_outbox (delivery-intent only: realm/subject_uid/purpose/
-- status 'unavailable'). That name collided with this durable outbox,
-- so a fresh migrate failed here with 42P07 (see docs/verification.md).
-- This file now renames the Phase 1 table to auth_email_intent (only
-- when it has the Phase 1 `realm` column, so a table that already has
-- the tranche shape is never renamed) and then creates the durable
-- outbox as email_outbox. Phase 1 rows are preserved by the rename;
-- the auth store writes them to auth_email_intent from V13 on.
-- In-place edit justification: the runner refuses changed files on
-- databases that already applied them (checksum mismatch, by design).
-- No production/deployed database exists for Velix — sandbox-only,
-- CI never ran, all 8 launch gates BLOCKED — the only databases that
-- ever applied 0016 are disposable local test databases, which must
-- be dropped and recreated fresh after this edit. No deployed data is
-- migrated or lost.
BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = 'public'
                 AND table_name = 'email_outbox'
                 AND column_name = 'realm') THEN
        ALTER TABLE email_outbox RENAME TO auth_email_intent;
        ALTER TABLE auth_email_intent RENAME CONSTRAINT email_outbox_pkey
            TO auth_email_intent_pkey;
    END IF;
END $$;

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
