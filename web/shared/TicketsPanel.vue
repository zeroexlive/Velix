<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Phase 7 customer support tickets in the trader shell: create, list,
// view (customer-visible messages only — internal notes never arrive),
// reply. Honest empty state; no fake tickets.
const props = defineProps<{ t: Record<string, string> }>()

interface Ticket { id: string; subject: string; status: string; priority: string }
interface Message { id: string; author_role: string; body: string }

const error = ref('')
const tickets = ref<Ticket[]>([])
const selected = ref<Ticket | null>(null)
const messages = ref<Message[]>([])
const subject = ref('')
const body = ref('')
const replyBody = ref('')

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
}

async function load() {
  error.value = ''
  try {
    const res = await api<{ tickets: Ticket[] }>('/api/v1/support/tickets')
    tickets.value = res.tickets
  } catch (e) {
    fail(e)
  }
}

async function create() {
  try {
    await api('/api/v1/support/tickets', {
      method: 'POST',
      body: JSON.stringify({ subject: subject.value, body: body.value }),
    })
    subject.value = ''
    body.value = ''
    await load()
  } catch (e) {
    fail(e)
  }
}

async function open(ticket: Ticket) {
  try {
    const res = await api<{ ticket: Ticket; messages: Message[] }>(
      `/api/v1/support/tickets/${ticket.id}`,
    )
    selected.value = res.ticket
    messages.value = res.messages
  } catch (e) {
    fail(e)
  }
}

async function reply() {
  if (!selected.value) return
  try {
    await api(`/api/v1/support/tickets/${selected.value.id}/reply`, {
      method: 'POST',
      body: JSON.stringify({ body: replyBody.value }),
    })
    replyBody.value = ''
    await open(selected.value)
    await load()
  } catch (e) {
    fail(e)
  }
}

onMounted(load)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-5" data-testid="tickets-panel">
    <h2 class="text-lg font-bold">{{ props.t.tickets }}</h2>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <div class="mt-4 grid gap-4 text-sm md:grid-cols-2">
      <div>
        <ul class="space-y-2">
          <li v-for="ticket in tickets" :key="ticket.id">
            <button class="text-start underline" @click="open(ticket)">
              {{ ticket.subject }} · {{ ticket.status }}
            </button>
          </li>
        </ul>
        <p v-if="tickets.length === 0" class="text-subdued">{{ props.t.noResults }}</p>
        <h3 class="mt-4 font-semibold">{{ props.t.newTicket }}</h3>
        <input v-model="subject" class="mt-2 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.subject" />
        <textarea v-model="body" class="mt-2 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.message" />
        <button class="mt-1 rounded-full border border-line px-3 py-1" @click="create">
          {{ props.t.newTicket }}
        </button>
      </div>
      <div v-if="selected">
        <h3 class="font-semibold">{{ selected.subject }}</h3>
        <ul class="mt-2 space-y-2">
          <li v-for="m in messages" :key="m.id">
            <span class="font-semibold">{{ m.author_role }}</span>: {{ m.body }}
          </li>
        </ul>
        <textarea v-model="replyBody" class="mt-3 w-full rounded-[11px] border border-line px-2 py-1" :placeholder="props.t.reply" />
        <button class="mt-1 rounded-full border border-line px-3 py-1" @click="reply">
          {{ props.t.reply }}
        </button>
      </div>
    </div>
  </section>
</template>
