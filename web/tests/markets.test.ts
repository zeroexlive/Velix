// V24 frontend tests: DCA market-picker logic and markets
// favorites shaping (web/shared/markets.ts). Node's built-in test
// runner; no new dependency. These cover the pure logic only — the
// Vue rendering is verified by build + screenshots, not claimed here.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  defaultMarketSymbol,
  favoritesFirst,
  isSelectableMarket,
  isSelectableSymbol,
  marketOptions,
  type MarketLike,
} from '../shared/markets.ts'

const MARKETS: MarketLike[] = [
  { symbol: 'ETHUSDT', display: 'ETH/USDT', status: 'enabled_sandbox' },
  { symbol: 'SOLUSDT', display: 'SOL/USDT', status: 'disabled' },
  { symbol: 'BNBUSDT', display: 'BNB/USDT', status: 'halted' },
]

test('only enabled_sandbox markets are selectable', () => {
  assert.equal(isSelectableMarket(MARKETS[0]!), true)
  assert.equal(isSelectableMarket(MARKETS[1]!), false)
  assert.equal(isSelectableMarket(MARKETS[2]!), false)
  assert.equal(isSelectableMarket({ symbol: 'XUSDT', status: 'live' }), false)
  assert.equal(isSelectableMarket({ symbol: 'XUSDT', status: '' }), false)
})

test('picker options label disabled/halted markets with their status', () => {
  const options = marketOptions(MARKETS)
  assert.deepEqual(
    options.map((o) => [o.symbol, o.selectable, o.label]),
    [
      ['ETHUSDT', true, 'ETH/USDT'],
      ['SOLUSDT', false, 'SOL/USDT (disabled)'],
      ['BNBUSDT', false, 'BNB/USDT (halted)'],
    ],
  )
})

test('picker falls back to a derived display when the API omits it', () => {
  const [opt] = marketOptions([{ symbol: 'ETHUSDT', status: 'disabled' }])
  assert.equal(opt!.display, 'ETH/USDT')
  assert.equal(opt!.label, 'ETH/USDT (disabled)')
})

test('default symbol is the first selectable market, never a disabled one', () => {
  assert.equal(defaultMarketSymbol(MARKETS), 'ETHUSDT')
  assert.equal(defaultMarketSymbol([MARKETS[1]!, MARKETS[0]!]), 'ETHUSDT')
  assert.equal(defaultMarketSymbol([MARKETS[1]!, MARKETS[2]!]), '')
  assert.equal(defaultMarketSymbol([]), '')
})

test('isSelectableSymbol rejects unknown, empty and disabled symbols', () => {
  assert.equal(isSelectableSymbol(MARKETS, 'ETHUSDT'), true)
  assert.equal(isSelectableSymbol(MARKETS, 'SOLUSDT'), false)
  assert.equal(isSelectableSymbol(MARKETS, 'BNBUSDT'), false)
  assert.equal(isSelectableSymbol(MARKETS, 'DOGEUSDT'), false)
  assert.equal(isSelectableSymbol(MARKETS, ''), false)
})

test('favoritesFirst puts favorites first and keeps original order otherwise', () => {
  const rows = [
    { symbol: 'ETHUSDT' },
    { symbol: 'SOLUSDT' },
    { symbol: 'BNBUSDT' },
    { symbol: 'XRPUSDT' },
  ]
  const sorted = favoritesFirst(rows, new Set(['BNBUSDT', 'ETHUSDT']))
  assert.deepEqual(
    sorted.map((r) => r.symbol),
    ['ETHUSDT', 'BNBUSDT', 'SOLUSDT', 'XRPUSDT'],
  )
  // Input is not mutated.
  assert.deepEqual(
    rows.map((r) => r.symbol),
    ['ETHUSDT', 'SOLUSDT', 'BNBUSDT', 'XRPUSDT'],
  )
})

test('favoritesFirst handles no favorites and rows without a symbol', () => {
  const rows: { symbol?: unknown }[] = [{ symbol: 'ETHUSDT' }, {}, { symbol: 'SOLUSDT' }]
  assert.deepEqual(favoritesFirst(rows, new Set()), rows)
  const sorted = favoritesFirst(rows, new Set(['SOLUSDT']))
  assert.equal(sorted[0]!.symbol, 'SOLUSDT')
  assert.equal(sorted.length, 3)
})
