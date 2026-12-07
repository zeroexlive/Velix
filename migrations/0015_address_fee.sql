-- Velix address/fee tranche: canonical address-book destinations with
-- bound memo/tag, versioned maker-checker network-fee policies, and
-- fee estimate/actual snapshot columns on withdrawals. No policy rows
-- are seeded: default fee estimate is unavailable, never invented.
BEGIN;

ALTER TABLE address_book ADD COLUMN memo text NOT NULL DEFAULT '';
DO $$
DECLARE c text;
BEGIN
    SELECT conname INTO c FROM pg_constraint
     WHERE conrelid = 'address_book'::regclass AND contype = 'u';
    IF c IS NOT NULL THEN
        EXECUTE 'ALTER TABLE address_book DROP CONSTRAINT ' || quote_ident(c);
    END IF;
END $$;
ALTER TABLE address_book ADD CONSTRAINT address_book_identity_key
    UNIQUE (owner_uid, network, asset_id, address, memo);
ALTER TABLE address_book ADD CONSTRAINT address_book_memo_len
    CHECK (char_length(memo) <= 256);

CREATE TABLE network_fee_policies (
    id          text PRIMARY KEY,
    network     text NOT NULL,
    asset_id    text NOT NULL REFERENCES assets(id),
    version     integer NOT NULL CHECK (version > 0),
    flat_atomic numeric(78,0) NOT NULL CHECK (flat_atomic >= 0),
    bps         integer NOT NULL CHECK (bps BETWEEN 0 AND 10000),
    min_atomic  numeric(78,0) NOT NULL CHECK (min_atomic >= 0),
    max_atomic  numeric(78,0) NOT NULL CHECK (max_atomic >= 0),
    status      text NOT NULL CHECK (status IN ('proposed','approved','rejected','superseded')),
    proposed_by text NOT NULL,
    approved_by text NOT NULL DEFAULT '',
    reason      text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    decided_at  timestamptz,
    UNIQUE (network, asset_id, version),
    CHECK (max_atomic = 0 OR max_atomic >= min_atomic),
    CHECK (status <> 'approved' OR (approved_by <> '' AND approved_by <> proposed_by))
);
CREATE INDEX network_fee_policies_active_idx
    ON network_fee_policies (network, asset_id, status, version DESC);

ALTER TABLE withdrawals ADD COLUMN fee_policy_id text NOT NULL DEFAULT '';
ALTER TABLE withdrawals ADD COLUMN fee_policy_version integer NOT NULL DEFAULT 0;
ALTER TABLE withdrawals ADD COLUMN estimated_fee_atomic numeric(78,0);
ALTER TABLE withdrawals ADD COLUMN actual_fee_atomic numeric(78,0);
ALTER TABLE withdrawals ADD COLUMN fee_variance_atomic numeric(78,0);
ALTER TABLE withdrawals ADD COLUMN fee_recon_status text NOT NULL DEFAULT ''
    CHECK (fee_recon_status IN ('','pending','unavailable','matched','variance'));

COMMIT;
