-- Velix V31: history query scaling + duplicate event write retired.
--
-- Indexes for the V31 pushed-down history queries (orders page
-- filter+pagination, fills by maker/taker, own trades, ticker
-- window). Demo twins follow the 0014/0029 pattern.
--
-- market_data_events is dropped: consumer inventory (V31, docs/
-- engine-persistence.md) proved nothing reads it — events are
-- served from hot state plus engine_archived_events, the complete
-- ordinal record since V29. The table was a duplicate write
-- (1.3 rows/command, 41.6 MB at 100k soak commands) whose
-- (symbol, seq, type, created_at) key silently dropped same-seq
-- same-type events. Existing rows are duplicate event payloads,
-- not a record of anything else; dropping loses no history.
BEGIN;

CREATE INDEX orders_symbol_owner_created_idx
    ON orders (symbol, owner_uid, created_at DESC, id DESC);
CREATE INDEX demo_orders_symbol_owner_created_idx
    ON demo.orders (symbol, owner_uid, created_at DESC, id DESC);

CREATE INDEX trades_maker_ordinal_idx ON trades (maker_order_id, ordinal);
CREATE INDEX demo_trades_maker_ordinal_idx ON demo.trades (maker_order_id, ordinal);
CREATE INDEX trades_taker_ordinal_idx ON trades (taker_order_id, ordinal);
CREATE INDEX demo_trades_taker_ordinal_idx ON demo.trades (taker_order_id, ordinal);

CREATE INDEX trades_symbol_buyer_ordinal_idx
    ON trades (symbol, buyer_uid, ordinal DESC);
CREATE INDEX demo_trades_symbol_buyer_ordinal_idx
    ON demo.trades (symbol, buyer_uid, ordinal DESC);
CREATE INDEX trades_symbol_seller_ordinal_idx
    ON trades (symbol, seller_uid, ordinal DESC);
CREATE INDEX demo_trades_symbol_seller_ordinal_idx
    ON demo.trades (symbol, seller_uid, ordinal DESC);

CREATE INDEX trades_symbol_created_idx ON trades (symbol, created_at, ordinal);
CREATE INDEX demo_trades_symbol_created_idx ON demo.trades (symbol, created_at, ordinal);

DROP TABLE market_data_events;
DROP TABLE demo.market_data_events;

COMMIT;
