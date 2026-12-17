-- Velix V27: delta snapshot segments for the matching engine.
--
-- V25 compaction rewrote the full engine state (engine_snapshots)
-- every 256 seqs: O(total history) marshal + jsonb write on one
-- placement. V27 compaction writes only the records changed since
-- the previous snapshot tip into engine_snapshot_deltas; recovery
-- loads the base snapshot, verifies and applies the delta chain in
-- seq order, then replays the command-journal tail exactly as
-- before (same 255-command replay bound). After 64 deltas the next
-- compaction rebases: base replace + delta delete in one
-- transaction. A pre-V27 base snapshot with no deltas loads
-- unchanged. The demo schema gets the same table shape (no FKs
-- copied, matching migration 0014) so the demo engine, reached via
-- search_path=demo,public, can never write deltas into public rows.
BEGIN;

CREATE TABLE engine_snapshot_deltas (
    symbol     text NOT NULL REFERENCES markets(symbol),
    seq        bigint NOT NULL CHECK (seq >= 0),
    prev_seq   bigint NOT NULL CHECK (prev_seq >= 0 AND prev_seq < seq),
    payload    jsonb NOT NULL,
    checksum   text NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (symbol, seq)
);

CREATE TABLE demo.engine_snapshot_deltas
    (LIKE public.engine_snapshot_deltas INCLUDING ALL);

COMMIT;
