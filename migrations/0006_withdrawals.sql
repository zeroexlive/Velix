-- Velix Phase 5: withdrawals, address book, freezes, treasury sweep jobs,
-- reconciliation snapshots, withdrawal audit. Sandbox only; every variant
-- remains disabled in network_assets until listing + custody verification.
BEGIN;

CREATE TABLE withdrawals (
    id                  text PRIMARY KEY,
    owner_uid           text NOT NULL,
    network             text NOT NULL,
    asset_id            text NOT NULL REFERENCES assets(id),
    destination_address text NOT NULL,
    memo                text NOT NULL DEFAULT '',
    gross_atomic        numeric(78,0) NOT NULL CHECK (gross_atomic > 0),
    fee_atomic          numeric(78,0) NOT NULL CHECK (fee_atomic >= 0),
    net_atomic          numeric(78,0) NOT NULL CHECK (net_atomic > 0),
    status              text NOT NULL CHECK (status IN
        ('requested','held','under_review','approved','dispatched',
         'unknown','completed','failed','rejected','cancelled')),
    hold_id             text REFERENCES holds(id),
    journal_id          text REFERENCES journals(id),
    custody_id          text NOT NULL DEFAULT '',
    custody_status      text NOT NULL DEFAULT '',
    chain_tx_hash       text NOT NULL DEFAULT '',
    idempotency_key     text NOT NULL,
    payload_hash        text NOT NULL,
    reviewed_by         text NOT NULL DEFAULT '',
    approved_by         text NOT NULL DEFAULT '',
    reason              text NOT NULL DEFAULT '',
    dispatch_attempts   integer NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_uid, idempotency_key),
    CHECK (gross_atomic = fee_atomic + net_atomic),
    CHECK (status <> 'completed' OR journal_id IS NOT NULL)
);
CREATE UNIQUE INDEX withdrawals_custody_idx ON withdrawals (custody_id)
    WHERE custody_id <> '';
CREATE INDEX withdrawals_owner_idx ON withdrawals (owner_uid, created_at DESC);
CREATE INDEX withdrawals_status_idx ON withdrawals (status, created_at);

CREATE TABLE address_book (
    id         text PRIMARY KEY,
    owner_uid  text NOT NULL,
    network    text NOT NULL,
    asset_id   text NOT NULL REFERENCES assets(id),
    address    text NOT NULL,
    label      text NOT NULL DEFAULT '',
    usable_at  timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_uid, network, asset_id, address)
);
CREATE INDEX address_book_owner_idx ON address_book (owner_uid);

CREATE TABLE withdrawal_freezes (
    owner_uid  text PRIMARY KEY,
    reason     text NOT NULL,
    set_by     text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE withdrawal_audit (
    id         text PRIMARY KEY,
    actor_id   text NOT NULL,
    action     text NOT NULL,
    target_id  text NOT NULL,
    reason     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX withdrawal_audit_target_idx ON withdrawal_audit (target_id, created_at DESC);

-- Treasury sweep jobs: deliberately NO destination column. Destinations
-- come only from Custodium's registered resolver/static policy.
CREATE TABLE sweep_jobs (
    id             text PRIMARY KEY,
    wallet_id      text NOT NULL,
    network        text NOT NULL,
    asset_id       text NOT NULL REFERENCES assets(id),
    status         text NOT NULL CHECK (status IN
        ('requested','dispatched','unknown','completed','failed')),
    custody_id     text NOT NULL DEFAULT '',
    custody_status text NOT NULL DEFAULT '',
    amount_atomic  numeric(78,0),
    reason         text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sweep_jobs_status_idx ON sweep_jobs (status, created_at DESC);

CREATE TABLE reconciliation_snapshots (
    id         text PRIMARY KEY,
    day        date NOT NULL UNIQUE,
    rows       jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

COMMIT;
