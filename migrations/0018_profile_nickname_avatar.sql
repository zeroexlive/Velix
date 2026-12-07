-- Velix: optional nickname + preset avatar (no uploads).
-- Nickname is display-only and non-unique; it never replaces the
-- 10-digit UID for transfers or referral verification.
-- avatar_id is constrained to the pre-provided preset allowlist.
BEGIN;

ALTER TABLE customer_users
    ADD COLUMN IF NOT EXISTS nickname text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS avatar_id text NOT NULL DEFAULT 'avatar-01';

ALTER TABLE customer_users
    ADD CONSTRAINT customer_users_nickname_len
        CHECK (char_length(nickname) <= 24),
    ADD CONSTRAINT customer_users_avatar_preset
        CHECK (avatar_id IN ('avatar-01','avatar-02','avatar-03','avatar-04',
                             'avatar-05','avatar-06','avatar-07','avatar-08'));

COMMIT;
