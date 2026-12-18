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

## V28: sustained-load soak + operational growth fixes

Status: implemented in V28 (branch `v28-soak-growth`, not pushed).
Sandbox/testnet only; order semantics, API responses and launch
gates unchanged.

### Soak harness

`internal/trading/soak_test.go` is an env-gated sustained-load
harness (not in the default suite: `VELIX_SOAK=1`, volume and
PostgreSQL URL via env, documented in the file header). Mix:
deterministic 10-command cycle alternating ETHUSDT/SOLUSDT blocks,
16 funded sandbox accounts — resting sells, crossing buys, resting
buy + crossing sell, cancels of tracked resting orders. The book
stays bounded; history grows. It samples window throughput and
latency percentiles, heap/RSS/goroutines, journal/snapshot/delta
and (on PostgreSQL) read-model/ledger table growth, and asserts
end-of-soak invariants: trial balance balanced, no negative user
balances, book not crossed, restart recovery reconstructs
identical state content (streaming hash over every order/trade/
event and the client index).

### Measured first (baseline, before V28 fixes)

In-memory, 200,000 commands, AMD EPYC 9D25, Go 1.27.5, cell under
concurrent load from other projects (load average ~2-4.5):

- p50 flat at 34-45 µs in every 20k window; p95 128-224 µs.
  Throughput was bimodal: ~9,500-11,700 cmd/s in windows without a
  rebase, collapsing to 2,149-3,471 cmd/s in windows containing
  rebases, with single-command maxima of 0.82 s (40k commands)
  growing to 4.40 s (180k) — the rebase full marshal of a
  ~103 MB base per symbol, plus GC pressure from a multi-GB heap.
- Journal retained all 200,000 commands; snapshot bases totalled
  ~246 MB of JSON across the two symbols at 200k commands.
- Heap alloc 2,216 MB / RSS 3,014 MB at 200k commands
  (~11 KB heap per command: hot engine state retaining every
  order/trade/event, journal command copies, snapshot bytes,
  ledger journals/holds). Extrapolating, 500k in-memory commands
  would need ~5.5 GB heap plus a second state copy at recovery —
  beyond this 8 GiB cell alongside other projects — so the
  in-memory soak volume is 200k, stated honestly rather than
  OOM-killed at 500k.
- Restart recovery at 200k commands: 7.67 s for both symbols.
  LoadSnapshot marshalled total history to canonical JSON and the
  service unmarshalled it again; delta apply also rebuilt an
  order-id membership map per segment (O(chain x history)).
- Goroutines flat at 2; no goroutine leak. Invariants passed.

PostgreSQL baseline (trading + ledger stores, 100,000 commands,
23m02s, 72 cmd/s overall): window rate 57-108 cmd/s declining
from the first window, p50 ~6.5 ms, p95 ~50-69 ms — per-command
cost is transaction-count bound (journal append + ledger
hold/settle/release + checkpoint, each its own commit). Rebase
maxima 2.89 s (40k), 7.41 s (70k), 7.22 s (100k). Storage at
100k: engine_commands 100,000 rows / 105.7 MB, snapshots
59.1 MB, delta table 10.9 MB (dead tuples from deleted chains),
orders read model 136.9 MB, trades 41.2 MB, events 41.6 MB,
ledger journals 41.4 MB, holds 25.4 MB. Process heap 505 MB /
RSS 672 MB at end (rebase-window spike; ~150 MB heap in steady
windows — journal and ledger live in PostgreSQL, not the
process), goroutines flat at 3. Restart recovery 29.13 s for
both symbols at 50k seq each. Invariants passed. Full
baseline-vs-fixed tables in `docs/verification.md` (V28).

### Fixes (measured order)

1. **Journal pruning with retention window** (migration 0028).
   At each compaction, entries at/below snapshot-tip minus 16,384
   seqs are pruned in the same transaction (PostgreSQL) or locked
   swap (memory) as the snapshot write covering them, so a crash
   commits snapshot+prune+floor together or none. Recovery replays
   only commands after the tip (<=255), so nothing recovery needs
   is removed; the retained window keeps a bounded replay/audit
   tail (`Service.Commands` is now that window, documented as
   such; order/trade read models and ledger journals keep the
   full record). `engine_writers.journal_floor` (demo twin too)
   records the highest pruned seq so append seq-continuity stays
   exact even at retention 0; a stale-epoch writer cannot prune
   (epoch check precedes any delete, tested on both stores).
2. **Rebase spike smoothing.** `maxDeltaChain` 64 -> 256 (rebase
   at most once per 65,536 seqs instead of 16,384): the spike at a
   given history is unchanged but lands 4x less often. This is
   only safe because delta apply is now O(delta) — the order-id
   membership set is built once per reconstruction and maintained
   (`engineState.orderIDSet`), not rebuilt per segment. A
   segmented/incremental base rewrite remains the fuller fix and
   is recorded as the next lever; the spike is smoothed, not
   eliminated.
3. **Recovery fast path.** `Store.LoadState` reconstructs the
   snapshot tip directly as engine state with identical checksum/
   chain verification; `ensureLoaded` uses it, removing one full
   marshal + one full unmarshal of total history per restart.
   `LoadSnapshot` (canonical JSON) is retained for existing
   callers/tests. Memory `CommandsAfter` binary-searches the
   retained tail instead of scanning + re-sorting it.
4. **Halt commands on PostgreSQL (bug found by the V28 PG
   pruning test).** `SetHalted` appends kind=`halt`, but the
   engine_commands kind check (0009) allowed only
   place/cancel/cancel_all, so market halt/resume could never
   persist on PostgreSQL (halt persistence was memory-tested
   only). Migration 0028 extends the check to include `halt` on
   public and demo schemas.

### What the soak showed is NOT fixed here

Hot engine state retains every order/trade/event and client-index
entry forever, and the snapshot base is that same history as JSON;
heap growth is linear in total commands (~11 KB/command in-memory
including journal/ledger) even though the book is bounded.
Archiving terminal history out of hot state (order/trade/event
queries would move to the PostgreSQL read models; the memory store
would need equivalents) is a phase of its own and is the next
operational lever, recorded with these numbers rather than
half-done here. PostgreSQL per-command cost is likewise dominated
by transaction count (journal append + ledger hold/settle/release
+ checkpoint, each its own commit/fsync); batching those is
recorded, not attempted in V28.

## V29: hot-state history archival

Status: implemented in V29. Sandbox/testnet only; order semantics,
API responses and launch gates unchanged.

### Consumer inventory (every reader of hot-state history)

Hot state (`engineState`) retains every order, trade, event and
client-index entry since genesis. Inventory of consumers, and what
each actually needs:

| Consumer | Needs | Archival answer |
|---|---|---|
| Matching (`matchOrder`, `simulateEligible`, depth, best bid/ask) | resting book only | hot index (V26), untouched |
| Cancel / cancel-all / OCO sibling / iceberg refresh | active orders only | hot; archived (terminal) cancel returns the same `ErrOrderState`/`ErrNotFound` via archive lookup |
| Expiry heap, trigger scan | active orders; local last trade | hot; last trade is always in the hot trade window |
| `PlaceOrder` client-id idempotency | client index + hash, forever | hot index, else archive lookup (hash archived with the order); semantics preserved exactly, no window |
| `Orders` / `OrderByID` (trader history/detail, admin/CS lookup, strategy MM/copy reads, demo) | full history | merge archive + hot, hot wins, placement order |
| `OwnTrades` (history, PnL/statement inputs), `RecentTrades`, `AllTrades` (admin/CS, referral accrual, strategy stats), `FillsForOrder` | full history up to caller limit | merge archive + hot, chronological, dedup by trade id; `FillsForOrder` keeps its existing `RecentTrades(10000)` bound unchanged |
| `Ticker` 24h stats, `Candles` | trades in window / all buckets | merge archive + hot trades |
| `EventsAfter` (SSE/WS gap recovery) | events after a seq | archive events + hot events, ordinal order |
| Snapshot delta/rebase encoding, recovery | hot state at tip + journal tail | eviction is a deterministic function of state at compaction; delta v2 carries evictions + absolute bases |
| Soak invariant hash | hot state equivalence | unchanged (both sides evict identically); archive completeness asserted separately |

Two inventory findings shaped the design:

- The PostgreSQL `orders`/`trades` read models already retain the
  full record with canonical JSON payloads, upserted incrementally
  since V25/V27 — they are the archive. The one missing piece was
  the client-order payload hash (needed for idempotency after
  eviction): migration 0029 adds `orders.client_hash`, written at
  eviction time from hot state, so pre-V29 orders (all still hot at
  upgrade) archive with their hash intact. No backfill gap.
- `market_data_events` is **not** a full event record: its primary
  key `(symbol, seq, type, created_at)` with `ON CONFLICT DO
  NOTHING` drops same-type events sharing a seq and timestamp
  (e.g. two fills from one taker). Events therefore archive to a
  dedicated `engine_archived_events` table keyed by absolute
  ordinal (migration 0029, demo twin), written in the compaction
  transaction.

### Design: bounded hot window, eviction at compaction

- Windows (per symbol, store-configured constants): terminal
  orders placed more than **8,192 seqs** ago, and trades/events
  beyond the most recent **8,192**, are evicted from hot state.
  Active (resting/pending-trigger) orders are never evicted,
  however old. Client-index/hash entries evict with their order.
- Eviction runs inside `SaveState` compaction (every >=256 seqs),
  after read-model upserts and in the same PostgreSQL transaction /
  locked memory swap as the delta-or-rebase write and journal
  prune. A crash commits archive + evicted snapshot + prune
  together or none of them; there is no window where a record is
  neither hot nor archived. Eviction is a pure function of state
  and window, so replay/recovery reconstruct byte-identical hot
  state.
- State carries absolute bases (`trade_base`, `event_base`,
  `order_id_base`: counts archived) so delta encoding, cache
  counts and read-model append offsets stay exact across eviction.
  Delta payloads bump to v=2 (evicted order ids + client keys,
  bases, totals, absolute append offsets); v=1 segments and V28
  full-history bases load unchanged, and the first V29 compaction
  on a V28 base appends a v2 delta that evicts.
- PostgreSQL archive queries read the read models (a superset that
  includes hot rows; the service merge dedups with hot winning, so
  a stale read-model copy of an active order never surfaces) plus
  `engine_archived_events` (exact evicted set).
- The memory store has no read models, so it archives to an
  append-only JSON-lines file per symbol in a lazily created temp
  directory, with an in-memory offset index for order/client
  lookups and sequential scans for history merges. This is a
  documented equivalent for the sandbox dev/test store: archive
  lifetime is the store instance (same as every other memory-store
  record), and heap retention per archived record drops to the
  offset index (~100 B/order) instead of the full record. If the
  temp directory cannot be created, the store falls back to
  in-memory archive slices and heap grows linearly again — that
  fallback is logged in code and never silent in tests.
- Snapshot base size and rebase marshal cost become O(window +
  active), not O(history): the V28 rebase spike stops growing with
  total history once the window fills.

What archival does not change: matching, settlement, journal
retention (V28), replay bound (<=255), epoch fencing, checksum /
chain-gap / torn-segment rejection, API response shapes, and the
`FillsForOrder` 10,000-recent-trades bound. History merge queries
are O(history) per call on both stores (as the in-memory scans
were before); indexing those reads is a separate lever.

### V29 soak re-run (same harness, sandbox only)

In-memory, 200,000 commands (AMD EPYC 9D25, Go 1.27.5, cell load
~3-5 from other projects): hot state bounded at 6,681 orders /
8,240 trades / 8,399 events per symbol with 73,319 orders /
21,760 trades / 121,601 events archived per symbol; merged
history completeness asserted (merged orders = placed, 80,000
per symbol). Base snapshot 81.4 -> 12.9 MB per symbol, RSS
1,899 -> 1,245 MB, heap 1,192 -> 1,088 MB (GC-sample noisy),
max latency 4.50 s -> 294 ms (rebase marshal is now O(window),
not O(history)), final window 4,531 cmd/s p50 32 us p95 123 us,
recovery 6.69 -> 6.26 s, invariants PASS. Remaining heap slope
(~4.4 KB/command between the 100k and 200k samples) is the ledger
memory store (journals/holds retained), the delta chain payloads
(133 segments / 43.7 MB per symbol at sample time, capped at 256
segments then rebased), the 16,384-seq journal window and the
archive offset index — recorded as the next levers, not hidden.

PostgreSQL, 100,000 commands: 126 cmd/s overall (V28: 76; cell
contention differs, p50 4.0 ms vs 6.4 ms), heap 198 -> 51 MB,
RSS 264 -> 89 MB, hot orders 80,000 -> 13,234 total, recovery
11.37 -> 8.46 s, invariants PASS incl. merged completeness.
Window max latency 382-509 ms (V28: 201 ms) — compaction now
also writes archive rows; still two orders below the pre-V28
rebase spikes. New storage: `engine_archived_events` 113,410
rows / 30.9 MB (events retained exactly; `market_data_events`
continues to be written for compatibility, 41.6 MB — retiring
that duplicate write is a recorded follow-up). Snapshot base is
~0 MB (bounded window); delta chain 390 rows / 35.2 MB.

## V30 — One atomic commit per command + ledger archival (2026-12-17)

Measured first (sandbox, PostgreSQL 16.16, `fsync=on`,
`synchronous_commit=on`, `shared_buffers=128MB`, no durability
overrides anywhere in the repo; 1,000 commands per type,
`pg_stat_database.xact_commit` deltas):

| Command | Commits before | Rate before | p50 before | Ledger / append / save split |
| --- | ---: | ---: | ---: | --- |
| Resting place | 3.00 | 171/s | 2.58 ms | 3.15 / 1.20 / 1.42 ms mean |
| Crossing pair (2 cmds) | 7.00 | 60 pairs/s | 10.13 ms/pair | 11.27 / 1.69 / 3.61 ms/pair |
| Cancel | 5.00 | 390/s | 2.16 ms | 1.59 / 0.38 / 0.57 ms mean |

Every command committed its ledger hold, its journal append and
its checkpoint separately (cancel: three ledger transactions —
read hold, re-read in settle, post). `SaveState` opened a
transaction on every command even between compactions. A journal
post was ~10 sequential statement round trips.

Design: an ambient unit of work in context
(`internal/platform/uow`), keyed by connection pool. The trading
service wraps each command (`PlaceOrder`, `CancelOrder`,
`CancelAllForOwner`, `SetHalted`) in the store's unit of work;
ledger `WithTx`, journal append and checkpoint join the ambient
transaction, so a command is **one atomic commit**: hold +
append + read-model upserts + archive eviction writes either all
land or none do. `ReplaceOrder` stays cancel+place as two
commands (unchanged semantics). Epoch claims and archive reads
deliberately stay outside (claims commit independently; reads
must not see uncommitted writes). On any command error the
cached engine state is evicted, so the next command reloads
snapshot+journal — the in-memory state may have mutated ahead of
a rolled-back transaction. Statement round trips collapsed too:
ledger writes buffer into a pipelined `pgx.Batch` flushed before
reads and at transaction end (read-your-writes and lock order
unchanged; `RowsAffected` expectations checked at flush),
accounts/balances/journal-lines write multi-row, the append
fencing check is one statement, checkpoint upserts batch.

Durability is unchanged: same `fsync`/`synchronous_commit`
settings, one commit now instead of 3-5 — strictly stronger
atomicity (a crash mid-command can no longer leave a hold
without its journal entry, or a journal entry without its
checkpoint). Fault-injection test arms a SaveState failure on a
crossing buy: error surfaces, journal seq/trade count/journal
count/balances unchanged, retry with the same client id fills
exactly once, restart recovery hash identical.

Tradeoffs recorded: GTC expiries triggered by a command now
commit or roll back with it (a failed place rolls expiry
releases back; the next command re-expires deterministically);
a duplicate-client-id return commits expiries; a fenced append
rolls the hold back with the transaction (compensating release
code retained, harmless); balance-row locks are held for the
whole command instead of per post (trading commands are
serialised by the service mutex; lock order within each post
stays sorted; no retry added).

After (same harness): resting **1.00 commits, 538/s, p50
1.57 ms**; crossing pair **2 commits, 145 pairs/s, p50
5.41 ms/pair**; cancel **1.00 commits, 420/s, p50 1.81 ms**.

### Heap slope decomposition and ledger archival

In-memory 200k soak with GC-forced samples: live heap
408 MB @100k -> 634 MB @200k (**2.26 KB/command**). Decomposition:
ledger journals 130k->260k (JSON 130->261 MB), outbox events
130k->260k (JSON 40->80 MB), holds 80k->160k, idempotency
130k->260k — the ledger memory store is essentially the whole
slope (1.3 journals + 1.3 outbox + 0.8 holds + 1.3 idempotency
records per command). Trading components are bounded: delta
chain 87-126 MB oscillating under the 256-segment rebase cap,
bases ~26 MB, journal window JSON flat 24 MB, hot state flat;
archive offset indexes grow ~160k entries/100k commands.

Fix: the ledger memory store archives history exactly like the
trading store (V29). Hot windows of 32,768 journals / holds /
outbox events; older committed records evict in batches at
transaction start to an append-only JSON-lines file with offset
indexes (journal id, hold id, hold journal id, idempotency
key). Eviction only touches records committed by earlier
transactions, so rollback semantics are unchanged; active holds
never evict. Queries merge archive + hot (hot wins): journal
lookup/list, hold lookup (archived terminal holds still reject
re-release with the state error), idempotent replay of archived
keys, outbox pending in sequence order (archived marks recorded
in a published set; re-mark now returns not-found, matching
PostgreSQL). History list/outbox scans are O(archive) per call,
as the pre-archival scans were O(history). Archive lifetime is
the store instance; temp-dir failure stops eviction and heap
grows again (recorded in `archive.failed`, asserted not taken
in tests). Note the archive lives under `os.TempDir()` — on
small-tmpfs cells set `TMPDIR` for soak-scale runs.

After: live heap 274 MB @100k -> 314 MB @200k
(**0.40 KB/command**, archive indexes only); soak-sample heap
336->356 MB, RSS 565->634 MB (before 676->1,035 MB heap,
804->1,328 MB RSS), recovery 8.65 -> 3.98 s, invariants PASS.
In-memory soak rate 4,727 -> 3,312 cmd/s in this run (archive
marshal+fsync batches plus cell contention; p50 unchanged
~35 us). Delta-chain payload compression (~87 MB bounded) and
trading archive-index compaction are recorded next levers, not
slope.

## V31: history query scaling + archive index bounding (2026-12-18)

V30 left three recorded levers: archive offset indexes growing
unbounded in memory (~0.40 KB/command slope), history merges
O(history) per query, and the duplicate `market_data_events`
write. V31 measures all three at soak scale first
(`internal/trading/history_measure_test.go`, env-gated
`VELIX_MEASURE=1`, same deterministic mix as the soak), then
fixes them in measured order. Sandbox numbers only.

### Measured first (baseline, V30 code)

In-memory, 200,000 commands seeded (archive/symbol: 73,319
orders, 21,760 trades, 121,601 events; hot window 8,192):

| Query | Results | Avg | Alloc/op |
|---|---:|---:|---:|
| orders (one owner) | 10,000 | 1.65 s | 171 MB |
| orders (all) | 80,000 | 1.74 s | 203 MB |
| history page 50 (handler-equivalent) | 50 | 2.50 s | 171 MB |
| order detail (archived) | 1 | 21 us | 6 KB |
| own trades limit 50 | 50 | 0.69 ms | 1 MB |
| own trades limit 100,000 | 5,000 | 2.45 s | 173 MB |
| recent trades limit 50 | 50 | 66 us | 1.5 MB |
| fills (archived order) | 0 | 3.35 s | 396 MB |
| ticker 24h | 30,000 | 1.73 s | 209 MB |
| candles 1m/1d limit 100 | 2/1 | 1.78/1.67 s | 201 MB |
| events after tip-1000 | 1,300 | 47 us | 0.3 MB |
| events after 0 | 130,000 | 1.72 s | 242 MB |

Every archive-touching query unmarshalled the whole interleaved
archive file (orders+trades+events in one JSON-lines file):
~1.7 s and ~200 MB of allocation per call, independent of
result size. Queries answered from the hot window alone (own/
recent trades limit 50, recent events) were already fast.
Archive index heap: trading orders+client maps **166
bytes/archived order**, ledger five maps **415
bytes/record-set** — the V30 heap slope.

### Design

**Compact archive indexes** (`internal/platform/compactindex`):
sorted (hash, offset) pairs, 16 bytes/entry, keys not stored;
lookups verify candidates against the archived record, so hash
collisions cost reads, never correctness. Replaces every archive
`map[string]int64`: trading order/client/owner and trade
buyer/seller/maker/taker indexes measure **48 bytes/archived
order** (three indexes; was 166 for two maps), ledger
journal/hold/hold-journal/idempotency **64 bytes/record-set**
(was 415). Index growth is still linear in archived records but
bounded at 16 bytes/entry/index — the documented bound.

**Memory archive**: per-kind JSON-lines files (orders/trades/
events) so a query touches only its kind; trade/event offset
arrays (8 bytes/record) seek recent-trades and events-after;
owner/buyer/seller/maker/taker compact indexes answer orders,
own-trades and fills without scanning; candle bucket aggregates
are maintained at append time (bounded by distinct buckets —
wall time, not record count); ticker aggregates scan only the
trades file without materialising/merging/sorting.

**PostgreSQL**: migration 0030 adds the history indexes
(orders symbol+owner+created, trades maker/taker+ordinal,
symbol+buyer/seller+ordinal, symbol+created) and drops
`market_data_events`. Candles aggregate in SQL (`date_bin` on
UTC wall time = Go UTC truncation for the supported intervals;
open/close by ordinal) over the evicted set, fetching only the
newest limit+hot-buckets; ticker aggregates in SQL over the
evicted set; fills query maker/taker indexes with the historical
newest-10,000-trades bound preserved as an ordinal floor; order
history pages filter+paginate in SQL (`OrdersPage`, hot payloads
overlay the page) instead of loading full history to slice 50.
Unprimed stores fall back to the V29 merge path, exact either
way. Equivalence is test-proven against brute-force merged
history (all intervals/limits, filters, page edges, archived+
hot mixes) on both stores.

**Duplicate write retired**: consumer inventory proved nothing
reads `market_data_events` (only the insert, soak storage
listing and a test cleanup referenced it; events serve from hot
state + `engine_archived_events`). The write stops and migration
0030 drops both tables; existing rows were duplicate payloads,
no history is lost. It cost 1.3 rows/command.

Ordering note: order-history pages order `created_at DESC, id
DESC` — the endpoint's previous ordering with a deterministic
tiebreak (the old in-handler sort was unstable on ties).

### Measured after (same harness, same volumes)

In-memory 200,000 commands (heap after seeding 314 -> 256 MB):

| Query | Before | After | Alloc before -> after |
|---|---:|---:|---:|
| orders (one owner, 10,000) | 1.65 s | 167 ms | 171 -> 22 MB |
| orders (all, 80,000) | 1.74 s | 992 ms | 203 -> 127 MB |
| history page 50 | 2.50 s | 170 ms | 171 -> 22 MB |
| order detail (archived) | 21 us | 16 us | 6 -> 2 KB |
| own trades limit 50 | 0.69 ms | 0.27 ms | 1 MB |
| own trades limit 100,000 (5,000) | 2.45 s | 80 ms | 173 -> 12 MB |
| recent trades limit 50 | 66 us | 103 us | 1.5 MB |
| fills (archived order) | 3.35 s | 0.60 ms | 396 MB -> 3 KB |
| ticker 24h (30,000) | 1.73 s | 275 ms | 209 -> 39 MB |
| candles 1m/1d limit 100 | 1.78/1.67 s | 9.2/8.8 ms | 201 -> 1.7 MB |
| events after tip-1000 | 47 us | 50 us | 0.3 MB |
| events after 0 (130,000) | 1.72 s | 938 ms | 242 -> 107 MB |

The memory store's history page still materialises the owner's
archived orders to filter/sort/slice (170 ms at 10,000 owner
orders, down from 2.50 s); PostgreSQL pushes the page into SQL.
Full-history exports (orders all, events after 0) remain
proportional to result size, as they must.

PostgreSQL 100,000 commands (baseline tables: orders 80,000
rows/147.2 MB, trades 30,000/44.0 MB, `market_data_events`
130,000/41.6 MB duplicate, archived events 113,410/30.9 MB;
after: orders 167.6 MB and trades 59.6 MB include the new
history indexes, `market_data_events` gone):

| Query | Before | After | Alloc before -> after |
|---|---:|---:|---:|
| orders (one owner, 5,000) | 117.7 ms | 116.4 ms | 9.1 MB |
| orders (all, 40,000) | 1.047 s | 1.062 s | 78.7 MB |
| history page 50 | 136.8 ms | 0.75 ms | 9.1 MB -> 88 KB |
| history page 50 (filled only) | — | 1.09 ms | 95 KB |
| order detail (archived) | 102 us | 71 us | 2 KB |
| own trades limit 50 | 3.19 ms | 0.55 ms | 1 MB |
| own trades limit 100,000 (2,500) | 35.5 ms | 133.8 ms* | 4.7 MB |
| recent trades limit 50 | 811 us | 553 us | 1.5 MB |
| fills (archived order) | 304.1 ms | 3.8 ms | 50.4 MB -> 1 KB |
| ticker 24h (15,000) | 334.1 ms | 29.3 ms | 51.6 -> 3.8 MB |
| candles 1m/1d limit 100 | 326.8/320.1 ms | 39.1/35.2 ms | 47 -> 1.3/1.7 MB |
| events after tip-1000 | 246 us | 363 us | 0.3 MB |
| events after 0 (65,000) | 134.0 ms | 112.0 ms | 42.2 MB |

*own-trades full-history after-run overlapped a concurrent test
suite on the shared cell; allocation identical, treat as
contention, not regression. The history-page handler now takes
the `OrdersPage` SQL path (0.75 ms); the harness's
handler-equivalent full-owner fetch is retained for comparison
(90.7 ms).

### Remaining levers (recorded, not done in V31)

- Archive indexes still grow linearly, now bounded at
  16 bytes/entry/index (trading 48 B/archived order, ledger
  64 B/record-set); a disk-backed index is the next step if
  archive scale outgrows that bound.
- Memory-store order-history pages and ticker still scan the
  owner's orders / trades file; PostgreSQL is the scaled path.
- Ledger history list/outbox archive scans remain O(archive).
- Deep offset pagination is O(offset) in SQL; keyset cursors
  would change the API contract and were not introduced.
- Delta-chain payloads (~87 MB bounded) not compressed;
  segmented base rewrite still open.

## V32: concurrency verification + fixes (2026-12-18)

All V24–V31 load work was sequential single-client. V32 verifies
parallel clients: race detector, adversarial concurrency tests in
the default suite, and an env-gated parallel harness
(`VELIX_PARALLEL=1`, `internal/trading/concurrency_test.go`).

### Race findings (reproduced before fixing)

The pre-existing suite was race-clean (`go test -race ./...`, no
PG) — its tests are sequential and never triggered the paths.
New barrier-synchronized concurrency tests produced **39 data-race
warnings from two root causes**, both API-reachable:

1. `Markets()`/`Market()` read `states`/`Halted` maps without the
   engine mutex, racing `ensureLoaded`/`SetHalted` writes. Every
   order placement calls `Market()` first, so parallel clients
   raced on the first load and on every halt toggle; concurrent
   map read/write can also fatal-crash the process.
2. Returned `*Order` values aliased live engine state.
   Handlers marshal them after the mutex is released, racing
   concurrent fills/cancels mutating `FilledLots`/`Status`/
   `HoldRemaining` (including inside `Amount` JSON encoding).

Fixes: engine mutex is now an `RWMutex`; `Markets`/`Market` take
the read lock (internal locked callers use `*Locked` variants);
returned orders are snapshot clones (`PlaceOrder`, `CancelOrder`,
`Orders`, `OrderByID`, `OrdersPage`; amounts are immutable, time
pointers are copied). `CreateMarket` rechecks duplicates under
`extraMu` (LoadMarkets interleaving). Adversarial tests assert:
same-account double-spend (balance for exactly 10 buys, 32 racers
-> 10 placed / 22 insufficient, funds conserved), raced client
order id (16 racers, one application, rest replays; payload clash
refused), cancel-vs-fill (50 rounds, exactly one outcome),
cancel-all vs place, halt vs place, concurrent market/history
reads, snapshot reads during fills, and 32 parallel HTTP clients
(auth/CSRF/order/history; shared client id applied once; the
per-account 60/min order rate limit is correct behaviour and
bounds order-placing clients in that test).

### Contention (measured, sandbox only)

Parallel harness: 8/32/64 clients x 500 ops (60% crossing buys,
20% resting sells, 10% cancels, 10% history/depth/markets
queries), invariants asserted at every client count (trial
balance, non-negative, uncrossed, contiguous journal, recovery
hash identical). PostgreSQL, before the query-path fixes:
138/115/128 ops/s at 8/32/64 clients, p50 63/264/457 ms —
throughput flat, latency linear in client count: the single
writer mutex plus one PG commit per command (~7 ms) is the bound,
clients queue. After fixes, on the same database with 104k
commands of accumulated history and shared-cell load ~3:
67/72/59 ops/s, p50 99/409/1106 ms. No throughput improvement is
claimed on PG; the bound is serialization, recorded below.

Memory store exposed a worse pathology: at 2,000 ops/client,
8 clients ran 1,130 ops/s, 32 clients collapsed to 335 ops/s and
64 did not finish in 13 minutes. Causes, in order: history/depth
queries took the write lock (serializing against commands and
each other), `Orders`/`OrdersPage` held the lock across archive
file I/O, `OrdersPage` cloned the whole hot set per query, and
`Depth` aggregated the whole book with a big-int decimal
conversion per order. Fixes: pure reads take the shared read
lock once state is loaded (`lockStateRead`); `Orders`/
`OrdersPage` snapshot hot orders under the lock and run archive
queries unlocked (merge dedupes, hot wins, as-of snapshot);
`OrdersPage` clones only the owner's/page's orders; `Depth`
stops at the limit-th level and formats once per level. After,
500 ops/client: 8 clients 2,504 ops/s p50 111 us, 32 clients
1,120 ops/s p50 6.9 ms, 64 clients 641 ops/s p50 78 ms,
invariants PASS at every count (32k commands at 64 clients runs
compaction/archival under parallel load).

### Remaining levers (recorded, not done in V32)

- One writer mutex for all symbols: PG throughput is capped by
  serialized command + commit latency regardless of clients.
  Per-symbol sharding changes epoch fencing, cross-symbol ledger
  ordering and halt semantics; it is its own design phase.
- Memory-store `OrdersPage` still merges O(owner history) per
  query (now unlocked and parallel, still CPU); PostgreSQL is
  the scaled path (V31).
- Balance-row locks are held for the whole command transaction
  (V30 recorded); same-account parallel orders serialize there
  too, which the double-spend test relies on for exactness.

## V33: per-symbol writer sharding (2026-12-18)

V32 measured PostgreSQL parallel throughput flat regardless of
client count: one engine writer mutex serializes every command on
every symbol, so throughput is capped by serialized command +
commit latency and latency grows linearly as clients queue. V33
shards the writer per symbol. Design written before
implementation; measured numbers below it.

### What is global today vs already per-symbol

Already per-symbol (no change, no migration): engine state/book,
journal sequence (`st.Seq`, commands keyed symbol+seq), writer
epoch fencing (`ClaimWriter` per symbol), halt flag and halt
commands, snapshot/delta chain, hot-window archival, read models,
and the cancel-all command (one durable command per symbol; the
all-symbols API form already loops symbols sequentially and was
never atomic across symbols).

Global today: the service mutex `s.mu` (writer + read lock for all
symbols), the `states`/`epochs`/`Halted`/`FeeOverrides` maps, the
PostgreSQL store mutex (held across the whole `SaveState`
transaction body, so checkpoint writes serialize cross-symbol
even once the engine lock is sharded), the memory store mutex
(held across snapshot marshal and archive append), and the ledger
memory-store mutex (one posting at a time, all accounts).
PostgreSQL ledger concurrency is row locks: balances locked in
sorted account-id order, then hold rows (buyer hold, then seller
hold; a hold's role is fixed by its order's side, so no reversed
hold pair exists). Fee-income accounts are shared across symbols
and remain a contention point, ordered by the same sorted rule.

### Sharded semantics

- One shard per symbol: an `sync.RWMutex`, the engine state, the
  writer epoch, and an atomic halted mirror for status reads.
  Commands (place/cancel/cancel-all/halt) take only their symbol's
  write lock; pure reads take only their symbol's read lock.
  Same-symbol ordering, journal seq contiguity, epoch fencing and
  replay are unchanged.
- A registry lock guards only the shard map (and runtime-created
  markets). It is never held during a command, and no code path
  holds two shard locks at once: multi-symbol operations
  (all-symbols cancel-all, `FillsForOrder`, `LoadHalts`) process
  symbols sequentially in sorted order, one shard lock at a time.
  Lock order is therefore acyclic: registry (brief) → shard →
  store-shard → ledger row locks (sorted balances, then holds).
- `FeeOverrides` gets its own RWMutex; placement snapshots the
  override under the read lock. `EnabledSandbox` is operator
  config set before use and never mutated at runtime (unchanged).
- Cross-symbol same-account commands run concurrently; the ledger
  is the arbiter, exactly as it already is against non-trading
  ledger writers. Double-spend exactness rests on balance-row
  locks (PostgreSQL) / the ledger mutex (memory), not on the
  engine mutex. A cross-symbol double-spend test pins this.
- Halt stays per-symbol; there is no global halt and none is
  added. Halting one symbol does not block commands on another.
- Store locks shard per symbol too: the PostgreSQL store cache
  lock and the memory store lock become per-symbol, so
  `SaveState` on one symbol no longer serializes another symbol's
  checkpoint/archive work. The memory archive keeps one lock per
  symbol archive (files/indexes are already per symbol). The
  ledger memory-store mutex stays global per posting — recorded
  bound of the memory path; PostgreSQL row locks are the scaled
  path.
- Recovery is per symbol and unchanged: first load of a symbol
  claims its epoch and replays under its shard write lock;
  different symbols may load/replay concurrently, same symbol
  serializes.

### Guarantees changed (exact, documented, test-pinned)

1. `FillsForOrder` was one global-lock snapshot across markets;
   it is now a union of per-symbol snapshots taken sequentially.
   A fill landing on a later symbol during the read may or may
   not appear. No funds or ordering guarantee depended on the
   cross-market snapshot.
2. `Markets()`/`Market()` status reads the atomic halted mirror;
   statuses of different symbols may be as of slightly different
   instants (previously one lock snapshot). Single-symbol status
   is exact as of the read.
3. All-symbols cancel-all atomicity: unchanged in fact (it was
   always sequential per-symbol commands, partial completion on
   error possible), now documented and test-pinned rather than
   implied by the global mutex. Per-symbol cancel-all remains
   one durable atomic command.

Nothing else changes: public API and single-symbol order
semantics are byte-identical, per-command atomicity/durability
(V30) is preserved, journal/snapshot formats are unchanged, and
no migration is needed.

### Measured before vs after (same harness, sandbox only)

Harness extended for V33: `VELIX_PARALLEL_SYMBOLS=2` splits
clients across ETHUSDT/SOLUSDT (default 1 = V32 harness
unchanged); PostgreSQL pool sized explicitly (`MaxConns=32`) so
the harness measures engine/ledger contention, not pgxpool's
default `max(4, NumCPU)` cap — `cmd/api` still uses pool
defaults, recorded below as a bound. 8/32/64 clients, 500
ops/client, same mix as V32. Invariants asserted at every count,
store and symbol count: trial balance balanced, no negative
balances, books uncrossed, per-symbol journal seqs contiguous,
recovery hash identical per symbol. Shared cell, load ~1.6–2.5
(before) / ~1.7–2.4 (after); the PostgreSQL database accumulated
history across runs (before-runs added ~104k commands, after-runs
ran on top), so before/after is same-day indicative, not a
controlled A/B. No production claim.

| Store | Symbols | Clients | Before ops/s | After ops/s | Before p50 | After p50 |
|---|---:|---:|---:|---:|---:|---:|
| Memory | 1 | 8 | 1,844 | 4,076 | 148 us | 527 us |
| Memory | 1 | 32 | 925 | 2,223 | 8.475 ms | 5.469 ms |
| Memory | 1 | 64 | 748 | 1,542 | 73.064 ms | 19.491 ms |
| Memory | 2 | 8 | 2,894 | 5,869 | 119 us | 102 us |
| Memory | 2 | 32 | 1,936 | 4,013 | 5.256 ms | 2.558 ms |
| Memory | 2 | 64 | 802 | 2,303 | 62.523 ms | 7.587 ms |
| PG | 1 | 8 | 111 | 135 | 80.8 ms | 57.4 ms |
| PG | 1 | 32 | 95 | 224 | 317.7 ms | 140.2 ms |
| PG | 1 | 64 | 75 | 147 | 874.9 ms | 462.7 ms |
| PG | 2 | 8 | 79 | 121 | 93.9 ms | 68.6 ms |
| PG | 2 | 32 | 75 | 126 | 404.0 ms | 208.9 ms |
| PG | 2 | 64 | 66 | 94 | 909.4 ms | 679.1 ms |

Reading the numbers honestly:

- Two-symbol PostgreSQL throughput rises ~1.4–1.7x and p50 falls
  at every client count: cross-symbol commands no longer queue
  behind one writer mutex. Overlap is also proven directly, not
  just inferred from rates: a blocking-store test parks one
  symbol's writer inside `AppendCommand` and the other symbol's
  command completes, while a same-symbol command still
  serializes (both directions).
- Two-symbol PG after (121/126/94) is still slower than
  one-symbol PG after (135/224/147). The remaining cross-symbol
  serialization is in the ledger, not the engine: every
  settlement locks the shared fee-income balance rows
  (`system:velix:USDT` seller fee, base-asset buyer fee) in
  sorted order and holds them for the whole command transaction,
  so settlements on different symbols still queue on the USDT
  fee row. Splitting fee income per symbol would change the
  account taxonomy (admin ledger views, trial balance) and is
  recorded as the next design lever, not done silently here.
- One-symbol rates also rose (memory ~2.1–2.4x, PG ~1.2–2.4x):
  `Markets()`/status reads no longer take a lock the writer
  excludes, archive/store locks are per-symbol, and fee-override
  reads are copy-on-write. Cell-load variance contributes; the
  direction is consistent across all twelve cells.
- Memory-store two-symbol scaling is bounded by the ledger
  memory mutex (one posting at a time, all accounts) and the
  O(owner history) history-page merge (V31/V32 recorded).

Sequential benchmark (`-benchtime 2000x`, 3 runs, medians):
resting 0.158 ms/op, 6,344/s, p50 30.5 us; crossing 0.744 ms/op,
1,344/s, p50 96.3 us. Same-day clean V32 worktree: resting
0.145/6,887/26.4, crossing 0.649/1,542/68.7. Means swing ±30%
run-to-run on the shared cell; p50s sit in the same band as V32
recorded (30.0/70.9 us). No clear sequential regression beyond
cell variance; shard-registry lookups on the command path are
read-lock map reads.

### Remaining levers (recorded, not done in V33)

- Fee-income balance rows serialize settlements across symbols
  on PostgreSQL (above). Per-symbol fee accounts or deferred
  fee aggregation are account-taxonomy changes needing their
  own design/evidence phase.
- `cmd/api` uses pgxpool default sizing (`max(4, NumCPU)`
  connections); with sharded writers the pool becomes a bound
  under parallel clients. Sizing it is an operations decision
  (database connection budget), recorded, not changed here.
- Ledger memory-store mutex stays global per posting; memory
  history page still O(owner history) CPU (V31/V32).

## V34: per-symbol fee accounts (2026-12-18)

Status: implemented in V34 (design written before implementation).
Sandbox/testnet only; no order semantics, fee amounts, or launch
gates change. V33 left one cross-symbol serialization point on
PostgreSQL: every settlement locks the shared fee-income balance
rows for the whole command transaction, so ETHUSDT and SOLUSDT
settlements queue on `fee_income:velix:USDT` even though their
writers are sharded.

### Inventory: readers/writers of fee income (pre-V34)

Writers (all in `internal/ledger/service.go`, account
`FeeIncome(asset)` = `fee_income:velix:<asset>`, kind `fee_income`,
owner `system/velix`, credit-normal, nonnegative):

- `SettleTrade` — the hot path. Buyer base-asset fee + seller
  quote-asset fee credited per fill. This is the contended writer:
  the quote asset (USDT) is shared by every symbol.
- `Transfer` — explicit internal-transfer fee (coverage handler,
  strategy subaccount moves). Not symbol-scoped.
- `SettleWithdrawal` — explicit withdrawal fee. Not symbol-scoped.
- `ReferralPayout` — debits fee income (maker-checker, rare).

Readers:

- `Reconciliation` — sums balances by account **kind** per asset
  into `fee_income_atomic`; feeds admin reconciliation and the
  withdrawals treasury three-way view (`FeeIncomeAtomic`). Already
  an aggregate over all `fee_income` accounts, so per-symbol
  accounts sum into the same total with no reader change.
- Trial balance — sums by asset over all accounts; unaffected.
- Referral accrual verification — checks the settlement journal
  contains a `fee_income` credit line of the exact asset/amount;
  kind-based, unaffected by which fee account holds it.
- Admin ledger/journal views — show journal lines verbatim; new
  account IDs appear in settlement lines (additive, documented).
- Tests/seed: ledger/referral/withdrawal tests assert fee totals
  via reconciliation/trial balance; no seed/demo rows create fee
  accounts (accounts are created lazily on first posting).

### Taxonomy

- Settlement fees post to `FeeIncomeForSymbol(symbol, asset)` =
  `fee_income:velix:<SYMBOL>:<asset>` (owner `system/velix:<SYMBOL>`,
  same kind/normal-side/nonnegative as legacy). `TradeSettlement`
  gains a `Symbol` field; the trading service passes the market
  symbol. Empty symbol is a validation error — settlement without
  a symbol must not silently fall back to the shared row.
- The legacy `fee_income:velix:<asset>` account stays, readable,
  never moved or merged. It continues to receive the
  non-symbol-scoped fees (transfer, withdrawal) exactly as before.
  Fee-income totals everywhere = legacy + sum of per-symbol,
  because every total reader aggregates by kind (above). No
  balance is moved by this phase; a pre-V34 database keeps its
  legacy balance and starts accruing per-symbol beside it.
- `ReferralPayout` must not fail just because collected fees now
  sit in per-symbol accounts: it allocates its debit across the
  asset's fee accounts deterministically (legacy first, then
  per-symbol in account-ID order, each up to its balance) in one
  balanced journal. Payouts are rare maker-checker operations;
  touching several fee rows there does not re-serialize
  settlement. If total fee income is insufficient, the posting
  still fails nonnegative exactly as before. Idempotency key/hash
  unchanged (uid, asset, amount), so replay returns the original
  journal regardless of later allocation.
- No migration: account rows are created lazily by the existing
  posting path (memory + PostgreSQL, incl. demo schema, which
  shares the ledger code); `UNIQUE(kind, owner_id, asset_id)`
  already admits the new owner IDs. No API shape change:
  `fee_income_atomic` totals are identical for the same trade
  sequence; only journal-line account IDs for settlement fees
  gain the symbol segment.
- Lock ordering unchanged: deterministic sorted account IDs per
  journal (V30/V33). Cross-symbol settlements now share no fee
  row; same-symbol settlements still serialize on their symbol's
  fee row inside the writer shard, as before. Shared rows that
  remain across symbols: user balances when the same account
  trades both symbols (correctness, V33) and custody-asset rows
  on deposit/withdrawal paths (not settlement).

### Measured (V34, sandbox only, shared cell)

Parallel harness (8/32/64 clients x 500 ops, invariants PASS at
every count/store/symbol count), same-day before/after; cell load
~0.2-4.9 from other projects and the PostgreSQL database
accumulated history across runs, so absolute rates are indicative,
not controlled A/B. The within-run two-symbol vs one-symbol
comparison is the headline:

| Store | Symbols | Clients | Before ops/s | After ops/s | Before p50 | After p50 |
|---|---:|---:|---:|---:|---:|---:|
| Memory | 1 | 8/32/64 | 2,070/1,382/757 | 3,291/1,045/729 | 234us/6.4ms/60.3ms | 164us/7.2ms/71.5ms |
| Memory | 2 | 8/32/64 | 2,812/1,888/1,140 | 2,847/1,798/1,214 | 82us/3.9ms/14.9ms | 88us/4.1ms/14.9ms |
| PG | 1 | 8/32/64 | 124/94/84 | 87/76/82 | 77.2/322.8/787.2ms | 90.9/395.0/731.4ms |
| PG | 2 | 8/32/64 | 76/91/82 | **162/253/199** | 96.9/312.7/713.3ms | **28.3/115.9/277.6ms** |

PostgreSQL two-symbol now beats one-symbol by ~1.9x/3.3x/2.4x
(before: slower than one-symbol at 8 clients, level at 32/64 —
the V33 fee-row bound). Two-symbol before->after is
2.1x/2.8x/2.4x despite the after runs carrying a larger
accumulated database. Memory store is unchanged within variance,
as expected: its ledger mutex is still global per posting, so
fee-row splitting cannot help there. One-symbol PG after is
slower than before at 8/32 clients — database growth plus cell
load; same-symbol settlement still serializes on its own fee row
inside the writer shard, unchanged by design.

Sequential benchmark (2000x, 3 runs, medians): resting
0.043 ms/op, 23,194/s, p50 21.8 us; crossing 0.155 ms/op,
6,443/s, p50 62.4 us. Same-day clean V33 worktree: resting
0.044/22,844/22.4, crossing 0.160/6,259/62.6. No sequential
regression. No production claim.

### Remaining levers (recorded, not done in V34)

- `cmd/api` pgxpool default sizing (`max(4, NumCPU)`) is now a
  likelier bound under parallel clients than any engine/ledger
  row; sizing is an operations decision, recorded, not changed.
- Ledger memory-store mutex stays global per posting; memory
  history page still O(owner history) CPU (V31/V32).
- Same-account cross-symbol commands still serialize on user
  balance rows (correctness), and custody-asset rows on
  deposit/withdrawal paths are shared by design.
