<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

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
  <section class="rounded-[24px] border border-line bg-white p-5" data-testid="admin-panel">
    <h2 class="text-lg font-bold">{{ props.t.adminTitle }}</h2>
    <nav class="mt-3 flex flex-wrap gap-2" :aria-label="props.t.adminTitle">
      <button
        v-for="item in tabs"
        :key="item.id"
        class="rounded-full border border-line px-3 py-1 text-sm"
        :class="tab === item.id ? 'bg-accent font-semibold' : ''"
        @click="tab = item.id"
      >
        {{ props.t[item.key] }}
      </button>
      <button class="rounded-full border border-line px-3 py-1 text-sm" @click="load">
        {{ props.t.refresh }}
      </button>
    </nav>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>

    <div v-if="tab === 'overview'" class="mt-4 text-sm">
      <pre v-if="overview" class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(overview, null, 2) }}</pre>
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
