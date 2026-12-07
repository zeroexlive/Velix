<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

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
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="strategy-panel">
    <h2 class="text-lg font-bold">{{ props.t.strategies }}</h2>
    <p v-if="!enabled" class="mt-2 text-sm text-subdued">{{ props.t.strategiesDisabled }}</p>
    <p class="mt-2 text-sm">{{ props.t.strategyRisk }}</p>
    <p v-if="error" class="mt-2 text-sm">{{ error }}</p>

    <div class="mt-4 grid gap-4 md:grid-cols-2">
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.copyLeaders }}</h3>
        <p v-if="leaders.length === 0" class="mt-2 text-sm text-subdued">{{ props.t.noLeaders }}</p>
        <ul v-else class="mt-2 space-y-1 text-sm">
          <li v-for="l in leaders" :key="l.leader_id">
            {{ l.handle }} · {{ l.followers }} · {{ l.local_fills }} · {{ l.performance }}
          </li>
        </ul>
        <form class="mt-3 flex gap-2" @submit.prevent="applyLeader">
          <input v-model="handle" class="rounded-[11px] border border-line px-2 py-1 text-sm"
            :placeholder="props.t.copyLeaders" :disabled="!enabled" />
          <button type="submit" class="rounded-full border border-line px-3 py-1 text-sm"
            :disabled="!enabled">{{ props.t.confirm }}</button>
        </form>
        <p v-if="notice" class="mt-2 text-sm">{{ notice }}</p>
        <ul class="mt-3 space-y-1 text-sm">
          <li v-for="s in subs" :key="s.id">{{ s.symbol }} · {{ s.state }}</li>
        </ul>
      </div>
      <div>
        <h3 class="text-sm font-semibold">{{ props.t.dcaPlans }}</h3>
        <p v-if="plans.length === 0" class="mt-2 text-sm text-subdued">{{ props.t.noDcaPlans }}</p>
        <ul v-else class="mt-2 space-y-1 text-sm">
          <li v-for="p in plans" :key="p.id">
            {{ p.symbol }} · {{ p.interval }} · {{ p.state }} · {{ p.next_slot_utc }}
          </li>
        </ul>
      </div>
    </div>
  </section>
</template>
