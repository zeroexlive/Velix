# Phase 8: advanced orders, MM controls, copy/DCA, SDK, ops

Sandbox only, disabled by default (`VELIX_STRATEGIES=true` in sandbox
enables copy/DCA/MM enrolment; it never enables markets, deposits or
withdrawals). Ourbit remains reference price/klines only.

## Advanced orders (local last trade only)

- **Stop-limit / stop-market**: hold reserved at placement; order rests
  as `pending_trigger` (not in depth) until a local trade crosses the
  trigger, then activates in the same sequenced command processing.
  Reference prices never trigger or execute.
- **Trailing stop**: peak/trough from local trades; sell trigger =
  floor(peak·(1−bps)), buy trigger = ceil(trough·(1+bps)). Requires an
  existing local last trade. Deterministic under replay.
- **OCO**: two legs sharing `oco_group`; a fill or trigger of one leg
  cancels the sibling and releases its hold before/without the sibling
  executing. A third active leg is refused.
- **Iceberg**: post-only limit only; depth and matching expose the
  displayed slice only; refresh moves behind orders already queued at
  the price (priority reset). Hidden quantity is never shown as depth.
- **Expiry**: `expires_at` processed at command time (live and replay),
  status `expired`, residual hold released exactly once.
- **Cancel/replace**: pending-trigger orders are cancelable; replace is
  cancel + new order (priority resets; advanced fields revalidated).
- **Replay**: triggers/OCO/iceberg/expiry/cancel-all are deterministic
  from the command log (tested). Known limit: market halt state is
  in-memory admin state, not in the command log, so replaying during a
  halt can differ in trigger timing; halt/resume durability is a gap.
- Fee bps are snapshotted onto each order at placement (MM tier or
  market schedule), so schedule changes never rewrite resting orders.

## Market-maker controls

Versioned programme (fee tier, max open orders, max order notional,
min quote lots, max spread, rate-limit tier 600/min vs 60/min standard),
quote-obligation **monitoring only** from the real book, kill-switch
cancel-all for the MM account and authorized admin. No house liquidity,
no guaranteed fills/spread, same book priority, separately funded
account. Conduct limits (no wash/self/related trading, spoofing,
layering, front-running, CS-data use, volume inflation) are policy +
surveillance; automated manipulation detection is not claimed.

## Copy trading (gated)

Leader application → staff review (SoD: no self-review, CS denied) →
approved discovery with actual local fill counts/volume only;
performance is `unavailable_no_verified_track_record`, earnings zero
(no profit share). Follower allocation moves to an isolated ledger
subaccount; the leader cannot access it. Child orders are capped IOC
limits through normal matching/holds/fees: fixed or ratio sizing,
max-order/daily caps, slippage price guard vs leader fill, sell capped
to strategy-owned base (no shorting), deterministic child IDs,
(signal, subscription) dedup, no recursive copy from child orders,
durable skip reasons. Pause fences dispatch; stop returns balances.
Loss-limit is recorded and validated; automatic loss-limit pausing
needs a documented valuation method and is a recorded gap (no invented
valuation without a local last trade).

## DCA (gated)

Daily/weekly/monthly UTC plans with anchor clamping (Jan 31 → Feb 28 →
Mar 31), preview of next slots, total cap allocated to an isolated
subaccount, IOC buy with slippage collar vs local best ask, unique
(plan, slot) runs, insufficient-funds/no-liquidity/missed-slot skips
recorded, no catch-up bulk buys, pause/resume/stop, completion returns
remaining allocation. History is actual child orders only.

## SDK and ops

Go + TypeScript clients in `sdk/` with contract tests. Runbooks,
alert definitions and backup/restore dry-run in `docs/runbooks.md` and
`scripts/backup-restore-dry-run.sh`. Public status at
`GET /api/v1/public/status`.

## Coverage

Trader copy/DCA concepts: setup/portfolio/history, lead apply/dashboard/
earnings, DCA create/plans/detail/history are implemented as API + panel
(partial where the pack expects richer detail pages). Admin market-maker,
admin-copy, admin-dca, admin-strategy-runs and CS strategy read are
implemented (CS redacted, no mutations). Exact counts in
`docs/trader.md` / `docs/admin-cs.md`.
