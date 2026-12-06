-- Velix Phase 2: assets/networks registry, exact ledger, holds, journals,
-- idempotency, transactional outbox/inbox, adjustments.
-- Atomic units are NUMERIC(78,0); never float. Journals/lines append-only.
-- Registry rows are sandbox system catalogue, NOT sample user balances:
-- every network variant starts disabled; USDT contract identity is
-- unverified (empty) and cannot be enabled until pinned from Custodium.
BEGIN;

CREATE TABLE assets (
    id       text PRIMARY KEY,
    symbol   text NOT NULL,
    decimals integer NOT NULL CHECK (decimals BETWEEN 0 AND 36)
);

CREATE TABLE network_assets (
    network           text NOT NULL,
    asset_id          text NOT NULL REFERENCES assets(id),
    kind              text NOT NULL CHECK (kind IN ('native','token')),
    contract          text NOT NULL DEFAULT '',
    decimals          integer NOT NULL CHECK (decimals BETWEEN 0 AND 36),
    status            text NOT NULL DEFAULT 'disabled'
                      CHECK (status IN ('disabled','enabled')),
    identity_verified boolean NOT NULL DEFAULT false,
    disclosure        text NOT NULL DEFAULT '',
    PRIMARY KEY (network, asset_id, contract, decimals),
    -- A token variant may not be enabled with unverified contract identity.
    CHECK (status = 'disabled' OR kind = 'native'
           OR (contract <> '' AND identity_verified))
);

INSERT INTO assets (id, symbol, decimals) VALUES
    ('ETH','ETH',18), ('BNB','BNB',18), ('TRX','TRX',6),
    ('SOL','SOL',9), ('TON','TON',9), ('USDT','USDT',18);

INSERT INTO network_assets (network, asset_id, kind, contract, decimals, status, identity_verified, disclosure) VALUES
    ('ethereum','ETH','native','',18,'disabled',true,''),
    ('bsc','BNB','native','',18,'disabled',true,''),
    ('tron','TRX','native','',6,'disabled',true,''),
    ('solana','SOL','native','',9,'disabled',true,''),
    ('ton','TON','native','',9,'disabled',true,''),
    ('ethereum','USDT','token','',6,'disabled',false,'Contract identity unverified; pin from Custodium before enabling.'),
    ('bsc','USDT','token','',18,'disabled',false,'BSC USDT is Binance-Peg USDT with 18 decimals, not Tether-native; separate risk decision required before enabling.'),
    ('tron','USDT','token','',6,'disabled',false,'Contract identity unverified; pin from Custodium before enabling.'),
    ('solana','USDT','token','',6,'disabled',false,'Contract identity unverified; pin from Custodium before enabling.'),
    ('ton','USDT','token','',6,'disabled',false,'Contract identity unverified; pin from Custodium before enabling.');

CREATE TABLE ledger_accounts (
    id             text PRIMARY KEY,
    owner_type     text NOT NULL CHECK (owner_type IN ('user','system')),
    owner_id       text NOT NULL,
    asset_id       text NOT NULL REFERENCES assets(id),
    kind           text NOT NULL CHECK (kind IN
        ('user_available','user_hold','custody_asset','fee_income',
         'deficit_receivable','adjustment_clearing')),
    normal_side    text NOT NULL CHECK (normal_side IN ('debit','credit')),
    allow_negative boolean NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, owner_id, asset_id)
);

-- Derived balance projection in normal-side terms. The journal is the
-- authority; this row is locked FOR UPDATE in deterministic order.
CREATE TABLE ledger_balances (
    account_id text PRIMARY KEY REFERENCES ledger_accounts(id),
    balance    numeric(78,0) NOT NULL DEFAULT 0,
    version    bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE journals (
    id              text PRIMARY KEY,
    operation       text NOT NULL,
    idempotency_key text NOT NULL UNIQUE,
    actor_id        text NOT NULL,
    reason          text NOT NULL DEFAULT '',
    reversal_of     text REFERENCES journals(id),
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE journal_lines (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    journal_id text NOT NULL REFERENCES journals(id),
    account_id text NOT NULL REFERENCES ledger_accounts(id),
    asset_id   text NOT NULL REFERENCES assets(id),
    side       text NOT NULL CHECK (side IN ('debit','credit')),
    amount     numeric(78,0) NOT NULL CHECK (amount > 0)
);
CREATE INDEX journal_lines_journal_idx ON journal_lines (journal_id);
CREATE INDEX journal_lines_account_idx ON journal_lines (account_id);

-- Deferred balanced-journal validation: at commit, every journal touched
-- in this transaction must balance per asset.
CREATE FUNCTION journal_balanced_check() RETURNS trigger AS $$
DECLARE
    bad integer;
BEGIN
    SELECT count(*) INTO bad FROM (
        SELECT asset_id,
               sum(CASE WHEN side='debit' THEN amount ELSE 0 END) AS d,
               sum(CASE WHEN side='credit' THEN amount ELSE 0 END) AS c
        FROM journal_lines WHERE journal_id = NEW.journal_id
        GROUP BY asset_id
    ) s WHERE d <> c;
    IF bad > 0 THEN
        RAISE EXCEPTION 'journal % does not balance per asset', NEW.journal_id;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
CREATE CONSTRAINT TRIGGER journal_lines_balanced
    AFTER INSERT ON journal_lines
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION journal_balanced_check();

-- Journals and lines are append-only.
CREATE FUNCTION ledger_immutable() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION '% is append-only', TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER journals_no_update BEFORE UPDATE OR DELETE ON journals
    FOR EACH ROW EXECUTE FUNCTION ledger_immutable();
CREATE TRIGGER journal_lines_no_update BEFORE UPDATE OR DELETE ON journal_lines
    FOR EACH ROW EXECUTE FUNCTION ledger_immutable();

CREATE TABLE idempotency_records (
    key          text PRIMARY KEY,
    payload_hash text NOT NULL,
    journal_id   text NOT NULL REFERENCES journals(id),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE holds (
    id          text PRIMARY KEY,
    owner_uid   text NOT NULL,
    asset_id    text NOT NULL REFERENCES assets(id),
    amount      numeric(78,0) NOT NULL CHECK (amount > 0),
    remaining   numeric(78,0) NOT NULL CHECK (remaining >= 0 AND remaining <= amount),
    purpose     text NOT NULL,
    status      text NOT NULL CHECK (status IN
        ('active','released','consumed','partially_settled')),
    journal_id  text NOT NULL REFERENCES journals(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX holds_owner_idx ON holds (owner_uid, asset_id);

CREATE TABLE adjustments (
    id              text PRIMARY KEY,
    idempotency_key text NOT NULL UNIQUE,
    payload_hash    text NOT NULL,
    maker_id        text NOT NULL,
    approver_id     text NOT NULL DEFAULT '',
    owner_uid       text NOT NULL,
    asset_id        text NOT NULL REFERENCES assets(id),
    direction       text NOT NULL CHECK (direction IN ('credit','debit')),
    amount          numeric(78,0) NOT NULL CHECK (amount > 0),
    reason          text NOT NULL,
    status          text NOT NULL CHECK (status IN ('proposed','approved','rejected')),
    journal_id      text REFERENCES journals(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CHECK (approver_id = '' OR approver_id <> maker_id)
);

CREATE TABLE outbox_events (
    id           text PRIMARY KEY,
    sequence     bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    topic        text NOT NULL,
    aggregate_id text NOT NULL,
    payload      text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz
);
CREATE INDEX outbox_pending_idx ON outbox_events (sequence) WHERE published_at IS NULL;

CREATE TABLE inbox_events (
    provider   text NOT NULL,
    event_id   text NOT NULL,
    body_hash  text NOT NULL,
    status     text NOT NULL CHECK (status IN ('accepted')),
    body       bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, event_id)
);

CREATE TABLE inbox_quarantine (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider   text NOT NULL,
    event_id   text NOT NULL,
    body_hash  text NOT NULL,
    body       bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Finance read permission (CS intentionally not granted).
INSERT INTO permissions (name) VALUES ('finance.read')
    ON CONFLICT (name) DO NOTHING;
INSERT INTO role_permissions (role, permission) VALUES
    ('finance_operator','finance.read'),
    ('finance_approver','finance.read'),
    ('auditor','finance.read')
    ON CONFLICT DO NOTHING;

COMMIT;
