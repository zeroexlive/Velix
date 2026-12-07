<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import NavIcon from './NavIcon.vue'

// Phase 7 admin console: operations overview, users, markets, audit and
// announcements from real staff APIs. Honest empty/zero states; actions
// that need step-up surface the API error instead of faking success.
const props = defineProps<{ t: Record<string, string> }>()

type Tab = 'overview' | 'users' | 'markets' | 'strategies' | 'gates' | 'audit' | 'content' | 'email'
const tab = ref<Tab>('overview')
const tabs: { id: Tab; key: string }[] = [
  { id: 'overview', key: 'operationsOverview' },
  { id: 'users', key: 'users' },
  { id: 'markets', key: 'markets' },
  { id: 'strategies', key: 'strategyAdmin' },
  { id: 'gates', key: 'launchGates' },
  { id: 'audit', key: 'auditTrail' },
  { id: 'content', key: 'announcements' },
  { id: 'email', key: 'emailDelivery' },
]

const error = ref('')
const overview = ref<Record<string, unknown> | null>(null)
const customers = ref<{ uid: string; email: string; status: string }[]>([])
const search = ref('')
const markets = ref<{ symbol: string; display: string; status: string }[]>([])
const audit = ref<{ action: string; actor_uid: string; resource: string; created_at: string }[]>([])
const strategyOverview = ref<Record<string, unknown> | null>(null)
const announcements = ref<{ id: string; slug: string; status: string }[]>([])
const emailHealth = ref<Record<string, unknown> | null>(null)
const gates = ref<{ decision: string; blocked_count: number; gates: { gate: { id: string; title: string }; status: string }[] } | null>(null)

// Metric cards + activity bars (previews/admin-overview.png) from the
// real overview aggregates only; empty system shows honest zeros.
interface Overview {
  users?: { customers?: number; staff?: number }
  orders_by_status?: Record<string, number>
  trades?: number
  deposits_by_status?: Record<string, number>
  withdrawals_by_status?: Record<string, number>
  tickets_by_status?: Record<string, number>
  reconciliation?: { status?: string }
  activity_series?: { date: string; orders: number; trades: number; tickets: number }[]
  markets?: { symbol: string; display: string; status: string }[]
  components?: Record<string, string>
}
const ov = computed(() => overview.value as Overview | null)
const sum = (m?: Record<string, number>) =>
  Object.values(m ?? {}).reduce((a, b) => a + b, 0)
const activityBars = computed(() => {
  const rows = [
    { label: props.t.orders, n: sum(ov.value?.orders_by_status) },
    { label: props.t.recentTrades, n: ov.value?.trades ?? 0 },
    { label: props.t.deposits, n: sum(ov.value?.deposits_by_status) },
    { label: props.t.withdrawalsTitle, n: sum(ov.value?.withdrawals_by_status) },
    { label: props.t.tickets, n: sum(ov.value?.tickets_by_status) },
  ]
  const max = Math.max(...rows.map((r) => r.n), 0)
  return rows.map((r) => ({ ...r, width: max > 0 ? `${Math.round((r.n / max) * 100)}%` : '0%' }))
})

// Time-series (previews/admin-overview.png) from the real per-day
// activity_series aggregates; zero days stay zero, nothing estimated.
const seriesChart = computed(() => {
  const rows = ov.value?.activity_series ?? []
  if (rows.length === 0) return null
  const max = Math.max(...rows.flatMap((r) => [r.orders, r.trades, r.tickets]), 0)
  const W = 720
  const H = 220
  const plotW = W - 44
  const plotH = H - 34
  const step = plotW / rows.length
  const barW = Math.max(2, Math.min(9, step / 4))
  const y = (n: number) => (max > 0 ? plotH - (n / max) * (plotH - 12) : plotH)
  const h = (n: number) => plotH - y(n)
  return {
    W, H, plotW, plotH, max,
    days: rows.map((r, i) => ({
      date: r.date.slice(5),
      x: i * step,
      labelX: i * step + step / 2,
      showLabel: i % 2 === 0 || i === rows.length - 1,
      bars: [
        { x: i * step + step / 2 - barW * 1.5, y: y(r.orders), h: h(r.orders), cls: 'vx-series-orders' },
        { x: i * step + step / 2 - barW / 2, y: y(r.trades), h: h(r.trades), cls: 'vx-series-trades' },
        { x: i * step + step / 2 + barW / 2, y: y(r.tickets), h: h(r.tickets), cls: 'vx-series-tickets' },
      ],
    })),
  }
})

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    overview.value = await api('/staff/v1/admin/overview')
    const u = await api<{ customers: typeof customers.value }>(
      `/staff/v1/admin/users?search=${encodeURIComponent(search.value)}`,
    )
    customers.value = u.customers
    const m = await api<{ markets: typeof markets.value }>('/staff/v1/admin/markets')
    markets.value = m.markets
    const a = await api<{ audit_events: typeof audit.value }>('/staff/v1/admin/audit?limit=50')
    audit.value = a.audit_events
    const c = await api<{ announcements: typeof announcements.value }>(
      '/staff/v1/admin/content/announcements',
    )
    announcements.value = c.announcements
    try {
      strategyOverview.value = await api('/staff/v1/admin/strategies/overview')
    } catch {
      strategyOverview.value = null
    }
    try {
      emailHealth.value = await api('/staff/v1/admin/email/health')
    } catch {
      emailHealth.value = null
    }
    try {
      gates.value = await api('/staff/v1/admin/launch-gates')
    } catch {
      gates.value = null
    }
  } catch (e) {
    fail(e)
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="admin-panel">
    <h2 class="text-lg font-bold">{{ props.t.adminTitle }}</h2>
    <nav class="mt-3 flex flex-wrap gap-2" :aria-label="props.t.adminTitle">
      <button
        v-for="item in tabs"
        :key="item.id"
        class="rounded-full border border-line px-3 py-1 text-sm"
        :class="tab === item.id ? 'bg-accent font-semibold' : ''"
        @click="tab = item.id"
      >
        <NavIcon :name="item.id" />{{ props.t[item.key] }}
      </button>
      <button class="rounded-full border border-line px-3 py-1 text-sm" @click="load">
        <NavIcon name="refresh" />{{ props.t.refresh }}
      </button>
    </nav>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>

    <div v-if="tab === 'overview'" class="mt-4 text-sm">
      <template v-if="ov">
        <div class="vx-metrics">
          <div class="vx-metric">
            <small>{{ props.t.users }}</small>
            <strong>{{ ov.users?.customers ?? 0 }}</strong>
            <span class="sub">{{ props.t.users }} · {{ ov.users?.staff ?? 0 }} staff</span>
          </div>
          <div class="vx-metric">
            <small>{{ props.t.orders }}</small>
            <strong>{{ sum(ov.orders_by_status) }}</strong>
            <span class="sub">{{ props.t.recentTrades }} · {{ ov.trades ?? 0 }}</span>
          </div>
          <div class="vx-metric">
            <small>{{ props.t.tickets }}</small>
            <strong>{{ sum(ov.tickets_by_status) }}</strong>
            <span class="sub">{{ props.t.ticketQueue }}</span>
          </div>
          <div class="vx-metric">
            <small>{{ props.t.reconciliation }}</small>
            <strong>{{ ov.reconciliation?.status ?? 'unknown' }}</strong>
            <span class="sub">{{ props.t.custodyHealth }}</span>
          </div>
        </div>
        <div class="vx-term-panel mt-4">
          <h3>{{ props.t.activityTrend }}</h3>
          <div class="vx-bars">
            <div v-for="b in activityBars" :key="b.label" class="vx-bar-row">
              <span>{{ b.label }}</span>
              <span class="track"><span class="fill" :style="{ display: 'block', width: b.width }"></span></span>
              <span class="n">{{ b.n }}</span>
            </div>
          </div>
          <p v-if="activityBars.every((b) => b.n === 0)" class="vx-empty">{{ props.t.noResults }}</p>
          <svg v-if="seriesChart" class="vx-series" viewBox="0 0 720 220" role="img" :aria-label="props.t.activityTrend">
            <g class="vx-axis">
              <line x1="0" :x2="seriesChart.plotW" :y1="seriesChart.plotH" :y2="seriesChart.plotH" />
              <text :x="seriesChart.plotW + 6" y="16">{{ seriesChart.max }}</text>
              <text :x="seriesChart.plotW + 6" :y="seriesChart.plotH">{{ 0 }}</text>
            </g>
            <g v-for="d in seriesChart.days" :key="d.date">
              <rect v-for="(b, i) in d.bars" :key="i" :x="b.x" :y="b.y" width="7" :height="b.h" :class="b.cls" />
              <text v-if="d.showLabel" :x="d.labelX" :y="seriesChart.plotH + 18" text-anchor="middle" class="vx-axis-text">{{ d.date }}</text>
            </g>
          </svg>
          <p class="vx-legend">
            <span><i class="vx-series-orders"></i>{{ props.t.orders }}</span>
            <span><i class="vx-series-trades"></i>{{ props.t.recentTrades }}</span>
            <span><i class="vx-series-tickets"></i>{{ props.t.tickets }}</span>
          </p>
        </div>
        <div class="vx-term-panel mt-4">
          <h3>{{ props.t.markets }}</h3>
          <div v-for="m in ov.markets ?? []" :key="m.symbol" class="vx-allocation-row">
            <span>{{ m.display }}</span><b>{{ m.status }}</b>
          </div>
          <div v-for="(v, k) in ov.components ?? {}" :key="k" class="vx-allocation-row">
            <span>{{ k }}</span><b>{{ v }}</b>
          </div>
        </div>
      </template>
      <p v-else class="text-subdued">{{ props.t.signInRequired }}</p>
    </div>

    <div v-else-if="tab === 'users'" class="mt-4 text-sm">
      <div class="flex gap-2">
        <input v-model="search" class="rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.lookup" />
        <button class="rounded-full border border-line px-3 py-1" @click="load">{{ props.t.lookup }}</button>
      </div>
      <ul class="mt-3 space-y-1">
        <li v-for="u in customers" :key="u.uid">{{ u.email }} · {{ u.status }} · {{ u.uid }}</li>
      </ul>
      <p v-if="customers.length === 0" class="mt-2 text-subdued">{{ props.t.noResults }}</p>
    </div>

    <div v-else-if="tab === 'markets'" class="mt-4 text-sm">
      <ul class="space-y-1">
        <li v-for="m in markets" :key="m.symbol">{{ m.display }} · {{ m.status }}</li>
      </ul>
      <p v-if="markets.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
    </div>

    <div v-else-if="tab === 'strategies'" class="mt-4 text-sm">
      <pre v-if="strategyOverview" class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(strategyOverview, null, 2) }}</pre>
      <p v-else class="text-subdued">{{ props.t.strategiesDisabled }}</p>
    </div>

    <div v-else-if="tab === 'gates'" class="mt-4 text-sm">
      <template v-if="gates">
        <p class="font-semibold">{{ props.t.pilotNoGo }} · {{ props.t.gatesBlocked }} ({{ gates.blocked_count }})</p>
        <ul class="mt-2 space-y-1">
          <li v-for="g in gates.gates" :key="g.gate.id">{{ g.gate.title }} · {{ g.status }}</li>
        </ul>
      </template>
      <p v-else class="text-subdued">{{ props.t.signInRequired }}</p>
    </div>

    <div v-else-if="tab === 'audit'" class="mt-4 text-sm">
      <ul class="space-y-1">
        <li v-for="(e, i) in audit" :key="i">{{ e.created_at }} · {{ e.action }} · {{ e.resource }}</li>
      </ul>
      <p v-if="audit.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
    </div>

    <div v-else-if="tab === 'email'" class="mt-4 text-sm">
      <template v-if="emailHealth">
        <p class="font-semibold">{{ props.t.emailDelivery }} · {{ emailHealth.state }}</p>
        <pre class="mt-2 overflow-auto whitespace-pre-wrap">{{ JSON.stringify(emailHealth, null, 2) }}</pre>
      </template>
      <p v-else class="text-subdued">{{ props.t.emailDeliveryUnavailable }}</p>
    </div>

    <div v-else class="mt-4 text-sm">
      <ul class="space-y-1">
        <li v-for="a in announcements" :key="a.id">{{ a.slug }} · {{ a.status }}</li>
      </ul>
      <p v-if="announcements.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
    </div>
  </section>
</template>
