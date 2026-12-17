# Engine hot path (V26)

Status: implemented in V26 (merged, PR #17).
Sandbox/testnet only; nothing here changes order semantics, API
responses, or launch gates. Benchmarks are sandbox numbers (in-memory
stores, no PostgreSQL/network/HTTP, single process) and must be quoted
with the machine spec and those caveats — never as production claims.

## Profile first (crossing path, before V26 changes)

Method: `go test ./internal/trading/ -run '^$' -bench
BenchmarkPlaceOrderCrossing -benchtime 2000x -cpuprofile` on main
`5afa8e4` (AMD EPYC 9D25, 4 vCPU visible, 8 GiB, Go 1.27.4).
That run: 9.29 ms/op, 107.6 orders/sec, p50 5.06 ms, p95 13.68 ms,
p99 21.52 ms (single run, profiler attached; V25 medians without the
profiler were 10.96 ms/op, 91/sec).

Where CPU actually went (24.93 s total samples, cumulative):

| Cost | Cum | Share |
|---|---:|---:|
| `ledger.(*memState).clone` (clone-per-transaction) | 13.57 s | 54.4% |
| GC / allocation fallout of the clone (scan, map assign/split, hashing) | most of the rest | — |
| `trading.(*MemoryStore).SaveState` (compaction marshal, V25) | 0.87 s | 3.5% |
| `trading.(*engineState).resting` (scan all history + sort) | 0.60 s | 2.4% |
| `trading.(*Service).processTriggers` (full scan) | 0.53 s | 2.1% |
| `trading.(*Service).processExpiries` (full scan) | 0.45 s | 1.8% |

`ledger.Service.post` was 55.1% cumulative and `PlaceHold` alone
36.5%: every ledger transaction cloned every map in the memory store
(accounts, balances, journals, idempotency, holds, adjustments,
inbox) plus the outbox/quarantine slices, so each placement paid
O(total ledger history) several times (hold + settlement + release).
That is the top measured cost by an order of magnitude; the book and
expiry/trigger scans are real but second-order at this book depth,
and they grow with total order history rather than book size.

Fix order (measured, not guessed):

1. Ledger memory store: undo-log transactions instead of clone.
2. Book: maintained price-time index of resting orders only;
   matching takes the best maker in O(1) instead of scan+sort.
3. Expiry/trigger: due-queue (expiry heap) and a pending-trigger
   index, so only due/pending orders are touched.
4. Settlement journal-id assignment by recorded trade index instead
   of scanning all trades per fill (same history-scan shape).

## Fixes

1. **Ledger undo-log transactions** (`internal/ledger/memory.go`):
   memory transactions apply in place under the store mutex and
   record an undo closure per mutation; error or panic rolls back in
   reverse. Same serializable semantics as clone-per-transaction at
   O(writes) instead of O(total history). Derived indexes
   `holdByJournal` / `adjByKey` replace the hold/adjustment scans.
   PostgreSQL path unchanged (real transactions already).
   `TestMemoryTxRollback` proves failed/panicking transactions leave
   balances, journals, idempotency, holds, adjustments, outbox,
   inbox, sequence and both indexes exactly as before.
2. **Book index** (`internal/trading/engine.go`): derived,
   never-serialised indexes on `engineState` — resting book per side
   in price-time priority order, pending-trigger list in placement
   order, expiry heap. Rebuilt lazily after snapshot load
   (`ensureIndex`), maintained at every insertion/status transition
   (fill, iceberg refresh requeue, cancel, expiry, trigger).
   Matching takes the best maker in O(1); depth/ticker/post-only/
   simulate read the index; sibling/cancel-all/OCO scans touch
   active orders only. Price-time priority (best price, same-price
   FIFO, iceberg refresh behind same-price queue) is locked in by
   `TestPriceTimePriorityAcrossLevels` and
   `TestIcebergRefreshRequeuesBehindSamePrice`.
3. **Expiry/trigger due queues** (`internal/trading/advanced.go`):
   expiries pop only due heap entries (stale entries for
   filled/canceled orders skipped), processed in placement sequence
   order exactly as the old full scan did; triggers scan the
   pending index only, trailing extremes still updated for every
   pending order each pass. Locked in by
   `TestExpiryDueQueueOnlyDueOrders` and
   `TestTriggerPendingIndexOrder`.
4. **Settlement journal-id by index**: fills carry their trade
   index; `settleFills` no longer scans all trades per fill (scan
   retained only as a defensive fallback).
5. **Toolchain**: `go.mod` toolchain and CONTRIBUTING move to Go
   1.27.5 (installed on this cell from go.dev, SHA-256 verified
   against the release index). `govulncheck ./...` on 1.27.5:
   **No vulnerabilities found** (the 6 stdlib findings from V25 are
   gone; none were in imported modules).

One real bug was caught by the existing recovery test during
implementation: `unmarshalState` inherited `indexed=true` from
`newEngineState`, so snapshot-loaded resting orders were never
indexed and a replayed crossing order did not match. Fixed by
forcing an index rebuild after snapshot load;
`TestCrashAfterCommandAppendRecovery` covers it.

## Re-benchmark

Same harness/parameters (`-benchtime 2000x`, 3 runs, medians, AMD
EPYC 9D25, 4 vCPU visible, 8 GiB, sandbox only). V26 runs use Go
1.27.5; a same-toolchain pre-change baseline was also measured on
this cell before editing (resting median 1.98 ms/op, crossing
9.27 ms/op — cell load varies, so treat cross-day absolutes with
care; the before/after gap is far larger than that variance).

| Path | V25 median (Go 1.27.4) | V26 median (Go 1.27.5) | Change |
|---|---|---|---|
| Resting | 1.21 ms/op, 826/sec, p50 0.83, p95 3.00, p99 9.13 ms | **0.076 ms/op, 13,233/sec, p50 0.021, p95 0.043, p99 0.148 ms** | ~16x |
| Crossing | 10.96 ms/op, 91/sec, p50 5.21, p95 14.67, p99 47.66 ms | **0.41 ms/op, 2,438/sec, p50 0.059, p95 0.132, p99 0.298 ms** | ~27x |

Raw V26 runs: resting ms/op 0.080/0.076/0.070; crossing
0.394/0.410/0.463.

Remaining cost, measured honestly: an after-profile at
`-benchtime 20000x` shows snapshot compaction marshal dominating
mean latency at large history (SaveState 67% cumulative, marshal
58%): every 256 seqs the full state is marshalled, so compaction
cost grows with total history and mean ms/op rises with run length
(p50 stays ~0.07 ms; the mean is compaction spikes). That is the
next lever (incremental/cheaper snapshot encoding or a longer
compaction interval with its recovery-tail tradeoff). V27
addresses it with delta snapshot segments — measurements, design
and before/after numbers in `docs/engine-persistence.md`. No
production performance claim.
