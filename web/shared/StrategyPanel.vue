<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import identityArt from './assets/identity.webp'
import tradeArt from './assets/trade.webp'

// Phase 8 copy/DCA panel: real APIs, honest disabled/empty states.
// Leaders show actual local fills only; performance is unavailable,
// never estimated. No profit share.
const props = defineProps<{ t: Record<string, string> }>()

interface Leader { leader_id: string; handle: string; followers: number; local_fills: number; performance: string }
interface Sub { id: string; symbol: string; state: string }
interface Plan { id: string; symbol: string; interval: string; state: string; next_slot_utc: string }

const enabled = ref(false)
const leaders = ref<Leader[]>([])
const subs = ref<Sub[]>([])
const plans = ref<Plan[]>([])
const error = ref('')
const handle = ref('')
const notice = ref('')
const leadRows = ref<Record<string, unknown>[]>([])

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
    const dash = await api<Record<string, unknown>>('/api/v1/copy/leader-dashboard')
    const earn = await api<Record<string, unknown>>('/api/v1/copy/earnings').catch(() => null)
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

async function applyLeader() {
  notice.value = ''
  try {
    await api('/api/v1/copy/leader-applications', {
      method: 'POST',
      body: JSON.stringify({ handle: handle.value, bio: '', agreement_version: 'v1' }),
    })
    notice.value = 'pending'
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'failed'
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
          <button type="submit" class="vx-btn vx-btn-accent" :disabled="!enabled">{{ props.t.confirm }}</button>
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
        <span class="vx-status warn">{{ props.t.strategiesDisabled }}</span>
      </div>
    </div>
    <div v-else class="vx-tablecard"><div class="vx-directory-empty">{{ props.t.noLeaders }}</div></div>
    <div class="vx-tablecard">
      <h3>{{ props.t.activityRecords }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="sub in subs" :key="sub.id"><td><b>{{ sub.symbol }}</b></td><td><span class="vx-status warn">{{ sub.state }}</span></td></tr>
          <tr v-if="subs.length === 0"><td colspan="2" class="text-subdued">{{ props.t.noResults }}</td></tr>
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
    <div v-for="sec in [props.t.copyPortfolio, props.t.copySetup, props.t.copyHistory, props.t.leadTraderProfile, props.t.copyDetail]" :key="sec" class="vx-tablecard">
      <h3>{{ sec }}</h3>
      <table><thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.status }}</th></tr></thead>
      <tbody>
        <tr v-for="sub in subs" :key="sec + sub.id"><td><b>{{ sub.symbol }}</b></td><td><span class="vx-status warn">{{ sub.state }}</span></td></tr>
        <tr v-if="subs.length === 0"><td colspan="2" class="text-subdued">{{ enabled ? props.t.noResults : props.t.strategiesDisabled }}</td></tr>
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
      <div v-for="pair in ['ETH / USDT', 'SOL / USDT']" :key="pair" class="vx-leadercard">
        <div class="vx-initial">{{ pair.slice(0, 1) }}</div>
        <span class="vx-eyebrow">{{ props.t.dcaPlans }}</span>
        <h3>{{ pair }}</h3>
        <p>{{ props.t.foundationNotice }}</p>
        <span class="vx-status warn">{{ enabled ? props.t.dcaPlans : props.t.strategiesDisabled }}</span>
      </div>
    </div>
    <div v-for="sec in [props.t.createDcaPlan, props.t.dcaDetail, props.t.dcaHistory, props.t.recurringPlans]" :key="sec" class="vx-tablecard">
      <h3>{{ sec }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="plan in plans" :key="sec + plan.id">
            <td><b>{{ plan.symbol }}</b> · {{ plan.interval }}</td>
            <td>{{ plan.next_slot_utc.slice(0, 16).replace('T', ' ') }}</td>
            <td><span class="vx-status warn">{{ plan.state }}</span></td>
          </tr>
          <tr v-if="plans.length === 0"><td colspan="3" class="text-subdued">{{ enabled ? props.t.noDcaPlans : props.t.strategiesDisabled }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="vx-tablecard">
      <h3>{{ props.t.dcaPlans }}</h3>
      <table>
        <thead><tr><th>{{ props.t.pair }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="plan in plans" :key="plan.id">
            <td><b>{{ plan.symbol }}</b> · {{ plan.interval }}</td>
            <td>{{ plan.next_slot_utc.slice(0, 16).replace('T', ' ') }}</td>
            <td><span class="vx-status warn">{{ plan.state }}</span></td>
          </tr>
          <tr v-if="plans.length === 0"><td colspan="3" class="text-subdued">{{ props.t.noDcaPlans }}</td></tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
