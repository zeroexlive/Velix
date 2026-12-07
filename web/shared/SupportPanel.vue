<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import NavIcon from './NavIcon.vue'

// Phase 7 CS workspace: ticket queue, case view with internal notes,
// redacted lookup, escalations and macros from real staff APIs.
// CS has no financial mutation surface here (API denies it too).
const props = defineProps<{ t: Record<string, string> }>()

type Tab = 'queue' | 'lookup' | 'escalations' | 'macros'
const tab = ref<Tab>('queue')
const tabs: { id: Tab; key: string }[] = [
  { id: 'queue', key: 'ticketQueue' },
  { id: 'lookup', key: 'lookup' },
  { id: 'escalations', key: 'escalations' },
  { id: 'macros', key: 'macros' },
]

interface Ticket { id: string; subject: string; status: string; priority: string; escalated_to?: string }
interface Message { id: string; author_role: string; visibility: string; body: string }

const error = ref('')
const notice = ref('')
const tickets = ref<Ticket[]>([])
const escalations = ref<Ticket[]>([])
const macros = ref<{ id: string; title: string; body: string }[]>([])
const selected = ref<Ticket | null>(null)
const messages = ref<Message[]>([])
const replyBody = ref('')
const noteBody = ref('')
const lookupQuery = ref('')
const lookupResult = ref('')

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    const q = await api<{ tickets: Ticket[] }>('/staff/v1/cs/tickets')
    tickets.value = q.tickets
    const esc = await api<{ tickets: Ticket[] }>('/staff/v1/cs/escalations')
    escalations.value = esc.tickets
    const m = await api<{ macros: typeof macros.value }>('/staff/v1/cs/macros')
    macros.value = m.macros
  } catch (e) {
    fail(e)
  }
}

async function open(ticket: Ticket) {
  error.value = ''
  try {
    const res = await api<{ ticket: Ticket; messages: Message[] }>(`/staff/v1/cs/tickets/${ticket.id}`)
    selected.value = res.ticket
    messages.value = res.messages
  } catch (e) {
    fail(e)
  }
}

async function send(kind: 'reply' | 'note') {
  if (!selected.value) return
  const body = kind === 'reply' ? replyBody.value : noteBody.value
  try {
    await api(`/staff/v1/cs/tickets/${selected.value.id}/${kind}`, {
      method: 'POST',
      body: JSON.stringify({ body }),
    })
    if (kind === 'reply') replyBody.value = ''
    else noteBody.value = ''
    notice.value = props.t.confirm ?? ''
    await open(selected.value)
    await load()
  } catch (e) {
    fail(e)
  }
}

async function lookup() {
  error.value = ''
  lookupResult.value = ''
  try {
    const res = await api<Record<string, unknown>>(
      `/staff/v1/cs/lookup?q=${encodeURIComponent(lookupQuery.value)}`,
    )
    lookupResult.value = JSON.stringify(res, null, 2)
  } catch (e) {
    fail(e)
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="support-panel">
    <h2 class="text-lg font-bold">{{ props.t.support }}</h2>
    <nav class="mt-3 flex flex-wrap gap-2" :aria-label="props.t.support">
      <button
        v-for="item in tabs"
        :key="item.id"
        class="rounded-full border border-line px-3 py-1 text-sm"
        :class="tab === item.id ? 'bg-accent font-semibold' : ''"
        @click="tab = item.id"
      >
        <NavIcon :name="item.id" />{{ props.t[item.key] }}
      </button>
      <button class="rounded-full border border-line px-3 py-1 text-sm" @click="load">
        <NavIcon name="refresh" />{{ props.t.refresh }}
      </button>
    </nav>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>

    <div v-if="tab === 'queue'" class="mt-4 grid gap-4 text-sm md:grid-cols-2">
      <div>
        <ul class="space-y-2">
          <li v-for="ticket in tickets" :key="ticket.id">
            <button class="text-start underline" @click="open(ticket)">
              {{ ticket.subject }} · {{ ticket.status }} · {{ ticket.priority }}
            </button>
          </li>
        </ul>
        <p v-if="tickets.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
      </div>
      <div v-if="selected">
        <h3 class="font-semibold">{{ selected.subject }}</h3>
        <ul class="mt-2 space-y-2">
          <li v-for="m in messages" :key="m.id">
            <span class="font-semibold">{{ m.author_role }}</span>
            <span v-if="m.visibility === 'internal'"> ({{ props.t.internalNote }})</span>:
            {{ m.body }}
          </li>
        </ul>
        <textarea v-model="replyBody" class="mt-3 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.reply" />
        <button class="mt-1 rounded-full border border-line px-3 py-1" @click="send('reply')">
          {{ props.t.reply }}
        </button>
        <textarea v-model="noteBody" class="mt-3 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.internalNote" />
        <button class="mt-1 rounded-full border border-line px-3 py-1" @click="send('note')">
          {{ props.t.internalNote }}
        </button>
      </div>
    </div>

    <div v-else-if="tab === 'lookup'" class="mt-4 text-sm">
      <div class="flex gap-2">
        <input v-model="lookupQuery" class="rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.lookup" />
        <button class="rounded-full border border-line px-3 py-1" @click="lookup">{{ props.t.lookup }}</button>
      </div>
      <pre v-if="lookupResult" class="mt-3 overflow-auto whitespace-pre-wrap">{{ lookupResult }}</pre>
    </div>

    <div v-else-if="tab === 'escalations'" class="mt-4 text-sm">
      <ul class="space-y-1">
        <li v-for="ticket in escalations" :key="ticket.id">
          {{ ticket.subject }} · {{ ticket.status }} · {{ ticket.escalated_to }}
        </li>
      </ul>
      <p v-if="escalations.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
    </div>

    <div v-else class="mt-4 text-sm">
      <ul class="space-y-2">
        <li v-for="m in macros" :key="m.id"><span class="font-semibold">{{ m.title }}</span>: {{ m.body }}</li>
      </ul>
      <p v-if="macros.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
    </div>
  </section>
</template>
