<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import NavIcon from './NavIcon.vue'
import { formatAssetAtomic, formatAtomic } from './format'
import walletArt from './assets/wallet.svg'
import identityArt from './assets/identity.svg'

// Coverage tranche 1 panel: dedicated detail views, help/KB, incidents,
// blacklist, verification records, transfers, closure, attachments,
// SLA/profile and admin journals/reports/monitoring/webhooks/custody/
// gas/policies. Gas has its own endpoint (native-network rows with
// policy thresholds/top-ups; balances unknown, top-ups unavailable
// without deployed custody). Honest empty/disabled states; KYC
// undecided and malware scan unavailable are shown, never hidden.
const props = defineProps<{ t: Record<string, string>; workspace: 'trader' | 'admin' | 'support' }>()

const tabsByWorkspace: Record<string, { id: string; key: string }[]> = {
  trader: [
    { id: 'details', key: 'openOrders' },
    { id: 'help', key: 'helpCenter' },
    { id: 'transfers', key: 'transfers' },
    { id: 'verification', key: 'verification' },
    { id: 'closure', key: 'accountClosure' },
    { id: 'rewards', key: 'rewards' },
    { id: 'attachments', key: 'attachments' },
  ],
  admin: [
    { id: 'knowledge', key: 'knowledgeBase' },
    { id: 'incidents', key: 'incidents' },
    { id: 'blacklist', key: 'blacklist' },
    { id: 'verification', key: 'verificationQueue' },
    { id: 'journals', key: 'journals' },
    { id: 'reports', key: 'reports' },
    { id: 'monitoring', key: 'monitoring' },
    { id: 'webhooks', key: 'webhooks' },
    { id: 'custody', key: 'custodyIntegration' },
    { id: 'gas', key: 'gasStation' },
    { id: 'fees', key: 'feeSchedules' },
    { id: 'policies', key: 'policies' },
  ],
  support: [
    { id: 'knowledge', key: 'knowledgeBase' },
    { id: 'sla', key: 'sla' },
    { id: 'profile', key: 'csProfile' },
    { id: 'attachments', key: 'attachments' },
  ],
}
const tabs = computed(() => tabsByWorkspace[props.workspace] ?? [])
const wantedCoverage = new URLSearchParams(location.search).get('coverage')
const tab = ref(tabs.value.some((item) => item.id === wantedCoverage)
  ? (wantedCoverage as string) : (tabs.value[0]?.id ?? 'details'))
const error = ref('')
const notice = ref('')
const data = ref<Record<string, unknown> | null>(null)
const detail = ref<Record<string, unknown> | null>(null)
const title = ref('')
const body = ref('')
const slug = ref('')
const kbCategory = ref('general')
const subject = ref('')
const reason = ref('')
const toUid = ref('')
const amount = ref('')
const asset = ref('USDT')
const ticketId = ref('')
const closureConfirm = ref('')
const closureReason = ref('')
const blacklistNetwork = ref('')
const transferPreview = ref<Record<string, unknown> | null>(null)
const gasNetwork = ref('ethereum')
const gasKind = ref('threshold')
const gasAmount = ref('')
const gasReason = ref('')
const docType = ref('')
const docRef = ref('')
const fileInput = ref<HTMLInputElement | null>(null)
const webhookQuery = ref('')
const webhookStatus = ref('')
// V20: knowledge + journals search, reports type, detail fetchers,
// rewards date filter.
const knowledgeQuery = ref('')
const journalQuery = ref('')
const reportType = ref('operations')
const detailSubId = ref('')
const detailDcaId = ref('')
const rewardFrom = ref('')
const rewardTo = ref('')
const feePolicies = ref<Record<string, unknown>[]>([])
const inboxRows = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.inbox) ? (data.value.inbox as Record<string, unknown>[]) : [])
const quarantineRows = computed(() => inboxRows.value.filter((r) => r.status === 'quarantined'))
function fmtMedianSeconds(v: unknown): string {
  if (v == null) return '—'
  const secs = Number(v)
  return secs >= 3600 ? `${(secs / 3600).toFixed(1)}h` : secs >= 60 ? `${(secs / 60).toFixed(1)}m` : `${secs}s`
}
function journalTotals(row: Record<string, unknown>, side: 'debit_atomic' | 'credit_atomic'): string {
  const totals = Array.isArray(row.totals) ? (row.totals as Record<string, unknown>[]) : []
  if (!totals.length) return '—'
  return totals.map((t) => `${formatAtomic(t[side], Number(t.decimals ?? 0))} ${t.asset_id}`).join(' · ')
}

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

const endpoints: Record<string, string> = {
  'trader:details': '/api/v1/account/open-orders',
  'trader:help': '/api/v1/public/help',
  'trader:transfers': '/api/v1/account/transfers',
  'trader:verification': '/api/v1/account/verification',
  'trader:closure': '/api/v1/account/closure',
  'trader:rewards': '/api/v1/referral/dashboard',
  'admin:knowledge': '/staff/v1/admin/content/knowledge',
  'admin:incidents': '/staff/v1/admin/incidents',
  'admin:blacklist': '/staff/v1/admin/blacklist',
  'admin:verification': '/staff/v1/admin/verification-queue',
  'admin:journals': '/staff/v1/admin/finance/journals',
  'admin:reports': '/staff/v1/admin/reports?type=operations',
  'admin:monitoring': '/staff/v1/admin/monitoring',
  'admin:webhooks': '/staff/v1/admin/webhooks',
  'admin:custody': '/staff/v1/admin/custody-health',
  'admin:gas': '/staff/v1/admin/gas',
  'admin:fees': '/api/v1/public/fees',
  'admin:policies': '/staff/v1/admin/policies',
  'support:knowledge': '/staff/v1/cs/knowledge',
  'support:sla': '/staff/v1/cs/sla',
  'support:profile': '/staff/v1/cs/profile',
}

async function load() {
  error.value = ''
  detail.value = null
  let path = endpoints[`${props.workspace}:${tab.value}`]
  // V20: reports type selector — the endpoint takes ?type=.
  if (tab.value === 'reports' && props.workspace === 'admin') {
    path = `/staff/v1/admin/reports?type=${reportType.value}`
  }
  if (!path) {
    data.value = null
    return
  }
  try {
    data.value = await api<Record<string, unknown>>(path)
    if (tab.value === 'fees' && props.workspace === 'admin') {
      try {
        const f = await api<{ fee_policies: Record<string, unknown>[] }>(
          '/staff/v1/admin/finance/fee-policies')
        feePolicies.value = f.fee_policies ?? []
      } catch { feePolicies.value = [] }
    }
  } catch (e) {
    data.value = null
    fail(e)
  }
}

async function select(id: string) {
  tab.value = id
  await load()
}

async function showDetail(path: string) {
  try {
    detail.value = await api<Record<string, unknown>>(path)
  } catch (e) {
    fail(e)
  }
}

const rows = computed<Record<string, unknown>[]>(() => {
  if (!data.value) return []
  for (const key of ['custody_events', 'orders', 'articles', 'incidents', 'blacklist', 'cases', 'journals', 'policies', 'sent', 'received', 'referrals', 'trading_fees', 'networks', 'markets']) {
    const v = data.value[key]
    if (Array.isArray(v)) return v as Record<string, unknown>[]
  }
  return []
})

const breaches = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.breaches) ? (data.value.breaches as Record<string, unknown>[]) : [])

// V21: SLA breach drilldown — breaching tickets with full ticket + SLA fields.
const alerts = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.alerts) ? (data.value.alerts as Record<string, unknown>[]) : [])
async function acknowledgeAlert(ruleId: string) {
  error.value = ''
  try {
    await api(`/staff/v1/admin/monitoring/alerts/${encodeURIComponent(String(ruleId))}/acknowledge`, {
      method: 'POST',
      body: JSON.stringify({ note: 'acknowledged from monitoring' }),
    })
    notice.value = props.t.saved ?? ''
    await load()
  } catch (e) {
    fail(e)
  }
}
const breachDetails = ref<Record<string, unknown>[]>([])
const breachDetailsLoaded = ref(false)
const loadBreaches = async () => {
  breachDetailsLoaded.value = false
  try {
    const res = await api<{ breaches: Record<string, unknown>[] }>('/staff/v1/cs/sla/breaches')
    breachDetails.value = res.breaches
  } catch {
    breachDetails.value = []
  }
  breachDetailsLoaded.value = true
}
// V20: tab-scoped client-side filters (knowledge search, journals
// search, rewards date range). Other tabs pass through unchanged.
const visibleRows = computed(() =>
  rows.value.filter((row) => {
    if (tab.value === 'knowledge' && knowledgeQuery.value) {
      return JSON.stringify(row).toLowerCase().includes(knowledgeQuery.value.toLowerCase())
    }
    if (tab.value === 'journals' && journalQuery.value) {
      return JSON.stringify(row).toLowerCase().includes(journalQuery.value.toLowerCase())
    }
    if (tab.value === 'rewards' && (rewardFrom.value || rewardTo.value)) {
      const d = String(row.joined_at ?? row.created_at ?? '').slice(0, 10)
      if (rewardFrom.value && d < rewardFrom.value) return false
      if (rewardTo.value && d > rewardTo.value) return false
    }
    return true
  }),
)
function goPublicEvents() {
  location.hash = '#/events'
  document.getElementById('public')?.scrollIntoView({ behavior: 'smooth' })
}
const kvRows = computed(() =>
  Object.entries(data.value ?? {})
    .filter(([k]) => k !== 'activity_series' && k !== 'alerts')
    .map(([k, v]) => ({
      k, v: typeof v === 'object' ? JSON.stringify(v) : String(v),
    })))
// Monitoring time-series from the real per-day activity_series
// aggregates (stored timestamps); zero days stay zero.
interface ActivityDay { date: string; orders: number; trades: number; tickets: number; deposits: number; withdrawals: number }
const activitySeries = computed<ActivityDay[]>(() =>
  Array.isArray(data.value?.activity_series) ? (data.value.activity_series as ActivityDay[]) : [])
const monitoringChart = computed(() => {
  const rows = activitySeries.value
  if (rows.length === 0) return null
  const keys = ['orders', 'trades', 'tickets', 'deposits', 'withdrawals'] as const
  const max = Math.max(...rows.flatMap((r) => keys.map((k) => r[k])), 0)
  const W = 720
  const H = 220
  const plotW = W - 44
  const plotH = H - 34
  const step = plotW / rows.length
  const barW = Math.max(2, Math.min(7, step / 6))
  const y = (n: number) => (max > 0 ? plotH - (n / max) * (plotH - 12) : plotH)
  const classes = ['vx-series-orders', 'vx-series-trades', 'vx-series-tickets', 'vx-series-deposits', 'vx-series-withdrawals']
  return {
    W, H, plotW, plotH, max, barW,
    days: rows.map((r, i) => ({
      date: r.date.slice(5),
      labelX: i * step + step / 2,
      showLabel: i % 2 === 0 || i === rows.length - 1,
      bars: keys.map((k, j) => ({
        x: i * step + step / 2 + (j - 2) * barW - barW / 2,
        y: y(r[k]), h: plotH - y(r[k]), cls: classes[j],
      })),
    })),
  }
})
const tableTabs = ['knowledge', 'journals', 'sla', 'monitoring', 'blacklist', 'custody', 'gas', 'fees', 'incidents', 'reports', 'policies', 'details', 'webhooks']
const webhookRows = computed(() => rows.value.filter((row) =>
  (!webhookQuery.value || String(row.event_id ?? '').includes(webhookQuery.value)) &&
  (!webhookStatus.value || row.status === webhookStatus.value)))
const webhookStatuses = computed(() => [...new Set(rows.value.map((row) => String(row.status ?? '')).filter(Boolean))])
const isTableTab = computed(() => tableTabs.includes(tab.value) || (tab.value === 'verification' && props.workspace === 'admin'))
function rowLabel(row: Record<string, unknown>): string {
  return String(row.title ?? row.subject ?? row.id ?? row.symbol ?? JSON.stringify(row).slice(0, 80))
}

async function act(fn: () => Promise<void>) {
  error.value = ''
  notice.value = ''
  try {
    await fn()
    notice.value = props.t.confirm ?? ''
    await load()
  } catch (e) {
    fail(e)
  }
}

const createKB = () =>
  act(async () => {
    const path = props.workspace === 'admin' ? '/staff/v1/admin/content/knowledge' : '/staff/v1/cs/knowledge'
    await api(path, {
      method: 'POST',
      body: JSON.stringify({ title: title.value, body: body.value, locale: 'en', slug: slug.value, status: 'draft', category: kbCategory.value }),
    })
    title.value = body.value = slug.value = ''
  })

const createIncident = () =>
  act(async () => {
    await api('/staff/v1/admin/incidents', {
      method: 'POST',
      body: JSON.stringify({ title: title.value, body: body.value, severity: 'minor' }),
    })
    title.value = body.value = ''
  })

const proposeBlacklist = () =>
  act(async () => {
    await api('/staff/v1/admin/blacklist', {
      method: 'POST',
      body: JSON.stringify({ subject_type: 'email', subject: subject.value, reason: reason.value, network: blacklistNetwork.value || undefined }),
    })
    subject.value = reason.value = ''
    blacklistNetwork.value = ''
  })

const previewTransfer = () =>
  act(async () => {
    transferPreview.value = await api<Record<string, unknown>>('/api/v1/transfers/preview', {
      method: 'POST',
      body: JSON.stringify({
        to_uid: toUid.value,
        asset_id: asset.value,
        amount: amount.value,
      }),
    })
  })

const createTransfer = () =>
  act(async () => {
    await api('/api/v1/account/transfers', {
      method: 'POST',
      body: JSON.stringify({
        to_uid: toUid.value,
        asset_id: asset.value,
        amount: amount.value,
        idempotency_key: `ui-${Date.now()}`,
      }),
    })
    amount.value = ''
    transferPreview.value = null
  })

const closeAccount = () =>
  act(async () => {
    detail.value = await api<Record<string, unknown>>('/api/v1/account/closure', {
      method: 'POST',
      body: JSON.stringify({ confirm: 'CLOSE', reason: closureReason.value || undefined }),
    })
  })

// Gas policy proposal: maker-checker via the policies endpoint; the key
// is validated server-side (native network + non-negative atomic int).
const proposeGasPolicy = () =>
  act(async () => {
    const prefix = gasKind.value === 'topup' ? 'gas_topup_atomic_' : 'gas_threshold_atomic_'
    await api('/staff/v1/admin/policies', {
      method: 'POST',
      body: JSON.stringify({ key: `${prefix}${gasNetwork.value}`, value: gasAmount.value, reason: gasReason.value }),
    })
    gasAmount.value = gasReason.value = ''
  })

// Verification case submission (records only; KYC undecided by design).
const submitVerificationCase = () =>
  act(async () => {
    await api('/api/v1/account/verification/cases', {
      method: 'POST',
      body: JSON.stringify({ document_type: docType.value, reference: docRef.value }),
    })
    docType.value = docRef.value = ''
  })

async function uploadAttachment() {
  const file = fileInput.value?.files?.[0]
  if (!file || !ticketId.value) return
  error.value = ''
  try {
    const form = new FormData()
    form.append('file', file)
    const staff = props.workspace === 'support'
    const csrfName = staff ? 'velix_staff_csrf' : 'velix_csrf'
    const csrf = document.cookie
      .split(';')
      .map((p) => p.trim())
      .find((p) => p.startsWith(`${csrfName}=`))
      ?.slice(csrfName.length + 1)
    const path = staff
      ? `/staff/v1/cs/tickets/${ticketId.value}/attachments`
      : `/api/v1/support/tickets/${ticketId.value}/attachments`
    const res = await fetch(path, {
      method: 'POST',
      body: form,
      credentials: 'same-origin',
      headers: csrf ? { 'X-CSRF-Token': decodeURIComponent(csrf) } : {},
    })
    detail.value = (await res.json().catch(() => ({}))) as Record<string, unknown>
    if (!res.ok) throw new Error(String(detail.value.code ?? res.status))
    notice.value = props.t.malwareScanUnavailable ?? ''
  } catch (e) {
    fail(e)
  }
}

const retryWebhook = (row: Record<string, unknown>) =>
  act(async () => {
    if (!window.confirm(`${props.t.retry} ${row.event_id}?`)) return
    detail.value = await api<Record<string, unknown>>(
      `/staff/v1/admin/webhooks/${encodeURIComponent(String(row.event_id))}/retry`,
      { method: 'POST', body: JSON.stringify({}) })
  })
const releaseQuarantine = (row: Record<string, unknown>) =>
  act(async () => {
    const reason = window.prompt(props.t.quarantineRelease)
    if (!reason) return
    detail.value = await api<Record<string, unknown>>(
      '/staff/v1/admin/webhooks/quarantine/release',
      { method: 'POST', body: JSON.stringify({
        provider: row.provider, event_id: row.event_id,
        body_hash: row.body_hash, reason }) })
  })

onMounted(load)
</script>

<template>
  <section class="mb-10 rounded-[24px] border border-line bg-surface p-5" data-testid="coverage-panel">
    <h2 class="text-lg font-bold">{{ props.t.coverage }}</h2>
    <nav class="mt-3 flex flex-wrap gap-2" :aria-label="props.t.coverage">
      <button
        v-for="item in tabs"
        :key="item.id"
        class="rounded-full border border-line px-3 py-1 text-sm"
        :class="tab === item.id ? 'bg-accent font-semibold' : ''"
        @click="select(item.id)"
      >
        <NavIcon :name="item.id" />{{ props.t[item.key] ?? item.id }}
      </button>
      <button class="rounded-full border border-line px-3 py-1 text-sm" @click="load">
        <NavIcon name="refresh" />{{ props.t.refresh }}
      </button>
    </nav>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>
    <p v-if="tab === 'verification'" class="mt-3 text-sm text-subdued">{{ props.t.kycUndecided }}</p>
    <p v-if="tab === 'attachments'" class="mt-3 text-sm text-subdued">{{ props.t.malwareScanUnavailable }}</p>

    <div v-if="isTableTab" class="vx-tablecard mt-4 text-sm">
      <h3>{{ tab === 'incidents' ? props.t.incidentsMaintenance : tab === 'reports' ? props.t.financialReports : tab === 'policies' ? props.t.riskWithdrawalPolicies : props.t[tabs.find((x) => x.id === tab)?.key ?? ''] ?? tab }}</h3>
      <div v-if="tab === 'knowledge'" class="vx-filters">
        <label style="flex: 1">{{ props.t.search }}<input v-model="knowledgeQuery" :placeholder="props.t.search" /></label>
      </div>
      <table v-if="tab === 'knowledge'">
        <thead><tr><th>{{ props.t.subject }}</th><th>{{ props.t.category }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="String(row.id ?? i)" class="cursor-pointer" @click="detail = row">
            <td>{{ row.title ?? '—' }}</td><td>{{ (row.data as Record<string, string> | undefined)?.category ?? row.locale ?? '—' }}</td>
            <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
            <td><span :class="row.status === 'published' ? 'vx-status ok' : 'vx-status warn'">{{ row.status ?? '—' }}</span></td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="4" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <div v-if="tab === 'journals'" class="vx-filters">
        <label style="flex: 1">{{ props.t.search }}<input v-model="journalQuery" :placeholder="props.t.search" /></label>
        <a class="vx-btn" href="/staff/v1/admin/reports?type=journals&format=csv">{{ props.t.downloadCsv }}</a>
      </div>
      <table v-else-if="tab === 'journals'">
        <thead><tr><th>ID</th><th>{{ props.t.operation }}</th><th>{{ props.t.debit }}</th><th>{{ props.t.credit }}</th><th>{{ props.t.actor }}</th><th>{{ props.t.created }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="String(row.id ?? i)">
            <td class="font-mono">{{ String(row.id ?? '—').slice(0, 8) }}</td><td>{{ row.operation ?? '—' }}</td>
            <td>{{ journalTotals(row, 'debit_atomic') }}</td><td>{{ journalTotals(row, 'credit_atomic') }}</td>
            <td class="font-mono">{{ row.actor_id ?? '—' }}</td><td>{{ String(row.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="6" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <p v-else-if="tab === 'sla'" style="margin:0 18px 12px">
        <button type="button" class="vx-btn" @click="loadBreaches">{{ props.t.viewBreaches }}</button>
      </p>
      <table v-if="tab === 'sla' && breachDetailsLoaded">
        <thead><tr><th>{{ props.t.subject }}</th><th>{{ props.t.priority }}</th><th>{{ props.t.status }}</th><th>{{ props.t.slaBreaches }}</th></tr></thead>
        <tbody>
          <tr v-for="(b, i) in breachDetails" :key="i">
            <td>{{ (b.ticket as Record<string, unknown> | undefined)?.subject ?? '—' }}</td>
            <td>{{ (b.ticket as Record<string, unknown> | undefined)?.priority ?? '—' }}</td>
            <td>{{ (b.ticket as Record<string, unknown> | undefined)?.status ?? '—' }}</td>
            <td>{{ b.breached_kind }} · {{ b.age_minutes }} / {{ b.target_minutes }} min</td>
          </tr>
          <tr v-if="breachDetails.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
      <table v-else-if="tab === 'sla'">
        <thead><tr><th>{{ props.t.priority }}</th><th>{{ props.t.status }}</th><th>{{ props.t.overdue }}</th><th>{{ props.t.medianFirstResponse }}</th><th>{{ props.t.medianResolution }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in rows" :key="String(row.id ?? i)">
            <td>{{ (row.data as Record<string, string> | undefined)?.priority ?? '—' }}</td>
            <td><span class="vx-status ok">{{ row.status ?? '—' }}</span></td>
            <td>{{ breaches.filter((b) => b.priority === (row.data as Record<string, string> | undefined)?.priority).length }}</td>
            <td>{{ fmtMedianSeconds(((data?.medians_by_priority as Record<string, Record<string, unknown>> | undefined)?.[(row.data as Record<string, string> | undefined)?.priority ?? ''])?.median_first_response_seconds) }}</td>
            <td>{{ fmtMedianSeconds(((data?.medians_by_priority as Record<string, Record<string, unknown>> | undefined)?.[(row.data as Record<string, string> | undefined)?.priority ?? ''])?.median_resolution_seconds) }}</td>
          </tr>
          <tr v-if="rows.length === 0"><td colspan="5" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <table v-else-if="tab === 'blacklist'">
        <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th>{{ props.t.message }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in rows" :key="String(row.id ?? i)">
            <td class="font-mono">{{ String(row.id ?? '—').slice(0, 8) }}</td>
            <td>{{ row.subject ?? row.subject_type ?? '—' }}</td><td>{{ row.reason ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
          </tr>
          <tr v-if="rows.length === 0"><td colspan="4" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <template v-else-if="tab === 'fees'">
        <table>
          <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.maker }}</th><th>{{ props.t.taker }}</th><th>{{ props.t.scheduleVersion }}</th><th>{{ props.t.status }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in rows" :key="String(row.symbol ?? i)">
              <td><b>{{ row.symbol ?? '—' }}</b></td>
              <td>{{ row.maker_fee_bps != null ? (Number(row.maker_fee_bps) / 100).toFixed(2) + '%' : '—' }}</td>
              <td>{{ row.taker_fee_bps != null ? (Number(row.taker_fee_bps) / 100).toFixed(2) + '%' : '—' }}</td>
              <td>{{ row.fee_schedule_version ?? '—' }}</td>
              <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
            </tr>
            <tr v-if="rows.length === 0"><td colspan="5" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
          </tbody>
        </table>
        <h3>{{ props.t.networkFeePolicies }}</h3>
        <table>
          <thead><tr><th>{{ props.t.network }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.version }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.effective }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in feePolicies" :key="String(row.id ?? i)">
              <td>{{ row.network ?? '—' }}</td><td>{{ row.asset_id ?? '—' }}</td>
              <td>v{{ row.version ?? '—' }}</td>
              <td>{{ formatAssetAtomic(row.flat_atomic, row.asset_id) }} + {{ row.bps }}bps ({{ formatAssetAtomic(row.min_atomic, row.asset_id) }}–{{ formatAssetAtomic(row.max_atomic, row.asset_id) }})</td>
              <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
              <td>{{ row.status === 'approved' || row.status === 'superseded' ? String(row.decided_at ?? '—').slice(0, 16).replace('T', ' ') : '—' }}</td>
            </tr>
            <tr v-if="feePolicies.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
      </template>
      <div v-if="tab === 'custody'" class="vx-kv" style="margin: 0 18px 12px">
        <div><small>Provider</small><b>{{ data?.provider ?? '—' }}</b></div>
        <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ data?.health ?? '—' }}</span></b></div>
        <div><small>Configured</small><b>{{ String(data?.configured ?? '—') }}</b></div>
        <div><small>Events by status</small><b class="font-mono">{{ JSON.stringify(data?.custody_events_by_status ?? {}) }}</b></div>
        <div><small>Reconciliation</small><b class="font-mono">{{ JSON.stringify(data?.reconciliation ?? {}) }}</b></div>
      </div>
      <table v-else-if="tab === 'custody'">
        <thead><tr><th>{{ props.t.networkStatus }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in rows" :key="i">
            <td>{{ row.network ?? '—' }}</td><td>{{ row.asset_id ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.deposit_status ?? row.status ?? '—' }}</span></td>
          </tr>
          <tr v-if="rows.length === 0"><td colspan="3" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <table v-else-if="tab === 'gas'">
        <thead><tr><th>{{ props.t.network }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.status }}</th><th>{{ props.t.nativeBalance }}</th><th>{{ props.t.gasThreshold }}</th><th>{{ props.t.gasTopUpAmount }}</th><th>{{ props.t.gasTopUp }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in rows" :key="i">
            <td>{{ row.network ?? '—' }}</td><td>{{ row.asset_id ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.deposit_status ?? row.status ?? '—' }}</span></td>
            <td>{{ row.native_balance != null && row.native_balance !== '' ? formatAssetAtomic(row.native_balance, row.asset_id) : '—' }}</td>
            <td>{{ row.threshold_atomic != null ? formatAssetAtomic(row.threshold_atomic, row.asset_id) : '—' }}</td>
            <td>{{ row.topup_atomic != null ? formatAssetAtomic(row.topup_atomic, row.asset_id) : '—' }}</td>
            <td><span class="vx-status warn">{{ props.t.gasTopUpUnavailable }}</span></td>
          </tr>
          <tr v-if="rows.length === 0"><td colspan="7" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <div v-if="tab === 'reports' && props.workspace === 'admin'" class="vx-filters">
        <label>{{ props.t.reports }}
          <select v-model="reportType" @change="load">
            <option value="operations">operations</option>
            <option value="trial_balance">trial_balance</option>
            <option value="reconciliation">reconciliation</option>
            <option value="journals">journals</option>
          </select>
        </label>
        <a class="vx-btn" :href="`/staff/v1/admin/reports?type=${reportType}&format=csv`">{{ props.t.downloadCsv }}</a>
      </div>
      <table v-else-if="['incidents', 'reports', 'policies', 'verification', 'details'].includes(tab)">
        <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th v-if="tab === 'incidents'">{{ props.t.severity }}</th><th>{{ props.t.status }}</th><th>{{ props.t.updated }}</th><th v-if="tab === 'verification' && props.workspace === 'admin'">{{ props.t.action }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in rows" :key="String(row.id ?? i)">
            <td class="font-mono">{{ String(row.id ?? '—').slice(0, 8) }}</td>
            <td><button v-if="tab === 'details' && row.id" type="button" class="vx-pillbtn"
              @click="showDetail(`/api/v1/orders/${row.id}?symbol=${row.symbol ?? ''}`)">{{ row.symbol ?? props.t.viewDetail }}</button>
              <span v-else>{{ row.title ?? row.subject ?? row.symbol ?? row.kind ?? '—' }}</span></td>
            <td v-if="tab === 'incidents'">{{ (row.data as Record<string, unknown> | undefined)?.severity ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.status ?? row.state ?? '—' }}</span></td>
            <td>{{ String(row.updated_at ?? row.created_at ?? '—').slice(0, 10) }}</td>
            <td v-if="tab === 'verification' && props.workspace === 'admin'"><button type="button" class="vx-pillbtn" @click="detail = row">{{ props.t.viewDetail }}</button></td>
          </tr>
          <tr v-if="rows.length === 0"><td :colspan="tab === 'incidents' ? 5 : tab === 'verification' && props.workspace === 'admin' ? 5 : 4" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <template v-else-if="tab === 'webhooks'">
        <div class="vx-filters">
          <label>{{ props.t.eventId }}<input v-model="webhookQuery" :placeholder="props.t.eventId" /></label>
          <label>{{ props.t.status }}
            <select v-model="webhookStatus">
              <option value="">{{ props.t.allStatuses }}</option>
              <option v-for="s in webhookStatuses" :key="s" :value="s">{{ s }}</option>
            </select>
          </label>
          <button type="button" class="vx-pillbtn" @click="load">{{ props.t.filter }}</button>
        </div>
        <table>
          <thead><tr><th>{{ props.t.eventId }}</th><th>{{ props.t.eventType }}</th><th>{{ props.t.received }}</th><th>{{ props.t.status }}</th><th>{{ props.t.attempts }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in webhookRows" :key="String(row.event_id ?? i)">
              <td class="font-mono">{{ row.event_id ?? '—' }}</td>
              <td>{{ row.event_type ?? '—' }}</td>
              <td>{{ String(row.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
              <td><span :class="row.status === 'processed' ? 'vx-status ok' : 'vx-status warn'">{{ row.status ?? '—' }}</span></td>
              <td>{{ row.attempts ?? '—' }}</td>
              <td><button type="button" class="vx-pillbtn" @click="detail = row">{{ props.t.viewDetail }}</button>
                <button v-if="row.status === 'failed' || row.status === 'pending'" type="button" class="vx-pillbtn" @click="retryWebhook(row)">{{ props.t.retry }}</button></td>
            </tr>
            <tr v-if="webhookRows.length === 0"><td colspan="6" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
          </tbody>
        </table>
        <table v-if="quarantineRows.length">
          <thead><tr><th>{{ props.t.eventId }}</th><th>{{ props.t.status }}</th><th>{{ props.t.attempts }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in quarantineRows" :key="String(row.event_id ?? i)">
              <td class="font-mono">{{ row.provider }} · {{ row.event_id }}</td>
              <td><span class="vx-status warn">{{ row.status }}</span></td>
              <td>{{ row.attempts ?? '—' }}</td>
              <td><button type="button" class="vx-pillbtn" @click="releaseQuarantine(row)">{{ props.t.quarantineRelease }}</button></td>
            </tr>
          </tbody>
        </table>
      </template>
      <template v-else-if="tab === 'monitoring'">
        <table v-if="alerts.length">
          <thead><tr><th>{{ props.t.alerts }}</th><th>{{ props.t.severity }}</th><th>{{ props.t.status }}</th><th>{{ props.t.acknowledgedBy }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="a in alerts" :key="String(a.rule_id)">
              <td><b>{{ a.rule_id }}</b><br /><small>{{ a.detail }}</small></td>
              <td><span :class="a.severity === 'critical' ? 'vx-status warn' : 'vx-status'">{{ a.severity }}</span></td>
              <td><span :class="a.firing ? 'vx-status warn' : 'vx-status ok'">{{ a.firing ? 'firing' : 'quiet' }}</span></td>
              <td>{{ a.acknowledged_by ?? '—' }}</td>
              <td><button v-if="a.firing && !a.acknowledged_by" type="button" class="vx-pillbtn" @click="acknowledgeAlert(String(a.rule_id))">{{ props.t.acknowledge }}</button>
                <span v-else class="text-subdued">—</span></td>
            </tr>
          </tbody>
        </table>
        <svg v-if="monitoringChart" class="vx-series" viewBox="0 0 720 220" role="img" :aria-label="props.t.activityTrend">
          <g class="vx-axis">
            <line x1="0" :x2="monitoringChart.plotW" :y1="monitoringChart.plotH" :y2="monitoringChart.plotH" />
            <text :x="monitoringChart.plotW + 6" y="16">{{ monitoringChart.max }}</text>
            <text :x="monitoringChart.plotW + 6" :y="monitoringChart.plotH">{{ 0 }}</text>
          </g>
          <g v-for="d in monitoringChart.days" :key="d.date">
            <rect v-for="(b, i) in d.bars" :key="i" :x="b.x" :y="b.y" :width="monitoringChart.barW" :height="b.h" :class="b.cls" />
            <text v-if="d.showLabel" :x="d.labelX" :y="monitoringChart.plotH + 18" text-anchor="middle" class="vx-axis-text">{{ d.date }}</text>
          </g>
        </svg>
        <p class="vx-legend">
          <span><i class="vx-series-orders"></i>{{ props.t.orders }}</span>
          <span><i class="vx-series-trades"></i>{{ props.t.recentTrades }}</span>
          <span><i class="vx-series-tickets"></i>{{ props.t.tickets }}</span>
          <span><i class="vx-series-deposits"></i>{{ props.t.deposits }}</span>
          <span><i class="vx-series-withdrawals"></i>{{ props.t.withdrawalsTitle }}</span>
        </p>
        <table>
          <thead><tr><th>{{ props.t.date }}</th><th>{{ props.t.orders }}</th><th>{{ props.t.recentTrades }}</th><th>{{ props.t.tickets }}</th><th>{{ props.t.deposits }}</th><th>{{ props.t.withdrawalsTitle }}</th></tr></thead>
          <tbody>
            <tr v-for="r in activitySeries" :key="r.date">
              <td>{{ r.date }}</td><td>{{ r.orders }}</td><td>{{ r.trades }}</td>
              <td>{{ r.tickets }}</td><td>{{ r.deposits }}</td><td>{{ r.withdrawals }}</td>
            </tr>
            <tr v-if="activitySeries.length === 0"><td colspan="6" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
          </tbody>
        </table>
        <table>
          <tbody>
            <tr v-for="r in kvRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
          </tbody>
        </table>
      </template>
      <table v-else>
        <tbody>
          <tr v-for="r in kvRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
          <tr v-if="kvRows.length === 0"><td class="text-subdued">{{ props.t.signInRequired }}</td></tr>
        </tbody>
      </table>
      <p class="vx-rowcount"><span>{{ tab === 'monitoring' ? kvRows.length : tab === 'webhooks' ? webhookRows.length : visibleRows.length }}</span><span>1 / 1</span></p>
      <p v-if="['custody', 'gas', 'fees', 'incidents', 'reports', 'policies', 'verification', 'webhooks'].includes(tab)" class="text-subdued" style="margin:0 18px 16px">
        {{ props.t.operationalGuardrails }} · {{ data?.gas_station_status ?? data?.health ?? props.t.noResults }}
      </p>
    </div>

    <div class="mt-4 grid gap-4 text-sm md:grid-cols-2">
      <div>
        <ul v-if="!isTableTab" class="space-y-2">
          <li v-for="(row, i) in rows" :key="String(row.id ?? i)">
            <button
              v-if="props.workspace === 'trader' && tab === 'details' && row.id"
              class="text-start underline"
              @click="showDetail(`/api/v1/orders/${row.id}?symbol=${row.symbol ?? ''}`)"
            >
              {{ rowLabel(row) }} · {{ row.status ?? '' }}
            </button>
            <a
              v-else-if="props.workspace === 'trader' && tab === 'help' && row.id"
              class="text-start underline"
              :href="`#/help-article/${row.id}`"
            >
              {{ rowLabel(row) }} · {{ row.status ?? '' }}
            </a>
            <span v-else>{{ rowLabel(row) }} · {{ row.status ?? '' }}</span>
          </li>
        </ul>
        <p v-if="!isTableTab && rows.length === 0 && !data" class="text-subdued">{{ props.t.signInRequired }}</p>
        <p v-else-if="!isTableTab && rows.length === 0" class="text-subdued">{{ props.t.noResults }}</p>

        <div v-if="props.workspace === 'trader' && tab === 'details'" class="mt-4 flex flex-wrap gap-2">
          <button class="rounded-full border border-line px-3 py-1" @click="showDetail('/api/v1/copy/leader-dashboard')">
            {{ props.t.leadDashboard }}
          </button>
          <button class="rounded-full border border-line px-3 py-1" @click="showDetail('/api/v1/account/history/deposits?limit=1')">
            {{ props.t.depositDetail }}
          </button>
          <button class="rounded-full border border-line px-3 py-1" @click="showDetail('/api/v1/account/history/withdrawals?limit=1')">
            {{ props.t.withdrawalDetail }}
          </button>
          <label class="flex items-center gap-1 text-sm">{{ props.t.copyDetail }}
            <input v-model="detailSubId" class="rounded-[11px] border border-line px-2 py-1" placeholder="subscription id" />
            <button type="button" class="rounded-full border border-line px-3 py-1" :disabled="!detailSubId" @click="showDetail(`/api/v1/copy/subscriptions/${detailSubId}`)">{{ props.t.viewDetail }}</button>
          </label>
          <label class="flex items-center gap-1 text-sm">{{ props.t.dcaDetail }}
            <input v-model="detailDcaId" class="rounded-[11px] border border-line px-2 py-1" placeholder="plan id" />
            <button type="button" class="rounded-full border border-line px-3 py-1" :disabled="!detailDcaId" @click="showDetail(`/api/v1/dca/plans/${detailDcaId}`)">{{ props.t.viewDetail }}</button>
          </label>
        </div>

        <div v-if="tab === 'knowledge'" class="mt-4 space-y-2">
          <input v-model="title" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.subject" />
          <input v-model="slug" class="w-full rounded-[11px] border border-line px-2 py-1" placeholder="slug" />
          <textarea v-model="body" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.message" />
          <select v-model="kbCategory" class="w-full rounded-[11px] border border-line px-2 py-1">
            <option value="general">general</option>
            <option value="listing">listing</option>
            <option value="delisting">delisting</option>
            <option value="maintenance">maintenance</option>
            <option value="policy">policy</option>
          </select>
          <button class="rounded-full border border-line px-3 py-1" @click="createKB">{{ props.t.knowledgeBase }}</button>
        </div>
        <div v-if="tab === 'incidents'" class="mt-4 space-y-2">
          <input v-model="title" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.subject" />
          <textarea v-model="body" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.message" />
          <button class="rounded-full border border-line px-3 py-1" @click="createIncident">{{ props.t.incidents }}</button>
        </div>
        <div v-if="tab === 'blacklist'" class="mt-4 space-y-2">
          <input v-model="subject" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.email" />
          <input v-model="reason" class="w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.message" />
          <select v-model="blacklistNetwork" class="w-full rounded-[11px] border border-line px-2 py-1">
            <option value="">{{ props.t.blacklistNetwork }}</option>
            <option value="ethereum">ethereum</option>
            <option value="bsc">bsc</option>
            <option value="tron">tron</option>
            <option value="solana">solana</option>
            <option value="ton">ton</option>
          </select>
          <button class="rounded-full border border-line px-3 py-1" @click="proposeBlacklist">{{ props.t.blacklist }}</button>
        </div>
        <div v-if="tab === 'verification' && props.workspace === 'trader'" class="mt-4">
          <div class="vx-banner">
            <div class="vx-banner-copy">
              <span class="vx-eyebrow">VELIX / ACCOUNT</span>
              <h3>{{ props.t.verification }}<em>.</em></h3>
              <p>{{ props.t.kycUndecided }}</p>
            </div>
            <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
          </div>
          <div class="vx-tablecard">
            <h3>{{ props.t.verification }}</h3>
            <div class="vx-filters">
              <label>{{ props.t.documentType }}<input v-model="docType" :placeholder="props.t.documentType" /></label>
              <label>{{ props.t.reference }}<input v-model="docRef" :placeholder="props.t.reference" /></label>
              <button type="button" class="vx-pillbtn" @click="submitVerificationCase">{{ props.t.submitInformation }}</button>
            </div>
            <table>
              <thead><tr><th>ID</th><th>{{ props.t.requirement }}</th><th>{{ props.t.status }}</th><th>{{ props.t.updated }}</th></tr></thead>
              <tbody>
                <tr v-for="(row, i) in rows" :key="String(row.id ?? i)">
                  <td class="font-mono">{{ String(row.id ?? '—').slice(0, 8) }}</td>
                  <td>{{ (row.data as Record<string, unknown> | undefined)?.document_type ?? '—' }}</td>
                  <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
                  <td>{{ String(row.updated_at ?? row.created_at ?? '—').slice(0, 10) }}</td>
                </tr>
                <tr v-if="rows.length === 0"><td colspan="4" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
              </tbody>
            </table>
          </div>
        </div>
        <div v-if="tab === 'rewards'" class="mt-4">
          <div class="vx-banner">
            <div class="vx-banner-copy">
              <span class="vx-eyebrow">VELIX / WALLET</span>
              <h3>{{ props.t.rewards }}<em>.</em></h3>
              <p>{{ props.t.commissionDisabled }}</p>
            </div>
            <div class="vx-banner-art"><img :src="walletArt" alt="" /></div>
          </div>
          <div class="vx-tablecard">
            <h3>{{ props.t.rewards }}</h3>
            <p style="margin:0 18px 12px" class="text-sm text-subdued">
              Commission — accrued: {{ (data?.commission as Record<string, unknown> | undefined)?.accrued ?? '—' }} · paid: {{ (data?.commission as Record<string, unknown> | undefined)?.paid ?? '—' }}
            </p>
            <div class="vx-filters">
              <label>{{ props.t.dateFrom }}<input v-model="rewardFrom" type="date" /></label>
              <label>{{ props.t.dateTo }}<input v-model="rewardTo" type="date" /></label>
              <button type="button" class="vx-btn" @click="goPublicEvents">{{ props.t.viewEvents }}</button>
            </div>
            <table>
              <thead><tr><th>ID</th><th>{{ props.t.status }}</th><th>{{ props.t.updated }}</th></tr></thead>
              <tbody>
                <tr v-for="(row, i) in visibleRows" :key="String(row.id ?? i)">
                  <td class="font-mono">{{ String(row.masked_uid ?? row.id ?? '—') }}</td>
                  <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
                  <td>{{ String(row.updated_at ?? row.created_at ?? '—').slice(0, 10) }}</td>
                </tr>
                <tr v-if="visibleRows.length === 0"><td colspan="3" class="text-subdued">{{ data ? props.t.noResults : props.t.signInRequired }}</td></tr>
              </tbody>
            </table>
          </div>
        </div>
        <div v-if="tab === 'transfers'" class="mt-4">
          <div class="vx-banner">
            <div class="vx-banner-copy">
              <span class="vx-eyebrow">VELIX / WALLET</span>
              <h3>{{ props.t.moveBetweenAccounts }}<em>.</em></h3>
              <p>{{ props.t.foundationNotice }}</p>
            </div>
            <div class="vx-banner-art"><img :src="walletArt" alt="" /></div>
          </div>
          <div class="vx-tablecard">
            <h3>{{ props.t.transfers }}</h3>
            <div class="vx-filters">
              <label>{{ props.t.recipientUid }}<input v-model="toUid" placeholder="10-digit UID" inputmode="numeric" maxlength="10" /></label>
              <label>{{ props.t.asset }}<input v-model="asset" aria-label="asset" /></label>
              <label>{{ props.t.amount }}<input v-model="amount" :placeholder="props.t.amount" /></label>
              <button type="button" class="vx-btn" @click="previewTransfer">{{ props.t.previewTransfer }}</button>
              <button type="button" class="vx-btn vx-btn-dark" @click="createTransfer">{{ props.t.transfers }}</button>
            </div>
            <p v-if="transferPreview" class="vx-noticebox">{{ props.t.previewResult }}: {{ JSON.stringify(transferPreview) }}</p>
            <table>
              <thead><tr><th>ID</th><th>{{ props.t.recipientUid }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th></tr></thead>
              <tbody>
                <tr v-for="(row, i) in rows" :key="String(row.id ?? i)">
                  <td class="font-mono">{{ String(row.id ?? '—').slice(0, 8) }}</td>
                  <td>{{ row.to_uid ?? row.recipient_uid ?? '—' }}</td>
                  <td>{{ row.asset_id ?? row.asset ?? '—' }}</td>
                  <td>{{ row.amount_atomic != null ? formatAssetAtomic(row.amount_atomic, row.asset_id ?? row.asset) : row.amount ?? '—' }}</td>
                  <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
                </tr>
                <tr v-if="rows.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
              </tbody>
            </table>
          </div>
        </div>
        <div v-if="tab === 'closure'" class="mt-4">
          <div class="vx-banner">
            <div class="vx-banner-copy">
              <span class="vx-eyebrow">VELIX / ACCOUNT</span>
              <h3>{{ props.t.accountClosure }}<em>.</em></h3>
              <p>{{ props.t.foundationNotice }}</p>
            </div>
            <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
          </div>
          <div class="vx-split2">
            <div class="vx-formcard">
              <h3>{{ props.t.enterDetails }}</h3>
              <label class="grid gap-1 text-sm">{{ props.t.confirm }}
                <input v-model="closureConfirm" class="rounded-[11px] border border-line px-3 py-2" placeholder="CLOSE" autocomplete="off" />
              </label>
              <label class="grid gap-1 text-sm">{{ props.t.closureReason }}
                <input v-model="closureReason" class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.closureReason" autocomplete="off" />
              </label>
              <button class="vx-btn vx-btn-dark mt-3" :disabled="closureConfirm !== 'CLOSE'" @click="closeAccount">
                {{ props.t.accountClosure }}
              </button>
            </div>
            <div class="vx-formcard">
              <h3>{{ props.t.beforeYouSubmit }}</h3>
              <p class="text-sm text-subdued">{{ props.t.foundationNotice }}</p>
              <div v-if="data" class="vx-kv">
                <div><small>Eligible</small><b>{{ String(data.eligible ?? '—') }}</b></div>
                <div v-if="Array.isArray(data.blockers) && data.blockers.length"><small>Blockers</small><b>{{ (data.blockers as unknown[]).join(' · ') }}</b></div>
                <div v-else><small>Blockers</small><b>—</b></div>
              </div>
            </div>
          </div>
        </div>
        <div v-if="tab === 'attachments'" class="mt-4 space-y-2">
          <input v-model="ticketId" class="w-full rounded-[11px] border border-line px-2 py-1" placeholder="ticket_id" />
          <input ref="fileInput" type="file" class="w-full text-sm" />
          <button class="rounded-full border border-line px-3 py-1" @click="uploadAttachment">
            {{ props.t.attachments }}
          </button>
        </div>
        <div v-if="tab === 'gas' && props.workspace === 'admin'" class="mt-4 space-y-2">
          <div class="vx-filters">
            <label>{{ props.t.network }}
              <select v-model="gasNetwork">
                <option value="ethereum">ethereum (ETH)</option>
                <option value="bsc">bsc (BNB)</option>
                <option value="tron">tron (TRX)</option>
                <option value="solana">solana (SOL)</option>
                <option value="ton">ton (TON)</option>
              </select>
            </label>
            <label>{{ props.t.gasTopUp }}
              <select v-model="gasKind">
                <option value="threshold">{{ props.t.gasThreshold }}</option>
                <option value="topup">{{ props.t.gasTopUpAmount }}</option>
              </select>
            </label>
            <label>{{ props.t.amount }}<input v-model="gasAmount" :placeholder="props.t.amount" inputmode="numeric" /></label>
            <label>{{ props.t.reason }}<input v-model="gasReason" :placeholder="props.t.reason" /></label>
            <button type="button" class="vx-pillbtn" @click="proposeGasPolicy">{{ props.t.requestPolicyChange }}</button>
          </div>
          <p class="text-sm text-subdued">{{ props.t.gasTopUpUnavailable }}</p>
        </div>
      </div>
      <div>
        <div v-if="detail" class="vx-formcard">
          <h3>{{ tab === 'webhooks' ? props.t.webhooks : props.t.orderDetail }}</h3>
          <div class="vx-kv">
            <div v-for="[k, v] in Object.entries(detail)" :key="k">
              <small>{{ k }}</small><b class="font-mono">{{ typeof v === 'object' ? JSON.stringify(v) : String(v) }}</b>
            </div>
          </div>
          <p class="mt-2 text-subdued">{{ props.t.restrictedEvidence }} · {{ props.t.foundationNotice }}</p>
        </div>
        <pre v-else-if="data && !isTableTab" class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(data, null, 2) }}</pre>
      </div>
    </div>
  </section>
</template>
