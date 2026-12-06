-- Velix Phase 4: spot markets, orders, trades, engine command log,
-- snapshots and local market-data events. Markets start DISABLED;
-- enabling is explicit sandbox config in the service, never a row edit
-- that implies launch. Amounts NUMERIC(78,0), prices integer ticks,
-- quantities integer lots. Book/trades/stats are local fills only.
BEGIN;

CREATE TABLE markets (
    symbol           text PRIMARY KEY,
    display          text NOT NULL,
    base_asset       text NOT NULL REFERENCES assets(id),
    quote_asset      text NOT NULL REFERENCES assets(id),
    tick_atomic      numeric(78,0) NOT NULL CHECK (tick_atomic > 0),
    lot_atomic       numeric(78,0) NOT NULL CHECK (lot_atomic > 0),
    min_notional     numeric(78,0) NOT NULL CHECK (min_notional > 0),
    fee_schedule     text NOT NULL,
    maker_fee_bps    bigint NOT NULL CHECK (maker_fee_bps BETWEEN 0 AND 9999),
    taker_fee_bps    bigint NOT NULL CHECK (taker_fee_bps BETWEEN 0 AND 9999),
    reference_symbol text NOT NULL DEFAULT '',
    status           text NOT NULL DEFAULT 'disabled'
                     CHECK (status IN ('disabled','halted','enabled_sandbox')),
    CHECK (base_asset <> quote_asset)
);
INSERT INTO markets (symbol, display, base_asset, quote_asset, tick_atomic,
    lot_atomic, min_notional, fee_schedule, maker_fee_bps, taker_fee_bps,
    reference_symbol, status) VALUES
    ('ETHUSDT','ETH/USDT','ETH','USDT',10000000000000000,1000000000000000,
     10000000000000000000,'v1',10,20,'ETHUSDT','disabled'),
    ('SOLUSDT','SOL/USDT','SOL','USDT',10000000000000000,10000000,
     10000000000000000000,'v1',10,20,'SOLUSDT','disabled');

CREATE TABLE engine_writers (
    symbol     text PRIMARY KEY REFERENCES markets(symbol),
    epoch      bigint NOT NULL DEFAULT 0,
    token      text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE engine_commands (
    symbol     text NOT NULL REFERENCES markets(symbol),
    seq        bigint NOT NULL CHECK (seq > 0),
    kind       text NOT NULL CHECK (kind IN ('place','cancel')),
    payload    jsonb NOT NULL,
    hash       text NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (symbol, seq)
);

CREATE TABLE orders (
    id              text PRIMARY KEY,
    client_order_id text NOT NULL,
    owner_uid       text NOT NULL,
    symbol          text NOT NULL REFERENCES markets(symbol),
    side            text NOT NULL CHECK (side IN ('buy','sell')),
    type            text NOT NULL CHECK (type IN ('limit','market')),
    time_in_force   text NOT NULL CHECK (time_in_force IN ('GTC','IOC','FOK','POST_ONLY')),
    price_ticks     bigint NOT NULL CHECK (price_ticks > 0),
    qty_lots        bigint NOT NULL CHECK (qty_lots >= 0),
    quote_budget    numeric(78,0) NOT NULL DEFAULT 0 CHECK (quote_budget >= 0),
    filled_lots     bigint NOT NULL DEFAULT 0 CHECK (filled_lots >= 0),
    filled_quote    numeric(78,0) NOT NULL DEFAULT 0 CHECK (filled_quote >= 0),
    status          text NOT NULL CHECK (status IN
        ('open','partially_filled','filled','canceled','rejected')),
    reject_reason   text NOT NULL DEFAULT '',
    hold_id         text NOT NULL DEFAULT '',
    seq             bigint NOT NULL,
    payload         jsonb NOT NULL,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    UNIQUE (owner_uid, client_order_id)
);
CREATE INDEX orders_symbol_status_idx ON orders (symbol, status, seq);
CREATE INDEX orders_owner_idx ON orders (owner_uid, created_at DESC);

CREATE TABLE trades (
    id               text PRIMARY KEY,
    symbol           text NOT NULL REFERENCES markets(symbol),
    seq              bigint NOT NULL,
    price_ticks      bigint NOT NULL CHECK (price_ticks > 0),
    qty_lots         bigint NOT NULL CHECK (qty_lots > 0),
    base_amount      numeric(78,0) NOT NULL CHECK (base_amount > 0),
    quote_amount     numeric(78,0) NOT NULL CHECK (quote_amount > 0),
    maker_order_id   text NOT NULL REFERENCES orders(id),
    taker_order_id   text NOT NULL REFERENCES orders(id),
    buyer_uid        text NOT NULL,
    seller_uid       text NOT NULL,
    buyer_fee_base   numeric(78,0) NOT NULL CHECK (buyer_fee_base >= 0),
    seller_fee_quote numeric(78,0) NOT NULL CHECK (seller_fee_quote >= 0),
    journal_id       text REFERENCES journals(id),
    payload          jsonb NOT NULL,
    created_at       timestamptz NOT NULL,
    CHECK (buyer_uid <> seller_uid)
);
CREATE INDEX trades_symbol_seq_idx ON trades (symbol, seq);
CREATE INDEX trades_buyer_idx ON trades (buyer_uid, created_at DESC);
CREATE INDEX trades_seller_idx ON trades (seller_uid, created_at DESC);

CREATE TABLE engine_snapshots (
    symbol     text PRIMARY KEY REFERENCES markets(symbol),
    seq        bigint NOT NULL CHECK (seq >= 0),
    state      jsonb NOT NULL,
    checksum   text NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE TABLE market_data_events (
    symbol     text NOT NULL REFERENCES markets(symbol),
    seq        bigint NOT NULL,
    type       text NOT NULL CHECK (type IN ('trade','depth','order')),
    payload    jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (symbol, seq, type, created_at)
);
CREATE INDEX market_data_events_seq_idx ON market_data_events (symbol, seq);

COMMIT;
