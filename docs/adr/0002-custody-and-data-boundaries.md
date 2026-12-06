# ADR-0002: Custody and market-data boundaries

Status: accepted (Phase 0/1)

- Custodium is the sole custody/signing provider. Velix never sees private
  keys or MPC shares, never silently switches provider, and never exposes
  a Custodium balance as an exchange available balance. Exchange ledger
  (Phase 2+) is authoritative for user balances; Custodium for custody
  operations. Stable opaque UID (`vx_…`) is the custody customer ID, never
  email/PII.
- Ourbit is reference-only: `GET /api/v3/ticker/price` and
  `GET /api/v3/klines` are the only permitted external calls. No depth,
  trades, 24h ticker, exchange-info, execution or liquidity. Reference
  price/candles are labelled, never settlement inputs; local book, trades
  and statistics come only from Velix's own engine. Empty local market
  means no trades, not imported or simulated activity.
- No leverage, margin, futures, fiat, P2P, yield/interest products in
  scope. Copy trading and DCA are required later, gated on core
  matching/ledger.
