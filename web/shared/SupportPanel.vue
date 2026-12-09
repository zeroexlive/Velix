<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, ApiFailure } from './api'
import NavIcon from './NavIcon.vue'

// Phase 7 CS workspace: ticket queue, case view with internal notes,
// redacted lookup, escalations and macros from real staff APIs.
// CS has no financial mutation surface here (API denies it too).
const props = defineProps<{ t: Record<string, string> }>()

type Tab = 'overview' | 'queue' | 'new' | 'lookup' | 'order' | 'user' | 'withdrawal' | 'strategy' | 'escalations' | 'macros' | 'deposit' | 'profile'
const tab = ref<Tab>('overview')
const tabs: { id: Tab; key: string }[] = [
  { id: 'overview', key: 'supportWorkspace' },
  { id: 'queue', key: 'ticketQueue' },
  { id: 'new', key: 'createSupportCase' },
  { id: 'order', key: 'orderInvestigation' },
  { id: 'user', key: 'customerOverview' },
  { id: 'withdrawal', key: 'withdrawalInvestigation' },
  { id: 'strategy', key: 'strategyInvestigation' },
  { id: 'lookup', key: 'lookup' },
  { id: 'escalations', key: 'escalations' },
  { id: 'macros', key: 'macros' },
  { id: 'deposit', key: 'depositInvestigation' },
  { id: 'profile', key: 'csProfile' },
]

interface Ticket { id: string; subject: string; status: string; priority: string; escalated_to?: string; category?: string; assignee_uid?: string; owner_uid?: string; created_at?: string }
interface Message { id: string; author_role: string; visibility: string; body: string; created_at?: string }

const error = ref('')
const notice = ref('')
const tickets = ref<Ticket[]>([])
const escalations = ref<Ticket[]>([])
const macros = ref<{ id: string; title: string; body: string }[]>([])
const selected = ref<Ticket | null>(null)
const messages = ref<Message[]>([])
const replyBody = ref('')
const noteBody = ref('')
const lookupQuery = ref('')
const lookupType = ref('')
const lookupReference = ref('')
const lookupNetwork = ref('')
const linkTicketId = ref('')
const createdCaseId = ref('')
const lookupResult = ref('')
const lookupRows = ref<{ k: string; v: string }[]>([])
const depositId = ref('')
const depositRows = ref<{ k: string; v: string }[]>([])
const overview = ref<Record<string, unknown>>({})
const profileRows = ref<{ k: string; v: string }[]>([])
const invId = ref('')
const invRows = ref<{ k: string; v: string }[]>([])
const orderFills = ref<Record<string, unknown>[]>([])
const fillsLoaded = ref(false)
const csLedger = ref<{ journals: Record<string, unknown>[]; transfers: Record<string, unknown>[] } | null>(null)
const csLedgerView = ref<'journals' | 'transfers'>('journals')
const newCase = ref({ owner_uid: '', subject: '', category: '', priority: 'normal', body: '' })
const queuePriority = ref('')
const queueStatus = ref('')
const escTarget = ref('admin')
const profileLocale = ref(localStorage.getItem('velix-locale') ?? 'en')
const visibleTickets = computed(() =>
  tickets.value.filter((tk) =>
    (!queuePriority.value || tk.priority === queuePriority.value) &&
    (!queueStatus.value || tk.status === queueStatus.value)),
)
const queuePriorities = computed(() => [...new Set(tickets.value.map((tk) => tk.priority))])
const queueStatuses = computed(() => [...new Set(tickets.value.map((tk) => tk.status))])
const invEndpoints: Partial<Record<Tab, (id: string) => string>> = {
  order: (id) => `/staff/v1/cs/orders/${encodeURIComponent(id)}`,
  user: (id) => `/staff/v1/cs/customers/${encodeURIComponent(id)}`,
  withdrawal: (id) => `/staff/v1/cs/withdrawals/${encodeURIComponent(id)}`,
  strategy: (id) => `/staff/v1/cs/strategies/${encodeURIComponent(id)}`,
}
async function investigate() {
  const make = invEndpoints[tab.value]
  if (!make || !invId.value) return
  error.value = ''
  orderFills.value = []
  fillsLoaded.value = false
  csLedger.value = null
  try {
    const res = await api<Record<string, unknown>>(make(invId.value))
    // Flatten one nested record (order/withdrawal/customer) so its
    // fields — including chain_tx_hash — are addressable rows.
    const flat: { k: string; v: string }[] = []
    for (const [k, v] of Object.entries(res)) {
      if (v !== null && typeof v === 'object' && !Array.isArray(v)) {
        for (const [k2, v2] of Object.entries(v as Record<string, unknown>)) {
          flat.push({ k: k2, v: typeof v2 === 'object' ? JSON.stringify(v2) : String(v2) })
        }
      } else {
        flat.push({ k, v: typeof v === 'object' ? JSON.stringify(v) : String(v) })
      }
    }
    invRows.value = flat
    if (tab.value === 'order') await loadFills()
  } catch (e) {
    // V23: a failed lookup must never leave another record's rows on
    // screen — clear every investigation detail before showing the error.
    invRows.value = []
    orderFills.value = []
    fillsLoaded.value = false
    csLedger.value = null
    fail(e)
  }
}

// V23: switching investigation tabs clears the previous tab's detail
// rows, so a stale record is never shown under a different tab.
watch(tab, () => {
  invRows.value = []
  orderFills.value = []
  fillsLoaded.value = false
  csLedger.value = null
  depositRows.value = []
  lookupRows.value = []
  lookupResult.value = ''
})
async function loadFills() {
  fillsLoaded.value = false
  try {
    const res = await api<{ fills: Record<string, unknown>[] }>(
      `/staff/v1/cs/orders/${encodeURIComponent(invId.value)}/fills`)
    orderFills.value = res.fills ?? []
  } catch {
    orderFills.value = []
  }
  fillsLoaded.value = true
}
async function openCsLedger(view: 'journals' | 'transfers') {
  error.value = ''
  try {
    csLedgerView.value = view
    csLedger.value = await api(`/staff/v1/cs/customers/${encodeURIComponent(invId.value)}/ledger`)
  } catch (e) { fail(e) }
}
async function createCase() {
  error.value = ''
  try {
    const res = await api<{ ticket: { id: string } }>('/staff/v1/cs/tickets', { method: 'POST', body: JSON.stringify(newCase.value) })
    notice.value = props.t.confirm ?? ''
    createdCaseId.value = res.ticket.id
    newCase.value = { owner_uid: '', subject: '', category: '', priority: 'normal', body: '' }
    tab.value = 'queue'
    await load()
  } catch (e) { fail(e) }
}

async function linkCreatedCase() {
  if (!createdCaseId.value || !linkTicketId.value) return
  error.value = ''
  try {
    await api(`/staff/v1/cs/tickets/${encodeURIComponent(createdCaseId.value)}/link`, {
      method: 'POST',
      body: JSON.stringify({ ticket_id: linkTicketId.value }),
    })
    notice.value = props.t.ticketLinked ?? ''
    linkTicketId.value = ''
    await load()
  } catch (e) { fail(e) }
}
const priorityCounts = computed(() => {
  const counts: Record<string, number> = {}
  for (const t of tickets.value) counts[t.priority] = (counts[t.priority] ?? 0) + 1
  return Object.entries(counts).map(([priority, n]) => ({ priority, n }))
})
async function investigateDeposit() {
  error.value = ''
  try {
    const res = await api<Record<string, unknown>>(`/staff/v1/cs/deposits/${encodeURIComponent(depositId.value)}`)
    const flat = (res.deposit as Record<string, unknown> | undefined) ?? res
    depositRows.value = Object.entries(flat).map(([k, v]) => ({ k, v: typeof v === 'object' ? JSON.stringify(v) : String(v) }))
  } catch (e) {
    depositRows.value = []
    fail(e)
  }
}

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    const q = await api<{ tickets: Ticket[] }>('/staff/v1/cs/tickets')
    tickets.value = q.tickets
    const esc = await api<{ tickets: Ticket[] }>('/staff/v1/cs/escalations')
    escalations.value = esc.tickets
    const m = await api<{ macros: typeof macros.value }>('/staff/v1/cs/macros')
    macros.value = m.macros
    overview.value = await api<Record<string, unknown>>('/staff/v1/cs/overview')
    const prof = await api<Record<string, unknown>>('/staff/v1/cs/profile')
    profileRows.value = Object.entries(prof).map(([k, v]) => ({
      k, v: typeof v === 'object' ? JSON.stringify(v) : String(v),
    }))
  } catch (e) {
    fail(e)
  }
}

async function open(ticket: Ticket) {
  error.value = ''
  try {
    const res = await api<{ ticket: Ticket; messages: Message[] }>(`/staff/v1/cs/tickets/${ticket.id}`)
    selected.value = res.ticket
    messages.value = res.messages
  } catch (e) {
    fail(e)
  }
}

async function send(kind: 'reply' | 'note') {
  if (!selected.value) return
  const body = kind === 'reply' ? replyBody.value : noteBody.value
  try {
    await api(`/staff/v1/cs/tickets/${selected.value.id}/${kind}`, {
      method: 'POST',
      body: JSON.stringify({ body }),
    })
    if (kind === 'reply') replyBody.value = ''
    else noteBody.value = ''
    notice.value = props.t.confirm ?? ''
    await open(selected.value)
    await load()
  } catch (e) {
    fail(e)
  }
}

// V20: queue assign-to-me, case escalate/resolve, macro copy,
// CS profile language save.
async function assignToMe(ticket: Ticket) {
  error.value = ''
  try {
    await api(`/staff/v1/cs/tickets/${ticket.id}/assign`, {
      method: 'POST',
      body: JSON.stringify({ assignee: 'me' }),
    })
    notice.value = props.t.confirm ?? ''
    await load()
  } catch (e) {
    fail(e)
  }
}

async function escalateCase() {
  if (!selected.value) return
  error.value = ''
  try {
    await api(`/staff/v1/cs/tickets/${selected.value.id}/escalate`, {
      method: 'POST',
      body: JSON.stringify({ target: escTarget.value, note: 'escalated from case workspace' }),
    })
    notice.value = props.t.confirm ?? ''
    await open(selected.value)
    await load()
  } catch (e) {
    fail(e)
  }
}

async function resolveCase() {
  if (!selected.value) return
  error.value = ''
  try {
    await api(`/staff/v1/cs/tickets/${selected.value.id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status: 'resolved' }),
    })
    notice.value = props.t.confirm ?? ''
    await open(selected.value)
    await load()
  } catch (e) {
    fail(e)
  }
}

async function openEscalation(ticket: Ticket) {
  tab.value = 'queue'
  await open(ticket)
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notice.value = props.t.copied ?? text
  } catch {
    notice.value = text
  }
}

async function saveProfileLanguage() {
  error.value = ''
  try {
    await api('/staff/v1/cs/profile', {
      method: 'PATCH',
      body: JSON.stringify({ locale: profileLocale.value }),
    })
    localStorage.setItem('velix-locale', profileLocale.value)
    notice.value = props.t.saved ?? ''
    await load()
  } catch (e) {
    fail(e)
  }
}

async function lookup() {
  error.value = ''
  lookupResult.value = ''
  try {
    const params = new URLSearchParams()
    if (lookupQuery.value) params.set('q', lookupQuery.value)
    if (lookupReference.value) params.set('reference', lookupReference.value)
    if (lookupType.value) params.set('type', lookupType.value)
    if (lookupNetwork.value) params.set('network', lookupNetwork.value)
    const res = await api<Record<string, unknown>>(
      `/staff/v1/cs/lookup?${params}`,
    )
    lookupResult.value = JSON.stringify(res, null, 2)
    lookupRows.value = Object.entries(res).map(([k, v]) => ({
      k, v: typeof v === 'object' ? JSON.stringify(v) : String(v),
    }))
  } catch (e) {
    lookupResult.value = ''
    lookupRows.value = []
    fail(e)
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="support-panel">
    <h2 class="text-lg font-bold">{{ props.t.support }}</h2>
    <div class="vx-csnotice">{{ props.t.csNotice }}</div>
    <nav class="mt-3 flex flex-wrap gap-2" :aria-label="props.t.support">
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
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>

    <div v-if="tab === 'overview'" class="mt-4 text-sm">
      <div class="vx-metrics">
        <div v-for="(v, k) in overview" :key="k" class="vx-metric">
          <small>{{ k }}</small><strong>{{ typeof v === 'object' ? '—' : v }}</strong>
          <span class="sub">{{ props.t.supportWorkspace }}</span>
        </div>
        <div v-if="Object.keys(overview).length === 0" class="vx-metric">
          <small>{{ props.t.ticketQueue }}</small><strong>—</strong>
          <span class="sub">{{ props.t.signInRequired }}</span>
        </div>
      </div>
      <div class="vx-split2">
        <div class="vx-tablecard">
          <h3>{{ props.t.ticketQueue }}</h3>
          <p class="flex flex-wrap gap-2" style="margin:0 18px 12px">
            <button type="button" class="vx-btn vx-btn-accent" @click="tab = 'queue'">{{ props.t.ticketQueue }}</button>
            <button type="button" class="vx-btn" @click="tab = 'new'">{{ props.t.createSupportCase }}</button>
          </p>
          <table>
            <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th>{{ props.t.priority }}</th><th>{{ props.t.assignee }}</th><th>{{ props.t.status }}</th></tr></thead>
            <tbody>
              <tr v-for="ticket in tickets.slice(0, 5)" :key="ticket.id">
                <td class="font-mono">{{ String(ticket.id).slice(0, 8) }}</td><td>{{ ticket.subject }}</td>
                <td><span class="vx-status">{{ ticket.priority }}</span></td>
                <td class="font-mono">{{ ticket.assignee_uid ?? '—' }}</td>
                <td><span class="vx-status warn">{{ ticket.status }}</span></td>
              </tr>
              <tr v-if="tickets.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.priorityQueue }}</h3>
          <table>
            <thead><tr><th>{{ props.t.priority }}</th><th>{{ props.t.tickets }}</th></tr></thead>
            <tbody>
              <tr v-for="r in priorityCounts" :key="r.priority"><td>{{ r.priority }}</td><td>{{ r.n }}</td></tr>
              <tr v-if="priorityCounts.length === 0"><td colspan="2" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <div v-else-if="tab === 'new'" class="mt-4 text-sm">
      <div class="vx-split2">
        <form class="vx-formcard grid gap-3" @submit.prevent="createCase">
          <h3>{{ props.t.createSupportCase }}</h3>
          <label class="grid gap-1">UID<input v-model="newCase.owner_uid" required inputmode="numeric" maxlength="10" class="rounded-[11px] border border-line px-3 py-2" placeholder="10-digit UID" /></label>
          <label class="grid gap-1">{{ props.t.category }}<input v-model="newCase.category" class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.category" /></label>
          <label class="grid gap-1">{{ props.t.subject }}<input v-model="newCase.subject" required class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.subject" /></label>
          <label class="grid gap-1">{{ props.t.message }}<textarea v-model="newCase.body" rows="4" class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.message" /></label>
          <label class="grid gap-1">{{ props.t.priority }}
            <select v-model="newCase.priority" class="rounded-[11px] border border-line bg-surface px-2 py-2">
              <option value="low">low</option><option value="normal">normal</option>
              <option value="high">high</option><option value="urgent">urgent</option>
            </select>
          </label>
          <button type="submit" class="vx-btn vx-btn-accent w-fit">{{ props.t.createSupportCase }}</button>
        </form>
        <div v-if="createdCaseId" class="vx-formcard">
          <h3>{{ props.t.linkTicket }}</h3>
          <p class="text-subdued">{{ createdCaseId }}</p>
          <label class="grid gap-1">{{ props.t.linkTicket }}<input v-model="linkTicketId" class="rounded-[11px] border border-line px-3 py-2" placeholder="tkt_…" /></label>
          <button type="button" class="vx-btn mt-2" @click="linkCreatedCase">{{ props.t.linkTicket }}</button>
        </div>
        <div class="vx-formcard">
          <h3>{{ props.t.beforeYouSubmit }}</h3>
          <p class="text-subdued">{{ props.t.csNotice }}</p>
        </div>
      </div>
    </div>

    <div v-else-if="['order', 'user', 'withdrawal', 'strategy'].includes(tab)" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t[tabs.find((x) => x.id === tab)?.key ?? ''] }}</h3>
        <div class="vx-filters">
          <label>{{ tab === 'user' || tab === 'strategy' ? 'UID' : 'ID' }}<input v-model="invId" :placeholder="tab === 'user' || tab === 'strategy' ? '10-digit UID' : 'ID'" /></label>
          <button class="vx-btn vx-btn-accent" @click="investigate">{{ props.t.search }}</button>
        </div>
        <p class="vx-eyebrow" style="margin:12px 18px 0">{{ props.t.restrictedEvidence }}</p>
        <p v-if="tab === 'withdrawal' && invRows.find((r) => r.k === 'chain_tx_hash')" class="flex gap-2" style="margin:12px 18px 0">
          <button type="button" class="vx-btn" @click="copyText(invRows.find((r) => r.k === 'chain_tx_hash')?.v ?? '')">{{ props.t.copyTxId }}</button>
        </p>
        <p v-if="tab === 'user' && invRows.length" class="flex gap-2" style="margin:12px 18px 0">
          <button type="button" class="vx-btn" @click="openCsLedger('journals')">{{ props.t.viewLedger }}</button>
          <button type="button" class="vx-btn" @click="openCsLedger('transfers')">{{ props.t.viewTransfers }}</button>
        </p>
        <table v-if="invRows.length"><tbody>
          <tr v-for="r in invRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
        </tbody></table>
        <p v-else class="vx-directory-empty">{{ props.t.noResults }}</p>
        <template v-if="tab === 'order' && fillsLoaded">
          <h3 class="mt-4 px-[18px]">{{ props.t.fills }}</h3>
          <table><thead><tr><th>ID</th><th>{{ props.t.pair }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.created }}</th></tr></thead>
          <tbody>
            <tr v-for="f in orderFills" :key="String(f.id)">
              <td class="font-mono">{{ String(f.id ?? '—').slice(0, 12) }}</td>
              <td>{{ f.symbol ?? '—' }}</td>
              <td class="font-mono">{{ f.qty_lots ?? '—' }} @ {{ f.price_ticks ?? '—' }}</td>
              <td>{{ f.journal_id ? 'settled' : '—' }}</td>
              <td>{{ String(f.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
            </tr>
            <tr v-if="orderFills.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody></table>
        </template>
        <template v-if="tab === 'user' && csLedger">
          <h3 class="mt-4 px-[18px]">{{ csLedgerView === 'journals' ? props.t.ledgerEntries : props.t.viewTransfers }}</h3>
          <table><thead><tr><th>ID</th><th>{{ props.t.action }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.created }}</th></tr></thead>
          <tbody>
            <tr v-for="(j, i) in (csLedgerView === 'journals' ? csLedger.journals : csLedger.transfers)" :key="String(j.id ?? i)">
              <td class="font-mono">{{ String(j.id ?? '—').slice(0, 12) }}</td>
              <td>{{ j.operation ?? '—' }}</td>
              <td class="font-mono">{{ JSON.stringify(j.totals ?? j.lines ?? '—').slice(0, 80) }}</td>
              <td>{{ String(j.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
            </tr>
            <tr v-if="(csLedgerView === 'journals' ? csLedger.journals : csLedger.transfers).length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody></table>
        </template>
      </div>
    </div>

    <div v-else-if="tab === 'profile'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.csProfile }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.language }}
            <select v-model="profileLocale">
              <option value="en">English</option>
              <option value="fa">فارسی</option>
              <option value="zh-CN">简体中文</option>
              <option value="ar">العربية</option>
              <option value="tr">Türkçe</option>
              <option value="ru">Русский</option>
              <option value="de">Deutsch</option>
              <option value="vi">Tiếng Việt</option>
              <option value="ja">日本語</option>
            </select>
          </label>
          <button type="button" class="vx-btn vx-btn-dark" @click="saveProfileLanguage">{{ props.t.saveProfile }}</button>
        </div>
        <table v-if="profileRows.length"><tbody>
          <tr v-for="r in profileRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
        </tbody></table>
        <p v-else class="vx-directory-empty">{{ props.t.signInRequired }}</p>
      </div>
    </div>

    <div v-else-if="tab === 'queue'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.ticketQueue }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.priority }}
            <select v-model="queuePriority"><option value="">{{ props.t.priority }}</option>
              <option v-for="p in queuePriorities" :key="p" :value="p">{{ p }}</option></select>
          </label>
          <label>{{ props.t.status }}
            <select v-model="queueStatus"><option value="">{{ props.t.status }}</option>
              <option v-for="s in queueStatuses" :key="s" :value="s">{{ s }}</option></select>
          </label>
        </div>
        <table>
          <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th>{{ props.t.priority }}</th><th>{{ props.t.assignee }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="ticket in visibleTickets" :key="ticket.id">
              <td class="font-mono">{{ String(ticket.id).slice(0, 8) }}</td><td>{{ ticket.subject }}</td>
              <td><span class="vx-status">{{ ticket.priority }}</span></td>
              <td class="font-mono">{{ ticket.assignee_uid ?? '—' }}</td>
              <td><span class="vx-status warn">{{ ticket.status }}</span></td>
              <td><button class="vx-pillbtn" @click="open(ticket)">{{ props.t.openTicket }}</button>
                <button v-if="!ticket.assignee_uid" class="vx-pillbtn" @click="assignToMe(ticket)">{{ props.t.assignToMe }}</button></td>
            </tr>
            <tr v-if="visibleTickets.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ visibleTickets.length }}</span><span>1 / 1</span></p>
      </div>
      <div v-if="selected" class="vx-casegrid">
        <div class="vx-formcard">
          <h3>{{ props.t.caseWorkspace }} · {{ selected.subject }}</h3>
          <div v-for="m in messages" :key="m.id" class="vx-msg" :class="{ internal: m.visibility === 'internal' }">
            <small>{{ m.author_role }}<span v-if="m.visibility === 'internal'"> · {{ props.t.internalNote }}</span><span v-if="m.created_at"> · {{ String(m.created_at).slice(0, 16).replace('T', ' ') }}</span></small>
            {{ m.body }}
          </div>
          <p v-if="messages.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
          <textarea v-model="replyBody" class="mt-3 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.reply" />
          <button class="vx-btn vx-btn-accent mt-1" @click="send('reply')">{{ props.t.reply }}</button>
          <textarea v-model="noteBody" class="mt-3 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.internalNote" />
          <button class="vx-pillbtn mt-1" @click="send('note')">{{ props.t.internalNote }}</button>
          <div class="mt-3 flex flex-wrap gap-2">
            <label class="flex items-center gap-1">{{ props.t.escalate }}
              <select v-model="escTarget" class="rounded-[11px] border border-line bg-surface px-2 py-1">
                <option value="admin">admin</option>
                <option value="finance">finance</option>
                <option value="security">security</option>
              </select>
            </label>
            <button type="button" class="vx-btn" @click="escalateCase">{{ props.t.escalate }}</button>
            <button v-if="selected.status !== 'resolved' && selected.status !== 'closed'" type="button" class="vx-btn" @click="resolveCase">{{ props.t.resolveCase }}</button>
          </div>
        </div>
        <div class="vx-formcard">
          <h3>{{ props.t.caseWorkspace }}</h3>
          <div class="vx-kv">
            <div><small>{{ props.t.status }}</small><b>{{ selected.status }}</b></div>
            <div><small>{{ props.t.priority }}</small><b>{{ selected.priority }}</b></div>
            <div><small>{{ props.t.category }}</small><b>{{ selected.category ?? '—' }}</b></div>
            <div><small>{{ props.t.assignee }}</small><b class="font-mono">{{ selected.assignee_uid ?? '—' }}</b></div>
            <div><small>{{ props.t.created }}</small><b>{{ String(selected.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</b></div>
          </div>
        </div>
      </div>
    </div>

    <div v-else-if="tab === 'lookup'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.lookup }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.lookup }}<input v-model="lookupQuery" :placeholder="props.t.lookup" /></label>
          <label>{{ props.t.lookupReference }}<input v-model="lookupReference" :placeholder="props.t.lookupReference" /></label>
          <label>{{ props.t.lookupType }}
            <select v-model="lookupType">
              <option value="">{{ props.t.lookupType }}</option>
              <option value="customer">customer</option>
              <option value="ticket">ticket</option>
              <option value="deposit">deposit</option>
              <option value="withdrawal">withdrawal</option>
              <option value="order">order</option>
            </select>
          </label>
          <label>{{ props.t.lookupNetwork }}
            <select v-model="lookupNetwork">
              <option value="">{{ props.t.lookupNetwork }}</option>
              <option value="ethereum">ethereum</option>
              <option value="bsc">bsc</option>
              <option value="tron">tron</option>
              <option value="solana">solana</option>
              <option value="ton">ton</option>
            </select>
          </label>
          <button class="vx-btn vx-btn-accent" @click="lookup">{{ props.t.search }}</button>
        </div>
        <table v-if="lookupRows.length">
          <tbody>
            <tr v-for="r in lookupRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
          </tbody>
        </table>
        <p v-else class="vx-directory-empty">{{ props.t.noResults }}</p>
      </div>
    </div>

    <div v-else-if="tab === 'escalations'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.escalations }}</h3>
        <table>
          <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th>{{ props.t.status }}</th><th>{{ props.t.team }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="ticket in escalations" :key="ticket.id">
              <td class="font-mono">{{ String(ticket.id).slice(0, 8) }}</td>
              <td>{{ ticket.subject }}</td><td><span class="vx-status warn">{{ ticket.status }}</span></td>
              <td>{{ ticket.escalated_to ?? '—' }}</td>
              <td><button class="vx-pillbtn" @click="openEscalation(ticket)">{{ props.t.openTicket }}</button></td>
            </tr>
            <tr v-if="escalations.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-else-if="tab === 'deposit'" class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.depositInvestigation }}</h3>
        <div class="vx-filters">
          <label>ID<input v-model="depositId" placeholder="deposit_id" /></label>
          <button class="vx-btn vx-btn-accent" @click="investigateDeposit">{{ props.t.search }}</button>
          <button
            v-if="depositRows.find((r) => r.k === 'chain_tx_hash')"
            type="button" class="vx-btn"
            @click="copyText(depositRows.find((r) => r.k === 'chain_tx_hash')?.v ?? '')"
          >{{ props.t.copyTxId }}</button>
        </div>
        <table v-if="depositRows.length"><tbody>
          <tr v-for="r in depositRows" :key="r.k"><td>{{ r.k }}</td><td class="font-mono">{{ r.v }}</td></tr>
        </tbody></table>
        <p v-else class="vx-directory-empty">{{ props.t.noResults }}</p>
      </div>
    </div>

    <div v-else class="mt-4 text-sm">
      <div class="vx-tablecard">
        <h3>{{ props.t.macros }}</h3>
        <table>
          <thead><tr><th>{{ props.t.subject }}</th><th>{{ props.t.message }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="m in macros" :key="m.id"><td><b>{{ m.title }}</b></td><td>{{ m.body }}</td>
              <td><button type="button" class="vx-pillbtn" @click="copyText(m.body)">{{ props.t.copyText }}</button></td></tr>
            <tr v-if="macros.length === 0"><td colspan="3" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ macros.length }}</span><span>1 / 1</span></p>
      </div>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.csNotice }}</p></div>
    </div>
  </section>
</template>
