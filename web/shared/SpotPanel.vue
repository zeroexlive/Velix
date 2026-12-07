<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Phase 4 minimal spot view wired to real APIs. Local book/trades come
// only from Velix fills (empty market renders empty); the Ourbit reference
// is labelled external and never shown as a local price. The order form
// is disabled unless the market is enabled_sandbox.
const props = defineProps<{ t: Record<string, string> }>()

interface Market { symbol: string; display: string; status: string }
interface Level { price: string; quantity: string }
interface Trade { id: string; price_ticks: number; qty_lots: number; created_at: string }

const markets = ref<Market[]>([])
const symbol = ref('ETHUSDT')
const status = ref('')
const bids = ref<Level[]>([])
const asks = ref<Level[]>([])
const trades = ref<Trade[]>([])
const lastTrade = ref('')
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

async function load() {
  error.value = ''
  try {
    const m = await api<{ markets: Market[] }>('/api/v1/public/markets')
    markets.value = m.markets
    const current = m.markets.find((x) => x.symbol === symbol.value)
    status.value = current?.status ?? ''
    const depth = await api<{ depth: { bids: Level[]; asks: Level[] } }>(
      `/api/v1/public/markets/${symbol.value}/depth`,
    )
    bids.value = depth.depth.bids
    asks.value = depth.depth.asks
    const recent = await api<{ trades: Trade[] }>(
      `/api/v1/public/markets/${symbol.value}/trades?limit=10`,
    )
    trades.value = recent.trades
    const ticker = await api<{ ticker: { last_trade?: string } }>(
      `/api/v1/public/markets/${symbol.value}/ticker`,
    )
    lastTrade.value = ticker.ticker.last_trade ?? ''
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'unavailable'
  }
  try {
    const refPrice = await api<{ reference_price: { price: string; stale: boolean } }>(
      `/api/v1/public/markets/${symbol.value}/reference`,
    )
    reference.value = refPrice.reference_price.price + (refPrice.reference_price.stale ? ' (stale)' : '')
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
  <section class="rounded-[24px] border border-line bg-white p-5" data-testid="spot-panel">
    <div class="flex flex-wrap items-center gap-3">
      <h2 class="text-lg font-bold">{{ props.t.spotTitle }}</h2>
      <select v-model="symbol" class="rounded-[11px] border border-line px-2 py-1" @change="load">
        <option v-for="m in markets" :key="m.symbol" :value="m.symbol">
          {{ m.display }} ({{ m.status }})
        </option>
      </select>
      <span v-if="status !== 'enabled_sandbox'" class="text-sm text-subdued">
        {{ props.t.marketDisabled }}
      </span>
    </div>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="mt-4 grid gap-4 md:grid-cols-3">
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.orderBook }}</h3>
        <p class="mt-2 text-sm text-subdued">{{ props.t.asks }}</p>
        <ul class="text-sm">
          <li v-for="l in asks" :key="'a' + l.price">{{ l.price }} · {{ l.quantity }}</li>
        </ul>
        <p v-if="asks.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
        <p class="mt-2 text-sm text-subdued">{{ props.t.bids }}</p>
        <ul class="text-sm">
          <li v-for="l in bids" :key="'b' + l.price">{{ l.price }} · {{ l.quantity }}</li>
        </ul>
        <p v-if="bids.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.recentTrades }}</h3>
        <p class="mt-2 text-sm">
          {{ props.t.localLastTrade }}: {{ lastTrade || props.t.noLocalTrades }}
        </p>
        <p v-if="trades.length === 0" class="text-sm text-subdued">{{ props.t.noLocalTrades }}</p>
        <p class="mt-3 text-sm">
          {{ props.t.referencePrice }}:
          {{ reference || props.t.referenceUnavailable }}
        </p>
        <p class="text-xs text-subdued">{{ props.t.externalReference }}</p>
      </div>
      <form class="space-y-2" @submit.prevent="place">
        <div class="flex gap-2">
          <button type="button" class="rounded-[11px] border border-line px-3 py-1"
            :disabled="status !== 'enabled_sandbox'" @click="side = 'buy'">{{ props.t.buy }}</button>
          <button type="button" class="rounded-[11px] border border-line px-3 py-1"
            :disabled="status !== 'enabled_sandbox'" @click="side = 'sell'">{{ props.t.sell }}</button>
        </div>
        <label class="block text-sm">{{ props.t.price }}
          <input v-model="price" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
            :disabled="status !== 'enabled_sandbox'" />
        </label>
        <label class="block text-sm">{{ props.t.quantity }}
          <input v-model="quantity" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
            :disabled="status !== 'enabled_sandbox'" />
        </label>
        <fieldset class="space-y-2">
          <legend class="text-sm font-semibold">{{ props.t.advancedOrder }}</legend>
          <label class="block text-sm">{{ props.t.triggerPrice }}
            <input v-model="triggerPrice" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
          <label class="block text-sm">{{ props.t.trailingBps }}
            <input v-model="trailingBps" inputmode="numeric" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
          <label class="block text-sm">{{ props.t.ocoGroup }}
            <input v-model="ocoGroup" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
          <label class="block text-sm">{{ props.t.displayQuantity }}
            <input v-model="displayQuantity" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
              :disabled="status !== 'enabled_sandbox'" />
          </label>
        </fieldset>
        <button type="submit" class="rounded-full bg-accent px-4 py-2 text-sm font-semibold"
          :disabled="status !== 'enabled_sandbox'">{{ props.t.placeOrder }}</button>
        <p v-if="notice" class="text-sm">{{ notice }}</p>
      </form>
    </div>
  </section>
</template>
