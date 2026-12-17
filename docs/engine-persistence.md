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

## V27: delta snapshot segments (compaction cost)

Status: implemented in V27 (branch `v27-snapshot-compaction`, not
pushed). Sandbox/testnet only; order semantics, API responses and
launch gates unchanged.

### Measured first

Crossing path, in-memory stores, AMD EPYC 9D25, Go 1.27.5. At
20,000 crossing iterations (seq 40,000; 40,000 orders, 20,000
trades, 60,000 events) the full snapshot JSON is **67.3 MB**;
marshalling it takes **~744 ms**, its SHA-256 checksum **~78 ms**,
unmarshalling ~748 ms. Compaction ran every 256 seqs, so the
compaction placement paid ~0.82 s at that history and mean latency
grew linearly with history while p50 stayed flat: ask-side mean
3.57 ms / p50 24 µs / p99.9 794 ms / max 1.91 s over 20,000
iterations (compactions land on the ask side in this harness by
seq parity, which is why bid p99 hid them). Marshal is ~90 MB/s
(reflection over maps, big-int amounts, timestamps); checksum is
~860 MB/s — marshal dominates, checksum is second, and on
PostgreSQL the full jsonb write is the same order again.
PostgreSQL was worse: every `SaveState` also marshalled **every**
order/trade to hash-diff read-model rows, so per-placement cost
grew with history even between compactions (3,000 crossing
iterations, PG16: ask p50 18.2 ms at 1,000 iterations → 49.6 ms at
3,000; mean 63.5 ms; max 805 ms).

Rejected alternatives, measured: struct-copy compare scan to find
changed records cost 39–96 ms per compaction at 40,000 orders
(map lookups + cache misses) — better than 820 ms but still
O(history) and ~300 µs/iteration amortised. A longer/adaptive
compaction interval only makes the spike rarer and the replay tail
longer; the spike itself stays O(history). Fragment-cache assembly
still copies + checksums O(history) bytes per compaction and does
nothing for the PostgreSQL jsonb write.

### Design

Compaction now writes a **delta segment** (`snapshotDelta`, v=1):
orders mutated since the previous snapshot tip (dirty tracking —
every mutation path calls `engineState.touch`; new orders are also
included via the appended order-id tail as a safety net), appended
trades/events/order-ids, client-index/hash entries for those
orders, and the halt flag. Segments are checksummed and chained by
`prev_seq`. Recovery loads the base, verifies and applies each
segment in order, then replays the journal tail exactly as in V25:
**the replay bound is unchanged (snapshot tip lags state by at
most 255 commands)**, replay stays idempotent, tampered/torn
segments and chain gaps are rejected, unknown delta versions are
rejected, and stale-epoch checkpoints are still refused even when
nothing writes. After 64 segments (`maxDeltaChain`, i.e. at most
once per 16,384 seqs) the next compaction **rebases**: full base
replace + chain delete in one transaction (PostgreSQL) or one
locked swap (memory), so a crash mid-compaction cannot tear base
and chain apart; a delta insert whose commit outcome was unknown
is accepted on retry only if byte-identical.

Compatibility: a V26 snapshot is a base with no deltas and loads
unchanged (proven by test with a hand-built V26-format base +
journal); the first V27 compaction appends a delta on top of it.
Migration `0027_v27_snapshot_deltas.sql` adds
`engine_snapshot_deltas` (plus the demo-schema twin, so the demo
engine reached via `search_path=demo,public` cannot write into
public rows). PostgreSQL read-model upserts are now dirty-driven
(mutated orders + appended trades/events) once the snapshot cache
is primed by `LoadSnapshot`; an unprimed save keeps the V25
hash-diff + full-base fallback, once.

### Result (sandbox numbers, same harness)

`-benchtime 2000x`, 3 runs, medians, same cell/day before vs after
(cell load varies; V26 recorded medians in parentheses):

| Path | Before V27 | V27 | Change |
|---|---|---|---|
| Resting | 0.185 ms/op, 5,415/sec, p50 23.8 µs (V26: 0.076, 13,233) | **0.067 ms/op, 14,927/sec, p50 21.4 µs, p95 55.1 µs, p99 162.8 µs** | ~2.8x vs same-day |
| Crossing | 0.988 ms/op, 1,012/sec, p50 62.8 µs (V26: 0.410, 2,438) | **0.257 ms/op, 3,891/sec, p50 64.7 µs, p95 162.9 µs, p99 359.3 µs** | ~3.8x vs same-day |

Large history `-benchtime 20000x`, single runs before vs after:
resting **0.847 → 0.071 ms/op** (1,180 → 14,121/sec, p50
25.5 → 23.5 µs, p99 258 → 210 µs); crossing **5.506 → 0.437
ms/op** (182 → 2,288/sec, p50 74.1 → 71.9 µs, p99 377.7 →
480.3 µs bid-side, load variance — compactions land on the ask
side in this harness). Mean no longer grows with history; the
remaining spike is the rebase full marshal once per 16,384 seqs.
PostgreSQL, 3,000 crossing iterations: ask mean 63.5 → **3.79
ms**, bid mean 68.6 → **8.25 ms**, ask p50 49.6 → **2.23 ms**, and
cost is flat from 1,000 to 3,000 iterations instead of growing;
23 delta segments totalled 2.32 MB jsonb vs a 2.58 MB single full
snapshot at seq 5,889 before. No production performance claim.
