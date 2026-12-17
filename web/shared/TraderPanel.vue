<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'
import { explorerTxUrl } from './explorer'
import NavIcon from './NavIcon.vue'
import SpotPanel from './SpotPanel.vue'
import WithdrawalPanel from './WithdrawalPanel.vue'
import TicketsPanel from './TicketsPanel.vue'
import StrategyPanel from './StrategyPanel.vue'
import walletArt from './assets/wallet.svg'
import securityArt from './assets/security.svg'
import identityArt from './assets/identity.svg'

// Phase 6 trader shell: navigation across implemented surfaces, wired to
// real private APIs. Honest empty/disabled states only — no fake
// balances, prices, or success. Unimplemented route concepts (copy/DCA,
// tickets, referrals, rewards, reserve, closure) are not shown as done.
const props = defineProps<{ t: Record<string, string> }>()

type Tab =
  | 'dashboard' | 'spot' | 'balances' | 'deposits' | 'withdrawals'
  | 'orders' | 'strategies' | 'reports' | 'security' | 'apiKeys' | 'notifications' | 'tickets' | 'settings'
const tab = ref<Tab>('dashboard')
const tabs: { id: Tab; key: string }[] = [
  { id: 'dashboard', key: 'dashboard' },
  { id: 'spot', key: 'trade' },
  { id: 'balances', key: 'balances' },
  { id: 'deposits', key: 'deposits' },
  { id: 'withdrawals', key: 'withdraw' },
  { id: 'orders', key: 'ordersHistory' },
  { id: 'strategies', key: 'strategies' },
  { id: 'reports', key: 'reports' },
  { id: 'security', key: 'securityCenter' },
  { id: 'apiKeys', key: 'apiKeys' },
  { id: 'notifications', key: 'notifications' },
  { id: 'tickets', key: 'tickets' },
  { id: 'settings', key: 'settings' },
]

interface Balance { asset_id: string; available_atomic: string; hold_atomic: string; decimals: number }
interface Order { id: string; symbol: string; side: string; type: string; status: string; price_ticks: number; filled_lots: number; qty_lots: number; created_at: string }
interface Trade { id: string; symbol: string; price_ticks: number; qty_lots: number; created_at: string; maker_order_id?: string; taker_order_id?: string; buyer_uid?: string; seller_uid?: string; buyer_fee_base_atomic?: string; seller_fee_quote_atomic?: string }
interface Deposit { id: string; network: string; asset_id: string; status: string; canonical_amount_atomic: string; created_at: string; updated_at?: string; tx_hash?: string; from_address?: string; to_address?: string; block_number?: number; confirmations?: number; confirmations_required?: number; held?: boolean; reason?: string }
interface Network { network: string; asset_id: string; deposit_status: string; withdrawal_status: string }
interface ApiKey { id: string; name: string; prefix: string; scopes: string[]; ip_allowlist?: string[]; created_at: string; last_used_at?: string; revoked_at?: string; expires_at?: string }
interface Notif { id: string; kind: string; detail?: string; created_at: string; read_at?: string }
interface LoginEvent { id: string; success: boolean; reason?: string; ip?: string; created_at: string }
interface Prefs { trades: boolean; deposits: boolean; withdrawals: boolean; security: boolean; email: boolean }

const authed = ref(false)
const error = ref('')
const notice = ref('')
const balances = ref<Balance[]>([])
const markets = ref<{ symbol: string; status: string }[]>([])
const openOrders = ref(0)
const unread = ref(0)
const orders = ref<Order[]>([])
const trades = ref<Trade[]>([])
const deposits = ref<Deposit[]>([])
const selectedDeposit = ref<Deposit | null>(null)
const depositExplorerUrl = ref('')

async function openDeposit(d: Deposit) {
  selectedDeposit.value = d
  depositExplorerUrl.value = ''
  try {
    const res = await api<{ explorer_url?: string }>(`/api/v1/wallet/deposits/${encodeURIComponent(d.id)}`)
    if (res.explorer_url) depositExplorerUrl.value = res.explorer_url
  } catch { /* explorer stays hidden when unconfigured */ }
}
const selectedOrder = ref<Order | null>(null)
const networks = ref<Network[]>([])
const depositAddresses = ref<{ network: string; asset_id: string; address?: string; status: string }[]>([])
const apiKeys = ref<ApiKey[]>([])
const notifications = ref<Notif[]>([])
const loginEvents = ref<LoginEvent[]>([])
const prefs = ref<Prefs>({ trades: true, deposits: true, withdrawals: true, security: true, email: false })
const security = ref<Record<string, unknown>>({})
const pnl = ref<Record<string, unknown>[]>([])
const pnlMethod = ref('')
const statement = ref<{ journal_id: string; operation: string; asset_id: string; delta_atomic: string; created_at: string }[]>([])

// Portfolio donut (previews/balances.png): allocation valued in USDT
// only from real balances + local last trade (USDT = 1). Assets with
// no local price are listed unvalued, never assigned a fake share;
// zero/unvalued portfolio renders the empty ring.
const lastPrices = ref<Record<string, number>>({})
const DONUT_COLORS = ['#b5fa9e', '#8899ff', '#b89af9', '#f1d08a', '#fa8591', '#7fd4c1']
function atomicToNumber(atomic: string, decimals: number): number {
  const neg = atomic.startsWith('-')
  const digits = (neg ? atomic.slice(1) : atomic).padStart(decimals + 1, '0')
  const whole = decimals ? digits.slice(0, -decimals) : digits
  const frac = decimals ? digits.slice(-decimals) : ''
  const v = Number(frac ? `${whole}.${frac}` : whole)
  return neg ? -v : v
}
const allocation = computed(() => {
  const rows = balances.value.map((b) => {
    const amount =
      atomicToNumber(b.available_atomic, b.decimals) +
      atomicToNumber(b.hold_atomic, b.decimals)
    const price = b.asset_id === 'USDT' ? 1 : lastPrices.value[b.asset_id]
    return { asset: b.asset_id, amount, value: price ? amount * price : null }
  })
  const total = rows.reduce((sum, r) => sum + (r.value ?? 0), 0)
  let acc = 0
  const segments = rows
    .filter((r) => r.value !== null && r.value > 0 && total > 0)
    .map((r, i) => {
      const pct = ((r.value as number) / total) * 100
      const seg = { ...r, pct, color: DONUT_COLORS[i % DONUT_COLORS.length], from: acc }
      acc += pct
      return seg
    })
  const gradient = segments.length
    ? `conic-gradient(${segments.map((x) => `${x.color} ${x.from}% ${x.from + x.pct}%`).join(', ')})`
    : ''
  return { rows, segments, total, gradient }
})

const keyName = ref('')
const keyScope = ref('read')
const keyIpAllowlist = ref('')
const keyExpiry = ref('')
const newSecret = ref('')
const stepUpPassword = ref('')
const currentPassword = ref('')
const newPassword = ref('')
const depNetwork = ref('ethereum')
const depAsset = ref('ETH')
// V20: own UID (trade side/fee), date-range + deposit filters, settings
// language. Trade side/fee are derived from the trade record + own UID;
// no new endpoint.
const meUid = ref('')
const orderFrom = ref('')
const orderTo = ref('')
const tradePair = ref('')
const tradeFrom = ref('')
const tradeTo = ref('')
const depAssetFilter = ref('')
const depNetworkFilter = ref('')
const depStatusFilter = ref('')
const profileLocale = ref(localStorage.getItem('velix-locale') ?? 'en')
const profileTimezone = ref('UTC')
const stmtFrom = ref('')
const stmtTo = ref('')

const balanceQuery = ref('')
const hideZero = ref(false)
const orderPair = ref('')
const orderStatus = ref('')
const visibleBalances = computed(() =>
  balances.value.filter((b) => {
    if (balanceQuery.value && !b.asset_id.toLowerCase().includes(balanceQuery.value.toLowerCase())) return false
    if (hideZero.value && atomicToNumber(b.available_atomic, b.decimals) + atomicToNumber(b.hold_atomic, b.decimals) === 0) return false
    return true
  }),
)
const visibleOrders = computed(() =>
  orders.value.filter((o) =>
    (!orderPair.value || o.symbol === orderPair.value) &&
    (!orderStatus.value || o.status === orderStatus.value) &&
    (!orderFrom.value || o.created_at.slice(0, 10) >= orderFrom.value) &&
    (!orderTo.value || o.created_at.slice(0, 10) <= orderTo.value)),
)
const orderStatuses = computed(() => [...new Set(orders.value.map((o) => o.status))])
// V20: trade side/fee from the trade record + own UID; fills for the
// selected order from the already-loaded trades (maker/taker order id).
function tradeSide(tr: Trade): string {
  if (meUid.value && tr.buyer_uid === meUid.value) return 'buy'
  if (meUid.value && tr.seller_uid === meUid.value) return 'sell'
  return '—'
}
function tradeFee(tr: Trade): string {
  const side = tradeSide(tr)
  const base = tr.symbol.split('/')[0] ?? ''
  const quote = tr.symbol.split('/')[1] ?? ''
  if (side === 'buy' && tr.buyer_fee_base_atomic) return formatAssetAtomic(tr.buyer_fee_base_atomic, base)
  if (side === 'sell' && tr.seller_fee_quote_atomic) return formatAssetAtomic(tr.seller_fee_quote_atomic, quote)
  return '—'
}
const visibleTrades = computed(() =>
  trades.value.filter((tr) =>
    (!tradePair.value || tr.symbol === tradePair.value) &&
    (!tradeFrom.value || tr.created_at.slice(0, 10) >= tradeFrom.value) &&
    (!tradeTo.value || tr.created_at.slice(0, 10) <= tradeTo.value)),
)
const selectedOrderFills = computed(() =>
  selectedOrder.value
    ? trades.value.filter((tr) => tr.maker_order_id === selectedOrder.value!.id || tr.taker_order_id === selectedOrder.value!.id)
    : [],
)
const visibleDeposits = computed(() =>
  deposits.value.filter((d) =>
    (!depAssetFilter.value || d.asset_id.toLowerCase().includes(depAssetFilter.value.toLowerCase())) &&
    (!depNetworkFilter.value || d.network.toLowerCase().includes(depNetworkFilter.value.toLowerCase())) &&
    (!depStatusFilter.value || d.status === depStatusFilter.value)),
)
const depositStatuses = computed(() => [...new Set(deposits.value.map((d) => d.status))])
// Valued totals from real balances + local last trade only (USDT=1);
// unpriced assets make the total partial, shown with a dash note.
function valuedTotal(part: 'available_atomic' | 'hold_atomic'): number | null {
  let total = 0
  for (const b of balances.value) {
    const amount = atomicToNumber(b[part], b.decimals)
    if (amount === 0) continue
    const price = b.asset_id === 'USDT' ? 1 : lastPrices.value[b.asset_id]
    if (!price) return null
    total += amount * price
  }
  return total
}
const availableValue = computed(() => valuedTotal('available_atomic'))
const holdValue = computed(() => valuedTotal('hold_atomic'))
const fmtUsd = (v: number | null) => (v === null ? '—' : `$${v.toLocaleString(undefined, { maximumFractionDigits: 2 })}`)
const fmtAtomic = (atomic: string, decimals: number) =>
  atomicToNumber(atomic, decimals).toLocaleString(undefined, { maximumFractionDigits: 8 })

let retry: ReturnType<typeof setInterval> | undefined

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    const ov = await api<{ balances: Balance[]; markets: { symbol: string; status: string }[]; open_orders: number; unread_notifications: number }>(
      '/api/v1/account/overview',
    )
    authed.value = true
    balances.value = ov.balances
    markets.value = ov.markets
    openOrders.value = ov.open_orders
    unread.value = ov.unread_notifications
    if (retry) { clearInterval(retry); retry = undefined }
  } catch (e) {
    authed.value = false
    if (e instanceof ApiFailure && e.status !== 401) fail(e)
    return
  }
  // Secondary loads are best-effort per tab data.
  const jobs: [string, (v: never) => void][] = []
  void jobs
  try {
    const me = await api<{ account: { uid: string } }>('/api/v1/auth/me')
    meUid.value = me.account.uid
    try {
      const prof = await api<{ account: { timezone?: string } }>('/api/v1/account/profile')
      if (prof.account.timezone) profileTimezone.value = prof.account.timezone
    } catch { /* profile timezone stays default */ }
    {
      const params = new URLSearchParams({ limit: '50' })
      if (orderFrom.value) params.set('from', orderFrom.value)
      if (orderTo.value) params.set('to', orderTo.value)
      orders.value = (await api<{ orders: Order[] }>(`/api/v1/account/history/orders?${params}`)).orders
    }
    trades.value = (await api<{ trades: Trade[] }>('/api/v1/account/history/trades?limit=50')).trades
    deposits.value = (await api<{ deposits: Deposit[] }>('/api/v1/account/history/deposits?limit=50')).deposits
    networks.value = (await api<{ networks: Network[] }>('/api/v1/public/network-status')).networks
    depositAddresses.value = (await api<{ deposit_addresses: typeof depositAddresses.value }>('/api/v1/wallet/deposit-addresses')).deposit_addresses
    apiKeys.value = (await api<{ api_keys: ApiKey[] }>('/api/v1/account/api-keys')).api_keys
    const n = await api<{ notifications: Notif[]; unread: number }>('/api/v1/account/notifications?limit=50')
    notifications.value = n.notifications
    unread.value = n.unread
    prefs.value = (await api<{ preferences: Prefs }>('/api/v1/account/notification-preferences')).preferences
    security.value = await api<Record<string, unknown>>('/api/v1/account/security')
    loginEvents.value = (await api<{ login_events: LoginEvent[] }>('/api/v1/account/login-history?limit=20')).login_events
    const p = await api<{ method: string; positions: Record<string, unknown>[] }>('/api/v1/account/reports/pnl')
    pnl.value = p.positions
    pnlMethod.value = p.method
    statement.value = (await api<{ entries: typeof statement.value }>('/api/v1/account/statement?limit=50')).entries
    for (const m of markets.value) {
      try {
        const tk = await api<{ ticker: { last_trade?: string } }>(
          `/api/v1/public/markets/${m.symbol}/ticker`,
        )
        const base = m.symbol.replace(/USDT$/, '')
        if (tk.ticker.last_trade) lastPrices.value[base] = Number(tk.ticker.last_trade)
      } catch {
        /* unvalued asset stays unvalued */
      }
    }
  } catch (e) {
    fail(e)
  }
}

async function act(fn: () => Promise<void>) {
  error.value = ''
  notice.value = ''
  try {
    await fn()
    await load()
  } catch (e) {
    fail(e)
  }
}

async function stepUp() {
  await api('/api/v1/auth/step-up', {
    method: 'POST',
    body: JSON.stringify({ password: stepUpPassword.value }),
  })
  stepUpPassword.value = ''
}

const createKey = () =>
  act(async () => {
    await stepUp()
    const body: Record<string, unknown> = { name: keyName.value, scopes: [keyScope.value] }
    const allowlist = keyIpAllowlist.value.split(',').map((s) => s.trim()).filter(Boolean)
    if (allowlist.length) body.ip_allowlist = allowlist
    if (keyExpiry.value) body.expires_at = new Date(keyExpiry.value).toISOString()
    const res = await api<{ secret: string }>('/api/v1/account/api-keys', {
      method: 'POST',
      body: JSON.stringify(body),
    })
    newSecret.value = res.secret
    keyName.value = ''
    keyIpAllowlist.value = ''
    keyExpiry.value = ''
  })

const revokeKey = (id: string) =>
  act(async () => {
    await stepUp()
    await api(`/api/v1/account/api-keys/${id}`, { method: 'DELETE' })
    newSecret.value = ''
  })

const rotateKey = (id: string) =>
  act(async () => {
    await stepUp()
    const res = await api<{ secret: string }>(`/api/v1/account/api-keys/${id}/rotate`, {
      method: 'POST',
      body: '{}',
    })
    newSecret.value = res.secret
  })

const changePassword = () =>
  act(async () => {
    await stepUp()
    await api('/api/v1/auth/password/change', {
      method: 'POST',
      body: JSON.stringify({ current_password: currentPassword.value, new_password: newPassword.value }),
    })
    currentPassword.value = ''
    newPassword.value = ''
    notice.value = props.t.passwordChanged ?? ''
  })

const markAllRead = () =>
  act(async () => {
    await api('/api/v1/account/notifications/read-all', { method: 'POST', body: '{}' })
  })

const markRead = (id: string) =>
  act(async () => {
    await api(`/api/v1/account/notifications/${id}/read`, { method: 'POST', body: '{}' })
  })

const savePrefs = () =>
  act(async () => {
    await api('/api/v1/account/notification-preferences', {
      method: 'PUT',
      body: JSON.stringify(prefs.value),
    })
  })

const requestAddress = () =>
  act(async () => {
    await api('/api/v1/wallet/deposit-addresses', {
      method: 'POST',
      body: JSON.stringify({ network: depNetwork.value, asset_id: depAsset.value }),
    })
  })

// V20: cancel an open order (POST /api/v1/orders/{id}/cancel, the same
// endpoint ActionPanel uses); copy helpers; statement date range
// (RFC3339 from/to, accepted by the statement JSON + CSV endpoints);
// settings language save (PATCH /api/v1/account/profile locale).
const cancelOrder = (id: string) =>
  act(async () => {
    await api(`/api/v1/orders/${encodeURIComponent(id)}/cancel`, { method: 'POST', body: '{}' })
    selectedOrder.value = null
  })

// V21: cancel all resting orders (POST /api/v1/orders/cancel-all).
const cancelAllOrders = () =>
  act(async () => {
    const res = await api<{ canceled_order_ids: string[]; count: number }>('/api/v1/orders/cancel-all', {
      method: 'POST',
      body: '{}',
    })
    selectedOrder.value = null
    notice.value = `${props.t.cancelledOrders}: ${res.count}`
  })

function scrollToDepositHistory() {
  document.getElementById('deposit-history')?.scrollIntoView({ behavior: 'smooth' })
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notice.value = props.t.copied ?? text
  } catch {
    notice.value = text
  }
}

const loadStatement = () =>
  act(async () => {
    const params = new URLSearchParams({ limit: '50' })
    if (stmtFrom.value) params.set('from', `${stmtFrom.value}T00:00:00Z`)
    if (stmtTo.value) params.set('to', `${stmtTo.value}T23:59:59Z`)
    statement.value = (await api<{ entries: typeof statement.value }>(`/api/v1/account/statement?${params}`)).entries
  })

const statementCsvHref = computed(() => {
  const params = new URLSearchParams()
  if (stmtFrom.value) params.set('from', `${stmtFrom.value}T00:00:00Z`)
  if (stmtTo.value) params.set('to', `${stmtTo.value}T23:59:59Z`)
  const qs = params.toString()
  return qs ? `/api/v1/account/statement.csv?${qs}` : '/api/v1/account/statement.csv'
})

const saveLanguage = () =>
  act(async () => {
    await api('/api/v1/account/profile', {
      method: 'PATCH',
      body: JSON.stringify({ locale: profileLocale.value, timezone: profileTimezone.value }),
    })
    localStorage.setItem('velix-locale', profileLocale.value)
    notice.value = props.t.saved ?? ''
  })

onMounted(() => {
  if (location.hash === '#trade') tab.value = 'spot'
  const wantedTab = new URLSearchParams(location.search).get('tab')
  if (wantedTab && tabs.some((item) => item.id === wantedTab)) tab.value = wantedTab as Tab
  void load()
  // After sign-in above, pick up the session without a page reload.
  retry = setInterval(() => { if (!authed.value) void load() }, 5000)
})
onUnmounted(() => { if (retry) clearInterval(retry) })
</script>

<template>
  <section class="mb-10 rounded-[24px] border border-line bg-surface p-5" :aria-label="props.t.dashboard">
    <div class="flex flex-wrap items-center gap-2" role="tablist">
      <button
        v-for="item in tabs"
        :key="item.id"
        role="tab"
        :aria-selected="tab === item.id"
        class="rounded-full border border-line px-3 py-1 text-sm"
        :class="tab === item.id ? 'bg-accent font-semibold' : 'bg-surface'"
        @click="tab = item.id"
      >
        <NavIcon :name="item.id" />{{ props.t[item.key] ?? item.id }}
        <span v-if="item.id === 'notifications' && unread > 0">({{ unread }})</span>
      </button>
      <button class="ms-auto rounded-full border border-line px-3 py-1 text-sm" @click="load">
        <NavIcon name="refresh" />{{ props.t.refresh }}
      </button>
    </div>

    <div v-if="['dashboard', 'balances', 'orders', 'security', 'settings', 'deposits', 'apiKeys', 'notifications'].includes(tab)" class="vx-pagehead">
      <div>
        <h2>{{ tab === 'dashboard' ? props.t.accountOverview : tab === 'balances' ? props.t.walletBalances : tab === 'orders' ? props.t.ordersHistory : tab === 'security' ? props.t.securityCenter : tab === 'deposits' ? props.t.depositCrypto : tab === 'apiKeys' ? props.t.apiKeys : tab === 'notifications' ? props.t.notifications : props.t.profile }}</h2>
        <p>{{ props.t.foundationNotice }}</p>
      </div>
      <div class="vx-pageactions">
        <button type="button" class="vx-btn vx-btn-dark" @click="tab = 'deposits'">{{ props.t.deposit }}</button>
        <button type="button" class="vx-btn" @click="tab = 'withdrawals'">{{ props.t.withdraw }}</button>
        <button v-if="tab === 'balances'" type="button" class="vx-btn" :aria-pressed="hideZero" @click="hideZero = !hideZero">{{ props.t.hideZero }}</button>
        <button type="button" class="vx-btn" @click="tab = 'orders'">{{ props.t.viewHistory }}</button>
      </div>
    </div>

    <p v-if="error" class="mt-3 text-sm text-red-700" role="alert">{{ error }}</p>
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>
    <p v-if="!authed && tab !== 'spot' && tab !== 'strategies'" class="mt-4 text-sm text-subdued">
      {{ props.t.signInRequired }}
    </p>

    <div v-if="tab === 'spot'" class="mt-4">
      <SpotPanel :t="props.t" />
    </div>
    <div v-else-if="tab === 'withdrawals'" class="mt-4">
      <WithdrawalPanel :t="props.t" />
    </div>
    <div v-else-if="tab === 'strategies'" class="mt-4">
      <StrategyPanel :t="props.t" />
    </div>
    <div v-else-if="tab === 'tickets'" class="mt-4">
      <TicketsPanel :t="props.t" />
    </div>

    <template v-else-if="authed">
      <div v-if="tab === 'dashboard'" class="mt-4 space-y-3 text-sm">
        <div class="vx-portfolio">
          <div class="vx-portfolio-main">
            <img :src="walletArt" alt="" />
            <div class="vx-portfolio-copy">
              <span class="vx-eyebrow">{{ props.t.total }} · {{ props.t.sandboxPreview }}</span>
              <div class="vx-portfolio-total">{{ allocation.total > 0 ? fmtUsd(allocation.total) : '—' }}</div>
              <p class="text-subdued">{{ balances.length === 0 ? props.t.noBalances : props.t.valuationUnavailable }}</p>
              <div class="mt-4 flex flex-wrap gap-3">
                <button type="button" class="vx-btn vx-btn-dark" @click="tab = 'deposits'">{{ props.t.deposit }}</button>
                <button type="button" class="vx-btn" @click="tab = 'withdrawals'">{{ props.t.withdraw }}</button>
                <button type="button" class="vx-btn" @click="tab = 'spot'">{{ props.t.trade }}</button>
              </div>
            </div>
          </div>
          <div class="vx-alloccard">
            <p class="vx-eyebrow">{{ props.t.allocation }}</p>
            <div class="vx-donut-wrap mt-3">
              <div class="vx-donut" :style="allocation.gradient ? { background: allocation.gradient } : {}">
                <div><b>{{ allocation.segments.length }}</b><small>{{ props.t.balances }}</small></div>
              </div>
              <div class="vx-allocation">
                <p v-if="allocation.segments.length === 0" class="text-subdued">{{ props.t.noBalances }}</p>
                <div v-for="seg in allocation.segments" :key="seg.asset" class="vx-allocation-row">
                  <span><i :style="{ background: seg.color }"></i>{{ seg.asset }}</span>
                  <b>{{ seg.pct.toFixed(1) }}%</b>
                </div>
                <p v-for="r in allocation.rows.filter((x) => x.value === null && x.amount > 0)" :key="'u' + r.asset" class="text-subdued">
                  {{ r.asset }} · {{ props.t.valuationUnavailable }}
                </p>
              </div>
            </div>
          </div>
        </div>
        <div class="vx-metrics" style="grid-template-columns: repeat(3, minmax(0, 1fr))">
          <div class="vx-metric"><small>{{ props.t.availableBalance }}</small><strong>{{ fmtUsd(availableValue) }}</strong></div>
          <div class="vx-metric"><small>{{ props.t.inOrders }}</small><strong>{{ fmtUsd(holdValue) }}</strong><span class="sub">{{ props.t.openOrders }}: {{ openOrders }}</span></div>
          <div class="vx-metric"><small>{{ props.t.pending }}</small><strong>—</strong><span class="sub">{{ props.t.notifications }}: {{ unread }}</span></div>
        </div>

        <div class="vx-tablecard">
          <h3>{{ props.t.accountOverview }}</h3>
          <table>
            <thead><tr><th>{{ props.t.asset }}</th><th>{{ props.t.availableBalance }}</th><th>{{ props.t.inOrders }}</th><th>{{ props.t.total }}</th><th>{{ props.t.pending }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="b in balances" :key="b.asset_id">
                <td><b>{{ b.asset_id }}</b></td>
                <td>{{ fmtAtomic(b.available_atomic, b.decimals) }}</td>
                <td>{{ fmtAtomic(b.hold_atomic, b.decimals) }}</td>
                <td>{{ fmtAtomic(String(BigInt(b.available_atomic) + BigInt(b.hold_atomic)), b.decimals) }}</td>
                <td>—</td>
                <td><button type="button" class="vx-btn" @click="tab = 'balances'">{{ props.t.viewHistory }}</button></td>
              </tr>
              <tr v-if="balances.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noBalances }}</td></tr>
            </tbody>
          </table>
        </div>
        <ul><li v-for="m in markets" :key="m.symbol">{{ m.symbol }} — {{ m.status }}</li></ul>
      </div>

      <div v-else-if="tab === 'balances'" class="mt-4 text-sm">
        <div class="vx-portfolio">
          <div class="vx-portfolio-main">
            <img :src="walletArt" alt="" />
            <div class="vx-portfolio-copy">
              <span class="vx-eyebrow">{{ props.t.total }} · {{ props.t.sandboxPreview }}</span>
              <div class="vx-portfolio-total">{{ allocation.total > 0 ? fmtUsd(allocation.total) : '—' }}</div>
              <p class="text-subdued">{{ balances.length === 0 ? props.t.noBalances : props.t.valuationUnavailable }}</p>
              <div class="mt-4 flex flex-wrap gap-3">
                <button type="button" class="vx-btn vx-btn-dark" @click="tab = 'deposits'">{{ props.t.deposit }}</button>
                <button type="button" class="vx-btn" @click="tab = 'withdrawals'">{{ props.t.withdraw }}</button>
                <button type="button" class="vx-btn" @click="tab = 'spot'">{{ props.t.trade }}</button>
              </div>
            </div>
          </div>
          <div class="vx-alloccard">
            <p class="vx-eyebrow">{{ props.t.allocation }}</p>
            <div class="vx-donut-wrap mt-3">
              <div class="vx-donut" :style="allocation.gradient ? { background: allocation.gradient } : {}">
                <div><b>{{ allocation.segments.length }}</b><small>{{ props.t.balances }}</small></div>
              </div>
              <div class="vx-allocation">
                <p v-if="allocation.segments.length === 0" class="text-subdued">{{ props.t.noBalances }}</p>
                <div v-for="seg in allocation.segments" :key="seg.asset" class="vx-allocation-row">
                  <span><i :style="{ background: seg.color }"></i>{{ seg.asset }}</span>
                  <b>{{ seg.pct.toFixed(1) }}%</b>
                </div>
                <p v-for="r in allocation.rows.filter((x) => x.value === null && x.amount > 0)" :key="'u' + r.asset" class="text-subdued">
                  {{ r.asset }} · {{ props.t.valuationUnavailable }}
                </p>
              </div>
            </div>
          </div>
        </div>
        <div class="vx-metrics" style="grid-template-columns: repeat(3, minmax(0, 1fr))">
          <div class="vx-metric"><small>{{ props.t.availableBalance }}</small><strong>{{ fmtUsd(availableValue) }}</strong></div>
          <div class="vx-metric"><small>{{ props.t.inOrders }}</small><strong>{{ fmtUsd(holdValue) }}</strong><span class="sub">{{ props.t.openOrders }}: {{ openOrders }}</span></div>
          <div class="vx-metric"><small>{{ props.t.pending }}</small><strong>—</strong><span class="sub">{{ props.t.notifications }}: {{ unread }}</span></div>
        </div>

        <div class="vx-tablecard">
          <h3>{{ props.t.walletBalances }}</h3>
          <div class="vx-filters">
            <label>{{ props.t.search }} {{ props.t.asset }}<input v-model="balanceQuery" :placeholder="props.t.search" /></label>
            <button type="button" class="vx-btn" :aria-pressed="hideZero" @click="hideZero = !hideZero">{{ props.t.hideZero }}</button>
          </div>
          <table>
            <thead><tr><th>{{ props.t.asset }}</th><th>{{ props.t.availableBalance }}</th><th>{{ props.t.inOrders }}</th><th>{{ props.t.total }}</th><th>{{ props.t.withdrawalHold }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="b in visibleBalances" :key="b.asset_id">
                <td><b>{{ b.asset_id }}</b></td>
                <td>{{ fmtAtomic(b.available_atomic, b.decimals) }}</td>
                <td>{{ fmtAtomic(b.hold_atomic, b.decimals) }}</td>
                <td>{{ fmtAtomic(String(BigInt(b.available_atomic) + BigInt(b.hold_atomic)), b.decimals) }}</td>
                <td>—</td>
                <td><button type="button" class="vx-btn" @click="tab = 'orders'">{{ props.t.viewHistory }}</button></td>
              </tr>
              <tr v-if="visibleBalances.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noBalances }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.statementsExports }}</h3>
          <div class="vx-filters">
            <a class="vx-btn vx-btn-dark" :href="statementCsvHref">{{ props.t.downloadCsv }}</a>
          </div>
          <table>
            <thead><tr><th>{{ props.t.updated }}</th><th>{{ props.t.operation }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.amount }}</th></tr></thead>
            <tbody>
              <tr v-for="e in statement" :key="e.journal_id + e.asset_id + e.delta_atomic">
                <td>{{ e.created_at.slice(0, 10) }}</td><td>{{ e.operation }}</td>
                <td><b>{{ e.asset_id }}</b></td><td>{{ formatAssetAtomic(e.delta_atomic, e.asset_id) }}</td>
              </tr>
              <tr v-if="statement.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div v-else-if="tab === 'deposits'" class="mt-4 text-sm">
        <div class="vx-banner">
          <div class="vx-banner-copy">
            <span class="vx-eyebrow">VELIX / WALLET</span>
            <h3>{{ props.t.fundSpotAccount }}<em>.</em></h3>
            <p>{{ props.t.foundationNotice }}</p>
          </div>
          <div class="vx-banner-art"><img :src="walletArt" alt="" /></div>
        </div>
        <div class="vx-split2">
          <div class="vx-formcard">
            <h3>{{ props.t.selectDepositRoute }}</h3>
            <div class="vx-formgrid">
              <label>{{ props.t.asset }}<input v-model="depAsset" aria-label="asset" /></label>
              <label>{{ props.t.networkStatus }}<input v-model="depNetwork" aria-label="network" /></label>
            </div>
            <div class="mt-4 flex flex-wrap gap-2">
              <button type="button" class="vx-btn vx-btn-dark" @click="requestAddress">{{ props.t.requestAddress }}</button>
              <button type="button" class="vx-btn" @click="scrollToDepositHistory">{{ props.t.depositHistory }}</button>
            </div>
            <div v-if="depositAddresses.length === 0" class="vx-noticebox">{{ props.t.noDeposits }}</div>
            <ul v-else class="mt-3 space-y-2">
              <li v-for="a in depositAddresses" :key="a.network + a.asset_id" class="break-all">
                {{ a.network }}/{{ a.asset_id }} — <span class="vx-status warn">{{ a.status }}</span> {{ a.address ?? '' }}
                <button v-if="a.address" type="button" class="vx-btn" @click="copyText(a.address)">{{ props.t.copyAddress }}</button>
              </li>
            </ul>
          </div>
          <div class="vx-formcard">
            <h3>{{ props.t.depositInformation }}</h3>
            <div class="vx-kv">
              <div v-for="n in networks" :key="n.network + n.asset_id">
                <small>{{ n.asset_id }} · {{ n.network }}</small>
                <b><span class="vx-status warn">{{ n.deposit_status }}</span></b>
              </div>
              <div v-if="networks.length === 0"><small>{{ props.t.networkStatus }}</small><b>—</b></div>
            </div>
            <div class="vx-noticebox">{{ props.t.foundationNotice }}</div>
          </div>
        </div>
        <div id="deposit-history" class="vx-tablecard">
          <h3>{{ props.t.depositHistory }}</h3>
          <div class="vx-filters">
            <label>{{ props.t.asset }}<input v-model="depAssetFilter" :placeholder="props.t.asset" /></label>
            <label>{{ props.t.networkStatus }}<input v-model="depNetworkFilter" :placeholder="props.t.networkStatus" /></label>
            <label>{{ props.t.status }}
              <select v-model="depStatusFilter"><option value="">{{ props.t.status }}</option>
                <option v-for="st in depositStatuses" :key="st" :value="st">{{ st }}</option></select>
            </label>
          </div>
          <table>
            <thead><tr><th>ID</th><th>{{ props.t.asset }}</th><th>{{ props.t.networkStatus }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.confirmations }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="d in visibleDeposits" :key="d.id">
                <td class="font-mono">{{ d.id.slice(0, 8) }}</td>
                <td><b>{{ d.asset_id }}</b></td><td>{{ d.network }}</td>
                <td>{{ formatAssetAtomic(d.canonical_amount_atomic, d.asset_id) }}</td>
                <td><span class="vx-status warn">{{ d.status }}</span></td>
                <td>{{ d.confirmations ?? '—' }} / {{ d.confirmations_required ?? '—' }}</td>
                <td>{{ d.created_at.slice(0, 10) }}</td>
                <td><button type="button" class="vx-pillbtn" @click="openDeposit(d)">{{ props.t.viewDetail }}</button></td>
              </tr>
              <tr v-if="visibleDeposits.length === 0"><td colspan="8" class="text-subdued">{{ props.t.noDeposits }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="selectedDeposit" class="vx-split2">
          <div class="vx-formcard">
            <h3>{{ props.t.depositDetail }}</h3>
            <div class="vx-kv">
              <div><small>ID</small><b class="font-mono">{{ selectedDeposit.id }}</b></div>
              <div><small>{{ props.t.asset }}</small><b>{{ selectedDeposit.asset_id }} · {{ selectedDeposit.network }}</b></div>
              <div><small>{{ props.t.amount }}</small><b>{{ formatAssetAtomic(selectedDeposit.canonical_amount_atomic, selectedDeposit.asset_id) }}</b></div>
              <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ selectedDeposit.status }}</span></b></div>
              <div><small>{{ props.t.created }}</small><b>{{ selectedDeposit.created_at.slice(0, 16).replace('T', ' ') }}</b></div>
              <div><small>{{ props.t.confirmations }}</small><b>{{ selectedDeposit.confirmations ?? '—' }} / {{ selectedDeposit.confirmations_required ?? '—' }}</b></div>
              <div><small>{{ props.t.blockNumber }}</small><b>{{ selectedDeposit.block_number || '—' }}</b></div>
              <div><small>{{ props.t.txHash }}</small><b class="font-mono break-all">{{ selectedDeposit.tx_hash || '—' }}</b></div>
              <div><small>{{ props.t.fromAddress }}</small><b class="font-mono break-all">{{ selectedDeposit.from_address || '—' }}</b></div>
              <div><small>{{ props.t.toAddress }}</small><b class="font-mono break-all">{{ selectedDeposit.to_address || '—' }}</b></div>
              <div><small>{{ props.t.held }}</small><b>{{ selectedDeposit.held ? props.t.held : '—' }}</b></div>
              <div v-if="selectedDeposit.reason"><small>{{ props.t.reason }}</small><b>{{ selectedDeposit.reason }}</b></div>
              <div><small>{{ props.t.updated }}</small><b>{{ selectedDeposit.updated_at ? selectedDeposit.updated_at.slice(0, 16).replace('T', ' ') : '—' }}</b></div>
            </div>
            <p class="mt-3 flex flex-wrap gap-2">
              <button v-if="selectedDeposit.tx_hash" type="button" class="vx-btn" @click="copyText(selectedDeposit.tx_hash)">{{ props.t.copyTxId }}</button>
              <a v-if="depositExplorerUrl && selectedDeposit.tx_hash" class="vx-btn" :href="explorerTxUrl(depositExplorerUrl, selectedDeposit.tx_hash)" target="_blank" rel="noopener">{{ props.t.openExplorer }}</a>
              <button type="button" class="vx-btn" @click="tab = 'tickets'">{{ props.t.contactSupport }}</button>
            </p>
          </div>
          <div class="vx-formcard">
            <h3>{{ props.t.restrictedEvidence }}</h3>
            <p class="text-subdued">{{ props.t.foundationNotice }}</p>
          </div>
        </div>
      </div>

      <div v-else-if="tab === 'orders'" class="mt-4 text-sm">
        <div class="vx-tablecard">
          <h3>{{ props.t.ordersHistory }}</h3>
          <div class="vx-filters">
            <label>{{ props.t.pair }}
              <select v-model="orderPair"><option value="">{{ props.t.pair }}</option>
                <option v-for="m in markets" :key="m.symbol" :value="m.symbol">{{ m.symbol }}</option></select>
            </label>
            <label>{{ props.t.status }}
              <select v-model="orderStatus"><option value="">{{ props.t.status }}</option>
                <option v-for="st in orderStatuses" :key="st" :value="st">{{ st }}</option></select>
            </label>
            <label>{{ props.t.dateFrom }}<input v-model="orderFrom" type="date" /></label>
            <label>{{ props.t.dateTo }}<input v-model="orderTo" type="date" /></label>
            <a class="vx-btn" href="/api/v1/account/reports/trades.csv">{{ props.t.downloadCsv }}</a>
          </div>
          <table>
            <thead><tr><th>ID</th><th>{{ props.t.pair }}</th><th>{{ props.t.side ?? 'Side' }}</th><th>{{ props.t.price }}</th><th>{{ props.t.quantity }}</th><th>{{ props.t.filled }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="o in visibleOrders" :key="o.id">
                <td class="font-mono">{{ o.id.slice(0, 8) }}</td>
                <td><b>{{ o.symbol }}</b></td><td>{{ o.side }} {{ o.type }}</td>
                <td>{{ o.price_ticks }}</td><td>{{ o.qty_lots }}</td>
                <td>{{ o.qty_lots ? Math.round((o.filled_lots / o.qty_lots) * 100) : 0 }}%</td>
                <td><span class="vx-status" :class="o.status === 'filled' ? 'ok' : 'warn'">{{ o.status }}</span></td>
                <td><button type="button" class="vx-pillbtn" @click="selectedOrder = o">{{ props.t.viewDetail }}</button></td>
              </tr>
              <tr v-if="visibleOrders.length === 0"><td colspan="8" class="text-subdued">{{ props.t.noOrders }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.openOrders }}</h3>
          <p style="margin:0 18px 12px"><button type="button" class="vx-btn" @click="cancelAllOrders">{{ props.t.cancelAllOrders }}</button></p>
          <table>
            <thead><tr><th>ID</th><th>{{ props.t.pair }}</th><th>{{ props.t.side }}</th><th>{{ props.t.orderType }}</th><th>{{ props.t.price }}</th><th>{{ props.t.quantity }}</th><th>{{ props.t.filled }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="o in visibleOrders.filter((x) => ['open', 'partially_filled', 'pending_trigger'].includes(x.status))" :key="'open' + o.id">
                <td class="font-mono">{{ o.id.slice(0, 8) }}</td><td><b>{{ o.symbol }}</b></td>
                <td>{{ o.side }}</td><td>{{ o.type }}</td>
                <td>{{ o.price_ticks }}</td><td>{{ o.qty_lots }}</td>
                <td>{{ o.qty_lots ? Math.round((o.filled_lots / o.qty_lots) * 100) : 0 }}%</td>
                <td><span class="vx-status warn">{{ o.status }}</span></td>
                <td><button type="button" class="vx-btn" @click="cancelOrder(o.id)">{{ props.t.cancelOrder }}</button></td>
              </tr>
              <tr v-if="!visibleOrders.some((x) => ['open', 'partially_filled', 'pending_trigger'].includes(x.status))">
                <td colspan="9" class="text-subdued">{{ props.t.noOrders }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="selectedOrder" class="vx-split2">
          <div class="vx-formcard">
            <h3>{{ props.t.orderDetail }}</h3>
            <div class="vx-kv">
              <div><small>ID</small><b class="font-mono">{{ selectedOrder.id }}</b></div>
              <div><small>{{ props.t.pair }}</small><b>{{ selectedOrder.symbol }} · {{ selectedOrder.side }} {{ selectedOrder.type }}</b></div>
              <div><small>{{ props.t.price }} / {{ props.t.quantity }}</small><b>{{ selectedOrder.price_ticks }} · {{ selectedOrder.filled_lots }}/{{ selectedOrder.qty_lots }}</b></div>
              <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ selectedOrder.status }}</span></b></div>
              <div><small>{{ props.t.created }}</small><b>{{ selectedOrder.created_at.slice(0, 16).replace('T', ' ') }}</b></div>
            </div>
            <p class="mt-3 flex flex-wrap gap-2">
              <button v-if="['open', 'partially_filled', 'pending_trigger'].includes(selectedOrder.status)" type="button" class="vx-btn" @click="cancelOrder(selectedOrder.id)">{{ props.t.cancelOrder }}</button>
              <button type="button" class="vx-btn" @click="tab = 'spot'">{{ props.t.trade }}</button>
            </p>
            <h3 class="mt-4 font-semibold">{{ props.t.tradeHistory }}</h3>
            <table>
              <thead><tr><th>ID</th><th>{{ props.t.side }}</th><th>{{ props.t.price }}</th><th>{{ props.t.quantity }}</th><th>{{ props.t.updated }}</th></tr></thead>
              <tbody>
                <tr v-for="tr in selectedOrderFills" :key="tr.id">
                  <td class="font-mono">{{ tr.id.slice(0, 8) }}</td><td>{{ tradeSide(tr) }}</td>
                  <td>{{ tr.price_ticks }}</td><td>{{ tr.qty_lots }}</td>
                  <td>{{ tr.created_at.slice(0, 16).replace('T', ' ') }}</td>
                </tr>
                <tr v-if="selectedOrderFills.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noLocalTrades }}</td></tr>
              </tbody>
            </table>
          </div>
          <div class="vx-formcard"><h3>{{ props.t.restrictedEvidence }}</h3>
            <p class="text-subdued">{{ props.t.foundationNotice }}</p></div>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.tradeHistory }}</h3>
          <div class="vx-filters">
            <label>{{ props.t.pair }}
              <select v-model="tradePair"><option value="">{{ props.t.pair }}</option>
                <option v-for="m in markets" :key="m.symbol" :value="m.symbol">{{ m.symbol }}</option></select>
            </label>
            <label>{{ props.t.dateFrom }}<input v-model="tradeFrom" type="date" /></label>
            <label>{{ props.t.dateTo }}<input v-model="tradeTo" type="date" /></label>
          </div>
          <table>
            <thead><tr><th>ID</th><th>{{ props.t.pair }}</th><th>{{ props.t.side }}</th><th>{{ props.t.price }}</th><th>{{ props.t.quantity }}</th><th>{{ props.t.fee }}</th><th>{{ props.t.updated }}</th></tr></thead>
            <tbody>
              <tr v-for="tr in visibleTrades" :key="tr.id">
                <td class="font-mono">{{ tr.id.slice(0, 8) }}</td><td><b>{{ tr.symbol }}</b></td>
                <td>{{ tradeSide(tr) }}</td>
                <td>{{ tr.price_ticks }}</td><td>{{ tr.qty_lots }}</td>
                <td>{{ tradeFee(tr) }}</td>
                <td>{{ tr.created_at.slice(0, 16).replace('T', ' ') }}</td>
              </tr>
              <tr v-if="visibleTrades.length === 0"><td colspan="7" class="text-subdued">{{ props.t.noLocalTrades }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div v-else-if="tab === 'reports'" class="mt-4 text-sm">
        <h3 class="font-semibold">{{ props.t.pnlReport }} ({{ pnlMethod }})</h3>
        <p v-if="pnl.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
        <ul v-else>
          <li v-for="(row, i) in pnl" :key="i">
            {{ row.symbol }} · realized {{ row.realized_pnl_quote_atomic }} · {{ row.valuation }}
          </li>
        </ul>
        <div class="vx-filters mt-3">
          <label>{{ props.t.dateFrom }}<input v-model="stmtFrom" type="date" /></label>
          <label>{{ props.t.dateTo }}<input v-model="stmtTo" type="date" /></label>
          <button type="button" class="vx-btn" @click="loadStatement">{{ props.t.filter }}</button>
        </div>
        <div class="mt-3 flex gap-4">
          <a class="underline" :href="statementCsvHref">{{ props.t.statement }} CSV</a>
          <a class="underline" href="/api/v1/account/reports/trades.csv">{{ props.t.recentTrades }} CSV</a>
        </div>
      </div>

      <div v-else-if="tab === 'security'" class="mt-4 space-y-3 text-sm">
        <div class="vx-banner">
          <div class="vx-banner-copy">
            <span class="vx-eyebrow">VELIX / ACCOUNT</span>
            <h3>{{ props.t.securityCenter }}<em>.</em></h3>
            <p>{{ props.t.foundationNotice }}</p>
          </div>
          <div class="vx-banner-art"><img :src="securityArt" alt="" /></div>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.securityCenter }}</h3>
          <table>
            <thead><tr><th>{{ props.t.securityCenter }}</th><th>{{ props.t.status }}</th></tr></thead>
            <tbody>
              <tr v-for="(v, k) in security" :key="k"><td>{{ k }}</td><td><span class="vx-status">{{ String(v) }}</span></td></tr>
              <tr v-if="Object.keys(security).length === 0"><td colspan="2" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="flex flex-wrap gap-2">
          <a class="vx-btn vx-btn-dark" href="#auth">{{ props.t.enrolMfa }}</a>
          <a class="vx-btn" href="#auth">{{ props.t.sessionsDevices }}</a>
        </div>
        <div class="flex flex-wrap gap-2">
          <input v-model="stepUpPassword" type="password" class="rounded border border-line px-2 py-1" :placeholder="props.t.stepUp" :aria-label="props.t.stepUp" />
          <input v-model="currentPassword" type="password" class="rounded border border-line px-2 py-1" :placeholder="props.t.currentPassword" :aria-label="props.t.currentPassword" />
          <input v-model="newPassword" type="password" class="rounded border border-line px-2 py-1" :placeholder="props.t.newPassword" :aria-label="props.t.newPassword" />
          <button class="rounded-full bg-accent px-3 py-1 font-semibold" @click="changePassword">
            {{ props.t.changePassword }}
          </button>
        </div>
        <h3 class="font-semibold">{{ props.t.loginHistory }}</h3>
        <p v-if="loginEvents.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
        <ul v-else>
          <li v-for="e in loginEvents" :key="e.id">
            {{ e.created_at }} · {{ e.success ? 'ok' : (e.reason ?? 'failed') }} · {{ e.ip ?? '' }}
          </li>
        </ul>
      </div>

      <div v-else-if="tab === 'apiKeys'" class="mt-4 text-sm">
        <div class="vx-banner">
          <div class="vx-banner-copy">
            <span class="vx-eyebrow">VELIX / ACCOUNT</span>
            <h3>{{ props.t.buildWithApi }}<em>.</em></h3>
            <p>{{ props.t.foundationNotice }}</p>
          </div>
          <div class="vx-banner-art"><img :src="securityArt" alt="" /></div>
        </div>
        <div class="vx-tablecard">
          <h3>{{ props.t.apiKeys }}</h3>
          <div class="vx-filters">
            <label>{{ props.t.stepUp }}<input v-model="stepUpPassword" type="password" :placeholder="props.t.stepUp" /></label>
            <label>{{ props.t.keyName }}<input v-model="keyName" :placeholder="props.t.keyName" /></label>
            <label>{{ props.t.scopes }}
              <select v-model="keyScope"><option value="read">read</option><option value="trade">trade</option></select>
            </label>
            <label>{{ props.t.ipAllowlist }}<input v-model="keyIpAllowlist" placeholder="1.2.3.4, 5.6.7.8" /></label>
            <label>{{ props.t.keyExpiry }}<input v-model="keyExpiry" type="datetime-local" /></label>
            <button type="button" class="vx-btn vx-btn-dark" @click="createKey">{{ props.t.createApiKey }}</button>
          </div>
          <p v-if="newSecret" class="vx-noticebox break-all">{{ props.t.secretOnce }}: <code>{{ newSecret }}</code></p>
          <table>
            <thead><tr><th>{{ props.t.keyName }}</th><th>{{ props.t.scopes }}</th><th>{{ props.t.ipAllowlist }}</th><th>{{ props.t.expiresAt }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="k in apiKeys" :key="k.id">
                <td><b>{{ k.name }}</b> · {{ k.prefix }}…</td>
                <td>{{ k.scopes.join(', ') }}</td>
                <td>{{ (k.ip_allowlist ?? []).join(', ') || '—' }}</td>
                <td>{{ k.expires_at ? k.expires_at.slice(0, 10) : '—' }}</td>
                <td>{{ (k.last_used_at ?? k.created_at).slice(0, 10) }}</td>
                <td><span class="vx-status" :class="k.revoked_at ? 'warn' : 'ok'">{{ k.revoked_at ? 'revoked' : 'active' }}</span></td>
                <td><button v-if="!k.revoked_at" type="button" class="vx-btn" @click="rotateKey(k.id)">{{ props.t.rotateKey }}</button>
                <button v-if="!k.revoked_at" type="button" class="vx-btn" @click="revokeKey(k.id)">{{ props.t.revoke }}</button></td>
              </tr>
              <tr v-if="apiKeys.length === 0"><td colspan="7" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div v-else-if="tab === 'notifications'" class="mt-4 text-sm">
        <div class="vx-tablecard">
          <h3>{{ props.t.notifications }}</h3>
          <div class="vx-filters">
            <button type="button" class="vx-btn vx-btn-dark" @click="markAllRead">{{ props.t.markAllRead }}</button>
            <span class="text-subdued">{{ unread }}</span>
          </div>
          <table>
            <thead><tr><th>{{ props.t.notifications }}</th><th>{{ props.t.category }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
            <tbody>
              <tr v-for="n in notifications" :key="n.id">
                <td :class="n.read_at ? 'text-subdued' : 'font-semibold'">{{ n.detail ?? n.kind }}</td>
                <td>{{ n.kind }}</td>
                <td>{{ n.created_at.slice(0, 16).replace('T', ' ') }}</td>
                <td><span class="vx-status" :class="n.read_at ? '' : 'ok'">{{ n.read_at ? 'read' : 'unread' }}</span></td>
                <td><button v-if="!n.read_at" type="button" class="vx-btn" @click="markRead(n.id)">{{ props.t.markRead }}</button></td>
              </tr>
              <tr v-if="notifications.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="vx-formcard">
          <h3>{{ props.t.preferences }}</h3>
          <div class="grid gap-2">
            <label class="flex gap-2"><input v-model="prefs.trades" type="checkbox" /> trades</label>
            <label class="flex gap-2"><input v-model="prefs.deposits" type="checkbox" /> deposits</label>
            <label class="flex gap-2"><input v-model="prefs.withdrawals" type="checkbox" /> withdrawals</label>
            <label class="flex gap-2"><input v-model="prefs.security" type="checkbox" /> security</label>
            <label class="flex gap-2"><input v-model="prefs.email" type="checkbox" /> email ({{ props.t.emailIntent }})</label>
          </div>
          <button type="button" class="vx-btn vx-btn-dark mt-3" @click="savePrefs">{{ props.t.confirm }}</button>
        </div>
      </div>

      <div v-else-if="tab === 'settings'" class="mt-4 text-sm">
        <div class="vx-banner">
          <div class="vx-banner-copy">
            <span class="vx-eyebrow">VELIX / ACCOUNT</span>
            <h3>{{ props.t.profile }}<em>.</em></h3>
            <p>{{ props.t.foundationNotice }}</p>
          </div>
          <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
        </div>
        <div class="vx-tablecard" style="padding: 22px">
          <h3 style="margin: 0 0 14px">{{ props.t.profile }}</h3>
          <p>{{ props.t.language }} · {{ props.t.settings }}</p>
          <div class="vx-filters">
            <label>{{ props.t.timezone }}
              <select v-model="profileTimezone">
                <option value="UTC">UTC</option>
                <option value="Asia/Tehran">Asia/Tehran</option>
                <option value="Asia/Dubai">Asia/Dubai</option>
                <option value="Europe/London">Europe/London</option>
                <option value="Europe/Berlin">Europe/Berlin</option>
                <option value="America/New_York">America/New_York</option>
                <option value="Asia/Shanghai">Asia/Shanghai</option>
                <option value="Asia/Tokyo">Asia/Tokyo</option>
              </select>
            </label>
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
            <button type="button" class="vx-btn vx-btn-dark" @click="saveLanguage">{{ props.t.saveProfile }}</button>
          </div>
          <p class="text-subdued">{{ props.t.emailDeliveryUnavailable }}</p>
        </div>
      </div>
    </template>
  </section>
</template>
