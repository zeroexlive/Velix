-- Velix V13: email outbox reconciliation guard.
--
-- Migration 0002 created the Phase 1 delivery-intent table as
-- email_outbox; migration 0016 (as edited in V13) renames it to
-- auth_email_intent and creates the durable tranche outbox as
-- email_outbox. This migration is a defensive guard for any database
-- that reached the tranche state by another path (for example a local
-- test database where the Phase 1 table was dropped by hand in V12):
-- it ensures the auth store's intent table exists, idempotently.
-- On a fresh database this is a no-op — 0002 + 0016 already created
-- both tables. No rows are seeded or moved here.
BEGIN;

CREATE TABLE IF NOT EXISTS auth_email_intent (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    realm       text NOT NULL CHECK (realm IN ('customer','staff')),
    subject_uid text NOT NULL,
    purpose     text NOT NULL,
    status      text NOT NULL DEFAULT 'unavailable'
                CHECK (status IN ('unavailable','queued','sent','failed')),
    created_at  timestamptz NOT NULL DEFAULT now()
);

COMMIT;
