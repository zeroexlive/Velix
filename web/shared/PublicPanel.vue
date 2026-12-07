<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'

// Public-site panel: hash-routed public concepts (#/markets, #/fees, …)
// rendered from real public APIs only. Empty lists stay empty, legal is
// draft-only, reserves/download show unavailable honestly, demo is isolated synthetic, and
// Ourbit reference is labelled reference-only. No fake prices, volume,
// users, testimonials, events, jobs, channels or downloads.
const props = defineProps<{ t: Record<string, string>; locale: string }>()

const sections: { slug: string; key: string; path?: string }[] = [
  { slug: 'home', key: 'publicSite', path: '/api/v1/public/pages/home' },
  { slug: 'markets', key: 'markets', path: '/api/v1/public/markets' },
  { slug: 'fees', key: 'fees', path: '/api/v1/public/fees' },
  { slug: 'status', key: 'systemStatus', path: '/api/v1/public/status' },
  { slug: 'network-status', key: 'networkStatus', path: '/api/v1/public/network-status' },
  { slug: 'announcements', key: 'announcements' },
  { slug: 'help-public', key: 'helpCenter' },
  { slug: 'faq', key: 'faq' },
  { slug: 'copy-trading', key: 'copyTrading', path: '/api/v1/public/copy/leaders' },
  { slug: 'dca', key: 'dca', path: '/api/v1/public/pages/dca' },
  { slug: 'strategy-risk', key: 'strategies', path: '/api/v1/public/pages/strategy-risk' },
  { slug: 'about', key: 'about', path: '/api/v1/public/pages/about' },
  { slug: 'trust-center', key: 'trustCenter', path: '/api/v1/public/pages/trust-center' },
  { slug: 'reserves', key: 'reserves', path: '/api/v1/public/pages/reserves' },
  { slug: 'referral', key: 'referral', path: '/api/v1/public/pages/referral' },
  { slug: 'affiliate', key: 'affiliate', path: '/api/v1/public/pages/affiliate' },
  { slug: 'events', key: 'events', path: '/api/v1/public/events' },
  { slug: 'careers', key: 'careers', path: '/api/v1/public/careers' },
  { slug: 'community', key: 'community', path: '/api/v1/public/community' },
  { slug: 'download', key: 'downloadApp', path: '/api/v1/public/downloads' },
  { slug: 'developer', key: 'developer', path: '/api/v1/public/pages/developer' },
  { slug: 'listing', key: 'listing', path: '/api/v1/public/pages/listing' },
  { slug: 'terms', key: 'legal', path: '/api/v1/public/legal/terms' },
  { slug: 'privacy', key: 'legal', path: '/api/v1/public/legal/privacy' },
  { slug: 'risk-disclosure', key: 'legal', path: '/api/v1/public/legal/risk-disclosure' },
  { slug: 'buy-crypto', key: 'buyCrypto', path: '/api/v1/public/assets' },
  { slug: 'demo-trading', key: 'demoTrading', path: '/api/v1/public/pages/demo-trading' },
  { slug: 'official-verify', key: 'officialVerify' },
  { slug: 'feedback', key: 'feedback' },
  { slug: 'support-inquiry', key: 'inquiry' },
]

function slugFromHash(): string {
  const raw = location.hash.replace(/^#\/?/, '').split(/[/?]/)[0] ?? ''
  return sections.some((s) => s.slug === raw) ? raw : 'home'
}
const slug = ref<string>(slugFromHash())
const data = ref<Record<string, unknown> | null>(null)
const error = ref('')
const notice = ref('')
const subject = ref('')
const message = ref('')
const contactEmail = ref('')
const consent = ref(false)
const channelType = ref('domain')
const identifier = ref('')

const current = computed(() => sections.find((s) => s.slug === slug.value) ?? sections[0]!)
const isForm = computed(() =>
  ['official-verify', 'feedback', 'support-inquiry', 'listing'].includes(slug.value),
)
const rows = computed<Record<string, unknown>[]>(() => {
  if (!data.value) return []
  for (const key of ['markets', 'announcements', 'articles', 'faq', 'events', 'jobs',
    'channels', 'downloads', 'leaders', 'networks', 'assets', 'trading_fees']) {
    const v = data.value[key]
    if (Array.isArray(v)) return v as Record<string, unknown>[]
  }
  return []
})
const summary = computed(() => {
  const page = data.value?.page as Record<string, unknown> | undefined
  if (page) return `${page.status}: ${page.summary}`
  if (typeof data.value?.body === 'string') return data.value.body
  if (typeof data.value?.note === 'string') return data.value.note
  return ''
})

function pathFor(s: string): string {
  if (s === 'announcements') return `/api/v1/public/announcements?locale=${props.locale}`
  if (s === 'help-public') return `/api/v1/public/help?locale=${props.locale}`
  if (s === 'faq') return `/api/v1/public/faq?locale=${props.locale}`
  return current.value.path ?? ''
}

async function load() {
  error.value = ''
  notice.value = ''
  data.value = null
  const path = pathFor(slug.value)
  if (!path) return
  try {
    data.value = await api<Record<string, unknown>>(path)
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  }
}

async function go(s: string) {
  slug.value = s
  location.hash = `/${s}`
  await load()
}

async function submitForm() {
  error.value = ''
  notice.value = ''
  try {
    if (slug.value === 'official-verify') {
      const res = await api<Record<string, unknown>>('/api/v1/public/verify-channel', {
        method: 'POST',
        body: JSON.stringify({ channel_type: channelType.value, identifier: identifier.value }),
      })
      notice.value = String(res.status)
      return
    }
    const path =
      slug.value === 'feedback'
        ? '/api/v1/public/feedback'
        : slug.value === 'listing'
          ? '/api/v1/public/listing-applications'
          : '/api/v1/public/inquiries'
    const res = await api<Record<string, unknown>>(path, {
      method: 'POST',
      body: JSON.stringify({
        subject: subject.value,
        message: message.value,
        contact_email: contactEmail.value,
        consent: consent.value,
      }),
    })
    notice.value = `${res.status}: ${res.receipt_id}`
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  }
}

onMounted(() => {
  window.addEventListener('hashchange', () => {
    slug.value = slugFromHash()
    void load()
  })
  void load()
})
</script>

<template>
  <section class="mb-6 rounded-[24px] border border-line bg-surface p-5" :aria-label="t.publicSite">
    <div class="flex flex-wrap items-center gap-3">
      <h2 class="text-xl font-bold">{{ t.publicSite }}</h2>
      <span class="rounded-full border border-line px-3 py-1 text-xs text-subdued">
        {{ t.gatesBlocked }} · {{ t.pilotNoGo }}
      </span>
      <span class="text-xs text-subdued">{{ t.referenceOnly }}</span>
    </div>
    <nav class="mt-4 flex flex-wrap gap-2" :aria-label="t.publicSite">
      <button
        v-for="s in sections"
        :key="s.slug"
        type="button"
        class="rounded-full border px-3 py-1 text-sm"
        :class="s.slug === slug ? 'border-brand bg-accent font-semibold' : 'border-line bg-surface'"
        @click="go(s.slug)"
      >
        {{ t[s.key] ?? s.slug }}{{ s.key === 'legal' ? ` (${s.slug})` : '' }}
      </button>
    </nav>

    <h3 class="mt-5 text-lg font-semibold">{{ t[current.key] ?? current.slug }}</h3>
    <p v-if="['terms', 'privacy', 'risk-disclosure'].includes(slug)" class="mt-1 text-sm text-subdued">
      {{ t.draftNotice }}
    </p>
    <p v-if="summary" class="mt-2 max-w-3xl text-sm text-subdued">{{ summary }}</p>
    <p v-if="error" class="mt-2 text-sm text-red-700" role="alert">{{ error }}</p>
    <p v-if="notice" class="mt-2 text-sm font-semibold" role="status">{{ notice }}</p>

    <ul v-if="rows.length" class="mt-4 grid gap-2 md:grid-cols-2">
      <li v-for="(row, i) in rows" :key="i" class="rounded-[16px] border border-line p-3 text-sm">
        <span class="font-semibold">
          {{ row.display ?? row.title ?? row.symbol ?? row.handle ?? row.asset_id ?? row.id ?? '—' }}
        </span>
        <span class="ms-2 text-subdued">
          {{ row.status ?? row.deposit_status ?? row.network ?? '' }}
        </span>
        <span v-if="row.maker_fee_bps !== undefined" class="ms-2 text-subdued">
          maker {{ row.maker_fee_bps }}bps · taker {{ row.taker_fee_bps }}bps
        </span>
        <p v-if="row.body" class="mt-1 text-subdued">{{ row.body }}</p>
      </li>
    </ul>
    <p v-else-if="data && !isForm" class="mt-4 text-sm text-subdued">{{ t.emptyPublished }}</p>

    <form v-if="isForm" class="mt-4 grid max-w-xl gap-3" @submit.prevent="submitForm">
      <template v-if="slug === 'official-verify'">
        <label class="grid gap-1 text-sm">
          {{ t.officialVerify }}
          <select v-model="channelType" class="rounded-[11px] border border-line bg-surface px-2 py-2">
            <option value="domain">domain</option>
            <option value="email">email</option>
            <option value="social">social</option>
          </select>
        </label>
        <input
          v-model="identifier"
          required
          class="rounded-[11px] border border-line px-3 py-2"
          :placeholder="t.officialVerify"
        />
      </template>
      <template v-else>
        <input
          v-model="subject"
          required
          class="rounded-[11px] border border-line px-3 py-2"
          :placeholder="t.subject"
        />
        <textarea
          v-model="message"
          required
          rows="4"
          class="rounded-[11px] border border-line px-3 py-2"
          :placeholder="t.message"
        />
        <input
          v-model="contactEmail"
          type="email"
          class="rounded-[11px] border border-line px-3 py-2"
          :placeholder="t.email"
        />
        <label class="flex items-center gap-2 text-sm">
          <input v-model="consent" type="checkbox" required />
          {{ t.consent }}
        </label>
      </template>
      <button type="submit" class="w-fit rounded-full bg-accent px-4 py-2 text-sm font-semibold">
        {{ t.submit }}
      </button>
    </form>
  </section>
</template>
