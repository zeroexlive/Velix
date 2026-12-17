-- Velix V29: hot-state history archival.
--
-- Hot engine state now retains a bounded window (terminal orders
-- placed >8,192 seqs ago and trades/events beyond the most recent
-- 8,192 are evicted at snapshot compaction; see
-- docs/engine-persistence.md V29). The orders/trades read models
-- already retain the full record; this migration adds the two
-- pieces archival queries need:
--
--   orders.client_hash — client-order payload hash, written at
--     eviction time from hot state so idempotency semantics are
--     preserved exactly after the client index entry evicts.
--     Pre-V29 orders are all still hot at upgrade, so no backfill
--     gap exists.
--   trades.ordinal — absolute trade index (archived + hot), so
--     archive queries can filter to the exact evicted set and
--     apply limits there. Written on every trade upsert; evicted
--     pre-V29 trades get their ordinal at eviction.
--
-- market_data_events cannot serve as the event archive: its
-- (symbol, seq, type, created_at) key drops same-type events
-- sharing a seq and timestamp (e.g. two fills from one taker).
-- engine_archived_events stores evicted events by absolute
-- ordinal with exact payload text. Demo twins follow the 0014 /
-- 0027 pattern so the demo engine (search_path=demo,public) can
-- never archive into public rows.
BEGIN;

ALTER TABLE orders ADD COLUMN client_hash text NOT NULL DEFAULT '';
ALTER TABLE demo.orders ADD COLUMN client_hash text NOT NULL DEFAULT '';

ALTER TABLE trades ADD COLUMN ordinal bigint;
ALTER TABLE demo.trades ADD COLUMN ordinal bigint;
CREATE INDEX trades_symbol_ordinal_idx ON trades (symbol, ordinal);
CREATE INDEX demo_trades_symbol_ordinal_idx ON demo.trades (symbol, ordinal);

CREATE TABLE engine_archived_events (
    symbol     text NOT NULL REFERENCES markets(symbol),
    ordinal    bigint NOT NULL CHECK (ordinal >= 0),
    seq        bigint NOT NULL,
    type       text NOT NULL CHECK (type IN ('trade', 'depth', 'order')),
    payload    text NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (symbol, ordinal)
);

CREATE TABLE demo.engine_archived_events
    (LIKE public.engine_archived_events INCLUDING ALL);
CREATE INDEX engine_archived_events_seq_idx
    ON engine_archived_events (symbol, seq);
CREATE INDEX demo_engine_archived_events_seq_idx
    ON demo.engine_archived_events (symbol, seq);

COMMIT;
