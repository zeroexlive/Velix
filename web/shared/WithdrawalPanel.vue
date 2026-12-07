<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import walletArt from './assets/wallet.webp'

// Withdrawal panel wired to real APIs: checksum address validation
// feedback, bound memo/tag, fee-estimate preview (unavailable when no
// approved policy — never invented), and a confirmation step showing
// destination + memo + fee/net before submitting. Withdrawals are
// disabled by default; history/address-book render real states.
const props = defineProps<{ t: Record<string, string> }>()

interface NetworkStatus { network: string; asset_id: string; withdrawal_status: string }
interface Withdrawal {
  id: string; network: string; asset_id: string; status: string
  gross_atomic: string; memo?: string; fee_recon_status?: string
}
interface Entry {
  id: string; network: string; asset_id: string; address: string
  memo?: string; usable_at: string
}
interface Estimate {
  status: string; reason?: string; gross?: string; fee?: string; net?: string
  policy_version?: number
}

const networks = ref<NetworkStatus[]>([])
const selected = ref('')
const history = ref<Withdrawal[]>([])
const addressBook = ref<Entry[]>([])
const destination = ref('')
const memo = ref('')
const amount = ref('')
const notice = ref('')
const error = ref('')
const validation = ref('')
const canonical = ref('')
const estimate = ref<Estimate | null>(null)
const confirming = ref(false)

const target = computed(() =>
  networks.value.find((n) => `${n.network}:${n.asset_id}` === selected.value))
const targetEnabled = computed(() => target.value?.withdrawal_status === 'enabled_sandbox')

async function load() {
  error.value = ''
  try {
    const ns = await api<{ networks: NetworkStatus[] }>('/api/v1/public/network-status')
    networks.value = ns.networks
    const first = ns.networks.find((n) => n.withdrawal_status === 'enabled_sandbox') ?? ns.networks[0]
    if (first && !selected.value) selected.value = `${first.network}:${first.asset_id}`
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'unavailable'
  }
  try {
    const h = await api<{ withdrawals: Withdrawal[] }>('/api/v1/wallet/withdrawals')
    history.value = h.withdrawals
    const ab = await api<{ address_book: Entry[] }>('/api/v1/wallet/address-book')
    addressBook.value = ab.address_book
  } catch {
    history.value = []
    addressBook.value = []
  }
}

function payload() {
  return {
    network: target.value?.network ?? '', asset_id: target.value?.asset_id ?? '',
    destination_address: destination.value, memo: memo.value, amount: amount.value,
  }
}

async function validate() {
  validation.value = ''
  canonical.value = ''
  try {
    const res = await api<{ destination_address: string; memo: string }>(
      '/api/v1/wallet/address-validate',
      { method: 'POST', body: JSON.stringify(payload()) })
    canonical.value = res.destination_address
    validation.value = `${props.t.addressValid}: ${res.destination_address}` +
      (res.memo ? ` · ${props.t.memoTag}: ${res.memo}` : '')
  } catch (e) {
    validation.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

async function previewFee() {
  estimate.value = null
  try {
    const res = await api<{ estimate: Estimate }>('/api/v1/wallet/fee-estimate',
      { method: 'POST', body: JSON.stringify(payload()) })
    estimate.value = res.estimate
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

async function addAddress() {
  notice.value = ''
  try {
    await api('/api/v1/wallet/address-book',
      { method: 'POST', body: JSON.stringify(payload()) })
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

async function request() {
  notice.value = ''
  if (!targetEnabled.value) return
  if (!confirming.value) {
    await validate()
    await previewFee()
    if (canonical.value) confirming.value = true
    return
  }
  try {
    const res = await api<{ withdrawal: Withdrawal }>('/api/v1/wallet/withdrawals', {
      method: 'POST',
      body: JSON.stringify({ ...payload(), idempotency_key: `web-wd-${Date.now()}` }),
    })
    notice.value = res.withdrawal.status
    confirming.value = false
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

onMounted(load)
</script>

<template>
  <section data-testid="withdrawal-panel">
    <div class="vx-pagehead">
      <div>
        <h2>{{ props.t.withdrawCrypto }}</h2>
        <p>{{ targetEnabled ? selected : props.t.withdrawalDisabled }}</p>
      </div>
      <div class="vx-pageactions">
        <button type="button" class="vx-btn vx-btn-dark" @click="previewFee">{{ props.t.feeEstimate }}</button>
        <button type="button" class="vx-btn" @click="validate">{{ props.t.validateAddress }}</button>
      </div>
    </div>
    <div class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / WALLET</span>
        <h3>{{ props.t.sendWithConfidence }}<em>.</em></h3>
        <p>{{ props.t.foundationNotice }}</p>
      </div>
      <div class="vx-banner-art"><img :src="walletArt" alt="" /></div>
    </div>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="vx-split2">
      <form class="vx-formcard" @submit.prevent="request">
        <h3>{{ props.t.withdrawalsTitle }}</h3>
        <div class="vx-formgrid">
          <label>{{ props.t.networkStatus }}
            <select v-model="selected">
              <option v-for="n in networks" :key="`${n.network}:${n.asset_id}`" :value="`${n.network}:${n.asset_id}`">
                {{ n.network }}:{{ n.asset_id }}
              </option>
            </select>
          </label>
          <label>{{ props.t.amount }}<input v-model="amount" inputmode="decimal" /></label>
          <label>{{ props.t.destinationAddress }}<input v-model="destination" /></label>
          <label>{{ props.t.memoTag }}<input v-model="memo" /></label>
        </div>
        <div class="mt-4 flex flex-wrap gap-2">
          <button type="button" class="vx-btn" @click="validate">{{ props.t.validateAddress }}</button>
          <button type="button" class="vx-btn" @click="previewFee">{{ props.t.feeEstimate }}</button>
          <button type="button" class="vx-btn" @click="addAddress">{{ props.t.addAddress }}</button>
        </div>
        <p v-if="validation" class="mt-3 break-all text-sm">{{ validation }}</p>
        <button type="submit" class="vx-btn vx-btn-dark mt-4" :disabled="!targetEnabled">
          {{ confirming ? props.t.confirmWithdrawal : props.t.requestWithdrawal }}
        </button>
        <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>
      </form>
      <div class="vx-formcard">
        <h3>{{ props.t.reviewBeforeConfirmation }}</h3>
        <div class="vx-kv">
          <div><small>{{ props.t.destinationAddress }}</small><b>{{ canonical || destination || '—' }}</b></div>
          <div><small>{{ props.t.memoTag }}</small><b>{{ memo || '—' }}</b></div>
          <div><small>{{ props.t.amount }}</small><b>{{ amount || '—' }}</b></div>
          <div><small>{{ props.t.feeEstimate }}</small><b>{{ estimate?.status === 'available' ? estimate.fee : props.t.feeUnavailable }}</b></div>
          <div><small>{{ props.t.netAmount }}</small><b>{{ estimate?.status === 'available' ? estimate.net : '—' }}</b></div>
          <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ targetEnabled ? selected : props.t.withdrawalDisabled }}</span></b></div>
        </div>
        <div class="vx-noticebox">{{ props.t.foundationNotice }}</div>
      </div>
    </div>
    <div class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / WALLET</span>
        <h3>{{ props.t.manageDestinations }}<em>.</em></h3>
        <p>{{ props.t.coolingNotice }}</p>
      </div>
      <div class="vx-banner-art"><img :src="walletArt" alt="" /></div>
    </div>
    <div class="vx-tablecard">
      <h3>{{ props.t.addressBook }}</h3>
      <table>
        <thead><tr><th>{{ props.t.networkStatus }}</th><th>{{ props.t.destinationAddress }}</th><th>{{ props.t.memoTag }}</th><th>{{ props.t.updated }}</th></tr></thead>
        <tbody>
          <tr v-for="e in addressBook" :key="e.id">
            <td>{{ e.network }}:{{ e.asset_id }}</td>
            <td class="break-all">{{ e.address }}</td>
            <td>{{ e.memo ?? '—' }}</td>
            <td>{{ e.usable_at.slice(0, 10) }}</td>
          </tr>
          <tr v-if="addressBook.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="vx-tablecard">
      <h3>{{ props.t.withdrawalHistory }}</h3>
      <table>
        <thead><tr><th>{{ props.t.networkStatus }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.memoTag }}</th><th>{{ props.t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="w in history" :key="w.id">
            <td>{{ w.network }}:{{ w.asset_id }}</td><td>{{ w.gross_atomic }}</td>
            <td>{{ w.memo ?? '—' }}</td>
            <td><span class="vx-status warn">{{ w.status }}{{ w.fee_recon_status ? ` · ${w.fee_recon_status}` : '' }}</span></td>
          </tr>
          <tr v-if="history.length === 0"><td colspan="4" class="text-subdued">{{ props.t.noWithdrawals }}</td></tr>
        </tbody>
      </table>
    </div>
  </section>
</template>
