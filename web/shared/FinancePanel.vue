<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'

// Phase 5 staff finance read model: withdrawal review queue,
// three-way reconciliation and treasury status from real APIs.
// Unknown/break states render as-is; nothing is auto-adjusted here.
const props = defineProps<{ t: Record<string, string> }>()

interface Withdrawal { id: string; network: string; asset_id: string; status: string; owner_uid?: string; amount_atomic?: string; fee_policy_id?: string; fee_policy_version?: number; destination_address?: string; gross_atomic?: string; fee_atomic?: string; net_atomic?: string; chain_tx_hash?: string; created_at?: string; updated_at?: string }
interface ReconRow { asset_id: string; status: string; severity: string }

const queue = ref<Withdrawal[]>([])
const recon = ref<ReconRow[]>([])
const treasuryStatus = ref('')
const sweeps = ref<Record<string, unknown>[]>([])
const treasury = ref<Record<string, unknown> | null>(null)
const error = ref('')
const selectedWithdrawal = ref<Withdrawal | null>(null)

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
    const tr = await api<{ treasury: Record<string, unknown> & { status: string } }>('/staff/v1/admin/treasury')
    treasury.value = tr.treasury
    treasuryStatus.value = tr.treasury.status
    try {
      const sw = await api<{ sweeps: Record<string, unknown>[] }>('/staff/v1/admin/treasury/sweeps')
      sweeps.value = sw.sweeps ?? []
    } catch { sweeps.value = [] }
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
    <div class="vx-tablecard mt-4">
      <h3>{{ props.t.withdrawalsTitle }} · {{ props.t.reviewQueue }}</h3>
      <table>
        <thead><tr><th>ID</th><th>UID</th><th>{{ props.t.networkStatus }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.policy }}</th><th>{{ props.t.status }}</th><th>{{ props.t.action }}</th></tr></thead>
        <tbody>
          <tr v-for="w in queue" :key="w.id">
            <td class="font-mono">{{ String(w.id).slice(0, 8) }}</td><td class="font-mono">{{ w.owner_uid ?? '—' }}</td>
            <td>{{ w.network }}</td><td>{{ w.asset_id }}</td><td>{{ w.amount_atomic != null ? formatAssetAtomic(w.amount_atomic, w.asset_id) : '—' }}</td>
            <td>{{ w.fee_policy_id ? `${w.fee_policy_id} v${w.fee_policy_version ?? '—'}` : '—' }}</td>
            <td><span class="vx-status warn">{{ w.status }}</span></td>
            <td><button type="button" class="vx-pillbtn" @click="selectedWithdrawal = w">{{ props.t.viewDetail }}</button></td>
          </tr>
          <tr v-if="queue.length === 0"><td colspan="8" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
      <p class="vx-rowcount"><span>{{ queue.length }}</span><span>1 / 1</span></p>
      <div v-if="selectedWithdrawal" class="vx-formcard">
        <h3>{{ props.t.withdrawalDetail }}</h3>
        <div class="vx-kv">
          <div><small>ID</small><b class="font-mono">{{ selectedWithdrawal.id }}</b></div>
          <div><small>UID</small><b class="font-mono">{{ selectedWithdrawal.owner_uid ?? '—' }}</b></div>
          <div><small>{{ props.t.asset }} / {{ props.t.network }}</small><b>{{ selectedWithdrawal.asset_id }} · {{ selectedWithdrawal.network }}</b></div>
          <div><small>{{ props.t.destinationAddress }}</small><b class="font-mono break-all">{{ selectedWithdrawal.destination_address ?? '—' }}</b></div>
          <div><small>{{ props.t.amount }} / {{ props.t.fee }} / {{ props.t.netAmount }}</small><b>{{ selectedWithdrawal.gross_atomic ?? selectedWithdrawal.amount_atomic ?? '—' }} / {{ selectedWithdrawal.fee_atomic ?? '—' }} / {{ selectedWithdrawal.net_atomic ?? '—' }}</b></div>
          <div><small>{{ props.t.policy }}</small><b>{{ selectedWithdrawal.fee_policy_id ? `${selectedWithdrawal.fee_policy_id} v${selectedWithdrawal.fee_policy_version ?? '—'}` : '—' }}</b></div>
          <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ selectedWithdrawal.status }}</span></b></div>
          <div v-if="selectedWithdrawal.chain_tx_hash"><small>TxID</small><b class="font-mono">{{ selectedWithdrawal.chain_tx_hash }}</b></div>
          <div><small>{{ props.t.created }}</small><b>{{ String(selectedWithdrawal.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</b></div>
        </div>
      </div>
    </div>
    <div class="vx-split2">
      <div class="vx-tablecard">
        <h3>{{ props.t.reconciliation }}</h3>
        <table>
          <thead><tr><th>{{ props.t.asset }}</th><th>{{ props.t.status }}</th><th>{{ props.t.priority }}</th></tr></thead>
          <tbody>
            <tr v-for="r in recon" :key="r.asset_id">
              <td>{{ r.asset_id }}</td>
              <td><span :class="r.status === 'ok' ? 'vx-status ok' : 'vx-status warn'">{{ r.status }}</span></td>
              <td>{{ r.severity }}</td>
            </tr>
            <tr v-if="recon.length === 0"><td colspan="3" class="text-subdued">{{ props.t.noResults }}</td></tr>
          </tbody>
        </table>
      </div>
      <div class="vx-formcard">
        <h3>{{ props.t.treasuryVaults }}</h3>
        <div class="vx-kv">
          <div><small>{{ props.t.status }}</small><b>{{ treasuryStatus || props.t.noResults }}</b></div>
          <div v-for="[k, v] in Object.entries(treasury ?? {}).filter(([k]) => k !== 'status')" :key="k">
            <small>{{ k }}</small><b class="font-mono">{{ typeof v === 'object' ? JSON.stringify(v).slice(0, 100) : String(v) }}</b>
          </div>
        </div>
        <p class="mt-2 text-subdued">{{ props.t.operationalGuardrails }} · {{ props.t.foundationNotice }}</p>
      </div>
    </div>
    <div class="vx-tablecard">
      <h3>{{ props.t.sweepsDestinations }}</h3>
      <table>
        <thead><tr><th>ID</th><th>{{ props.t.networkStatus }}</th><th>{{ props.t.asset }}</th><th>{{ props.t.amount }}</th><th>{{ props.t.status }}</th><th>{{ props.t.created }}</th></tr></thead>
        <tbody>
          <tr v-for="(r, i) in sweeps" :key="String(r.id ?? i)">
            <td class="font-mono">{{ String(r.id ?? '—').slice(0, 8) }}</td>
            <td>{{ r.network ?? '—' }}</td><td>{{ r.asset_id ?? '—' }}</td>
            <td>{{ r.amount_atomic != null ? formatAssetAtomic(r.amount_atomic, r.asset_id) : '—' }}</td>
            <td><span class="vx-status warn">{{ r.status ?? r.state ?? '—' }}</span></td>
            <td>{{ String(r.created_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
          </tr>
          <tr v-if="sweeps.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
      <p class="vx-rowcount"><span>{{ sweeps.length }}</span><span>1 / 1</span></p>
    </div>
  </section>
</template>
