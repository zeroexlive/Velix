<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Phase 5 withdrawal panel wired to real APIs. Withdrawals are disabled
// by default: network status drives the honest disabled state, the form
// stays disabled, and history/address-book render real (empty) states.
// No fake balances, fees or success are shown.
const props = defineProps<{ t: Record<string, string> }>()

interface NetworkStatus { network: string; asset_id: string; withdrawal_status: string }
interface Withdrawal { id: string; network: string; asset_id: string; status: string; gross_atomic: string }
interface Entry { id: string; network: string; asset_id: string; address: string; usable_at: string }

const enabled = ref<NetworkStatus[]>([])
const history = ref<Withdrawal[]>([])
const addressBook = ref<Entry[]>([])
const destination = ref('')
const amount = ref('')
const notice = ref('')
const error = ref('')

async function load() {
  error.value = ''
  try {
    const ns = await api<{ networks: NetworkStatus[] }>('/api/v1/public/network-status')
    enabled.value = ns.networks.filter((n) => n.withdrawal_status === 'enabled_sandbox')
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

async function request() {
  notice.value = ''
  const target = enabled.value[0]
  if (!target) return
  try {
    const res = await api<{ withdrawal: Withdrawal }>('/api/v1/wallet/withdrawals', {
      method: 'POST',
      body: JSON.stringify({
        network: target.network, asset_id: target.asset_id,
        destination_address: destination.value, amount: amount.value,
        idempotency_key: `web-wd-${Date.now()}`,
      }),
    })
    notice.value = res.withdrawal.status
    await load()
  } catch (e) {
    notice.value = e instanceof ApiFailure ? e.message : 'failed'
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-white p-5" data-testid="withdrawal-panel">
    <div class="flex flex-wrap items-center gap-3">
      <h2 class="text-lg font-bold">{{ props.t.withdrawalsTitle }}</h2>
      <span v-if="enabled.length === 0" class="text-sm text-subdued">
        {{ props.t.withdrawalDisabled }}
      </span>
      <span v-else class="text-sm text-subdued">
        {{ enabled.map((n) => `${n.network}:${n.asset_id}`).join(', ') }}
      </span>
    </div>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="mt-4 grid gap-4 md:grid-cols-3">
      <form class="space-y-2" @submit.prevent="request">
        <label class="block text-sm">{{ props.t.destinationAddress }}
          <input v-model="destination" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
            :disabled="enabled.length === 0" />
        </label>
        <label class="block text-sm">{{ props.t.amount }}
          <input v-model="amount" inputmode="decimal" class="mt-1 w-full rounded-[11px] border border-line px-2 py-1"
            :disabled="enabled.length === 0" />
        </label>
        <button type="submit" class="rounded-full bg-accent px-4 py-2 text-sm font-semibold"
          :disabled="enabled.length === 0">{{ props.t.requestWithdrawal }}</button>
        <p v-if="notice" class="text-sm">{{ notice }}</p>
      </form>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.addressBook }}</h3>
        <p class="mt-1 text-xs text-subdued">{{ props.t.coolingNotice }}</p>
        <ul class="mt-2 text-sm">
          <li v-for="e in addressBook" :key="e.id">
            {{ e.network }}:{{ e.asset_id }} · {{ e.address }}
          </li>
        </ul>
        <p v-if="addressBook.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.withdrawalHistory }}</h3>
        <ul class="mt-2 text-sm">
          <li v-for="w in history" :key="w.id">
            {{ w.network }}:{{ w.asset_id }} · {{ w.status }}
          </li>
        </ul>
        <p v-if="history.length === 0" class="text-sm text-subdued">{{ props.t.noWithdrawals }}</p>
      </div>
    </div>
  </section>
</template>
