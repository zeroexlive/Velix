// Package financial is a placeholder boundary only.
//
// Ledger, holds, matching, settlement, deposits and withdrawals are
// Phases 2-5. Nothing in this package moves money, and no handler may
// present synthetic balances, prices or fills as real. Ourbit reference
// price/klines (the only permitted external feed) are never settlement
// inputs; local book/trades/statistics come only from Velix's own engine
// once it exists.
package financial
