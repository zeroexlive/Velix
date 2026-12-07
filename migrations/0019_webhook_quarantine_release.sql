-- Velix: webhook quarantine release (operator discard of an altered
-- duplicate; the altered body is never processed) + webhooks.manage
-- permission for finance operator/approver (CS never granted).
BEGIN;

ALTER TABLE inbox_quarantine
    ADD COLUMN IF NOT EXISTS released_by text,
    ADD COLUMN IF NOT EXISTS release_reason text,
    ADD COLUMN IF NOT EXISTS released_at timestamptz;

-- Demo schema copy (migration 0014 LIKE) gets the same columns so the
-- shared ledger store works under search_path=demo,public.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = 'demo' AND table_name = 'inbox_quarantine') THEN
        ALTER TABLE demo.inbox_quarantine
            ADD COLUMN IF NOT EXISTS released_by text,
            ADD COLUMN IF NOT EXISTS release_reason text,
            ADD COLUMN IF NOT EXISTS released_at timestamptz;
    END IF;
END $$;

INSERT INTO permissions (name) VALUES ('admin.webhooks.manage')
    ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
    ('finance_operator','admin.webhooks.manage'),
    ('finance_approver','admin.webhooks.manage')
    ON CONFLICT DO NOTHING;

COMMIT;
