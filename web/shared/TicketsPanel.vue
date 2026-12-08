<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import identityArt from './assets/identity.svg'

// Phase 7 customer support tickets in the trader shell: create, list,
// view (customer-visible messages only — internal notes never arrive),
// reply. Honest empty state; no fake tickets.
const props = defineProps<{ t: Record<string, string> }>()

interface Ticket { id: string; subject: string; status: string; priority: string; category?: string; updated_at?: string }
interface Message { id: string; author_role: string; body: string }

const error = ref('')
const notice = ref('')
const tickets = ref<Ticket[]>([])
const selected = ref<Ticket | null>(null)
const messages = ref<Message[]>([])
const subject = ref('')
const body = ref('')
const replyBody = ref('')
const ticketCategory = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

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
      body: JSON.stringify({ subject: subject.value, body: body.value, category: ticketCategory.value || undefined }),
    })
    subject.value = ''
    body.value = ''
    ticketCategory.value = ''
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

// V20: attach a file to the selected ticket (same FormData + CSRF
// pattern as CoveragePanel; the attachment is quarantined server-side
// — malware scanning is unavailable, download is refused).
async function attachFile() {
  const file = fileInput.value?.files?.[0]
  if (!file || !selected.value) return
  error.value = ''
  notice.value = ''
  try {
    const form = new FormData()
    form.append('file', file)
    const csrf = document.cookie
      .split(';')
      .map((p) => p.trim())
      .find((p) => p.startsWith('velix_csrf='))
      ?.slice('velix_csrf='.length)
    const res = await fetch(`/api/v1/support/tickets/${selected.value.id}/attachments`, {
      method: 'POST',
      body: form,
      credentials: 'same-origin',
      headers: csrf ? { 'X-CSRF-Token': decodeURIComponent(csrf) } : {},
    })
    if (!res.ok) throw new Error(String(res.status))
    notice.value = props.t.malwareScanUnavailable ?? ''
  } catch (e) {
    fail(e)
  }
}

onMounted(load)
</script>

<template>
  <section data-testid="tickets-panel">
    <div class="vx-pagehead">
      <div><h2>{{ props.t.tickets }}</h2><p>{{ props.t.foundationNotice }}</p></div>
      <div class="vx-pageactions"><span class="vx-btn vx-btn-dark">{{ props.t.newTicket }}</span></div>
    </div>
    <div class="vx-banner">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / HELP</span>
        <h3>{{ props.t.supportThatStays }}<em>.</em></h3>
        <p>{{ props.t.foundationNotice }}</p>
      </div>
      <div class="vx-banner-art"><img :src="identityArt" alt="" /></div>
    </div>
    <p v-if="error" class="mt-3 text-sm">{{ error }}</p>
    <p v-if="notice" class="mt-3 text-sm">{{ notice }}</p>
    <div class="vx-tablecard">
      <h3>{{ props.t.tickets }}</h3>
      <div class="vx-filters">
        <label>{{ props.t.category }}<input v-model="ticketCategory" :placeholder="props.t.category" /></label>
        <label>{{ props.t.subject }}<input v-model="subject" :placeholder="props.t.subject" /></label>
      </div>
      <table>
        <thead><tr><th>ID</th><th>{{ props.t.subject }}</th><th>{{ props.t.priority }}</th><th>{{ props.t.status }}</th><th>{{ props.t.updated }}</th><th>{{ props.t.action }}</th></tr></thead>
        <tbody>
          <tr v-for="ticket in tickets" :key="ticket.id">
            <td class="font-mono">{{ ticket.id.slice(0, 8) }}</td>
            <td><b>{{ ticket.subject }}</b></td>
            <td><span class="vx-status">{{ ticket.priority }}</span></td>
            <td><span class="vx-status warn">{{ ticket.status }}</span></td>
            <td>{{ ticket.updated_at ? ticket.updated_at.slice(0, 10) : '—' }}</td>
            <td><button type="button" class="vx-btn" @click="open(ticket)">{{ props.t.openTicket }}</button></td>
          </tr>
          <tr v-if="tickets.length === 0"><td colspan="6" class="text-subdued">{{ props.t.noResults }}</td></tr>
        </tbody>
      </table>
    </div>
    <div class="vx-split2">
      <div class="vx-formcard">
        <h3>{{ props.t.newTicket }}</h3>
        <div class="grid gap-3">
          <input v-model="subject" class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.subject" />
          <textarea v-model="body" class="rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.message" />
          <button type="button" class="vx-btn vx-btn-dark w-fit" @click="create">{{ props.t.newTicket }}</button>
        </div>
      </div>
      <div v-if="selected" class="vx-formcard">
        <h3>{{ props.t.supportConversation }} · {{ selected.subject }}</h3>
        <p v-if="['resolved', 'closed'].includes(selected.status)" class="text-sm text-subdued">{{ props.t.reopenHint }}</p>
        <ul class="space-y-2 text-sm">
          <li v-for="m in messages" :key="m.id"><span class="font-semibold">{{ m.author_role }}</span>: {{ m.body }}</li>
          <li v-if="messages.length === 0" class="text-subdued">{{ props.t.noResults }}</li>
        </ul>
        <textarea v-model="replyBody" class="mt-3 w-full rounded-[11px] border border-line px-3 py-2" :placeholder="props.t.reply" />
        <button type="button" class="vx-btn mt-2" @click="reply">{{ props.t.reply }}</button>
        <div class="mt-3 flex flex-wrap gap-2">
          <input ref="fileInput" type="file" class="text-sm" :aria-label="props.t.attachFile" />
          <button type="button" class="vx-btn" @click="attachFile">{{ props.t.attachFile }}</button>
        </div>
        <h3 class="mt-4">{{ props.t.caseInformation }}</h3>
        <div class="vx-kv">
          <div><small>ID</small><b class="font-mono">{{ selected.id }}</b></div>
          <div><small>{{ props.t.priority }}</small><b>{{ selected.priority }}</b></div>
          <div><small>{{ props.t.status }}</small><b><span class="vx-status warn">{{ selected.status }}</span></b></div>
        </div>
      </div>
    </div>
  </section>
</template>
