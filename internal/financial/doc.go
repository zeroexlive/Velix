// Package financial is a boundary marker only. The Phase 2 exact ledger
// lives in internal/ledger and internal/assets; matching, settlement,
// deposits and withdrawals are Phases 3-5. Nothing here moves money, and
// no handler may present synthetic balances, prices or fills as real.
// Ourbit reference price/klines (the only permitted external feed) are
// never settlement inputs.
package financial
