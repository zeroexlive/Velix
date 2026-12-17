// V24: pure market-picker and market-list shaping logic, shared by
// the DCA create form (StrategyPanel), the generic action panel and
// the public markets table. Kept free of Vue/DOM so the Node test
// runner can cover it directly (web/tests/markets.test.ts).
//
// A market is selectable for DCA only while the backend reports it
// as enabled_sandbox. Disabled and halted markets are shown honestly
// with their status and can never be chosen — the picker never
// invents a market the API did not return.

export interface MarketLike {
  symbol: string
  display?: string
  status: string
}

export interface MarketOption {
  symbol: string
  display: string
  status: string
  selectable: boolean
  label: string
}

export function isSelectableMarket(market: MarketLike): boolean {
  return market.status === 'enabled_sandbox'
}

export function marketOptions(markets: readonly MarketLike[]): MarketOption[] {
  return markets.map((m) => {
    const display = m.display && m.display.length > 0
      ? m.display
      : m.symbol.replace(/USDT$/, '/USDT')
    const selectable = isSelectableMarket(m)
    return {
      symbol: m.symbol,
      display,
      status: m.status,
      selectable,
      label: selectable ? display : `${display} (${m.status})`,
    }
  })
}

// First selectable symbol, or '' when no market can be chosen. The
// form must not default to a disabled market.
export function defaultMarketSymbol(markets: readonly MarketLike[]): string {
  const first = markets.find(isSelectableMarket)
  return first ? first.symbol : ''
}

export function isSelectableSymbol(
  markets: readonly MarketLike[],
  symbol: string,
): boolean {
  if (!symbol) return false
  const found = markets.find((m) => m.symbol === symbol)
  return found !== undefined && isSelectableMarket(found)
}

// V20 markets favorites: favorites first, original order otherwise
// (stable). Rows without a symbol are never favorites.
export function favoritesFirst<T extends { symbol?: unknown }>(
  rows: readonly T[],
  favorites: ReadonlySet<string>,
): T[] {
  return [...rows].sort((a, b) =>
    (favorites.has(String(b.symbol ?? '')) ? 1 : 0) -
    (favorites.has(String(a.symbol ?? '')) ? 1 : 0))
}
