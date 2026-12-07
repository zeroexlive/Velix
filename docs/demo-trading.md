# Isolated demo trading — 2026-12-07

Sandbox only. Launch gates BLOCKED, pilot NO-GO. Demo is synthetic
virtual money in a separate namespace; it never routes to live spot.

## Isolation

- Separate demo ledger service + separate matching-engine instance
  (own book, command log, snapshots, halts). Demo orders match only
  demo orders; a demo order crossing a real resting order does not
  fill (tested).
- PostgreSQL: demo ledger/engine tables live in the `demo` schema
  (migration `0014_demo.sql`, same shapes, no FKs to real rows),
  reached only via a pool with `search_path=demo,public`. Demo
  journals/orders/trades cannot appear in real trial balances, real
  volume/stats, referral commission accrual (reads real fee journals)
  or copy stats (reads real fills).
- Demo balances are never withdrawable, transferable or convertible:
  there is no demo withdrawal/transfer/conversion endpoint, and demo
  sessions do not authenticate real order/balance routes (tested).
- Virtual balance per account generation: 100,000 USDT + 10 ETH +
  100 SOL (synthetic, labelled DEMO everywhere). Reset cancels open
  demo orders, advances the generation (fresh demo-ledger owner) and
  restores the virtual balance; real balances/orders untouched.
- Accounts: guest (HttpOnly cookie + double-submit CSRF, hashed token
  at rest, session creation rate-limited 10/min/IP) or customer-scoped
  (`customer.demo.own`; staff/CS roles have no demo permission).
  Order placement rate-limited 60/min/account. Plain limit/market
  orders only; advanced/conditional orders refused in demo.
- Demo market data (`/api/v1/demo/markets/*`) is labelled
  `demo_internal_execution` and derived only from demo fills. Ourbit
  reference (`.../reference`) is reference-only, never an execution
  input for demo or real.
- GUI: DemoPanel in trader shell with persistent DEMO banner, virtual
  balances, order entry/cancel, reset with confirm; 5 new i18n keys
  × 9 locales (unreviewed).

## Coverage

Public `demo-trading`: partial → implemented. Public coverage
34/6/0 → **35 implemented / 5 partial / 0 pending** (remaining partial:
terms, privacy, risk-disclosure drafts; reserves evidence; download
no release).

## Unrun

Live PostgreSQL not run (no server/Docker on cell); migration 0014 and
the search_path demo pool are compile-reviewed, CI-wired like other PG
stores. GitHub CI not run.
