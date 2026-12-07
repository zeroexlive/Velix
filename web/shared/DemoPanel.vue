<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import identityArt from './assets/identity.webp'

// Isolated demo terminal: persistent DEMO banner, synthetic virtual
// balances, demo-only book/orders. Controls call only /api/v1/demo/*
// and never live order APIs. Reference price is labelled reference-only.
const props = defineProps<{ t: Record<string, string> }>()

interface DemoBalance { asset_id: string; available: string; hold: string }
interface DemoOrder {
  id: string; symbol: string; side: string; status: string
  price_ticks: number; qty_lots: number; filled_lots: number
}

const started = ref(false)
const guest = ref(true)
const balances = ref<DemoBalance[]>([])
const orders = ref<DemoOrder[]>([])
const depth = ref<{ bids: unknown[]; asks: unknown[] } | null>(null)
const error = ref('')
const symbol = ref('ETHUSDT')
const side = ref('buy')
const price = ref('2000')
const quantity = ref('1')

async function refresh() {
  const b = await api<{ balances: DemoBalance[] }>('/api/v1/demo/balances')
  balances.value = b.balances
  const o = await api<{ orders: DemoOrder[] }>(`/api/v1/demo/orders?symbol=${symbol.value}`)
  orders.value = o.orders
  const d = await api<{ depth: { bids: unknown[]; asks: unknown[] } }>(
    `/api/v1/demo/markets/${symbol.value}/depth`)
  depth.value = d.depth
}

async function start() {
  error.value = ''
  try {
    const res = await api<{ account: { guest: boolean } }>('/api/v1/demo/session', { method: 'POST', body: '{}' })
    guest.value = res.account.guest
    started.value = true
    await refresh()
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'demo unavailable'
  }
}

async function place() {
  error.value = ''
  try {
    await api('/api/v1/demo/orders', {
      method: 'POST',
      body: JSON.stringify({
        symbol: symbol.value, side: side.value, type: 'limit', time_in_force: 'GTC',
        price: price.value, quantity: quantity.value,
        client_order_id: `demo-${Date.now()}`,
      }),
    })
    await refresh()
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'demo order failed'
  }
}

async function cancel(order: DemoOrder) {
  error.value = ''
  try {
    await api(`/api/v1/demo/orders/${order.id}/cancel`, {
      method: 'POST', body: JSON.stringify({ symbol: order.symbol }),
    })
    await refresh()
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'demo cancel failed'
  }
}

async function reset() {
  if (!window.confirm(props.t.demoReset)) return
  error.value = ''
  try {
    await api('/api/v1/demo/reset', { method: 'POST', body: JSON.stringify({ confirm: true }) })
    await refresh()
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'demo reset failed'
  }
}

onMounted(async () => {
  // Resume an existing demo session if present; otherwise show start.
  try {
    const res = await api<{ account: { guest: boolean } }>('/api/v1/demo/account')
    guest.value = res.account.guest
    started.value = true
    await refresh()
  } catch {
    started.value = false
  }
})
</script>

<template>
  <section id="demo" class="mb-6 rounded-[24px] border-2 border-amber-400 bg-surface p-5" aria-label="Demo trading">
    <p class="rounded-[12px] bg-amber-100 px-3 py-2 text-sm font-bold text-amber-900" role="alert">
      {{ props.t.demoBanner }}
    </p>
    <div class="vx-banner mt-4">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / PRODUCTS</span>
        <h3>{{ props.t.demoTrading }}<em>.</em></h3>
        <p>{{ props.t.demoVirtual }} · {{ props.t.foundationNotice }}</p>
      </div>
      <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
    </div>
    <p v-if="error" class="mt-2 text-sm text-red-700">{{ error }}</p>
    <button
      v-if="!started"
      class="mt-4 rounded-full bg-accent px-4 py-2 text-sm font-semibold"
      @click="start"
    >
      {{ props.t.demoStart }}
    </button>
    <div v-else class="mt-4 space-y-4">
      <p class="text-sm text-subdued">
        {{ guest ? props.t.demoGuest : props.t.demoTrading }} · {{ props.t.demoVirtual }}
      </p>
      <table class="w-full text-sm">
        <tbody>
          <tr v-for="b in balances" :key="b.asset_id" class="border-t border-line">
            <td class="py-1 font-semibold">{{ b.asset_id }} (DEMO)</td>
            <td class="py-1">{{ b.available }}</td>
            <td class="py-1 text-subdued">{{ props.t.orders }}: {{ b.hold }}</td>
          </tr>
        </tbody>
      </table>
      <form class="flex flex-wrap items-end gap-3" @submit.prevent="place">
        <label class="text-sm">{{ props.t.markets }}
          <select v-model="symbol" class="ms-2 rounded-[11px] border border-line px-2 py-1">
            <option>ETHUSDT</option>
            <option>SOLUSDT</option>
          </select>
        </label>
        <label class="text-sm">{{ props.t.side ?? props.t.trade }}
          <select v-model="side" class="ms-2 rounded-[11px] border border-line px-2 py-1">
            <option value="buy">{{ props.t.buy }}</option>
            <option value="sell">{{ props.t.sell }}</option>
          </select>
        </label>
        <label class="text-sm">{{ props.t.price }}
          <input v-model="price" inputmode="decimal" class="ms-2 w-24 rounded-[11px] border border-line px-2 py-1" />
        </label>
        <label class="text-sm">{{ props.t.quantity }}
          <input v-model="quantity" inputmode="decimal" class="ms-2 w-24 rounded-[11px] border border-line px-2 py-1" />
        </label>
        <button class="rounded-full bg-accent px-4 py-2 text-sm font-semibold" type="submit">
          {{ props.t.placeOrder }} (DEMO)
        </button>
        <button class="rounded-full border border-line px-4 py-2 text-sm" type="button" @click="reset">
          {{ props.t.demoReset }}
        </button>
      </form>
      <p class="text-sm text-subdued">
        {{ props.t.orderBook }} (DEMO): {{ depth?.bids.length ?? 0 }} / {{ depth?.asks.length ?? 0 }}
        · {{ props.t.referencePrice }}: reference-only
      </p>
      <table v-if="orders.length" class="w-full text-sm">
        <tbody>
          <tr v-for="o in orders" :key="o.id" class="border-t border-line">
            <td class="py-1">{{ o.symbol }} {{ o.side }} {{ o.status }} (DEMO)</td>
            <td class="py-1">{{ o.filled_lots }}/{{ o.qty_lots }}</td>
            <td class="py-1 text-end">
              <button
                v-if="o.status === 'open' || o.status === 'partially_filled'"
                class="rounded-full border border-line px-3 py-1"
                @click="cancel(o)"
              >
                {{ props.t.cancel }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
      <p v-else class="text-sm text-subdued">{{ props.t.noOrders }}</p>
    </div>
  </section>
</template>
