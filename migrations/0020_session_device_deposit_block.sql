-- Velix: coarse session device description (browser/OS/device class
-- parsed from User-Agent at login, masked IP prefix only; no raw
-- User-Agent, no full IP, no geo-IP/location lookup) and the
-- custody-reported deposit block number.
BEGIN;

ALTER TABLE sessions
    ADD COLUMN IF NOT EXISTS browser text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS os text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS device_class text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS ip_prefix text NOT NULL DEFAULT '';

ALTER TABLE deposits
    ADD COLUMN IF NOT EXISTS block_number bigint NOT NULL DEFAULT 0;

COMMIT;
