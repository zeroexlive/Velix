<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Phase 5 staff finance read model: withdrawal review queue,
// three-way reconciliation and treasury status from real APIs.
// Unknown/break states render as-is; nothing is auto-adjusted here.
const props = defineProps<{ t: Record<string, string> }>()

interface Withdrawal { id: string; network: string; asset_id: string; status: string }
interface ReconRow { asset_id: string; status: string; severity: string }

const queue = ref<Withdrawal[]>([])
const recon = ref<ReconRow[]>([])
const treasuryStatus = ref('')
const error = ref('')

async function load() {
  error.value = ''
  try {
    const q = await api<{ withdrawals: Withdrawal[] }>(
      '/staff/v1/admin/finance/withdrawals?status=under_review',
    )
    queue.value = q.withdrawals
    const r = await api<{ reconciliation: ReconRow[] }>(
      '/staff/v1/admin/finance/reconciliation',
    )
    recon.value = r.reconciliation
    const tr = await api<{ treasury: { status: string } }>('/staff/v1/admin/treasury')
    treasuryStatus.value = tr.treasury.status
  } catch (e) {
    error.value = e instanceof ApiFailure ? e.message : 'unavailable'
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="finance-panel">
    <h2 class="text-lg font-bold">{{ props.t.financeTitle }}</h2>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="mt-4 grid gap-4 md:grid-cols-3">
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.reviewQueue }}</h3>
        <ul class="mt-2 text-sm">
          <li v-for="w in queue" :key="w.id">
            {{ w.network }}:{{ w.asset_id }} · {{ w.status }}
          </li>
        </ul>
        <p v-if="queue.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.reconciliation }}</h3>
        <ul class="mt-2 text-sm">
          <li v-for="r in recon" :key="r.asset_id">
            {{ r.asset_id }} · {{ r.status }} · {{ r.severity }}
          </li>
        </ul>
        <p v-if="recon.length === 0" class="text-sm text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.treasury }}</h3>
        <p class="mt-2 text-sm">{{ treasuryStatus || props.t.noResults }}</p>
      </div>
    </div>
  </section>
</template>
