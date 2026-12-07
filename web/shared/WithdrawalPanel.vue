<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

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
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="withdrawal-panel">
    <div class="flex flex-wrap items-center gap-3">
      <h2 class="text-lg font-bold">{{ props.t.withdrawalsTitle }}</h2>
      <span v-if="!targetEnabled" class="text-sm text-subdued">
        {{ props.t.withdrawalDisabled }}
      </span>
      <span v-else class="text-sm text-subdued">{{ selected }}</span>
    </div>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="mt-4 grid gap-4 md:grid-cols-3">
      <form class="space-y-2" @submit.prevent="request">
        <label class="block text-sm">{{ props.t.network ?? 'Network' }}
          <select v-model="selected" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1">
            <option v-for="n in networks" :key="`${n.network}:${n.asset_id}`"
              :value="`${n.network}:${n.asset_id}`">
              {{ n.network }}:{{ n.asset_id }}
            </option>
          </select>
        </label>
        <label class="block text-sm">{{ props.t.destinationAddress }}
          <input v-model="destination" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1" />
        </label>
        <label class="block text-sm">{{ props.t.memoTag }}
          <input v-model="memo" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1" />
        </label>
        <label class="block text-sm">{{ props.t.amount }}
          <input v-model="amount" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1" />
        </label>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="rounded-full border border-line px-3 py-1 text-sm" @click="validate">
            {{ props.t.validateAddress }}
          </button>
          <button type="button" class="rounded-full border border-line px-3 py-1 text-sm" @click="previewFee">
            {{ props.t.feeEstimate }}
          </button>
          <button type="button" class="rounded-full border border-line px-3 py-1 text-sm" @click="addAddress">
            {{ props.t.addAddress }}
          </button>
        </div>
        <p v-if="validation" class="break-all text-sm">{{ validation }}</p>
        <p v-if="estimate && estimate.status === 'available'" class="text-sm">
          {{ props.t.feeEstimate }}: {{ estimate.fee }} · {{ props.t.netAmount }}: {{ estimate.net }}
          (v{{ estimate.policy_version }})
        </p>
        <p v-else-if="estimate" class="text-sm">{{ props.t.feeUnavailable }}</p>
        <div v-if="confirming" class="rounded-[11px] border border-line p-2 text-sm">
          <p class="break-all">{{ canonical }}</p>
          <p v-if="memo">{{ props.t.memoTag }}: {{ memo }}</p>
          <p>{{ props.t.amount }}: {{ amount }}</p>
          <p v-if="estimate?.status === 'available'">
            {{ props.t.feeEstimate }}: {{ estimate.fee }} · {{ props.t.netAmount }}: {{ estimate.net }}
          </p>
          <p v-else>{{ props.t.feeUnavailable }}</p>
        </div>
        <button type="submit" class="rounded-full bg-accent px-4 py-2 text-sm font-semibold"
          :disabled="!targetEnabled">
          {{ confirming ? props.t.confirmWithdrawal : props.t.requestWithdrawal }}
        </button>
        <p v-if="notice" class="text-sm">{{ notice }}</p>
      </form>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.addressBook }}</h3>
        <p class="mt-1 text-xs text-subdued">{{ props.t.coolingNotice }}</p>
        <ul class="mt-2 text-sm">
          <li v-for="e in addressBook" :key="e.id" class="break-all">
            {{ e.network }}:{{ e.asset_id }} · {{ e.address }}
            <span v-if="e.memo">· {{ props.t.memoTag }}: {{ e.memo }}</span>
          </li>
        </ul>
        <p v-if="addressBook.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.withdrawalHistory }}</h3>
        <ul class="mt-2 text-sm">
          <li v-for="w in history" :key="w.id">
            {{ w.network }}:{{ w.asset_id }} · {{ w.status }}
            <span v-if="w.memo">· {{ props.t.memoTag }}: {{ w.memo }}</span>
            <span v-if="w.fee_recon_status">· {{ w.fee_recon_status }}</span>
          </li>
        </ul>
        <p v-if="history.length === 0" class="text-sm text-subdued">{{ props.t.noWithdrawals }}</p>
      </div>
    </div>
  </section>
</template>
