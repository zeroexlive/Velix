# Phase 4 — Spot matching, market data, orders/fills, settlement

Sandbox/testnet only. Markets are **disabled by default**;
`VELIX_SANDBOX_MARKETS=ETHUSDT,SOLUSDT` (sandbox env only, unknown symbols
refused) enables them as `enabled_sandbox` for local testing. Enabling a
market does not enable asset network variants, deposits, or withdrawals,
and readiness still reports `trade_ready: false`. No real funds, no
mainnet, Custodium signing off.

## Markets

| Symbol | Tick | Lot | Min notional | Fees (v1) | Status |
|---|---|---|---|---|---|
| ETH/USDT | 0.01 USDT | 0.001 ETH | 10 USDT | maker 10 bps / taker 20 bps | disabled |
| SOL/USDT | 0.01 USDT | 0.01 SOL | 10 USDT | maker 10 bps / taker 20 bps | disabled |

No BTC market (Custodium has no BTC). Prices are integer ticks, quantities
integer lots; notional arithmetic is exact `big.Int` atomic units and a
market definition is only valid when tick×lot is an exact integer of quote
atomic units. Decimal API inputs that are not exact tick/lot multiples are
rejected, never rounded.

## Matching

Deterministic continuous limit order book, price-time FIFO, execution at
the maker (resting) price. Limit/market; GTC/IOC/FOK/post-only; market buy
takes a quote budget, market sell a base quantity, both require an explicit
slippage-collar price and never rest. Self-trade prevention cancels the
incoming remainder when it would trade with the same owner's resting order.
Replace is cancel + new order (priority resets; if the new placement fails
after the cancel, the old order stays canceled). Post-only/FOK rejections
are recorded as rejected orders without reserving a hold; insufficient-funds
placements record nothing and may be retried with the same client order ID.
Client order IDs are idempotent per owner with payload-hash clash detection.

Single writer per symbol: the store claims a fencing epoch; stale-epoch
appends/saves are refused. Commands are appended to the durable log before
apply/publish; snapshots carry a SHA-256 checksum. Recovery loads the
snapshot and replays later commands, re-applying holds/settlements/releases
through deterministic ledger idempotency keys, so crash-after-append and
snapshot reload settle exactly once. Memory and PostgreSQL stores share
these semantics (migration `0005_trading.sql`).

## Settlement

Holds are reserved at acceptance (buy: quote notional/budget; sell: base
quantity). Each fill posts one balanced journal across both assets: buyer
quote hold → seller quote available (minus seller fee) + fee income, with
price improvement credited back to the buyer; seller base hold → buyer base
available (minus buyer fee) + fee income. Fees are charged in the received
asset, floor-rounded to the atomic unit, maker/taker by role. Residual hold
(IOC/market/STP remainder, unspent budget) is released. Balances never go
negative; trial balance and reconciliation stay balanced (property-tested).

## Market data (local only) + Ourbit reference boundary

Ticker, depth (snapshot + seq), recent trades, UTC candles, and 24h stats
derive exclusively from Velix fills (`source: internal_execution`). An
empty market returns empty book/trades/candles and no prices — never
imported or simulated. Streaming is SSE (`/stream`: depth snapshot, updates
on seq advance, heartbeat; `after_seq` gap recovery, `once=1` polling);
WebSocket is not implemented yet, and the API server's write timeout means
clients must reconnect with `after_seq` — recorded gap, not faked.

Ourbit is reference-only and off unless `VELIX_OURBIT_REFERENCE=true`. The
adapter can only issue `GET /api/v3/ticker/price` and `GET /api/v3/klines`
(1m only; other intervals unverified and refused), enforced by an allowlist
guard and boundary tests with a local double. Responses are labelled
`external_reference`, cached 10s, stale-marked on outage; provider candle
volumes are validated but never exposed as Velix volume. Reference data
never writes orders, fills, balances, depth, or statistics, and matching
does not depend on it. No live Ourbit call was made in Phase 4 verification.

## APIs and GUI

Public markets/ticker/depth/trades/candles/reference/stream; private
place/cancel/replace/list orders and own trades (verified active customer,
own objects only, CSRF, 60/min rate limit); staff market-orders read scoped
to finance.read/market.list (CS denied). See `api/openapi.yaml`.

Trader shell has a minimal spot panel wired to these APIs: local book,
recent trades, labelled reference, order form disabled unless the market is
`enabled_sandbox`. New UI strings were added in all nine locales
(unreviewed translations). Admin/support shells unchanged.

## Verification limits

Live PostgreSQL, GitHub CI, and live Ourbit were not run on the build cell
(no PostgreSQL/Docker; CI workflow still local-only). PostgreSQL trading
store tests skip without `VELIX_TEST_DATABASE_URL` and run in CI. No
benchmark throughput is claimed.
