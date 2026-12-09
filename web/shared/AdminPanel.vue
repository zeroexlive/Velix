<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'
import NavIcon from './NavIcon.vue'

// Phase 7 admin console: operations overview, users, markets, audit and
// announcements from real staff APIs. Honest empty/zero states; actions
// that need step-up surface the API error instead of faking success.
const props = defineProps<{ t: Record<string, string> }>()

type Tab = 'overview' | 'users' | 'markets' | 'staff' | 'strategies' | 'gates' | 'audit' | 'content' | 'email' | 'orders' | 'trades' | 'deposits' | 'assets' | 'adjustments' | 'roles' | 'marketMaker'
const tab = ref<Tab>('overview')
const tabs: { id: Tab; key: string }[] = [
  { id: 'overview', key: 'operationsOverview' },
  { id: 'users', key: 'users' },
  { id: 'markets', key: 'markets' },
  { id: 'staff', key: 'staffAccounts' },
  { id: 'strategies', key: 'strategyAdmin' },
  { id: 'gates', key: 'launchGates' },
  { id: 'audit', key: 'auditTrail' },
  { id: 'content', key: 'announcements' },
  { id: 'email', key: 'emailDelivery' },
  { id: 'orders', key: 'orderSurveillance' },
  { id: 'trades', key: 'tradeSurveillance' },
  { id: 'deposits', key: 'depositOperations' },
  { id: 'assets', key: 'assetsNetworks' },
  { id: 'adjustments', key: 'adjustmentRequests' },
  { id: 'roles', key: 'rolesPermissions' },
  { id: 'marketMaker', key: 'marketMakerControls' },
]

const error = ref('')
const overview = ref<Record<string, unknown> | null>(null)
const customers = ref<{ uid: string; email: string; status: string; created_at?: string; email_verified?: boolean; nickname?: string }[]>([])
const staffList = ref<{ uid: string; email: string; status: string; roles?: string[]; mfa_enabled?: boolean }[]>([])
const search = ref('')
const markets = ref<{ symbol: string; display: string; status: string; tick_atomic?: string; lot_atomic?: string; min_notional_atomic?: string }[]>([])
const newMarketSymbol = ref('')
const newMarketBase = ref('')
const newMarketTick = ref('')
const newMarketLot = ref('')
const newMarketMinNotional = ref('')
const marketNotice = ref('')

async function createMarket() {
  marketNotice.value = ''
  try {
    await api('/staff/v1/admin/markets', {
      method: 'POST',
      body: JSON.stringify({
        symbol: newMarketSymbol.value,
        base_asset: newMarketBase.value,
        quote_asset: 'USDT',
        tick_atomic: newMarketTick.value,
        lot_atomic: newMarketLot.value,
        min_notional_atomic: newMarketMinNotional.value,
      }),
    })
    marketNotice.value = 'marketCreated'
    newMarketSymbol.value = ''
    newMarketBase.value = ''
    newMarketTick.value = ''
    newMarketLot.value = ''
    newMarketMinNotional.value = ''
    await load()
  } catch (e) {
    marketNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}
const audit = ref<{ action: string; actor_uid: string; resource: string; created_at: string }[]>([])
const strategyOverview = ref<Record<string, unknown> | null>(null)
const announcements = ref<{ id: string; slug: string; status: string; category?: string; titles?: Record<string, string>; updated_at?: string }[]>([])
const emailHealth = ref<Record<string, unknown> | null>(null)
const surveillance = ref<Record<string, Record<string, unknown>[]>>({ orders: [], trades: [], deposits: [], assets: [] })
const gates = ref<{ decision: string; blocked_count: number; gates: { gate: { id: string; title: string }; status: string }[] } | null>(null)
const roles = ref<{ role: string; realm: string; builtin?: boolean; permissions: string[]; created_by?: string }[]>([])
const roleVocab = ref<string[]>([])
const newRoleName = ref('')
const newRolePerms = ref<string[]>([])
const newRoleReason = ref('')
const roleNotice = ref('')
const editingRole = ref('')
const editRolePerms = ref<string[]>([])
const assignUid = ref('')
const assignRolesText = ref('')
const assignReason = ref('')
const assignNotice = ref('')
const userLedger = ref<{ journals: Record<string, unknown>[]; transfers: Record<string, unknown>[] } | null>(null)
const ledgerView = ref<'journals' | 'transfers'>('journals')

async function createRole() {
  roleNotice.value = ''
  try {
    await api('/staff/v1/admin/roles', {
      method: 'POST',
      body: JSON.stringify({ name: newRoleName.value, permissions: newRolePerms.value, reason: newRoleReason.value }),
    })
    roleNotice.value = 'roleCreated'
    newRoleName.value = ''
    newRolePerms.value = []
    newRoleReason.value = ''
    await load()
  } catch (e) {
    roleNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}
async function updateRole(name: string) {
  roleNotice.value = ''
  try {
    await api(`/staff/v1/admin/roles/${encodeURIComponent(name)}`, {
      method: 'PATCH',
      body: JSON.stringify({ permissions: editRolePerms.value, reason: newRoleReason.value || 'role permission update' }),
    })
    roleNotice.value = 'roleUpdated'
    editingRole.value = ''
    await load()
  } catch (e) {
    roleNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}
async function deleteRole(name: string) {
  roleNotice.value = ''
  try {
    await api(`/staff/v1/admin/roles/${encodeURIComponent(name)}`, { method: 'DELETE' })
    roleNotice.value = 'roleDeleted'
    await load()
  } catch (e) {
    roleNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}
function startEditRole(r: { role: string; permissions: string[] }) {
  editingRole.value = r.role
  editRolePerms.value = [...r.permissions]
}
async function assignRoles(uid: string) {
  assignNotice.value = ''
  try {
    await api(`/staff/v1/admin/staff/${encodeURIComponent(uid)}/roles`, {
      method: 'POST',
      body: JSON.stringify({
        roles: assignRolesText.value.split(',').map((x) => x.trim()).filter(Boolean),
        reason: assignReason.value,
      }),
    })
    assignNotice.value = 'roleAssigned'
    assignUid.value = ''
    await load()
  } catch (e) {
    assignNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}
async function openUserLedger(uid: string, view: 'journals' | 'transfers') {
  try {
    ledgerView.value = view
    userLedger.value = await api(`/staff/v1/admin/users/${encodeURIComponent(uid)}/ledger`)
  } catch (e) { fail(e) }
}
const mmProgrammes = ref<Record<string, unknown>[]>([])
const userDetail = ref<Record<string, unknown> | null>(null)
const adjustments = ref<Record<string, unknown>[]>([])
const selectedAdjustment = ref<Record<string, unknown> | null>(null)
const survDetail = ref<Record<string, unknown> | null>(null)
const userStatus = ref('')
const auditActor = ref('')
const auditAction = ref('')
const auditDate = ref('')
const survUid = ref('')
const survSymbol = ref('')
// V20: client-side audit + surveillance filters.
const visibleAudit = computed(() =>
  audit.value.filter((e) =>
    (!auditActor.value || e.actor_uid.toLowerCase().includes(auditActor.value.toLowerCase())) &&
    (!auditAction.value || e.action.toLowerCase().includes(auditAction.value.toLowerCase())) &&
    (!auditDate.value || String(e.created_at).slice(0, 10) === auditDate.value)),
)
const visibleSurv = computed(() => {
  const list = surveillance.value[tab.value] ?? []
  return list.filter((r) => {
    const uid = String(r.owner_uid ?? r.buyer_uid ?? r.seller_uid ?? '')
    const sym = String(r.symbol ?? r.asset_id ?? '')
    if (survUid.value && !uid.toLowerCase().includes(survUid.value.toLowerCase())) return false
    if (survSymbol.value && !sym.toLowerCase().includes(survSymbol.value.toLowerCase())) return false
    return true
  })
})
const userStatuses = computed(() => [...new Set(customers.value.map((u) => u.status))])
async function openUser(uid: string) {
  userLedger.value = null
  try { userDetail.value = await api(`/staff/v1/admin/users/${uid}`) } catch (e) { fail(e) }
}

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

const pill = (st: string) =>
  ['active', 'published', 'enabled_sandbox', 'ok', 'completed'].includes(st) ? 'vx-status ok'
  : ['disabled', 'draft', 'pending_verification', 'halted'].includes(st) ? 'vx-status warn' : 'vx-status'
const maskEmail = (e: string) => {
  const [a, b] = e.split('@')
  return b ? `${(a ?? '').slice(0, 2)}•••@${b}` : e
}
function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    overview.value = await api('/staff/v1/admin/overview')
    const u = await api<{ customers: typeof customers.value }>(
      `/staff/v1/admin/users?search=${encodeURIComponent(search.value)}${userStatus.value ? `&status=${encodeURIComponent(userStatus.value)}` : ''}`,
    )
    customers.value = u.customers
    try {
      const st = await api<{ staff: typeof staffList.value }>('/staff/v1/admin/staff')
      staffList.value = st.staff
    } catch { staffList.value = [] }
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
    try {
      const r = await api<{ roles: typeof roles.value; permissions?: string[] }>('/staff/v1/admin/roles')
      roles.value = r.roles
      roleVocab.value = r.permissions ?? []
    } catch { roles.value = [] }
    try {
      const mm = await api<{ programmes: Record<string, unknown>[] }>('/staff/v1/admin/market-maker/programmes')
      mmProgrammes.value = mm.programmes ?? []
    } catch { mmProgrammes.value = [] }
    try {
      const adj = await api<{ adjustments: Record<string, unknown>[] }>(
        '/staff/v1/admin/finance/adjustments')
      adjustments.value = adj.adjustments ?? []
    } catch { adjustments.value = [] }
    for (const [tabId, path, key] of [
      ['orders', '/staff/v1/admin/orders', 'orders'],
      ['trades', '/staff/v1/admin/trades', 'trades'],
      ['deposits', '/staff/v1/admin/deposits', 'deposits'],
      ['assets', '/staff/v1/admin/assets', 'network_assets'],
    ] as const) {
      try {
        const res = await api<Record<string, unknown>>(path)
        surveillance.value[tabId] = Array.isArray(res[key]) ? res[key] as Record<string, unknown>[] : []
      } catch { surveillance.value[tabId] = [] }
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
          <div class="mb-3 flex flex-wrap gap-2">
            <a class="vx-btn vx-btn-accent" href="/admin/?coverage=incidents">{{ props.t.incidents }}</a>
            <a class="vx-btn" href="#finance">{{ props.t.reconciliation }}</a>
          </div>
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
      <div class="vx-tablecard">
        <h3>{{ props.t.users }}</h3>
        <div class="vx-filters">
          <label>UID / {{ props.t.email }}<input v-model="search" :placeholder="props.t.lookup" /></label>
          <label>{{ props.t.status }}
            <select v-model="userStatus"><option value="">{{ props.t.status }}</option>
              <option v-for="st in userStatuses" :key="st" :value="st">{{ st }}</option></select>
          </label>
          <button class="vx-btn vx-btn-accent" @click="load">{{ props.t.search }}</button>
        </div>
        <table>
          <thead><tr><th>UID</th><th>{{ props.t.email }}</th><th>{{ props.t.verification }}</th><th>{{ props.t.created }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="u in customers" :key="u.uid">
              <td class="font-mono">{{ u.uid }}</td><td>{{ maskEmail(u.email) }}</td>
              <td><span :class="u.email_verified ? 'vx-status ok' : 'vx-status warn'">{{ u.email_verified ? props.t.verifyEmail : props.t.unverified }}</span></td>
              <td>{{ String(u.created_at ?? '—').slice(0, 10) }}</td>
              <td><span :class="pill(u.status)">{{ u.status }}</span></td>
              <td><button type="button" class="vx-pillbtn" @click="openUser(u.uid)">{{ props.t.viewDetail }}</button></td>
            </tr>
            <tr v-if="customers.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ customers.length }}</span><span>1 / 1</span></p>
      </div>
      <div v-if="userDetail" class="vx-split2">
        <div class="vx-formcard">
          <h3>{{ props.t.customerDetail }}</h3>
          <div class="vx-kv">
            <div v-for="[k, v] in Object.entries(userDetail)" :key="k">
              <small>{{ k }}</small><b class="font-mono">{{ typeof v === 'object' ? JSON.stringify(v).slice(0, 120) : String(v) }}</b>
            </div>
          </div>
          <p class="mt-3 flex flex-wrap gap-2">
            <button type="button" class="vx-btn" @click="openUserLedger((userDetail.customer as Record<string, unknown>)?.uid as string ?? (userDetail as Record<string, unknown>).uid as string, 'journals')">{{ props.t.viewLedger }}</button>
            <button type="button" class="vx-btn" @click="openUserLedger((userDetail.customer as Record<string, unknown>)?.uid as string ?? (userDetail as Record<string, unknown>).uid as string, 'transfers')">{{ props.t.viewTransfers }}</button>
          </p>
        </div>
        <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
          <p class="text-subdued">{{ props.t.restrictedEvidence }} · {{ props.t.foundationNotice }}</p></div>
      </div>
      <div v-if="userLedger" class="vx-tablecard">
        <h3>{{ ledgerView === 'journals' ? props.t.ledgerEntries : props.t.viewTransfers }}</h3>
        <table><thead><tr><th>ID</th><th>{{ props.t.action }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.created }}</th></tr></thead>
        <tbody>
          <tr v-for="(j, i) in (ledgerView === 'journals' ? userLedger.journals : userLedger.transfers)" :key="String(j.id ?? i)">
            <td class="font-mono">{{ String(j.id ?? '—').slice(0, 12) }}</td>
            <td>{{ j.operation ?? '—' }}</td>
            <td class="font-mono">{{ JSON.stringify(j.totals ?? j.lines ?? '—').slice(0, 80) }}</td>
            <td>{{ String(j.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
          </tr>
          <tr v-if="(ledgerView === 'journals' ? userLedger.journals : userLedger.transfers).length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody></table>
      </div>
    </div>

    <div v-else-if="tab === 'roles'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.rolesPermissions }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.roleName }}<input v-model="newRoleName" placeholder="risk_analyst" /></label>
          <label>{{ props.t.roleReason }}<input v-model="newRoleReason" :placeholder="props.t.roleReason" /></label>
          <button type="button" class="vx-btn vx-btn-dark" @click="createRole">{{ props.t.createRole }}</button>
        </div>
        <p class="text-subdued" style="margin:0 18px 8px">{{ props.t.customRoleNote }}</p>
        <div class="flex flex-wrap gap-2 px-[18px] pb-3">
          <label v-for="p in roleVocab" :key="p" class="flex items-center gap-1 text-xs">
            <input type="checkbox" :value="p" v-model="newRolePerms" /> <span class="font-mono">{{ p }}</span>
          </label>
        </div>
        <p v-if="roleNotice" class="vx-noticebox">{{ ['roleCreated', 'roleUpdated', 'roleDeleted'].includes(roleNotice) ? props.t[roleNotice] : roleNotice }}</p>
        <table>
          <thead><tr><th>{{ props.t.subject }}</th><th>{{ props.t.category }}</th><th>{{ props.t.scopes }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <template v-for="r in roles" :key="r.role">
              <tr><td><b>{{ r.role }}</b><br /><small>{{ r.builtin ? props.t.builtInRole : props.t.customRole }}</small></td><td>{{ r.realm }}</td>
                <td>{{ r.permissions.join(', ') || '—' }}</td>
                <td>
                  <template v-if="!r.builtin">
                    <button type="button" class="vx-pillbtn" @click="startEditRole(r)">{{ props.t.editRole }}</button>
                    <button type="button" class="vx-pillbtn" @click="deleteRole(r.role)">{{ props.t.deleteRole }}</button>
                  </template>
                  <span v-else class="text-subdued">—</span>
                </td></tr>
              <tr v-if="editingRole === r.role">
                <td colspan="4">
                  <div class="flex flex-wrap gap-2">
                    <label v-for="p in roleVocab" :key="p" class="flex items-center gap-1 text-xs">
                      <input type="checkbox" :value="p" v-model="editRolePerms" /> <span class="font-mono">{{ p }}</span>
                    </label>
                  </div>
                  <p class="mt-2 flex gap-2">
                    <button type="button" class="vx-btn vx-btn-accent" @click="updateRole(r.role)">{{ props.t.saveProfile }}</button>
                    <button type="button" class="vx-btn" @click="editingRole = ''">{{ props.t.cancel ?? 'Cancel' }}</button>
                  </p>
                </td>
              </tr>
            </template>
            <tr v-if="roles.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ roles.length }}</span><span>1 / 1</span></p>
      </div>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.foundationNotice }}</p></div>
    </div>

    <div v-else-if="tab === 'marketMaker'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.marketMakerControls }}</h3>
        <table>
          <thead><tr><th>ID</th><th>{{ props.t.pair }}</th><th>{{ props.t.status }}</th></tr></thead>
          <tbody>
            <tr v-for="(r, i) in mmProgrammes" :key="String(r.id ?? i)">
              <td class="font-mono">{{ String(r.id ?? '—').slice(0, 12) }}</td>
              <td>{{ r.symbol ?? r.market ?? '—' }}</td>
              <td><span class="vx-status warn">{{ r.status ?? r.state ?? props.t.strategiesDisabled }}</span></td>
            </tr>
            <tr v-if="mmProgrammes.length === 0"><td colspan="3" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ mmProgrammes.length }}</span><span>1 / 1</span></p>
      </div>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.strategiesDisabled }} · {{ props.t.gatesBlocked }}</p></div>
    </div>

    <div v-else-if="tab === 'markets'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.markets }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.marketSymbol }}<input v-model="newMarketSymbol" placeholder="BNBUSDT" /></label>
          <label>{{ props.t.baseAsset }}<input v-model="newMarketBase" placeholder="BNB" /></label>
          <label>{{ props.t.tickAtomic }}<input v-model="newMarketTick" placeholder="10000000000000000" /></label>
          <label>{{ props.t.lotAtomic }}<input v-model="newMarketLot" placeholder="1000000000000000" /></label>
          <label>{{ props.t.minNotionalAtomic }}<input v-model="newMarketMinNotional" placeholder="10000000000000000000" /></label>
          <button type="button" class="vx-btn vx-btn-dark" @click="createMarket">{{ props.t.createMarket }}</button>
        </div>
        <p v-if="marketNotice" class="vx-noticebox">{{ marketNotice === 'marketCreated' ? props.t.marketCreated : marketNotice }}</p>
        <table>
          <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.tickSize }}</th><th>{{ props.t.lotSize }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th></tr></thead>
          <tbody>
            <tr v-for="m in markets" :key="m.symbol">
              <td><b>{{ m.display }}</b></td><td class="font-mono">{{ m.tick_atomic ?? '—' }}</td>
              <td class="font-mono">{{ m.lot_atomic ?? '—' }}</td><td class="font-mono">{{ m.min_notional_atomic ?? '—' }}</td>
              <td><span :class="pill(m.status)">{{ m.status }}</span></td>
            </tr>
            <tr v-if="markets.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ markets.length }}</span><span>1 / 1</span></p>
      </div>
    </div>

    <div v-else-if="tab === 'staff'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.staffAccounts }}</h3>
        <table>
          <thead><tr><th>UID</th><th>{{ props.t.email }}</th><th>{{ props.t.scopes }}</th><th>MFA</th><th>{{ props.t.status }}</th></tr></thead>
          <tbody>
            <tr v-for="a in staffList" :key="a.uid">
              <td class="font-mono">{{ a.uid.slice(0, 12) }}</td>
              <td>{{ maskEmail(a.email) }}</td><td>{{ (a.roles ?? []).join(', ') || '—' }}</td>
              <td><span :class="a.mfa_enabled ? 'vx-status ok' : 'vx-status warn'">{{ a.mfa_enabled ? 'MFA' : '—' }}</span></td>
              <td><span :class="pill(a.status)">{{ a.status }}</span></td>
            </tr>
            <tr v-if="staffList.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ staffList.length }}</span><span>1 / 1</span></p>
        <div class="vx-filters">
          <label>UID<input v-model="assignUid" placeholder="vx_…" /></label>
          <label>{{ props.t.assignRoles }}<input v-model="assignRolesText" placeholder="risk_analyst, auditor" /></label>
          <label>{{ props.t.roleReason }}<input v-model="assignReason" :placeholder="props.t.roleReason" /></label>
          <button type="button" class="vx-btn vx-btn-dark" @click="assignRoles(assignUid)">{{ props.t.assignRoles }}</button>
        </div>
        <p v-if="assignNotice" class="vx-noticebox">{{ assignNotice === 'roleAssigned' ? props.t.roleAssigned : assignNotice }}</p>
      </div>
    </div>

    <div v-else-if="tab === 'strategies'" class="mt-4 text-sm">
      <div v-for="sec in [
        { title: props.t.copyOperations, rows: [['copy_leaders_approved', strategyOverview?.copy_leaders_approved], ['copy_leaders_pending', strategyOverview?.copy_leaders_pending], ['copy_subscriptions_active', strategyOverview?.copy_subscriptions_active]] },
        { title: props.t.dcaOperations, rows: [['dca_plans_active', strategyOverview?.dca_plans_active]] },
        { title: props.t.strategyRuns, rows: [['copy_executions', strategyOverview?.copy_executions], ['dca_runs', strategyOverview?.dca_runs]] },
      ]" :key="sec.title" class="vx-tablecard">
        <h3>{{ sec.title }}</h3>
        <table><tbody>
          <tr v-for="r in sec.rows" :key="String(r[0])"><td>{{ r[0] }}</td><td><span class="vx-status warn">{{ r[1] ?? 0 }}</span></td></tr>
        </tbody></table>
        <p class="vx-rowcount"><span>{{ sec.rows.length }}</span><span>1 / 1</span></p>
      </div>
      <p v-if="!strategyOverview" class="text-subdued">{{ props.t.strategiesDisabled }}</p>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.strategiesDisabled }} · {{ props.t.gatesBlocked }}</p></div>
    </div>

    <div v-else-if="['orders', 'trades', 'deposits', 'assets'].includes(tab)" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ tab === 'orders' ? props.t.orderSurveillance : tab === 'trades' ? props.t.tradeSurveillance : tab === 'deposits' ? props.t.depositOperations : props.t.assetsNetworks }}</h3>
        <div class="vx-filters">
          <label>UID<input v-model="survUid" placeholder="uid" /></label>
          <label>{{ props.t.pair }} / {{ props.t.asset }}<input v-model="survSymbol" :placeholder="props.t.pair" /></label>
        </div>
        <table>
          <thead><tr><th>ID</th><th>UID</th><th>{{ props.t.pair }} / {{ props.t.asset }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="(r, i) in visibleSurv" :key="String(r.id ?? i)">
              <td class="font-mono">{{ String(r.id ?? r.asset_id ?? '—').slice(0, 12) }}</td>
              <td class="font-mono">{{ String(r.owner_uid ?? r.buyer_uid ?? r.seller_uid ?? '—').slice(0, 12) }}</td>
              <td>{{ r.symbol ?? r.asset_id ?? r.network ?? '—' }}</td>
              <td>{{ r.amount_atomic != null ? formatAssetAtomic(r.amount_atomic, r.asset_id) : r.quantity_atomic ?? r.price_atomic ?? '—' }}</td>
              <td><span :class="pill(String(r.status ?? r.deposit_status ?? 'disabled'))">{{ r.status ?? r.deposit_status ?? '—' }}</span></td>
              <td><button type="button" class="vx-pillbtn" @click="survDetail = r">{{ props.t.viewDetail }}</button></td>
            </tr>
            <tr v-if="visibleSurv.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ visibleSurv.length }}</span><span>1 / 1</span></p>
      </div>
      <div v-if="survDetail" class="vx-formcard">
        <h3>{{ props.t.orderDetail }}</h3>
        <div class="vx-kv">
          <div v-for="[k, v] in Object.entries(survDetail)" :key="k">
            <small>{{ k }}</small><b class="font-mono">{{ typeof v === 'object' ? JSON.stringify(v) : String(v) }}</b>
          </div>
        </div>
      </div>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.foundationNotice }}</p></div>
    </div>

    <div v-else-if="tab === 'adjustments'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.adjustmentRequests }}</h3>
        <table><thead><tr><th>ID</th><th>{{ props.t.asset }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.created }}</th></tr></thead>
        <tbody>
          <tr v-for="(r, i) in adjustments" :key="String(r.id ?? i)" class="cursor-pointer" @click="selectedAdjustment = r">
            <td class="font-mono">{{ String(r.id ?? '—').slice(0, 12) }}</td>
            <td>{{ r.asset_id ?? '—' }}</td>
            <td>{{ r.direction }} {{ formatAssetAtomic(r.amount_atomic, r.asset_id) }}</td>
            <td><span class="vx-status warn">{{ r.status ?? '—' }}</span></td>
            <td>{{ String(r.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
          </tr>
          <tr v-if="adjustments.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody></table>
        <p class="vx-rowcount"><span>{{ adjustments.length }}</span><span>1 / 1</span></p>
      </div>
      <div class="vx-split2">
        <div class="vx-formcard"><h3>{{ props.t.approvalDetail }}</h3>
          <div v-if="selectedAdjustment" class="vx-kv">
            <div v-for="[k, v] in Object.entries(selectedAdjustment)" :key="k">
              <small>{{ k }}</small><b class="font-mono">{{ typeof v === 'object' ? JSON.stringify(v) : String(v) }}</b>
            </div>
          </div>
          <p v-else class="text-subdued">{{ props.t.noResults }}</p></div>
        <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
          <p class="text-subdued">{{ props.t.foundationNotice }}</p></div>
      </div>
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
      <div class="vx-tablecard">
        <h3>{{ props.t.auditTrail }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.actor }}<input v-model="auditActor" :placeholder="props.t.actor" /></label>
          <label>{{ props.t.action }}<input v-model="auditAction" :placeholder="props.t.action" /></label>
          <label>{{ props.t.date }}<input v-model="auditDate" type="date" /></label>
        </div>
        <table>
          <thead><tr><th>{{ props.t.actor }}</th><th>{{ props.t.action }}</th><th>{{ props.t.target }}</th><th>{{ props.t.updated }}</th></tr></thead>
          <tbody>
            <tr v-for="(e, i) in visibleAudit" :key="i">
              <td class="font-mono">{{ e.actor_uid }}</td><td>{{ e.action }}</td>
              <td class="font-mono">{{ e.resource }}</td><td>{{ String(e.created_at).slice(0, 16).replace('T', ' ') }}</td>
            </tr>
            <tr v-if="visibleAudit.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ visibleAudit.length }}</span><span>1 / 1</span></p>
      </div>
    </div>

    <div v-else-if="tab === 'email'" class="mt-4 text-sm">
      <template v-if="emailHealth">
        <div class="vx-metrics">
          <div class="vx-metric"><small>{{ props.t.emailDelivery }}</small>
            <strong>{{ emailHealth.state }}</strong>
            <span class="sub">{{ emailHealth.configured ? props.t.activeReferrals : props.t.emailDeliveryUnavailable }}</span></div>
          <div v-for="(n, k) in (emailHealth.counts as Record<string, number> ?? {})" :key="k" class="vx-metric">
            <small>{{ k }}</small><strong>{{ n }}</strong><span class="sub">{{ props.t.emailDelivery }}</span>
          </div>
        </div>
        <div class="vx-tablecard mt-4">
          <h3>{{ props.t.emailDelivery }}</h3>
          <table>
            <thead><tr><th>{{ props.t.email }}</th><th>{{ props.t.category }}</th><th>{{ props.t.status }}</th><th>{{ props.t.updated }}</th></tr></thead>
            <tbody>
              <tr v-for="(r, i) in ((emailHealth.recent as Record<string, unknown>[] | undefined) ?? [])" :key="i">
                <td>{{ r.masked_recipient ?? '—' }}</td><td>{{ r.kind ?? '—' }}</td>
                <td><span :class="pill(String(r.status ?? ''))">{{ r.status ?? '—' }}</span></td>
                <td>{{ String(r.updated_at ?? r.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
              </tr>
              <tr v-if="!((emailHealth.recent as unknown[] | undefined)?.length)"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
      </template>
      <p v-else class="text-subdued">{{ props.t.emailDeliveryUnavailable }}</p>
    </div>

    <div v-else class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.announcements }}</h3>
        <table>
          <thead><tr><th>{{ props.t.subject }}</th><th>Slug</th><th>{{ props.t.category }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th></tr></thead>
          <tbody>
            <tr v-for="a in announcements" :key="a.id">
              <td>{{ a.titles?.en ?? a.slug }}</td><td class="font-mono">{{ a.slug }}</td>
              <td>{{ a.category ?? '—' }}</td>
              <td>{{ String(a.updated_at ?? '—').slice(0, 10) }}</td>
              <td><span :class="pill(a.status)">{{ a.status }}</span></td>
            </tr>
            <tr v-if="announcements.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ announcements.length }}</span><span>1 / 1</span></p>
      </div>
    </div>
  </section>
</template>
