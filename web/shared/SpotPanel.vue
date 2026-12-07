<script setup lang="ts">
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
interface Candle { open: string; high: string; low: string; close: string }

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
const side = ref('buy')
const price = ref('')
const quantity = ref('')
const notice = ref('')
const triggerPrice = ref('')
const trailingBps = ref('')
const ocoGroup = ref('')
const displayQuantity = ref('')
const marketSearch = ref('')

const current = computed(() => markets.value.find((m) => m.symbol === symbol.value))
const visibleMarkets = computed(() =>
  markets.value.filter((m) =>
    m.display.toLowerCase().includes(marketSearch.value.trim().toLowerCase()),
  ),
)
const changePct = computed(() => {
  const bps = ticker.value?.change_24h_bps
  if (bps === undefined || bps === null) return ''
  return `${bps >= 0 ? '+' : ''}${(bps / 100).toFixed(2)}%`
})

// SVG candlesticks from real local candles, or labelled reference
// candles when the local market has no fills yet. Empty stays empty.
const chart = computed(() => {
  const rows = candles.value
    .map((c) => ({ o: +c.open, h: +c.high, l: +c.low, c: +c.close }))
    .filter((r) => [r.o, r.h, r.l, r.c].every((v) => Number.isFinite(v) && v > 0))
  if (rows.length === 0) return null
  const hi = Math.max(...rows.map((r) => r.h))
  const lo = Math.min(...rows.map((r) => r.l))
  const span = hi - lo || hi * 0.01 || 1
  const W = 640
  const H = 300
  const step = W / rows.length
  const y = (v: number) => 12 + ((hi - v) / span) * (H - 24)
  return rows.map((r, i) => ({
    x: i * step + step / 2,
    w: Math.max(2, Math.min(10, step * 0.6)),
    yHigh: y(r.h),
    yLow: y(r.l),
    yOpen: y(r.o),
    yClose: y(r.c),
    up: r.c >= r.o,
  }))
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

async function place() {
  notice.value = ''
  try {
    const res = await api<{ order: { status: string } }>('/api/v1/orders', {
      method: 'POST',
      body: JSON.stringify({
        symbol: symbol.value, side: side.value, type: 'limit', time_in_force: 'GTC',
        price: price.value, quantity: quantity.value,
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
        <h3>{{ props.t.orderBook }}</h3>
        <div class="vx-bookhead"><span>{{ props.t.price }}</span><span>{{ props.t.amount }}</span><span>{{ props.t.total }}</span></div>
        <p v-if="asks.length === 0" class="vx-empty">{{ props.t.noResults }} · {{ props.t.asks }}</p>
        <div
          v-for="(l, i) in [...asks].reverse()"
          :key="'a' + l.price"
          class="vx-bookrow vx-ask"
          :style="{ '--depth': depthWidth(asks, l) }"
        >
          <span>{{ l.price }}</span><span>{{ l.quantity }}</span><span>{{ depthTotal(asks, asks.length - 1 - i) }}</span>
        </div>
        <div class="vx-bookmid">{{ ticker?.last_trade || '—' }}</div>
        <p v-if="bids.length === 0" class="vx-empty">{{ props.t.noResults }} · {{ props.t.bids }}</p>
        <div
          v-for="(l, i) in bids"
          :key="'b' + l.price"
          class="vx-bookrow vx-bid"
          :style="{ '--depth': depthWidth(bids, l) }"
        >
          <span>{{ l.price }}</span><span>{{ l.quantity }}</span><span>{{ depthTotal(bids, i) }}</span>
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
            <g v-for="(c, i) in chart" :key="i">
              <line :x1="c.x" :x2="c.x" :y1="c.yHigh" :y2="c.yLow" :class="c.up ? 'vx-candle-up' : 'vx-candle-down'" />
              <rect
                :x="c.x - c.w / 2"
                :width="c.w"
                :y="Math.min(c.yOpen, c.yClose)"
                :height="Math.max(1, Math.abs(c.yClose - c.yOpen))"
                :class="c.up ? 'vx-candle-up' : 'vx-candle-down'"
              />
            </g>
          </svg>
          <p v-else class="vx-empty vx-chart-empty">{{ props.t.noLocalTrades }}</p>
        </div>

        <form class="vx-term-panel vx-orderbox" @submit.prevent="place">
          <h3>{{ props.t.spotTitle }}</h3>
          <div class="vx-side">
            <button type="button" :class="{ active: side === 'buy' }"
              :disabled="status !== 'enabled_sandbox'" @click="side = 'buy'">{{ props.t.buy }}</button>
            <button type="button" class="sell" :class="{ active: side === 'sell' }"
              :disabled="status !== 'enabled_sandbox'" @click="side = 'sell'">{{ props.t.sell }}</button>
          </div>
          <label class="block text-sm">{{ props.t.price }}
            <input v-model="price" inputmode="decimal" class="mt-1 w-full"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
          <label class="block text-sm">{{ props.t.quantity }}
            <input v-model="quantity" inputmode="decimal" class="mt-1 w-full"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
          <fieldset class="space-y-2">
            <legend class="text-sm font-semibold">{{ props.t.advancedOrder }}</legend>
            <label class="block text-sm">{{ props.t.triggerPrice }}
              <input v-model="triggerPrice" inputmode="decimal" class="mt-1 w-full"
                :disabled="status !== 'enabled_sandbox'" />
            </label>
            <label class="block text-sm">{{ props.t.trailingBps }}
              <input v-model="trailingBps" inputmode="numeric" class="mt-1 w-full"
                :disabled="status !== 'enabled_sandbox'" />
            </label>
            <label class="block text-sm">{{ props.t.ocoGroup }}
              <input v-model="ocoGroup" class="mt-1 w-full"
                :disabled="status !== 'enabled_sandbox'" />
            </label>
            <label class="block text-sm">{{ props.t.displayQuantity }}
              <input v-model="displayQuantity" inputmode="decimal" class="mt-1 w-full"
                :disabled="status !== 'enabled_sandbox'" />
            </label>
          </fieldset>
          <button type="submit" class="vx-orderbutton" :class="{ sellbutton: side === 'sell' }"
            :disabled="status !== 'enabled_sandbox'">
            {{ side === 'buy' ? props.t.buy : props.t.sell }} {{ current?.base_asset ?? '' }}
          </button>
          <p v-if="notice" class="text-sm">{{ notice }}</p>
        </form>
      </div>

      <!-- Markets + market trades column -->
      <div class="vx-term-side">
        <div class="vx-term-panel">
          <h3>{{ props.t.markets }}</h3>
          <input v-model="marketSearch" class="w-full" :placeholder="props.t.lookup" :aria-label="props.t.lookup" />
          <div class="vx-bookhead"><span>{{ props.t.markets }}</span><span>{{ props.t.price }}</span><span>{{ props.t.change24h }}</span></div>
          <button
            v-for="m in visibleMarkets"
            :key="m.symbol"
            type="button"
            class="vx-pairrow"
            :class="{ active: m.symbol === symbol }"
            @click="symbol = m.symbol; load()"
          >
            <span>{{ m.display }}<small> · {{ m.status }}</small></span>
            <span>{{ tickers[m.symbol]?.last_trade || '—' }}</span>
            <span>
              {{
                tickers[m.symbol]?.change_24h_bps !== undefined &&
                tickers[m.symbol]?.change_24h_bps !== null
                  ? `${(((tickers[m.symbol]?.change_24h_bps ?? 0) as number) / 100).toFixed(2)}%`
                  : '—'
              }}
            </span>
          </button>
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
