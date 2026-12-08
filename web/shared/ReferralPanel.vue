<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'
import walletArt from './assets/wallet.svg'

// Referral/affiliate panel: trader dashboard (code/link copy, masked
// referrals, real commission records, verify-by-UID, affiliate apply),
// admin growth (policy/affiliate/payout review, accrual run, abuse
// flags), support redacted counts. Commission defaults disabled/rate 0.
const props = defineProps<{ t: Record<string, string>; workspace: 'trader' | 'admin' | 'support' }>()

const error = ref('')
const notice = ref('')
const data = ref<Record<string, unknown> | null>(null)
const verifyUid = ref('')
const verifyResult = ref<Record<string, unknown> | null>(null)
const requestedCode = ref('')
const rateBps = ref('0')
const payoutUid = ref('')
const payoutAsset = ref('USDT')
const payoutAmount = ref('')
// V20: referral-dashboard date filter; admin growth type filter.
const refFrom = ref('')
const refTo = ref('')
const growthType = ref('')
const visibleReferrals = computed(() =>
  referrals.value.filter((row) => {
    const d = String(row.joined_at ?? '').slice(0, 10)
    if (refFrom.value && d < refFrom.value) return false
    if (refTo.value && d > refTo.value) return false
    return true
  }),
)
function goTerms() {
  location.hash = '#/terms'
  document.getElementById('public')?.scrollIntoView({ behavior: 'smooth' })
}

const endpoint = computed(() =>
  props.workspace === 'trader'
    ? '/api/v1/referral/dashboard'
    : props.workspace === 'admin'
      ? '/staff/v1/admin/growth'
      : '/staff/v1/cs/referral/counts',
)

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    data.value = await api<Record<string, unknown>>(endpoint.value)
  } catch (e) {
    data.value = null
    fail(e)
  }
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

const referrals = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.referrals) ? (data.value.referrals as Record<string, unknown>[]) : [],
)
const applications = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.affiliate_applications)
    ? (data.value.affiliate_applications as Record<string, unknown>[])
    : [],
)
const policies = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.policies) ? (data.value.policies as Record<string, unknown>[]) : [],
)
const payouts = computed<Record<string, unknown>[]>(() =>
  Array.isArray(data.value?.payouts) ? (data.value.payouts as Record<string, unknown>[]) : [],
)
const commissionEnabled = computed(
  () =>
    (data.value?.commission as Record<string, unknown> | undefined)?.policy_enabled === true ||
    (data.value?.effective_policy as Record<string, unknown> | undefined)?.enabled === true,
)

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notice.value = props.t.copyCode ?? ''
  } catch {
    notice.value = text
  }
}

const verify = () =>
  act(async () => {
    verifyResult.value = await api<Record<string, unknown>>(
      `/api/v1/referral/verify?uid=${encodeURIComponent(verifyUid.value)}`,
    )
  })

const applyAffiliate = () =>
  act(async () => {
    await api('/api/v1/referral/affiliate/apply', {
      method: 'POST',
      body: JSON.stringify({ requested_code: requestedCode.value }),
    })
    requestedCode.value = ''
  })

const proposePolicy = () =>
  act(async () => {
    await api('/staff/v1/admin/growth/policy', {
      method: 'POST',
      body: JSON.stringify({ enabled: Number(rateBps.value) > 0, rate_bps: Number(rateBps.value) }),
    })
  })

const review = (path: string, approve: boolean) =>
  act(async () => {
    await api(path, { method: 'POST', body: JSON.stringify({ approve }) })
  })

const accrue = () =>
  act(async () => {
    verifyResult.value = await api<Record<string, unknown>>('/staff/v1/admin/growth/accrue', {
      method: 'POST',
      body: JSON.stringify({}),
    })
  })

const proposePayout = () =>
  act(async () => {
    await api('/staff/v1/admin/growth/payouts', {
      method: 'POST',
      body: JSON.stringify({
        referrer_uid: payoutUid.value,
        asset_id: payoutAsset.value,
        amount_atomic: payoutAmount.value,
      }),
    })
    payoutAmount.value = ''
  })

onMounted(load)
</script>

<template>
  <section class="mb-10" data-testid="referral-panel">
    <div v-if="props.workspace === 'trader'" class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / ACCOUNT</span>
        <h3>{{ props.t.referral }}<em>.</em></h3>
        <p>{{ props.t.commissionDisabled }}</p>
        <button v-if="data" type="button" class="vx-btn vx-btn-accent" @click="copyText(String(data.link_path))">
          {{ props.t.copyCode }} {{ props.t.referralLink }} ↗
        </button>
      </div>
      <div class="vx-banner-art">
        <img :src="walletArt" alt="" />
        <span class="vx-art-tag">BUILT FOR WHAT'S NEXT</span>
      </div>
    </div>
    <h2 v-else class="text-lg font-bold">{{ props.t.growth }}</h2>
    <p v-if="!commissionEnabled" class="mt-2 text-sm text-subdued">{{ props.t.commissionDisabled }}</p>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>
    <button class="mt-3 rounded-full border border-line px-3 py-1 text-sm" @click="load">
      {{ props.t.refresh }}
    </button>

    <div v-if="props.workspace === 'trader' && data" class="mt-4 space-y-3 text-sm">
      <p>
        {{ props.t.referralCode }}: <strong>{{ data.code }}</strong> · {{ props.t.affiliate }}:
        {{ data.tier }} / {{ data.affiliate_status }}
        <button class="ms-2 rounded-full border border-line px-2 py-0.5" @click="copyText(String(data.code))">
          {{ props.t.copyCode }}
        </button>
      </p>
      <p>
        {{ props.t.referralLink }}: <code>{{ data.link_path }}</code>
        <button
          class="ms-2 rounded-full border border-line px-2 py-0.5"
          @click="copyText(String(data.link_path))"
        >
          {{ props.t.copyCode }}
        </button>
      </p>
      <p>
        {{ props.t.referredUsers }}: {{ data.referred_count }} · {{ props.t.activeReferrals }}:
        {{ data.active_count }}
        <button class="ms-2 rounded-full border border-line px-2 py-0.5" @click="goTerms">
          {{ props.t.viewProgramTerms }}
        </button>
      </p>
      <div class="vx-tablecard">
        <h3>{{ props.t.referral }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.dateFrom }}<input v-model="refFrom" type="date" /></label>
          <label>{{ props.t.dateTo }}<input v-model="refTo" type="date" /></label>
        </div>
        <table>
          <thead><tr><th>{{ props.t.referredUsers }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.status }}</th><th>{{ props.t.reward }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in visibleReferrals" :key="i">
              <td class="font-mono">{{ row.uid_masked }}</td>
              <td>{{ String(row.joined_at).slice(0, 10) }}</td>
              <td><span class="vx-status">{{ row.status }}</span></td>
              <td>{{ JSON.stringify((row.reward as Record<string, unknown> | undefined)?.accrued ?? []) }}</td>
            </tr>
            <tr v-if="visibleReferrals.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
      </div>
      <p class="text-sm text-subdued">
        Commission — policy enabled: {{ (data.commission as Record<string, unknown> | undefined)?.policy_enabled ?? '—' }} ·
        rate: {{ (data.commission as Record<string, unknown> | undefined)?.rate_bps ?? '—' }}bps ·
        accrued: {{ (data.commission as Record<string, unknown> | undefined)?.accrued ?? '—' }} ·
        paid: {{ (data.commission as Record<string, unknown> | undefined)?.paid ?? '—' }}
      </p>
      <div class="flex flex-wrap gap-2">
        <input
          v-model="verifyUid"
          class="rounded-[11px] border border-line px-2 py-1"
          placeholder="10-digit UID" inputmode="numeric" maxlength="10"
          :aria-label="props.t.verifyReferral"
        />
        <button class="rounded-full border border-line px-3 py-1" @click="verify">
          {{ props.t.verifyReferral }}
        </button>
      </div>
      <div class="flex flex-wrap gap-2">
        <input
          v-model="requestedCode"
          class="rounded-[11px] border border-line px-2 py-1"
          :placeholder="props.t.referralCode"
        />
        <button class="rounded-full border border-line px-3 py-1" @click="applyAffiliate">
          {{ props.t.applyAffiliate }}
        </button>
      </div>
    </div>

    <div v-else-if="props.workspace === 'admin' && data" class="mt-4 space-y-3 text-sm">
      <pre class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(data.stats, null, 2) }}</pre>
      <div class="flex flex-wrap gap-2">
        <input
          v-model="rateBps"
          class="rounded-[11px] border border-line px-2 py-1"
          aria-label="rate_bps"
          placeholder="rate_bps"
        />
        <button class="rounded-full border border-line px-3 py-1" @click="proposePolicy">
          {{ props.t.commission }}
        </button>
        <button class="rounded-full border border-line px-3 py-1" @click="accrue">
          {{ props.t.refresh }}
        </button>
      </div>
      <div class="vx-tablecard">
        <h3>{{ props.t.growth }}</h3>
        <div class="vx-filters">
          <label>{{ props.t.category }}
            <select v-model="growthType">
              <option value="">{{ props.t.category }}</option>
              <option value="policies">{{ props.t.policies }}</option>
              <option value="affiliate">{{ props.t.affiliate }}</option>
              <option value="commission">{{ props.t.commission }}</option>
            </select>
          </label>
        </div>
        <table>
          <thead><tr><th>{{ props.t.category }}</th><th>{{ props.t.subject }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
          <tbody>
            <template v-for="p in policies" :key="`pol-${String(p.id)}`">
              <tr v-if="!growthType || growthType === 'policies'">
                <td>{{ props.t.policies }}</td><td>v{{ p.version }} · {{ p.rate_bps }}bps</td>
                <td><span class="vx-status warn">{{ p.status }}</span></td>
                <td><button v-if="p.status === 'proposed'" class="vx-pillbtn" @click="review(`/staff/v1/admin/growth/policy/${p.id}/review`, true)">{{ props.t.confirm }}</button></td>
              </tr>
            </template>
            <template v-for="a in applications" :key="`app-${String(a.id)}`">
              <tr v-if="!growthType || growthType === 'affiliate'">
                <td>{{ props.t.affiliate }}</td><td>{{ a.requested_code || a.uid }}</td>
                <td><span class="vx-status warn">{{ a.status }}</span></td>
                <td><button v-if="a.status === 'pending'" class="vx-pillbtn" @click="review(`/staff/v1/admin/growth/affiliate/${a.id}/review`, true)">{{ props.t.confirm }}</button></td>
              </tr>
            </template>
            <template v-for="p in payouts" :key="`pay-${String(p.id)}`">
              <tr v-if="!growthType || growthType === 'commission'">
                <td>{{ props.t.commission }}</td><td>{{ formatAssetAtomic(p.amount_atomic, p.asset_id) }} {{ p.asset_id }}</td>
                <td><span class="vx-status warn">{{ p.status }}</span></td>
                <td><button v-if="p.status === 'proposed'" class="vx-pillbtn" @click="review(`/staff/v1/admin/growth/payouts/${p.id}/review`, true)">{{ props.t.confirm }}</button></td>
              </tr>
            </template>
            <tr v-if="!policies.length && !applications.length && !payouts.length"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
      </div>
      <div class="flex flex-wrap gap-2">
        <input v-model="payoutUid" class="rounded-[11px] border border-line px-2 py-1" placeholder="10-digit UID" inputmode="numeric" maxlength="10" />
        <input v-model="payoutAsset" class="rounded-[11px] border border-line px-2 py-1" aria-label="asset" />
        <input
          v-model="payoutAmount"
          class="rounded-[11px] border border-line px-2 py-1"
          placeholder="amount_atomic"
        />
        <button class="rounded-full border border-line px-3 py-1" @click="proposePayout">
          {{ props.t.commission }}
        </button>
      </div>
      <pre class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(data.abuse_events, null, 2) }}</pre>
    </div>

    <div v-else-if="data" class="mt-4 text-sm">
      <pre class="overflow-auto whitespace-pre-wrap">{{ JSON.stringify(data, null, 2) }}</pre>
    </div>
    <p v-else class="mt-3 text-sm text-subdued">{{ props.t.signInRequired }}</p>

    <pre v-if="verifyResult" class="mt-3 overflow-auto whitespace-pre-wrap text-sm">{{
      JSON.stringify(verifyResult, null, 2)
    }}</pre>
  </section>
</template>
