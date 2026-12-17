<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'
import {
  defaultMarketSymbol, isSelectableSymbol, marketOptions, type MarketLike,
} from './markets'
import identityArt from './assets/identity.svg'
import tradeArt from './assets/trade.svg'

// Phase 8 copy/DCA panel: real APIs, honest disabled/empty states.
// Leaders show actual local fills only; performance is unavailable,
// never estimated. No profit share.
const props = defineProps<{ t: Record<string, string> }>()

interface Leader { leader_id: string; handle: string; followers: number; local_fills: number; performance: string; status?: string }
interface Sub { id: string; symbol: string; state: string; allocation_quote_atomic?: string }
interface Plan { id: string; symbol: string; interval: string; state: string; next_slot_utc: string; amount_quote_atomic?: string; spent_quote_atomic?: string }

const enabled = ref(false)
const leaders = ref<Leader[]>([])
const subs = ref<Sub[]>([])
const plans = ref<Plan[]>([])
const markets = ref<MarketLike[]>([])
// V24: DCA create form with a live-market picker. Options come from
// GET /api/v1/public/markets; disabled/halted markets are shown with
// their status and are never selectable (see markets.ts).
const dcaSymbol = ref('')
const dcaInterval = ref('daily')
const dcaAnchor = ref('')
const dcaAmount = ref('')
const dcaTotalCap = ref('')
const dcaNotice = ref('')
const dcaOptions = computed(() => marketOptions(markets.value))
const dcaCanCreate = computed(() =>
  enabled.value && isSelectableSymbol(markets.value, dcaSymbol.value))
const error = ref('')
const handle = ref('')
const bio = ref('')
const approach = ref('')
const agreement = ref(false)
const notice = ref('')
const leadRows = ref<Record<string, unknown>[]>([])
const earningsAtomic = ref('0')
const claimNotice = ref('')
const previewLeader = ref('')
const previewSymbol = ref('')
const previewAllocation = ref('')
const copyPreview = ref<Record<string, unknown> | null>(null)

async function load() {
  error.value = ''
  try {
    const pub = await api<{ enabled: boolean; leaders: Leader[] }>('/api/v1/public/copy/leaders')
    enabled.value = pub.enabled
    leaders.value = pub.leaders
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'unavailable'
  }
  try {
    const m = await api<{ markets: MarketLike[] }>('/api/v1/public/markets')
    markets.value = m.markets
    if (!isSelectableSymbol(markets.value, dcaSymbol.value)) {
      dcaSymbol.value = defaultMarketSymbol(markets.value)
    }
  } catch {
    markets.value = []
  }
  try {
    const dash = await api<Record<string, unknown>>('/api/v1/copy/leader-dashboard')
    const earn = await api<Record<string, unknown>>('/api/v1/copy/earnings').catch(() => null)
    if (earn && typeof earn.earnings_atomic === 'string') earningsAtomic.value = earn.earnings_atomic
    leadRows.value = [dash, ...(earn ? [earn] : [])].filter(Boolean) as Record<string, unknown>[]
  } catch { leadRows.value = [] }
  try {
    const s = await api<{ subscriptions: Sub[] }>('/api/v1/copy/subscriptions')
    subs.value = s.subscriptions
    const p = await api<{ plans: Plan[] }>('/api/v1/dca/plans')
    plans.value = p.plans
  } catch {
    subs.value = []
    plans.value = []
  }
}

async function previewCopy() {
  notice.value = ''
  copyPreview.value = null
  try {
    copyPreview.value = await api<Record<string, unknown>>('/api/v1/copy/preview', {
      method: 'POST',
      body: JSON.stringify({
        leader_id: previewLeader.value,
        symbol: previewSymbol.value,
        allocation_quote_atomic: previewAllocation.value,
      }),
    })
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

async function claimEarnings() {
  claimNotice.value = ''
  try {
    const res = await api<Record<string, unknown>>('/api/v1/lead/earnings/claim', {
      method: 'POST',
      body: JSON.stringify({
        amount_atomic: earningsAtomic.value,
        idempotency_key: `claim-${Date.now()}`,
      }),
    })
    claimNotice.value = `${props.t.claimRecorded}: ${String((res.claim as Record<string, unknown> | undefined)?.id ?? (res as Record<string, unknown>).id ?? '')}`
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

async function applyLeader() {
  notice.value = ''
  try {
    // applyLeaderBody takes handle/bio/agreement_version only; the
    // trading approach has no dedicated field, so it is composed into
    // the bio (labelled), the same intake pattern as affiliate/listing.
    const composed = [bio.value, approach.value ? `Trading approach: ${approach.value}` : ''].filter(Boolean).join('\n')
    await api('/api/v1/copy/leader-applications', {
      method: 'POST',
      body: JSON.stringify({ handle: handle.value, bio: composed, agreement_version: 'v1' }),
    })
    notice.value = 'pending'
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}

async function createDcaPlan() {
  dcaNotice.value = ''
  if (!dcaCanCreate.value) {
    dcaNotice.value = props.t.noSelectableMarkets ?? 'No market is currently enabled for DCA plans'
    return
  }
  try {
    const anchor = dcaAnchor.value
      ? new Date(dcaAnchor.value).toISOString()
      : new Date().toISOString()
    const res = await api<Record<string, unknown>>('/api/v1/dca/plans', {
      method: 'POST',
      body: JSON.stringify({
        symbol: dcaSymbol.value,
        interval: dcaInterval.value,
        anchor_utc: anchor,
        amount_quote_atomic: dcaAmount.value,
        total_cap_quote_atomic: dcaTotalCap.value,
        consent_version: 'v1',
        idempotency_key: `dca-${Date.now()}`,
      }),
    })
    const plan = res.plan as Record<string, unknown> | undefined
    dcaNotice.value = `${props.t.dcaPlanCreated}: ${String(plan?.id ?? '')}`
    await load()
  } catch (e) {
    dcaNotice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
  }
}

onMounted(load)
</script>

<template>
  <section data-testid="strategy-panel">
    <div class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / STRATEGIES</span>
        <h3>{{ props.t.copyTrading }}<em>.</em></h3>
        <p>{{ props.t.strategyRisk }}</p>
        <p v-if="!enabled">{{ props.t.strategiesDisabled }}</p>
        <form class="flex flex-wrap gap-2" @submit.prevent="applyLeader">
          <input v-model="handle" class="rounded-[11px] border border-line px-3 py-2 text-sm"
            :placeholder="props.t.copyLeaders" :disabled="!enabled" />
          <input v-model="bio" class="rounded-[11px] border border-line px-3 py-2 text-sm"
            :placeholder="props.t.biography" :disabled="!enabled" />
          <input v-model="approach" class="rounded-[11px] border border-line px-3 py-2 text-sm"
            :placeholder="props.t.tradingApproach" :disabled="!enabled" />
          <label class="flex items-center gap-2 text-sm">
            <input v-model="agreement" type="checkbox" required :disabled="!enabled" /> {{ props.t.acceptAgreement }}
          </label>
          <button type="submit" class="vx-btn vx-btn-accent" :disabled="!enabled || !agreement">{{ props.t.confirm }}</button>
        </form>
        <p v-if="notice" class="text-sm">{{ notice }}</p>
        <p v-if="error" class="text-sm">{{ error }}</p>
      </div>
      <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
    </div>
    <div v-if="leaders.length" class="vx-cardgrid3">
      <div v-for="l in leaders" :key="l.leader_id" class="vx-leadercard">
        <div class="vx-initial">{{ l.handle.slice(0, 1).toUpperCase() }}</div>
        <span class="vx-eyebrow">{{ props.t.copyLeaders }}</span>
        <h3>{{ l.handle }}</h3>
        <p>{{ l.followers }} · {{ l.local_fills }} · {{ l.performance }}</p>
        <span class="vx-status warn">{{ l.status ?? '—' }}</span>
      </div>
    </div>
    <div v-else class="vx-tablecard"><div class="vx-directory-empty">{{ props.t.noLeaders }}</div></div>
    <div class="vx-tablecard">
      <h3>{{ props.t.activityRecords }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.allocation }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="sub in subs" :key="sub.id"><td><b>{{ sub.symbol }}</b></td><td>{{ sub.allocation_quote_atomic != null ? formatAssetAtomic(sub.allocation_quote_atomic, 'USDT') : '—' }}</td><td><span class="vx-status warn">{{ sub.state }}</span></td></tr>
          <tr v-if="subs.length === 0"><td colspan="3" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="vx-split2">
      <div class="vx-formcard">
        <h3>{{ props.t.becomeLeadTrader }}</h3>
        <p class="text-subdued">{{ props.t.strategyRisk }}</p>
        <p v-if="!enabled" class="text-subdued">{{ props.t.strategiesDisabled }}</p>
      </div>
      <div class="vx-formcard"><h3>{{ props.t.operationalGuardrails }}</h3>
        <p class="text-subdued">{{ props.t.foundationNotice }}</p></div>
    </div>
    <div v-for="sec in [props.t.leadDashboard, props.t.leadEarnings]" :key="sec" class="vx-tablecard">
      <h3>{{ sec }}</h3>
      <table><thead><tr><th>{{ props.t.subject }}</th><th>{{ props.t.status }}</th></tr></thead>
      <tbody>
        <tr v-for="(row, i) in leadRows" :key="(sec ?? '') + i">
          <td>{{ (row.leader as Record<string, unknown> | undefined)?.handle ?? row.note ?? '—' }}</td>
          <td><span class="vx-status warn">{{ enabled ? props.t.noResults : props.t.strategiesDisabled }}</span></td>
        </tr>
        <tr v-if="leadRows.length === 0"><td colspan="2" class="text-subdued">{{ enabled ? props.t.noResults : props.t.strategiesDisabled }}</td></tr>
      </tbody></table>
    </div>
    <div class="vx-split2">
      <div class="vx-formcard">
        <h3>{{ props.t.previewCopy }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.copyLeaders }}
            <select v-model="previewLeader">
              <option value="">{{ props.t.copyLeaders }}</option>
              <option v-for="l in leaders" :key="l.leader_id" :value="l.leader_id">{{ l.handle ?? l.leader_id }}</option>
            </select>
          </label>
          <label>{{ props.t.pair }}<input v-model="previewSymbol" placeholder="ETHUSDT" /></label>
          <label>{{ props.t.allocation }}<input v-model="previewAllocation" placeholder="1000000" /></label>
          <button type="button" class="vx-btn vx-btn-dark" @click="previewCopy">{{ props.t.previewCopy }}</button>
        </div>
        <p v-if="copyPreview" class="vx-noticebox">{{ props.t.previewResult }}: {{ JSON.stringify(copyPreview) }}</p>
      </div>
      <div class="vx-formcard">
        <h3>{{ props.t.claimEarnings }}</h3>
        <p class="text-subdued">{{ props.t.leadEarnings }}: {{ earningsAtomic }}</p>
        <p v-if="earningsAtomic === '0'" class="text-subdued">{{ props.t.noClaimableEarnings }}</p>
        <p v-if="claimNotice" class="vx-noticebox">{{ claimNotice }}</p>
        <button type="button" class="vx-btn vx-btn-dark" :disabled="earningsAtomic === '0'" @click="claimEarnings">{{ props.t.claimEarnings }}</button>
      </div>
    </div>
    <div v-for="sec in [props.t.copyPortfolio, props.t.copySetup, props.t.copyHistory, props.t.leadTraderProfile, props.t.copyDetail]" :key="sec" class="vx-tablecard">
      <h3>{{ sec }}</h3>
      <table><thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.allocation }}</th><th>{{ props.t.status }}</th></tr></thead>
      <tbody>
        <tr v-for="sub in subs" :key="sec + sub.id"><td><b>{{ sub.symbol }}</b></td><td>{{ sub.allocation_quote_atomic != null ? formatAssetAtomic(sub.allocation_quote_atomic, 'USDT') : '—' }}</td><td><span class="vx-status warn">{{ sub.state }}</span></td></tr>
        <tr v-if="subs.length === 0"><td colspan="3" class="text-subdued">{{ enabled ? props.t.noResults : props.t.strategiesDisabled }}</td></tr>
      </tbody></table>
    </div>
    <div class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / STRATEGIES</span>
        <h3>{{ props.t.dca }}<em>.</em></h3>
        <p>{{ props.t.strategyRisk }}</p>
        <p v-if="!enabled">{{ props.t.strategiesDisabled }}</p>
      </div>
      <div class="vx-banner-art"><img :src="tradeArt" alt="" /></div>
    </div>
    <div class="vx-cardgrid3">
      <div v-for="m in markets" :key="m.symbol" class="vx-leadercard">
        <div class="vx-initial">{{ m.symbol.slice(0, 1) }}</div>
        <span class="vx-eyebrow">{{ props.t.dcaPlans }}</span>
        <h3>{{ m.symbol.replace(/USDT$/, '/USDT') }}</h3>
        <p>{{ props.t.foundationNotice }}</p>
        <span class="vx-status warn">{{ m.status }}</span>
      </div>
      <div v-if="markets.length === 0" class="vx-leadercard">
        <span class="vx-eyebrow">{{ props.t.dcaPlans }}</span>
        <h3>—</h3>
        <p>{{ props.t.noResults }}</p>
      </div>
    </div>
    <div class="vx-formcard" data-testid="dca-create-form">
      <h3>{{ props.t.createDcaPlan }}</h3>
      <p v-if="!enabled" class="text-subdued">{{ props.t.strategiesDisabled }}</p>
      <p v-else-if="!dcaCanCreate" class="text-subdued">{{ props.t.noSelectableMarkets }}</p>
      <form class="vx-filters" @submit.prevent="createDcaPlan">
        <label>{{ props.t.selectMarket }}
          <select v-model="dcaSymbol" data-testid="dca-market-picker" :disabled="!enabled">
            <option value="" disabled>{{ props.t.selectMarket }}</option>
            <option v-for="o in dcaOptions" :key="o.symbol" :value="o.symbol"
              :disabled="!o.selectable">{{ o.label }}</option>
          </select>
        </label>
        <label>{{ props.t.dcaInterval }}
          <select v-model="dcaInterval" :disabled="!enabled">
            <option value="daily">daily</option>
            <option value="weekly">weekly</option>
            <option value="monthly">monthly</option>
          </select>
        </label>
        <label>{{ props.t.dcaAnchorUtc }}
          <input v-model="dcaAnchor" type="datetime-local" :disabled="!enabled" />
        </label>
        <label>{{ props.t.amountPerRun }}
          <input v-model="dcaAmount" placeholder="1000000" required :disabled="!enabled" />
        </label>
        <label>{{ props.t.dcaTotalCap }}
          <input v-model="dcaTotalCap" placeholder="10000000" required :disabled="!enabled" />
        </label>
        <button type="submit" class="vx-btn vx-btn-dark" :disabled="!dcaCanCreate">
          {{ props.t.createDcaPlan }}
        </button>
      </form>
      <p v-if="dcaNotice" class="vx-noticebox">{{ dcaNotice }}</p>
    </div>
    <div v-for="sec in [props.t.dcaDetail, props.t.dcaHistory, props.t.recurringPlans]" :key="sec" class="vx-tablecard">
      <h3>{{ sec }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.amountPerRun }}</th><th>{{ props.t.nextRun }}</th><th>{{ props.t.spent }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="plan in plans" :key="sec + plan.id">
            <td><b>{{ plan.symbol }}</b> · {{ plan.interval }}</td>
            <td>{{ plan.amount_quote_atomic != null ? formatAssetAtomic(plan.amount_quote_atomic, 'USDT') : '—' }}</td>
            <td>{{ plan.next_slot_utc.slice(0, 16).replace('T', ' ') }}</td>
            <td>{{ plan.spent_quote_atomic != null ? formatAssetAtomic(plan.spent_quote_atomic, 'USDT') : '—' }}</td>
            <td><span class="vx-status warn">{{ plan.state }}</span></td>
          </tr>
          <tr v-if="plans.length === 0"><td colspan="5" class="text-subdued">{{ enabled ? props.t.noDcaPlans : props.t.strategiesDisabled }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="vx-tablecard">
      <h3>{{ props.t.dcaPlans }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.amountPerRun }}</th><th>{{ props.t.nextRun }}</th><th>{{ props.t.spent }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="plan in plans" :key="plan.id">
            <td><b>{{ plan.symbol }}</b> · {{ plan.interval }}</td>
            <td>{{ plan.amount_quote_atomic != null ? formatAssetAtomic(plan.amount_quote_atomic, 'USDT') : '—' }}</td>
            <td>{{ plan.next_slot_utc.slice(0, 16).replace('T', ' ') }}</td>
            <td>{{ plan.spent_quote_atomic != null ? formatAssetAtomic(plan.spent_quote_atomic, 'USDT') : '—' }}</td>
            <td><span class="vx-status warn">{{ plan.state }}</span></td>
          </tr>
          <tr v-if="plans.length === 0"><td colspan="5" class="text-subdued">{{ props.t.noDcaPlans }}</td></tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
