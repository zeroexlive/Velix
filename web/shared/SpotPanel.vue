<script setup lang="ts">
import NavIcon from './NavIcon.vue'
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Spot terminal grid per pack previews/spot.png (+ spot-dark.png):
// trade bar, order book | chart + order entry | markets + market trades.
// Local book/trades/candles come only from Velix fills (empty market
// renders empty); Ourbit reference price/candles are labelled external
// reference and never shown as a local price. No preview data imported.
// The order form is disabled unless the market is enabled_sandbox.
const props = defineProps<{ t: Record<string, string> }>()

interface Market { symbol: string; display: string; status: string; base_asset: string; quote_asset: string }
interface Level { price: string; quantity: string }
interface Trade { id: string; price_ticks: number; qty_lots: number; created_at: string }
interface Ticker {
  last_trade?: string; high_24h?: string; low_24h?: string
  change_24h_bps?: number; volume_base_24h: string; status: string
}
interface Candle { open: string; high: string; low: string; close: string; open_time?: string; open_time_ms?: number; volume_base?: string }
interface Balance { asset_id: string; available_atomic: string; decimals: number }

const markets = ref<Market[]>([])
const tickers = ref<Record<string, Ticker>>({})
const symbol = ref('ETHUSDT')
const status = ref('')
const bids = ref<Level[]>([])
const asks = ref<Level[]>([])
const trades = ref<Trade[]>([])
const ticker = ref<Ticker | null>(null)
const candles = ref<Candle[]>([])
const candleSource = ref<'local' | 'reference' | ''>('')
const interval = ref('1h')
const reference = ref('')
const error = ref('')
// Dual buy/sell panels (preview): each side has own price/quantity and
// a % slider over the real available balance. No balance (signed out /
// zero) or disabled market = slider disabled, never a fake amount.
const buyPrice = ref('')
const buyQty = ref('')
const sellPrice = ref('')
const sellQty = ref('')
// V20: order type + time in force were hardcoded limit/GTC; the API
// accepts limit/market and GTC/IOC/FOK/POST_ONLY, so both are selectable.
const orderType = ref('limit')
const orderTif = ref('GTC')
const buyPct = ref(0)
const sellPct = ref(0)
const balances = ref<Balance[]>([])
const favorites = ref<string[]>(JSON.parse(localStorage.getItem('velix-favorites') || '[]'))
const favOnly = ref(false)
const depthStep = ref(0)
const notice = ref('')
const triggerPrice = ref('')
const trailingBps = ref('')
const ocoGroup = ref('')
const displayQuantity = ref('')
const marketSearch = ref('')

const current = computed(() => markets.value.find((m) => m.symbol === symbol.value))
const visibleMarkets = computed(() =>
  markets.value
    .filter((m) => m.display.toLowerCase().includes(marketSearch.value.trim().toLowerCase()))
    .filter((m) => !favOnly.value || favorites.value.includes(m.symbol))
    .sort((a, b) => Number(favorites.value.includes(b.symbol)) - Number(favorites.value.includes(a.symbol))),
)
function toggleFavorite(sym: string) {
  favorites.value = favorites.value.includes(sym)
    ? favorites.value.filter((x) => x !== sym)
    : [...favorites.value, sym]
  localStorage.setItem('velix-favorites', JSON.stringify(favorites.value))
}
function available(asset?: string): number | null {
  const b = balances.value.find((x) => x.asset_id === asset)
  if (!b) return null
  const neg = b.available_atomic.startsWith('-')
  const digits = (neg ? b.available_atomic.slice(1) : b.available_atomic).padStart(b.decimals + 1, '0')
  const whole = b.decimals ? digits.slice(0, -b.decimals) : digits
  const frac = b.decimals ? digits.slice(-b.decimals) : ''
  const v = Number(frac ? `${whole}.${frac}` : whole)
  return neg ? -v : v
}
const buyAvail = computed(() => available(current.value?.quote_asset))
const sellAvail = computed(() => available(current.value?.base_asset))
const enabled = computed(() => status.value === 'enabled_sandbox')
function applyBuyPct(pct: number) {
  buyPct.value = pct
  const avail = buyAvail.value
  const px = +buyPrice.value
  if (avail === null || avail <= 0 || !(px > 0)) return
  buyQty.value = String(Math.floor(((avail * pct) / 100 / px) * 1e8) / 1e8)
}
function applySellPct(pct: number) {
  sellPct.value = pct
  const avail = sellAvail.value
  if (avail === null || avail <= 0) return
  sellQty.value = String(Math.floor(((avail * pct) / 100) * 1e8) / 1e8)
}
// Depth aggregation toggle: group levels to the chosen price step
// (bids floor, asks ceil), quantities summed. Step 0 = raw book.
function aggregate(levels: Level[], isBid: boolean): Level[] {
  if (!depthStep.value) return levels
  const out = new Map<string, number>()
  for (const l of levels) {
    const px = +l.price
    if (!(px > 0)) continue
    const grouped = (isBid ? Math.floor(px / depthStep.value) : Math.ceil(px / depthStep.value)) * depthStep.value
    const key = grouped.toFixed(2)
    out.set(key, (out.get(key) ?? 0) + (+l.quantity || 0))
  }
  return [...out.entries()]
    .map(([price, quantity]) => ({ price, quantity: String(quantity) }))
    .sort((a, b) => (isBid ? +b.price - +a.price : +a.price - +b.price))
}
const aggBids = computed(() => aggregate(bids.value, true))
const aggAsks = computed(() => aggregate(asks.value, false))
const changePct = computed(() => {
  const bps = ticker.value?.change_24h_bps
  if (bps === undefined || bps === null) return ''
  return `${bps >= 0 ? '+' : ''}${(bps / 100).toFixed(2)}%`
})

// SVG candlesticks with price axis (right), time axis (bottom) and
// volume bars from real local klines only. Reference candles carry no
// Velix volume, so no volume bars are drawn for them. Empty stays empty.
const chart = computed(() => {
  const rows = candles.value
    .map((c) => ({
      o: +c.open, h: +c.high, l: +c.low, c: +c.close,
      vol: candleSource.value === 'local' ? +(c.volume_base ?? 0) || 0 : 0,
      t: c.open_time ? new Date(c.open_time) : c.open_time_ms ? new Date(c.open_time_ms) : null,
    }))
    .filter((r) => [r.o, r.h, r.l, r.c].every((v) => Number.isFinite(v) && v > 0))
  if (rows.length === 0) return null
  const hi = Math.max(...rows.map((r) => r.h))
  const lo = Math.min(...rows.map((r) => r.l))
  const span = hi - lo || hi * 0.01 || 1
  const W = 640
  const H = 300
  const plotW = W - 64 // price axis labels
  const priceH = 226
  const volTop = 238
  const volH = 38
  const step = plotW / rows.length
  const y = (v: number) => 10 + ((hi - v) / span) * (priceH - 20)
  const maxVol = Math.max(...rows.map((r) => r.vol), 0)
  const fmtT = (d: Date | null) =>
    d ? d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
  return {
    W, H, plotW, priceH, volTop,
    hi, lo, mid: (hi + lo) / 2,
    yHi: y(hi), yMid: y((hi + lo) / 2), yLo: y(lo),
    hasVolume: maxVol > 0,
    timeLabels: [
      { x: 0, text: fmtT(rows[0]?.t ?? null), anchor: 'start' },
      { x: plotW / 2, text: fmtT(rows[Math.floor(rows.length / 2)]?.t ?? null), anchor: 'middle' },
      { x: plotW, text: fmtT(rows[rows.length - 1]?.t ?? null), anchor: 'end' },
    ],
    candles: rows.map((r, i) => ({
      x: i * step + step / 2,
      w: Math.max(2, Math.min(10, step * 0.6)),
      yHigh: y(r.h), yLow: y(r.l), yOpen: y(r.o), yClose: y(r.c),
      up: r.c >= r.o,
      volH: maxVol > 0 ? (r.vol / maxVol) * volH : 0,
      volY: volTop + volH - (maxVol > 0 ? (r.vol / maxVol) * volH : 0),
    })),
  }
})

function depthTotal(levels: Level[], upto: number): string {
  let total = 0
  for (let i = 0; i <= upto && i < levels.length; i++) {
    const l = levels[i]
    if (l) total += (+l.price || 0) * (+l.quantity || 0)
  }
  return total ? total.toFixed(2) : '—'
}
function depthWidth(levels: Level[], level: Level): string {
  const max = Math.max(...levels.map((l) => +l.quantity || 0), 0)
  return max > 0 ? `${Math.round(((+level.quantity || 0) / max) * 100)}%` : '0%'
}

async function load() {
  error.value = ''
  try {
    balances.value = (
      await api<{ balances: Balance[] }>('/api/v1/account/overview')
    ).balances
  } catch {
    balances.value = []
  }
  try {
    const m = await api<{ markets: Market[] }>('/api/v1/public/markets')
    markets.value = m.markets
    if (!m.markets.some((x) => x.symbol === symbol.value) && m.markets.length > 0) {
      symbol.value = m.markets[0]?.symbol ?? symbol.value
    }
    status.value = current.value?.status ?? ''
    const depth = await api<{ depth: { bids: Level[]; asks: Level[] } }>(
      `/api/v1/public/markets/${symbol.value}/depth`,
    )
    bids.value = depth.depth.bids
    asks.value = depth.depth.asks
    trades.value = (
      await api<{ trades: Trade[] }>(`/api/v1/public/markets/${symbol.value}/trades?limit=10`)
    ).trades
    ticker.value = (
      await api<{ ticker: Ticker }>(`/api/v1/public/markets/${symbol.value}/ticker`)
    ).ticker
    for (const mk of m.markets) {
      try {
        tickers.value[mk.symbol] = (
          await api<{ ticker: Ticker }>(`/api/v1/public/markets/${mk.symbol}/ticker`)
        ).ticker
      } catch {
        /* per-market ticker is best-effort */
      }
    }
    candles.value = (
      await api<{ candles: Candle[] }>(
        `/api/v1/public/markets/${symbol.value}/candles?interval=${interval.value}&limit=60`,
      )
    ).candles
    candleSource.value = candles.value.length > 0 ? 'local' : ''
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'unavailable'
  }
  try {
    const refPrice = await api<{
      reference_price: { price: string; stale: boolean }
      reference_candles?: { candles: Candle[] }
    }>(`/api/v1/public/markets/${symbol.value}/reference?candles=1`)
    reference.value =
      refPrice.reference_price.price + (refPrice.reference_price.stale ? ' (stale)' : '')
    if (candles.value.length === 0 && refPrice.reference_candles?.candles.length) {
      candles.value = refPrice.reference_candles.candles
      candleSource.value = 'reference'
    }
  } catch {
    reference.value = ''
  }
}

async function place(side: 'buy' | 'sell') {
  notice.value = ''
  try {
    const res = await api<{ order: { status: string } }>('/api/v1/orders', {
      method: 'POST',
      body: JSON.stringify({
        symbol: symbol.value, side, type: orderType.value, time_in_force: orderTif.value,
        price: side === 'buy' ? buyPrice.value : sellPrice.value,
        quantity: side === 'buy' ? buyQty.value : sellQty.value,
        client_order_id: `web-${Date.now()}`,
        ...(triggerPrice.value ? { trigger_price: triggerPrice.value } : {}),
        ...(trailingBps.value ? { trailing_bps: Number(trailingBps.value) } : {}),
        ...(ocoGroup.value ? { oco_group: ocoGroup.value } : {}),
        ...(displayQuantity.value ? { display_quantity: displayQuantity.value } : {}),
      }),
    })
    notice.value = res.order.status
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

onMounted(load)
</script>

<template>
  <section class="vx-terminal-wrap" data-testid="spot-panel" :aria-label="props.t.spotTitle">
    <!-- Trade bar (preview) -->
    <div class="vx-tradebar">
      <div>
        <strong class="vx-pair">{{ current?.display ?? symbol }}</strong>
        <small>{{ props.t.spotTitle }} · {{ status || props.t.marketDisabled }}</small>
      </div>
      <div>
        <strong>{{ ticker?.last_trade || '—' }}</strong>
        <small>{{ props.t.localLastTrade }}</small>
      </div>
      <div>
        <small>{{ props.t.change24h }}</small>
        <strong :class="changePct.startsWith('-') ? 'vx-neg' : 'vx-pos'">{{ changePct || '—' }}</strong>
      </div>
      <div>
        <small>{{ props.t.high24h }}</small>
        <strong>{{ ticker?.high_24h || '—' }}</strong>
      </div>
      <div>
        <small>{{ props.t.low24h }}</small>
        <strong>{{ ticker?.low_24h || '—' }}</strong>
      </div>
      <div>
        <small>{{ props.t.volume24h }} ({{ current?.base_asset ?? '' }})</small>
        <strong>{{ ticker?.volume_base_24h ?? '0' }}</strong>
      </div>
      <div>
        <small>{{ props.t.referencePrice }}</small>
        <strong>{{ reference || props.t.referenceUnavailable }}</strong>
        <small>{{ props.t.externalReference }}</small>
      </div>
    </div>
    <p v-if="error" class="mt-3 text-sm" role="alert">{{ error }}</p>
    <p v-if="status !== 'enabled_sandbox'" class="mt-2 text-sm text-subdued">
      {{ props.t.marketDisabled }}
    </p>

    <div class="vx-terminal">
      <!-- Order book column -->
      <div class="vx-term-panel vx-bookbox">
        <div class="vx-charthead">
          <h3>{{ props.t.orderBook }}</h3>
          <label class="vx-depthagg">{{ props.t.depthAggregation }}
            <select v-model.number="depthStep" :aria-label="props.t.depthAggregation">
              <option :value="0">—</option>
              <option :value="0.01">0.01</option>
              <option :value="0.1">0.1</option>
              <option :value="1">1</option>
              <option :value="10">10</option>
            </select>
          </label>
        </div>
        <div class="vx-bookhead"><span>{{ props.t.price }}</span><span>{{ props.t.amount }}</span><span>{{ props.t.total }}</span></div>
        <p v-if="aggAsks.length === 0" class="vx-empty">{{ props.t.noResults }} · {{ props.t.asks }}</p>
        <div
          v-for="(l, i) in [...aggAsks].reverse()"
          :key="'a' + l.price"
          class="vx-bookrow vx-ask"
          :style="{ '--depth': depthWidth(aggAsks, l) }"
        >
          <span>{{ l.price }}</span><span>{{ l.quantity }}</span><span>{{ depthTotal(aggAsks, aggAsks.length - 1 - i) }}</span>
        </div>
        <div class="vx-bookmid">{{ ticker?.last_trade || '—' }}</div>
        <p v-if="aggBids.length === 0" class="vx-empty">{{ props.t.noResults }} · {{ props.t.bids }}</p>
        <div
          v-for="(l, i) in aggBids"
          :key="'b' + l.price"
          class="vx-bookrow vx-bid"
          :style="{ '--depth': depthWidth(aggBids, l) }"
        >
          <span>{{ l.price }}</span><span>{{ l.quantity }}</span><span>{{ depthTotal(aggBids, i) }}</span>
        </div>
      </div>

      <!-- Chart + order entry column -->
      <div class="vx-term-center">
        <div class="vx-term-panel vx-chartbox">
          <div class="vx-charthead">
            <h3>{{ props.t.chart }}</h3>
            <span class="text-xs text-subdued">
              {{
                candleSource === 'local'
                  ? props.t.localLastTrade
                  : candleSource === 'reference'
                    ? `${props.t.referencePrice} · ${props.t.externalReference}`
                    : props.t.noLocalTrades
              }}
            </span>
            <span class="vx-intervals" role="group" :aria-label="props.t.chart">
              <button
                v-for="iv in ['1m', '5m', '15m', '1h', '1d']"
                :key="iv"
                type="button"
                :class="{ active: interval === iv }"
                @click="interval = iv; load()"
              >
                {{ iv }}
              </button>
            </span>
          </div>
          <svg v-if="chart" class="vx-chart" viewBox="0 0 640 300" role="img" :aria-label="props.t.chart">
            <g class="vx-axis">
              <line x1="0" :x2="chart.plotW" :y1="chart.yHi" :y2="chart.yHi" />
              <line x1="0" :x2="chart.plotW" :y1="chart.yMid" :y2="chart.yMid" />
              <line x1="0" :x2="chart.plotW" :y1="chart.yLo" :y2="chart.yLo" />
              <text :x="chart.plotW + 6" :y="chart.yHi + 4">{{ chart.hi }}</text>
              <text :x="chart.plotW + 6" :y="chart.yMid + 4">{{ chart.mid }}</text>
              <text :x="chart.plotW + 6" :y="chart.yLo + 4">{{ chart.lo }}</text>
              <text v-for="(tl, i) in chart.timeLabels" :key="'t' + i" :x="tl.x" y="296" :text-anchor="tl.anchor">{{ tl.text }}</text>
              <text v-if="chart.hasVolume" x="0" :y="chart.volTop - 4">{{ props.t.volume }}</text>
            </g>
            <g v-for="(c, i) in chart.candles" :key="i">
              <line :x1="c.x" :x2="c.x" :y1="c.yHigh" :y2="c.yLow" :class="c.up ? 'vx-candle-up' : 'vx-candle-down'" />
              <rect
                :x="c.x - c.w / 2"
                :width="c.w"
                :y="Math.min(c.yOpen, c.yClose)"
                :height="Math.max(1, Math.abs(c.yClose - c.yOpen))"
                :class="c.up ? 'vx-candle-up' : 'vx-candle-down'"
              />
              <rect v-if="chart.hasVolume" :x="c.x - c.w / 2" :width="c.w" :y="c.volY" :height="c.volH"
                :class="c.up ? 'vx-candle-up vx-volbar' : 'vx-candle-down vx-volbar'" />
            </g>
          </svg>
          <p v-else class="vx-empty vx-chart-empty">{{ props.t.noLocalTrades }}</p>
        </div>

        <div class="vx-term-panel vx-orderbox">
          <h3>{{ props.t.spotTitle }}</h3>
          <div class="vx-dual">
            <form class="vx-sidepanel" @submit.prevent="place('buy')">
              <h4 class="vx-pos">{{ props.t.buy }} {{ current?.base_asset ?? '' }}</h4>
              <p class="vx-avail">{{ props.t.availableBalance }}: {{ buyAvail === null ? '—' : buyAvail }} {{ current?.quote_asset ?? '' }}</p>
              <label class="block text-sm">{{ props.t.orderType }}
                <select v-model="orderType" class="mt-1 w-full" :disabled="!enabled">
                  <option value="limit">limit</option>
                  <option value="market">market</option>
                </select>
              </label>
              <label class="block text-sm">{{ props.t.timeInForce }}
                <select v-model="orderTif" class="mt-1 w-full" :disabled="!enabled">
                  <option value="GTC">GTC</option>
                  <option value="IOC">IOC</option>
                  <option value="FOK">FOK</option>
                  <option value="POST_ONLY">POST_ONLY</option>
                </select>
              </label>
              <label class="block text-sm">{{ props.t.price }}
                <input v-model="buyPrice" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
              </label>
              <label class="block text-sm">{{ props.t.quantity }}
                <input v-model="buyQty" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
              </label>
              <label class="block text-sm">{{ props.t.percentOfBalance }} · {{ buyPct }}%
                <input type="range" min="0" max="100" step="1" :value="buyPct" class="vx-slider"
                  :disabled="!enabled || !buyAvail" :aria-label="props.t.percentOfBalance"
                  @input="applyBuyPct(Number(($event.target as HTMLInputElement).value))" />
              </label>
              <div class="vx-pctrow">
                <button v-for="pct in [0, 25, 50, 75, 100]" :key="pct" type="button"
                  :disabled="!enabled || !buyAvail" @click="applyBuyPct(pct)">{{ pct }}%</button>
              </div>
              <p class="vx-avail">{{ props.t.total }}: {{ (+buyPrice || 0) * (+buyQty || 0) || '—' }} {{ current?.quote_asset ?? '' }}</p>
              <button type="submit" class="vx-orderbutton" :disabled="!enabled">
                {{ props.t.buy }} {{ current?.base_asset ?? '' }}
              </button>
            </form>
            <form class="vx-sidepanel" @submit.prevent="place('sell')">
              <h4 class="vx-neg">{{ props.t.sell }} {{ current?.base_asset ?? '' }}</h4>
              <p class="vx-avail">{{ props.t.availableBalance }}: {{ sellAvail === null ? '—' : sellAvail }} {{ current?.base_asset ?? '' }}</p>
              <label class="block text-sm">{{ props.t.orderType }}
                <select v-model="orderType" class="mt-1 w-full" :disabled="!enabled">
                  <option value="limit">limit</option>
                  <option value="market">market</option>
                </select>
              </label>
              <label class="block text-sm">{{ props.t.timeInForce }}
                <select v-model="orderTif" class="mt-1 w-full" :disabled="!enabled">
                  <option value="GTC">GTC</option>
                  <option value="IOC">IOC</option>
                  <option value="FOK">FOK</option>
                  <option value="POST_ONLY">POST_ONLY</option>
                </select>
              </label>
              <label class="block text-sm">{{ props.t.price }}
                <input v-model="sellPrice" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
              </label>
              <label class="block text-sm">{{ props.t.quantity }}
                <input v-model="sellQty" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
              </label>
              <label class="block text-sm">{{ props.t.percentOfBalance }} · {{ sellPct }}%
                <input type="range" min="0" max="100" step="1" :value="sellPct" class="vx-slider"
                  :disabled="!enabled || !sellAvail" :aria-label="props.t.percentOfBalance"
                  @input="applySellPct(Number(($event.target as HTMLInputElement).value))" />
              </label>
              <div class="vx-pctrow">
                <button v-for="pct in [0, 25, 50, 75, 100]" :key="pct" type="button"
                  :disabled="!enabled || !sellAvail" @click="applySellPct(pct)">{{ pct }}%</button>
              </div>
              <p class="vx-avail">{{ props.t.total }}: {{ (+sellPrice || 0) * (+sellQty || 0) || '—' }} {{ current?.quote_asset ?? '' }}</p>
              <button type="submit" class="vx-orderbutton sellbutton" :disabled="!enabled">
                {{ props.t.sell }} {{ current?.base_asset ?? '' }}
              </button>
            </form>
          </div>
          <fieldset class="space-y-2 mt-3">
            <legend class="text-sm font-semibold">{{ props.t.advancedOrder }}</legend>
            <label class="block text-sm">{{ props.t.triggerPrice }}
              <input v-model="triggerPrice" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
            </label>
            <label class="block text-sm">{{ props.t.trailingBps }}
              <input v-model="trailingBps" inputmode="numeric" class="mt-1 w-full" :disabled="!enabled" />
            </label>
            <label class="block text-sm">{{ props.t.ocoGroup }}
              <input v-model="ocoGroup" class="mt-1 w-full" :disabled="!enabled" />
            </label>
            <label class="block text-sm">{{ props.t.displayQuantity }}
              <input v-model="displayQuantity" inputmode="decimal" class="mt-1 w-full" :disabled="!enabled" />
            </label>
          </fieldset>
          <p v-if="notice" class="text-sm">{{ notice }}</p>
        </div>
      </div>

      <!-- Markets + market trades column -->
      <div class="vx-term-side">
        <div class="vx-term-panel">
          <div class="vx-charthead">
            <h3>{{ props.t.markets }}</h3>
            <button type="button" class="vx-favfilter" :class="{ active: favOnly }"
              :aria-pressed="favOnly" @click="favOnly = !favOnly"><NavIcon name="favorites" />{{ props.t.favorites }}</button>
          </div>
          <input v-model="marketSearch" class="w-full" :placeholder="props.t.lookup" :aria-label="props.t.lookup" />
          <div class="vx-bookhead"><span>{{ props.t.markets }}</span><span>{{ props.t.price }}</span><span>{{ props.t.change24h }}</span></div>
          <div
            v-for="m in visibleMarkets"
            :key="m.symbol"
            class="vx-pairrow"
            :class="{ active: m.symbol === symbol }"
          >
            <span>
              <button type="button" class="vx-star" :class="{ on: favorites.includes(m.symbol) }"
                :aria-label="props.t.favorites" :aria-pressed="favorites.includes(m.symbol)"
                @click="toggleFavorite(m.symbol)"><NavIcon name="favorites" /></button>
              <button type="button" class="vx-pairname" @click="symbol = m.symbol; load()">{{ m.display }}<small> · {{ m.status }}</small></button>
            </span>
            <span>{{ tickers[m.symbol]?.last_trade || '—' }}</span>
            <span>
              {{
                tickers[m.symbol]?.change_24h_bps !== undefined &&
                tickers[m.symbol]?.change_24h_bps !== null
                  ? `${(((tickers[m.symbol]?.change_24h_bps ?? 0) as number) / 100).toFixed(2)}%`
                  : '—'
              }}
            </span>
          </div>
          <p v-if="visibleMarkets.length === 0" class="vx-empty">{{ props.t.noResults }}</p>
        </div>
        <div class="vx-term-panel">
          <h3>{{ props.t.recentTrades }}</h3>
          <p v-if="trades.length === 0" class="vx-empty">{{ props.t.noLocalTrades }}</p>
          <div v-for="tr in trades" :key="tr.id" class="vx-bookrow">
            <span>{{ tr.price_ticks }}</span><span>{{ tr.qty_lots }}</span>
            <span>{{ new Date(tr.created_at).toLocaleTimeString() }}</span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
