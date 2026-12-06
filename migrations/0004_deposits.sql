-- Velix Phase 3: deposit addresses, provisioning jobs, deposits and
-- custody webhook event linkage. Sandbox only; every variant remains
-- disabled in network_assets until listing + custody verification.
BEGIN;

CREATE TABLE deposit_addresses (
    id           text PRIMARY KEY,
    owner_uid    text NOT NULL,
    network      text NOT NULL,
    asset_id     text NOT NULL REFERENCES assets(id),
    wallet_id    text NOT NULL DEFAULT '',
    address      text NOT NULL DEFAULT '',
    memo         text NOT NULL DEFAULT '',
    status       text NOT NULL CHECK (status IN ('provisioning','active','failed')),
    attempts     integer NOT NULL DEFAULT 0,
    next_retry_at timestamptz,
    last_error   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_uid, network, asset_id),
    CHECK (status <> 'active' OR (address <> '' AND wallet_id <> ''))
);
CREATE INDEX deposit_addresses_wallet_idx ON deposit_addresses (wallet_id);
CREATE INDEX deposit_addresses_due_idx ON deposit_addresses (next_retry_at)
    WHERE status = 'provisioning';

-- Provisioning job view: one row per address record needing work. Kept as
-- a table (not only columns) so attempts/history survive address updates.
CREATE TABLE provisioning_jobs (
    id           text PRIMARY KEY,
    address_id   text NOT NULL REFERENCES deposit_addresses(id),
    owner_uid    text NOT NULL,
    network      text NOT NULL,
    asset_id     text NOT NULL REFERENCES assets(id),
    status       text NOT NULL CHECK (status IN ('pending','done','failed')),
    attempts     integer NOT NULL DEFAULT 0,
    next_retry_at timestamptz,
    last_error   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (address_id)
);

CREATE TABLE deposits (
    id                      text PRIMARY KEY,
    custody_deposit_id      text NOT NULL UNIQUE,
    owner_uid               text NOT NULL,
    wallet_id               text NOT NULL,
    network                 text NOT NULL,
    asset_id                text NOT NULL,
    contract                text NOT NULL DEFAULT '',
    tx_hash                 text NOT NULL,
    from_address            text NOT NULL DEFAULT '',
    to_address              text NOT NULL,
    amount_atomic           numeric(78,0) NOT NULL CHECK (amount_atomic >= 0),
    canonical_amount_atomic numeric(78,0) NOT NULL DEFAULT 0 CHECK (canonical_amount_atomic >= 0),
    confirmations           bigint NOT NULL DEFAULT 0,
    confirmations_required  bigint NOT NULL DEFAULT 0,
    status                  text NOT NULL CHECK (status IN
        ('detected','confirming','held','credited','reversed','unsupported')),
    held                    boolean NOT NULL DEFAULT false,
    journal_id              text REFERENCES journals(id),
    reversal_journal_id     text REFERENCES journals(id),
    freeze_required         boolean NOT NULL DEFAULT false,
    reason                  text NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (status <> 'credited' OR journal_id IS NOT NULL)
);
CREATE INDEX deposits_owner_idx ON deposits (owner_uid, created_at DESC);
CREATE INDEX deposits_wallet_idx ON deposits (wallet_id);
CREATE INDEX deposits_tx_idx ON deposits (network, tx_hash);

-- Linkage from persisted webhook inbox rows (inbox_events, provider
-- 'custodium:<env>') to async processing state.
CREATE TABLE custody_events (
    event_id   text PRIMARY KEY,
    event_type text NOT NULL,
    status     text NOT NULL CHECK (status IN ('pending','processed','ignored','failed')),
    detail     text NOT NULL DEFAULT '',
    body       bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX custody_events_pending_idx ON custody_events (created_at)
    WHERE status IN ('pending','failed');

COMMIT;
