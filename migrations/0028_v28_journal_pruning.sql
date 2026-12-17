-- Velix V28: bounded command-journal growth.
--
-- The engine command journal grew without bound: every place/cancel/
-- halt command since genesis was retained forever, even though
-- recovery only replays commands after the snapshot tip (at most
-- 255). V28 prunes entries at/below snapshot-tip minus a retention
-- window (16,384 seqs) inside the same transaction as the snapshot
-- compaction that durably covers them, so a crash commits
-- snapshot+prune together or neither. journal_floor records the
-- highest pruned seq so AppendCommand seq-continuity checks stay
-- exact after pruning. The demo schema twin gets the same column
-- so the demo engine (search_path=demo,public) prunes only demo rows.
--
-- Also fixes a bug the V28 PostgreSQL pruning test found: halt
-- commands could never persist on PostgreSQL — SetHalted appends
-- kind='halt' but the 0009 check allows only place/cancel/
-- cancel_all (halt persistence was memory-tested only). Extend the
-- check on both schemas; no other kind is admitted.
BEGIN;

ALTER TABLE engine_writers
    ADD COLUMN journal_floor bigint NOT NULL DEFAULT 0
    CHECK (journal_floor >= 0);

ALTER TABLE demo.engine_writers
    ADD COLUMN journal_floor bigint NOT NULL DEFAULT 0
    CHECK (journal_floor >= 0);

ALTER TABLE engine_commands DROP CONSTRAINT IF EXISTS engine_commands_kind_check;
ALTER TABLE engine_commands ADD CONSTRAINT engine_commands_kind_check
    CHECK (kind IN ('place','cancel','cancel_all','halt'));

ALTER TABLE demo.engine_commands DROP CONSTRAINT IF EXISTS engine_commands_kind_check;
ALTER TABLE demo.engine_commands ADD CONSTRAINT engine_commands_kind_check
    CHECK (kind IN ('place','cancel','cancel_all','halt'));

COMMIT;
