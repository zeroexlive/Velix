# Engine persistence design (V25)

Status: implemented in V25. Sandbox/testnet only; nothing here changes
order semantics, API responses, or launch gates.

## The bottleneck (V24 benchmark)

V24 measured the in-memory sandbox order path at 47.6 resting
orders/sec and 7.87 crossing bids/sec (AMD EPYC 9D25, Go 1.27.4,
`-benchtime 2000x`, medians; see `docs/verification.md` V24). The
recorded cause: every placement ended with `SaveState`, which
marshalled the **full** engine state (all orders, trades and events
since genesis) to JSON — O(total history) bytes per order, so cost
grew with every order ever placed. The PostgreSQL store additionally
upserted **every** order/trade/event row on every save.

## What already existed

The durable record was never the snapshot. Every mutating operation
(place, cancel, cancel-all, halt/resume) appends a `Command` to the
journal (`AppendCommand`: memory slice / `engine_commands` table)
**before** applying it, under single-writer epoch fencing
(`ClaimWriter`; stale-epoch appends/saves are refused with
`ErrFenced`). Recovery (`ensureLoaded`) loads the latest snapshot and
replays journal commands after the snapshot seq; replay settles
fills and releases holds idempotently (ledger idempotency keys), which
is also the crash-after-append-before-apply recovery path. Expiries
and trigger processing are deterministic functions of command times,
so replay reproduces them exactly.

The per-placement full snapshot was therefore redundant compaction:
correct, but O(history) on the hot path.

## V25 design: journal-first, periodic compaction

1. **Journal unchanged.** Commands are still appended durably before
   apply, with the same seq-continuity and fencing checks. A crash
   after append but before any snapshot write loses nothing: recovery
   replays the command.
2. **`SaveState` is now a checkpoint, not a full write.** It always
   validates the writer epoch (stale writers are still refused on
   every call). It writes a full snapshot only when compacting:
   no snapshot exists yet, or the state has advanced at least
   `snapshotEvery` (256) seqs past the last snapshot. Between
   compactions the memory store does O(1) bookkeeping and marshals
   nothing.
3. **PostgreSQL read models are incremental.** The `orders`,
   `trades` and `market_data_events` tables are write-only read
   models (nothing in the Go code reads them back). `SaveState` now
   upserts only rows whose payload changed since the last save in
   this process (per-row payload-hash diff; events are append-only
   and inserted by index). After a process restart the diff cache is
   empty, so the first save re-upserts all rows once — correct, and
   bounded by history size once per restart, not per order. The
   snapshot row follows the same compaction rule as the memory store.
4. **No schema change.** `engine_commands`, `engine_snapshots` and
   the read-model tables already exist (migration 0005); V25 adds no
   migration.

## Crash-recovery semantics (invariant)

After a restart, recovered state is identical to pre-restart state:
open orders, fills, halt state, client-order index and ledger
effects. Concretely:

- Snapshot seq may lag state seq by at most `snapshotEvery - 1`
  commands; recovery replays exactly that tail from the journal.
- Replay is idempotent: recovering twice from the same store yields
  the same state, and ledger settlement/release keys make re-settling
  a fill a no-op.
- A partial last journal entry cannot exist in either store: memory
  appends are single slice appends under lock; PostgreSQL appends
  are single transactions. A corrupted snapshot is rejected by
  checksum (`LoadSnapshot`), never silently trusted; a journal seq
  gap is rejected during replay (`ErrSequenceGap`).
- Fencing is unchanged: a partitioned old writer's appends and
  checkpoints are refused even when the checkpoint would write
  nothing.

## What this does not change

Public API, order semantics, error codes, audit records, coverage
counts and spec fidelity are unchanged. The benchmark remains a
sandbox, in-memory, single-process measurement — V25 numbers must be
quoted with the same caveats as V24 (no PostgreSQL/network/HTTP, no
production performance claim). The book itself is still derived by
scanning resting orders (`resting()` sorts per match step); that is
a separate, smaller cost and is not addressed here.
