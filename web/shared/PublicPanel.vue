<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { api, ApiFailure } from './api'
import { formatAssetAtomic } from './format'
import NavIcon from './NavIcon.vue'
import identityArt from './assets/identity.svg'
import tradeArt from './assets/trade.svg'
import securityArt from './assets/security.svg'
import walletArt from './assets/wallet.svg'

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
  // V18: #/announcement-detail/<id> renders the per-announcement
  // detail (GET /api/v1/public/announcements/{id}); without an id it
  // renders the real published list (pathFor below).
  { slug: 'announcement-detail', key: 'announcements' },
  { slug: 'help-public', key: 'helpCenter' },
  { slug: 'faq', key: 'faq' },
  { slug: 'copy-trading', key: 'copyTrading', path: '/api/v1/public/copy/leaders' },
  // V18: #/copy-trader/<id> renders the per-leader detail (GET
  // /api/v1/public/copy/leaders/{id}); without an id it renders the
  // real leaders list, same endpoint as copy-trading.
  { slug: 'copy-trader', key: 'copyTrading', path: '/api/v1/public/copy/leaders' },
  { slug: 'dca', key: 'dca', path: '/api/v1/public/pages/dca' },
  { slug: 'strategy-risk', key: 'strategies', path: '/api/v1/public/pages/strategy-risk' },
  { slug: 'about', key: 'about', path: '/api/v1/public/pages/about' },
  { slug: 'trust-center', key: 'trustCenter', path: '/api/v1/public/pages/trust-center' },
  { slug: 'reserves', key: 'reserves', path: '/api/v1/public/pages/reserves' },
  { slug: 'reserve-inclusion', key: 'reserveInclusion', path: '/api/v1/public/pages/reserve-inclusion' },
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
  { slug: 'event-detail', key: 'campaignDetail', path: '/api/v1/public/events' },
  { slug: 'help', key: 'helpCenter' },
  { slug: 'help-article', key: 'helpArticle' },
]

function hashParts(): { slug: string; id: string } {
  const parts = location.hash.replace(/^#\/?/, '').split(/[/?]/)
  const raw = parts[0] ?? ''
  const slug = sections.some((s) => s.slug === raw) ? raw : 'home'
  // V18: per-item detail id, e.g. #/copy-trader/<id> or
  // #/announcement-detail/<id>. V20: help-article and event-detail
  // also use a detail id. Only the detail slugs use it; any other
  // slug ignores the extra segment and renders its list.
  const id = slug === raw && ['copy-trader', 'announcement-detail', 'help-article', 'event-detail'].includes(slug) ? (parts[1] ?? '') : ''
  return { slug, id }
}
const slug = ref<string>(hashParts().slug)
const detailId = ref<string>(hashParts().id)
// V18 detail state: the inner record from the detail endpoint
// (leader stats / announcement), the leader endpoint's `enabled`
// flag, the announcement endpoint's locale-fallback flag, and the
// honest not-found state for an unknown id (never home, never fake).
const detail = ref<Record<string, unknown> | null>(null)
const detailEnabled = ref(false)
const detailFallback = ref(false)
const detailNotFound = ref(false)
const joinState = ref('')
const data = ref<Record<string, unknown> | null>(null)
const error = ref('')
const notice = ref('')
const subject = ref('')
const message = ref('')
const contactEmail = ref('')
const consent = ref(false)
const channelType = ref('domain')
const identifier = ref('')
const query = ref('')
const category = ref('')
// V10 markets tabs: hot/new/gainers/losers/volume, ranked by local data
// only. Values stay dash until local trades exist (see API ranking note).
const marketTab = ref('hot')
const marketTabs = ['hot', 'new', 'gainers', 'losers', 'volume'] as const

// V20: markets favorites (localStorage, same key as the spot terminal;
// favorites sort first). Copy-trading sort. Fee-schedule detail card.
// Status incidents. DCA markets table (real markets, not a page stub).
const FAVORITES_KEY = 'velix-favorites'
const favorites = ref<Set<string>>(new Set(JSON.parse(localStorage.getItem(FAVORITES_KEY) ?? '[]') as string[]))
function isFavorite(symbol: string): boolean { return favorites.value.has(symbol) }
function toggleFavorite(symbol: string) {
  const next = new Set(favorites.value)
  if (next.has(symbol)) next.delete(symbol)
  else next.add(symbol)
  favorites.value = next
  localStorage.setItem(FAVORITES_KEY, JSON.stringify([...next]))
}
const leaderSort = ref('followers')
const selectedFee = ref<Record<string, unknown> | null>(null)
const statusIncidents = ref<Record<string, unknown>[]>([])
// V20: per-slug intake fields (affiliate / listing). Composed into the
// existing intake subject/message on submit; no new endpoint.
const affiliateName = ref('')
const affiliateWebsite = ref('')
const affiliateAudience = ref('')
const listingProject = ref('')
const listingSymbol = ref('')
const listingNetwork = ref('')
const listingContract = ref('')
const listingWebsite = ref('')
const listingDescription = ref('')

function goTrader(tab: string) {
  location.href = `/trader/?tab=${tab}`
}
function goCoverage(coverage: string) {
  location.href = `/trader/?coverage=${coverage}`
}
function networkFeeFor(symbol: unknown): string {
  const base = String(symbol ?? '').split('/')[0] ?? ''
  const network = data.value?.network as Record<string, { fee_atomic?: string }> | undefined
  const fee = network?.[base]?.fee_atomic
  return fee === undefined ? '—' : formatAssetAtomic(fee, base)
}

const current = computed(() => sections.find((s) => s.slug === slug.value) ?? sections[0]!)
const isForm = computed(() =>
  ['official-verify', 'feedback', 'support-inquiry', 'listing', 'affiliate'].includes(slug.value),
)
const rows = computed<Record<string, unknown>[]>(() => {
  if (!data.value) return []
  for (const key of ['tab_rows', 'markets', 'announcements', 'articles', 'faq', 'seeded_faq', 'events', 'jobs',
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

const visibleRows = computed(() =>
  rows.value.filter((row) => {
    const text = JSON.stringify(row).toLowerCase()
    if (query.value && !text.includes(query.value.toLowerCase())) return false
    if (category.value && !text.includes(category.value.toLowerCase())) return false
    return true
  }),
)

// V20: markets with favorites first; leaders sorted by the selected key.
const favSortedRows = computed(() =>
  [...visibleRows.value].sort((a, b) =>
    (isFavorite(String(b.symbol ?? '')) ? 1 : 0) - (isFavorite(String(a.symbol ?? '')) ? 1 : 0)),
)
const sortedLeaders = computed(() => {
  const key = leaderSort.value === 'fills' ? 'local_fills' : 'followers'
  return [...visibleRows.value].sort((a, b) => Number(b[key] ?? 0) - Number(a[key] ?? 0))
})

// V19: announcement category display label. The backend serves the raw
// category id (listing/delisting/maintenance/policy/general); the label
// comes from i18n (announcementCategory*, English fallback pending
// native review). Unknown values fall back to the raw id, never blank.
function categoryLabel(raw: unknown): string {
  const id = String(raw ?? '')
  if (!id) return '—'
  const key = `announcementCategory${id.charAt(0).toUpperCase()}${id.slice(1)}`
  return props.t[key] ?? id
}
// Banner per preview: about/help-public use identity art, fees trade art.
const bannerArt = computed(() =>
  slug.value === 'fees' || slug.value === 'strategy-risk' ? tradeArt
    : ['reserves', 'reserve-inclusion', 'status', 'trust-center'].includes(slug.value) ? securityArt
    : slug.value === 'events' || slug.value === 'referral' ? walletArt
    : ['about', 'help-public', 'demo-trading', 'download', 'community', 'buy-crypto', 'copy-trading', 'copy-trader', 'dca', 'announcements', 'announcement-detail', 'affiliate',
      'terms', 'privacy', 'risk-disclosure', 'careers', 'listing', 'official-verify', 'developer', 'event-detail', 'faq', 'feedback', 'help', 'help-article',
      'network-status', 'support-inquiry'].includes(slug.value) ? identityArt : '',
)
const components = computed(() =>
  Object.entries((data.value?.components as Record<string, string> | undefined) ?? {}))

function pathFor(s: string): string {
  if (s === 'announcements' || s === 'announcement-detail') return `/api/v1/public/announcements?locale=${props.locale}`
  if (s === 'help-public' || s === 'help' || s === 'help-article') return `/api/v1/public/help?locale=${props.locale}`
  if (s === 'faq') return `/api/v1/public/faq?locale=${props.locale}`
  if (s === 'markets') return `/api/v1/public/markets?tab=${marketTab.value}`
  // V20: the DCA page renders a markets-based table (real markets,
  // spec columns Asset / Reference price / Local market status).
  if (s === 'dca') return '/api/v1/public/markets?tab=hot'
  return current.value.path ?? ''
}

async function setMarketTab(tab: string) {
  marketTab.value = tab
  await load()
}

async function refreshNetworkStatus() {
  await load()
  notice.value = props.t.refreshNetworkStatus ?? ''
}

function contactRecruiting() {
  notice.value = props.t.recruitingUnavailable ?? ''
}

async function openDemoTerminal() {
  document.getElementById('demo')?.scrollIntoView({ behavior: 'smooth' })
}

async function resetDemoBalance() {
  error.value = ''
  notice.value = ''
  if (!window.confirm(props.t.demoResetConfirm)) return
  try {
    await api('/api/v1/demo/reset', { method: 'POST', body: JSON.stringify({ confirm: true }) })
    notice.value = props.t.resetDemoBalance ?? ''
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  }
}

async function joinCampaign() {
  if (!detailId.value) return
  joinState.value = ''
  try {
    await api(`/api/v1/public/events/${encodeURIComponent(detailId.value)}/join`, { method: 'POST' })
    joinState.value = 'joined'
  } catch (e) {
    joinState.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  }
}

async function load() {
  error.value = ''
  notice.value = ''
  data.value = null
  detail.value = null
  detailEnabled.value = false
  detailFallback.value = false
  detailNotFound.value = false
  statusIncidents.value = []
  selectedFee.value = null
  // V18 detail views: real data from the existing backend detail
  // endpoints. Unknown id -> honest not-found state (404), never a
  // fake record. No follow/copy action is offered here: the shell
  // has no copy-setup flow, and copy trading stays disabled in
  // sandbox (see detailEnabled / strategiesDisabled).
  if (detailId.value && slug.value === 'copy-trader') {
    try {
      const res = await api<Record<string, unknown>>(
        `/api/v1/public/copy/leaders/${encodeURIComponent(detailId.value)}`,
      )
      detail.value = res.leader as Record<string, unknown>
      detailEnabled.value = res.enabled === true
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 404) detailNotFound.value = true
      else error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
    }
    return
  }
  if (detailId.value && slug.value === 'announcement-detail') {
    try {
      const res = await api<Record<string, unknown>>(
        `/api/v1/public/announcements/${encodeURIComponent(detailId.value)}?locale=${props.locale}`,
      )
      const ann = res.announcement as Record<string, unknown>
      detail.value = ann
      detailFallback.value = ann?.locale_fallback_en === true
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 404) detailNotFound.value = true
      else error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
    }
    return
  }
  // V20: help-article detail (GET /api/v1/public/help/{id}) and
  // event detail (GET /api/v1/public/events/{id}). Unknown id ->
  // honest not-found, never a fake article or campaign.
  if (detailId.value && slug.value === 'help-article') {
    try {
      const res = await api<Record<string, unknown>>(
        `/api/v1/public/help/${encodeURIComponent(detailId.value)}?locale=${props.locale}`,
      )
      detail.value = (res.article ?? res) as Record<string, unknown>
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 404) detailNotFound.value = true
      else error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
    }
    return
  }
  if (detailId.value && slug.value === 'event-detail') {
    try {
      const res = await api<Record<string, unknown>>(
        `/api/v1/public/events/${encodeURIComponent(detailId.value)}`,
      )
      detail.value = (res.event ?? res) as Record<string, unknown>
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 404) detailNotFound.value = true
      else error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
    }
    return
  }
  const path = pathFor(slug.value)
  if (!path) return
  try {
    data.value = await api<Record<string, unknown>>(path)
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  }
  // V20: the status page also lists public incidents (spec: status
  // shows incidents, not just component states).
  if (slug.value === 'status') {
    try {
      const res = await api<Record<string, unknown>>('/api/v1/public/incidents')
      statusIncidents.value = (res.incidents ?? res.records ?? []) as Record<string, unknown>[]
    } catch {
      statusIncidents.value = []
    }
  }
}

async function go(s: string, id = '') {
  slug.value = s
  detailId.value = id
  location.hash = id ? `/${s}/${id}` : `/${s}`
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
          : '/api/v1/public/inquiries' // affiliate public interest also via inquiry intake
    // V20: affiliate / listing per-slug fields are composed into the
    // existing intake subject/message; no new endpoint.
    let submitSubject = subject.value
    let submitMessage = message.value
    if (slug.value === 'affiliate') {
      submitSubject = `Affiliate application — ${affiliateName.value || 'unnamed'}`
      submitMessage = [
        `Name: ${affiliateName.value || '—'}`,
        `Website: ${affiliateWebsite.value || '—'}`,
        `Audience: ${affiliateAudience.value || '—'}`,
        '',
        message.value,
      ].join('\n')
    }
    if (slug.value === 'listing') {
      submitSubject = `Listing application — ${listingProject.value || 'unnamed'} (${listingSymbol.value || '—'})`
      submitMessage = [
        `Project: ${listingProject.value || '—'}`,
        `Symbol: ${listingSymbol.value || '—'}`,
        `Network: ${listingNetwork.value || '—'}`,
        `Contract: ${listingContract.value || '—'}`,
        `Website: ${listingWebsite.value || '—'}`,
        `Description: ${listingDescription.value || '—'}`,
        '',
        message.value,
      ].join('\n')
    }
    const res = await api<Record<string, unknown>>(path, {
      method: 'POST',
      body: JSON.stringify({
        category: category.value,
        subject: submitSubject,
        message: submitMessage,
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
    const parts = hashParts()
    slug.value = parts.slug
    detailId.value = parts.id
    void load()
  })
  void load()
})
</script>

<template>
  <section class="mb-6" :aria-label="t.publicSite">
    <div class="vx-pagehead">
      <div>
        <h2>{{ t[current.key] ?? current.slug }}</h2>
        <p>{{ t.gatesBlocked }} · {{ t.pilotNoGo }} · {{ t.referenceOnly }}</p>
      </div>
      <div class="vx-pageactions">
        <button type="button" class="vx-btn vx-btn-dark" @click="go('markets')">{{ t.markets }}</button>
        <a class="vx-btn" href="#trade">{{ t.trade }}</a>
        <button type="button" class="vx-btn" @click="go('fees')">{{ t.fees }}</button>
      </div>
    </div>
    <nav class="mt-2 flex flex-wrap gap-2" :aria-label="t.publicSite">
      <button
        v-for="s in sections"
        :key="s.slug"
        type="button"
        class="rounded-full border px-3 py-1 text-sm"
        :class="s.slug === slug ? 'border-brand bg-accent font-semibold' : 'border-line bg-surface'"
        @click="go(s.slug)"
      >
        <NavIcon :name="s.slug" />{{ t[s.key] ?? s.slug }}{{ s.key === 'legal' ? ` (${s.slug})` : '' }}
      </button>
    </nav>

    <div v-if="bannerArt" class="vx-banner mt-5">
      <div class="vx-banner-copy">
        <span class="vx-eyebrow">VELIX / DISCOVER</span>
        <h3>{{ t[current.key] ?? current.slug }}<em>.</em></h3>
        <p v-if="summary">{{ summary }}</p>
        <p v-else>{{ t.foundationNotice }}</p>
        <div class="flex flex-wrap gap-3">
          <button type="button" class="vx-btn vx-btn-accent" @click="go('markets')">{{ t.exploreMarkets }} ↗</button>
          <button type="button" class="vx-btn" @click="go('help-public')">{{ t.helpCenter }} ↗</button>
        </div>
      </div>
      <div class="vx-banner-art">
        <img :src="bannerArt" alt="" />
        <span class="vx-art-tag">BUILT FOR WHAT'S NEXT</span>
      </div>
    </div>
    <p v-if="['terms', 'privacy', 'risk-disclosure'].includes(slug)" class="mt-3 text-sm text-subdued">
      {{ t.draftNotice }}
    </p>
    <div v-if="['terms', 'privacy', 'risk-disclosure'].includes(slug)" class="vx-tablecard mt-5">
      <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.information }}</span>
      <h3>{{ t[current.key] }} ({{ slug }})</h3>
      <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ summary || t.draftNotice }}</p>
      <p style="margin:0 18px 18px" class="flex flex-wrap gap-3">
        <button v-if="slug !== 'terms'" type="button" class="vx-btn" @click="go('terms')">{{ t.legal }} (terms)</button>
        <button v-if="slug !== 'privacy'" type="button" class="vx-btn" @click="go('privacy')">{{ t.legal }} (privacy)</button>
        <button v-if="slug !== 'risk-disclosure'" type="button" class="vx-btn" @click="go('risk-disclosure')">{{ t.legal }} (risk-disclosure)</button>
      </p>
    </div>
    <div v-if="['network-status', 'status', 'reserve-inclusion', 'referral', 'strategy-risk', 'trust-center', 'about'].includes(slug)" class="vx-tablecard mt-5">
      <h3>{{ slug === 'status' ? t.operationalTransparency : t[current.key] }}</h3>
      <div class="flex flex-wrap gap-3" v-if="slug === 'network-status'">
        <input v-model="query" :placeholder="t.asset" :aria-label="t.asset" class="rounded-[11px] border border-line bg-surface px-2 py-2 text-sm" />
        <input v-model="category" :placeholder="t.network" :aria-label="t.network" class="rounded-[11px] border border-line bg-surface px-2 py-2 text-sm" />
        <button type="button" class="vx-btn" @click="refreshNetworkStatus">{{ t.refreshNetworkStatus }}</button>
        <button type="button" class="vx-btn" @click="go('status')">{{ t.viewSystemStatus }}</button>
      </div>
      <div class="flex flex-wrap gap-3" v-if="slug === 'about'">
        <button type="button" class="vx-btn vx-btn-accent" @click="go('markets')">{{ t.exploreMarkets }}</button>
        <button type="button" class="vx-btn" @click="go('trust-center')">{{ t.trustCenter }}</button>
        <button type="button" class="vx-btn" @click="contactRecruiting">{{ t.contactRecruiting }}</button>
      </div>
      <div class="flex flex-wrap gap-3" v-if="slug === 'referral'">
        <a class="vx-btn vx-btn-accent" href="#referral">{{ t.myReferrals }}</a>
        <button type="button" class="vx-btn" @click="go('terms')">{{ t.viewProgramTerms }}</button>
      </div>
      <div class="flex flex-wrap gap-3" v-if="slug === 'reserve-inclusion'">
        <button type="button" class="vx-btn vx-btn-accent" disabled :title="t.restrictedEvidence">{{ t.verifyProof }}</button>
        <button type="button" class="vx-btn" @click="go('reserves')">{{ t.viewReserveDisclosures }}</button>
      </div>
      <div class="flex flex-wrap gap-3" v-if="slug === 'strategy-risk'">
        <button type="button" class="vx-btn vx-btn-accent" @click="go('copy-trading')">{{ t.copyTrading }}</button>
        <button type="button" class="vx-btn" @click="go('dca')">{{ t.readDcaGuide }}</button>
        <button type="button" class="vx-btn" @click="go('help-public')">{{ t.helpCenter }}</button>
      </div>
      <div class="flex flex-wrap gap-3" v-if="slug === 'trust-center'">
        <button type="button" class="vx-btn vx-btn-accent" @click="goTrader('security')">{{ t.viewSecurity }}</button>
        <button type="button" class="vx-btn" @click="go('reserves')">{{ t.viewReserveDisclosures }}</button>
        <button type="button" class="vx-btn" @click="go('risk-disclosure')">{{ t.viewRiskDisclosure }}</button>
      </div>
      <table v-if="slug === 'network-status'">
        <thead><tr><th>{{ t.asset }}</th><th>{{ t.networkStatus }}</th><th>{{ t.deposit }}</th><th>{{ t.withdraw }}</th><th>{{ t.confirmations }}</th><th>{{ t.updated }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b>{{ row.asset_id ?? '—' }}</b></td><td>{{ row.network ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.deposit_status ?? 'unknown' }}</span></td>
            <td><span class="vx-status warn">{{ row.withdrawal_status ?? 'unknown' }}</span></td>
            <td>{{ row.confirmations_required ?? '—' }}</td>
            <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="6"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
      <table v-else-if="slug === 'status'">
        <thead><tr><th>{{ t.subject }}</th><th>{{ t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="[k, v] in components" :key="k"><td>{{ k }}</td>
            <td><span class="vx-status warn">{{ v }}</span></td></tr>
          <tr v-if="components.length === 0"><td colspan="2"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
      <template v-if="slug === 'status'">
        <h3>{{ t.incidents }}</h3>
        <table>
          <thead><tr><th>{{ t.subject }}</th><th>{{ t.status }}</th><th>{{ t.updated }}</th></tr></thead>
          <tbody>
            <tr v-for="(row, i) in statusIncidents" :key="i">
              <td><b>{{ row.title ?? row.id ?? '—' }}</b></td>
              <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
              <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
            </tr>
            <tr v-if="statusIncidents.length === 0"><td colspan="3"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
          </tbody>
        </table>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.subscribeUnavailable }}</p>
      </template>
      <template v-else>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ summary || t.emptyPublished }}</p>
        <p class="vx-rowcount"><span>0</span><span>1 / 1</span></p>
      </template>
    </div>
    <!-- V10 page actions from the new-page contracts. -->
    <div v-if="['demo-trading', 'buy-crypto', 'careers', 'community'].includes(slug)" class="mt-5 flex flex-wrap gap-3">
      <template v-if="slug === 'demo-trading'">
        <button type="button" class="vx-btn vx-btn-accent" @click="openDemoTerminal">{{ t.openDemoTerminal }}</button>
        <button type="button" class="vx-btn" @click="resetDemoBalance">{{ t.resetDemoBalance }}</button>
      </template>
      <template v-else-if="slug === 'buy-crypto'">
        <a class="vx-btn vx-btn-accent" href="#trade">{{ t.viewDepositGuide }}</a>
        <button type="button" class="vx-btn" @click="go('markets')">{{ t.exploreSpotMarkets }}</button>
      </template>
      <template v-else-if="slug === 'careers'">
        <button type="button" class="vx-btn" @click="go('careers')">{{ t.careers }}</button>
        <button type="button" class="vx-btn" @click="contactRecruiting">{{ t.contactRecruiting }}</button>
      </template>
      <template v-else-if="slug === 'community'">
        <button type="button" class="vx-btn" @click="go('official-verify')">{{ t.verifyChannelAction }}</button>
        <button type="button" class="vx-btn" @click="go('announcements')">{{ t.viewAnnouncements }}</button>
      </template>
    </div>
    <div v-if="slug === 'developer' || (slug === 'event-detail' && !detailId)" class="vx-tablecard mt-5">
      <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.information }}</span>
      <h3>{{ t[current.key] }}</h3>
      <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ summary || t.emptyPublished }}</p>
      <p v-if="slug === 'developer'" style="margin:0 18px 18px" class="flex flex-wrap gap-3">
        <a class="vx-btn vx-btn-accent" href="/openapi.yaml" target="_blank" rel="noopener">{{ t.viewOpenApi }}</a>
        <a class="vx-btn" href="https://github.com/zeroexlive/Velix/blob/main/api/openapi.yaml" target="_blank" rel="noopener">{{ t.viewApiDocs }}</a>
        <button type="button" class="vx-btn" @click="go('help-public')">{{ t.helpCenter }}</button>
      </p>
    </div>
    <p v-else-if="summary && !bannerArt" class="mt-3 max-w-3xl text-sm text-subdued">{{ summary }}</p>
    <p v-if="error" class="mt-2 text-sm text-red-700" role="alert">{{ error }}</p>
    <p v-if="notice" class="mt-2 text-sm font-semibold" role="status">{{ notice }}</p>

    <!-- Markets preview: cards + directory table, real local data only.
         No local last trade yet = dash, never a preview price. -->
    <template v-if="slug === 'markets'">
      <div class="vx-marketcards mt-5">
        <button v-for="row in visibleRows" :key="String(row.symbol)" type="button" class="vx-marketcard" @click="go('markets')">
          <b>{{ String(row.symbol ?? '').replace(/USDT$/, '') }}</b>
          <small>{{ row.symbol }} · {{ row.status }}</small>
          <span class="vx-mprice">—</span>
          <small>{{ t.localLastTrade }} · {{ t.referenceOnly }}</small>
        </button>
      </div>
      <span class="vx-eyebrow">MARKET DIRECTORY</span>
      <div class="vx-pagehead" style="margin-top: 8px"><h2 style="font-size: 38px">{{ t.allSpotMarkets }}</h2></div>
      <div class="vx-tablecard">
        <div class="vx-subtabs" role="tablist" aria-label="markets">
          <button
            v-for="tab in marketTabs"
            :key="tab"
            type="button"
            role="tab"
            :aria-selected="marketTab === tab"
            :class="{ active: marketTab === tab }"
            @click="setMarketTab(tab)"
          >{{ t['marketTab' + tab[0]!.toUpperCase() + tab.slice(1)] ?? tab }}</button>
          <input v-model="query" :placeholder="t.search" :aria-label="t.search" />
        </div>
        <p class="text-sm text-subdued">{{ t.marketsRankingNote }} {{ t.sparklineUnavailable }}</p>
        <table>
          <thead><tr>
            <th>{{ t.favorites }}</th><th>{{ t.pair }}</th><th>{{ t.localLastTrade }}</th><th>{{ t.change24h }}</th>
            <th>{{ t.volume }} (USDT)</th><th>{{ t.status }}</th><th>{{ t.action }}</th>
          </tr></thead>
          <tbody>
            <tr v-for="row in favSortedRows" :key="String(row.symbol)">
              <td><button type="button" class="vx-btn" :aria-label="t.favorites" @click="toggleFavorite(String(row.symbol ?? ''))">{{ isFavorite(String(row.symbol ?? '')) ? '★' : '☆' }}</button></td>
              <td><b>{{ String(row.symbol ?? '').replace(/USDT$/, '/USDT') }}</b></td>
              <td>—</td><td>—</td><td>—</td>
              <td><span class="vx-status warn">{{ row.status }}</span></td>
              <td><a class="vx-btn vx-btn-dark" href="#trade">{{ t.trade }}</a></td>
            </tr>
            <tr v-if="favSortedRows.length === 0"><td colspan="7" class="text-subdued">{{ t.emptyPublished }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- Fees preview: filter + maker/taker table from market policy. -->
    <div v-else-if="slug === 'fees'" class="vx-tablecard mt-5">
      <h3>{{ t.fees }}</h3>
      <div class="vx-filters">
        <label>{{ t.asset }}<input v-model="query" :placeholder="t.asset" /></label>
        <button type="button" class="vx-btn" @click="notice = `${t.filter}: ${visibleRows.length}`">{{ t.filter }}</button>
      </div>
      <table>
        <thead><tr>
          <th>{{ t.asset }}</th><th>{{ t.maker }}</th><th>{{ t.taker }}</th>
          <th>{{ t.networkFee }}</th><th>{{ t.status }}</th><th>{{ t.action }}</th>
        </tr></thead>
        <tbody>
          <tr v-for="row in visibleRows" :key="String(row.symbol)">
            <td><b>{{ row.symbol }}</b></td>
            <td>{{ (Number(row.maker_fee_bps) / 100).toFixed(2) }}%</td>
            <td>{{ (Number(row.taker_fee_bps) / 100).toFixed(2) }}%</td>
            <td>{{ networkFeeFor(row.symbol) }}</td>
            <td><span class="vx-status warn">{{ row.status }}</span></td>
            <td><button type="button" class="vx-btn" @click="selectedFee = row">{{ t.viewSchedule }}</button></td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="6" class="text-subdued">{{ t.emptyPublished }}</td></tr>
        </tbody>
      </table>
      <div v-if="selectedFee" class="vx-tablecard mt-5">
        <h3>{{ selectedFee.symbol }} — {{ t.viewSchedule }}</h3>
        <table><tbody>
          <tr><td><b>{{ t.scheduleVersion }}</b></td><td>{{ selectedFee.fee_schedule_version ?? '—' }}</td></tr>
          <tr><td><b>{{ t.maker }}</b></td><td>{{ (Number(selectedFee.maker_fee_bps) / 100).toFixed(2) }}%</td></tr>
          <tr><td><b>{{ t.taker }}</b></td><td>{{ (Number(selectedFee.taker_fee_bps) / 100).toFixed(2) }}%</td></tr>
          <tr><td><b>{{ t.networkFee }}</b></td><td>{{ networkFeeFor(selectedFee.symbol) }}</td></tr>
          <tr><td><b>{{ t.status }}</b></td><td>{{ selectedFee.status ?? '—' }}</td></tr>
        </tbody></table>
      </div>
    </div>

    <!-- V20 help-article detail: full article body from
         GET /api/v1/public/help/{id}; unknown id is an honest
         not-found, never the list. -->
    <div v-else-if="slug === 'help-article' && detailId" class="vx-tablecard mt-5">
      <template v-if="detailNotFound">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.helpCenter }}</span>
        <h3>{{ t.announcementNotFound }}</h3>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.notFoundHint }}</p>
        <p style="margin:0 18px 18px"><button type="button" class="vx-btn" @click="go('help-public')">{{ t.backToHelp }}</button></p>
      </template>
      <template v-else-if="detail">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.helpCenter }}</span>
        <h3>{{ detail.title ?? detail.id ?? '—' }}</h3>
        <p style="margin:0 18px 6px" class="text-sm text-subdued">{{ t.category }}: {{ (detail.data as Record<string, unknown> | undefined)?.category ?? '—' }} · {{ t.updated }}: {{ String(detail.updated_at ?? '—').slice(0, 10) }}</p>
        <p style="margin:0 18px 18px">{{ detail.body ?? '—' }}</p>
        <p style="margin:0 18px 18px" class="flex flex-wrap gap-3">
          <button type="button" class="vx-btn" @click="go('help-public')">{{ t.backToHelp }}</button>
          <button type="button" class="vx-btn" @click="go('support-inquiry')">{{ t.contactSupport }}</button>
        </p>
      </template>
    </div>

    <!-- V20 FAQ: accordion (spec) + help-center / contact-support. -->
    <div v-else-if="slug === 'faq'" class="vx-tablecard mt-5">
      <h3>{{ t.faq }}</h3>
      <div class="vx-filters">
        <label style="flex: 1">{{ t.search }}<input v-model="query" :placeholder="t.search" /></label>
      </div>
      <div v-if="visibleRows.length === 0" class="vx-directory-empty">{{ t.emptyPublished }}</div>
      <details v-for="(row, i) in visibleRows" :key="i" style="margin:0 18px 8px">
        <summary class="font-semibold">{{ row.title ?? row.id ?? '—' }}</summary>
        <p class="text-sm text-subdued">{{ row.body ?? '' }}</p>
      </details>
      <p style="margin:0 18px 18px" class="flex flex-wrap gap-3">
        <button type="button" class="vx-btn" @click="go('help-public')">{{ t.helpCenter }}</button>
        <button type="button" class="vx-btn" @click="go('support-inquiry')">{{ t.contactSupport }}</button>
      </p>
    </div>

    <!-- Help preview: directory search/category + article table. -->
    <div v-else-if="['help-public', 'help', 'help-article'].includes(slug)" class="vx-tablecard mt-5">
      <h3>{{ slug === 'help-article' ? t.helpArticle : t.helpCenter }}</h3>
      <div class="vx-filters">
        <label style="flex: 1">{{ t.search }}<input v-model="query" :placeholder="t.search" /></label>
        <label style="flex: 1">{{ t.category }}<input v-model="category" :placeholder="t.category" /></label>
      </div>
      <table>
        <thead><tr><th>{{ t.article }}</th><th>{{ t.category }}</th><th>{{ t.updated }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b><a :href="`#/help-article/${row.id}`">{{ row.title ?? row.id ?? '—' }}</a></b><p v-if="row.body" class="text-subdued">{{ row.body }}</p></td>
            <td>{{ (row.data as Record<string, unknown> | undefined)?.category ?? '—' }}</td>
            <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="3" class="text-subdued">{{ t.emptyPublished }}</td></tr>
        </tbody>
      </table>
    </div>

    <!-- V18 announcement detail: title, body, published date, slug.
         V19: category served by the backend (migration 0022) and shown
         here with its translated label; never invented. -->
    <div v-else-if="slug === 'announcement-detail' && detailId" class="vx-tablecard mt-5">
      <template v-if="detailNotFound">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.announcements }}</span>
        <h3>{{ t.announcementNotFound }}</h3>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.notFoundHint }}</p>
        <p style="margin:0 18px 18px"><button type="button" class="vx-btn" @click="go('announcements')">{{ t.backToAnnouncements }}</button></p>
      </template>
      <template v-else-if="detail">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.announcements }}</span>
        <h3>{{ detail.title ?? detail.slug ?? '—' }}</h3>
        <p style="margin:0 18px 6px" class="text-sm text-subdued">{{ t.publishedAt }}: {{ String(detail.published_at ?? '—').slice(0, 10) }} · {{ detail.slug ?? '—' }}</p>
        <p style="margin:0 18px 6px" class="text-sm text-subdued">{{ t.category }}: {{ categoryLabel(detail.category) }}</p>
        <p v-if="detailFallback" style="margin:0 18px 6px" class="text-sm text-subdued">{{ t.localeFallbackEn }}</p>
        <p style="margin:0 18px 18px">{{ detail.body ?? '—' }}</p>
        <p style="margin:0 18px 18px"><button type="button" class="vx-btn" @click="go('announcements')">{{ t.backToAnnouncements }}</button></p>
      </template>
    </div>

    <!-- V18 leader detail (pack: Lead trader profile): handle, status,
         followers, local fills, volume in atomic quote units, honest
         performance-unavailable, earnings (no profit share), the
         backend risk disclosure, and the sandbox disabled state. No
         follow/copy button: the shell has no copy-setup flow. -->
    <div v-else-if="slug === 'copy-trader' && detailId" class="vx-tablecard mt-5">
      <template v-if="detailNotFound">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.copyTrading }}</span>
        <h3>{{ t.leaderNotFound }}</h3>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.notFoundHint }}</p>
        <p style="margin:0 18px 18px"><button type="button" class="vx-btn" @click="go('copy-trading')">{{ t.backToCopyTrading }}</button></p>
      </template>
      <template v-else-if="detail">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.copyTraderDetail }}</span>
        <h3>{{ detail.handle ?? detail.leader_id ?? '—' }}</h3>
        <table>
          <tbody>
            <tr><td><b>{{ t.status }}</b></td><td><span class="vx-status warn">{{ detail.status ?? '—' }}</span></td></tr>
            <tr><td><b>{{ t.followers }}</b></td><td>{{ detail.followers ?? '—' }}</td></tr>
            <tr><td><b>{{ t.localFills }}</b></td><td>{{ detail.local_fills ?? '—' }}</td></tr>
            <tr><td><b>{{ t.volumeAtomic }}</b></td><td>{{ detail.volume_quote_atomic ?? '—' }}</td></tr>
            <tr><td><b>{{ t.performance }}</b></td><td>{{ t.performanceUnavailable }}</td></tr>
            <tr><td><b>{{ t.earningsAtomic }}</b></td><td>{{ detail.earnings_atomic ?? '—' }}</td></tr>
          </tbody>
        </table>
        <p style="margin:0 18px 18px" class="text-sm text-subdued"><b>{{ t.riskDisclosure }}:</b> {{ detail.risk_disclosure ?? t.strategyRisk }}</p>
        <p v-if="!detailEnabled" style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.strategiesDisabled }}</p>
        <p style="margin:0 18px 18px" class="flex flex-wrap gap-3">
          <button type="button" class="vx-btn vx-btn-accent" @click="goTrader('strategies')">{{ t.startCopying }}</button>
          <button type="button" class="vx-btn" @click="go('strategy-risk')">{{ t.viewRiskDisclosure }}</button>
          <button type="button" class="vx-btn" @click="go('copy-trading')">{{ t.backToCopyTrading }}</button>
        </p>
      </template>
    </div>

    <!-- V18 leaders list: rows link to the per-leader detail view.
         V20: search + sort, and the spec's performance columns as
         honest dashes (no verified track record exists yet). -->
    <div v-else-if="['copy-trading', 'copy-trader'].includes(slug)" class="vx-tablecard mt-5">
      <h3>{{ t.copyLeaders }}</h3>
      <p v-if="data && data.enabled === false" style="margin:0 18px 12px" class="text-sm text-subdued">{{ t.strategiesDisabled }}</p>
      <div class="vx-filters">
        <label style="flex: 1">{{ t.searchTrader }}<input v-model="query" :placeholder="t.searchTrader" /></label>
        <label>{{ t.sortBy }}<select v-model="leaderSort" class="rounded-[11px] border border-line bg-surface px-2 py-2">
          <option value="followers">{{ t.followers }}</option>
          <option value="fills">{{ t.localFills }}</option>
        </select></label>
      </div>
      <p style="margin:0 18px 12px" class="flex flex-wrap gap-3">
        <button type="button" class="vx-btn vx-btn-accent" @click="goTrader('strategies')">{{ t.copyPortfolio }}</button>
        <button type="button" class="vx-btn" @click="goTrader('strategies')">{{ t.becomeLeadTrader }}</button>
      </p>
      <table>
        <thead><tr><th>{{ t.copyLeaders }}</th><th>{{ t.followers }}</th><th>{{ t.localFills }}</th><th>30d {{ t.performance }}</th><th>Max drawdown</th><th>Closed trades</th><th>{{ t.performance }}</th><th>{{ t.status }}</th><th>{{ t.action }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in sortedLeaders" :key="i">
            <td><b>{{ row.handle ?? row.leader_id ?? '—' }}</b></td>
            <td>{{ row.followers ?? '—' }}</td>
            <td>{{ row.local_fills ?? '—' }}</td>
            <td>—</td>
            <td>—</td>
            <td>—</td>
            <td>{{ t.performanceUnavailable }}</td>
            <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
            <td><a class="vx-btn" :href="`#/copy-trader/${row.leader_id}`">{{ t.viewDetail }}</a></td>
          </tr>
          <tr v-if="sortedLeaders.length === 0"><td colspan="9"><div class="vx-directory-empty">{{ t.noLeaders }}</div></td></tr>
        </tbody>
      </table>
    </div>

    <div v-else-if="['announcements', 'announcement-detail'].includes(slug)" class="vx-tablecard mt-5">
      <h3>{{ t.stayInformed }}</h3>
      <div class="vx-filters"><label>{{ t.category }}<input v-model="category" :placeholder="t.category" /></label>
      <label>{{ t.search }}<input v-model="query" :placeholder="t.search" /></label></div>
      <table><thead><tr><th>{{ t.subject }}</th><th>{{ t.category }}</th><th>{{ t.updated }}</th><th>{{ t.status }}</th></tr></thead>
      <tbody>
        <tr v-for="(row, i) in visibleRows" :key="i">
          <td><b><a :href="`#/announcement-detail/${row.id}`">{{ row.title ?? row.slug ?? '—' }}</a></b><p v-if="row.body" class="text-subdued">{{ row.body }}</p></td>
          <td>{{ categoryLabel(row.category) }}</td><td>{{ String(row.updated_at ?? row.published_at ?? '—').slice(0, 10) }}</td>
          <td><span class="vx-status warn">{{ row.status ?? 'published' }}</span></td>
        </tr>
        <tr v-if="visibleRows.length === 0"><td colspan="4"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
      </tbody></table>
    </div>

    <!-- V21 event detail: Join now posts to the campaign-join
         endpoint (POST /api/v1/public/events/{id}/join); signed-out
         visitors are asked to sign in first. -->
    <div v-else-if="slug === 'event-detail' && detailId" class="vx-tablecard mt-5">
      <template v-if="detailNotFound">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.events }}</span>
        <h3>{{ t.announcementNotFound }}</h3>
        <p style="margin:0 18px 18px" class="text-sm text-subdued">{{ t.notFoundHint }}</p>
        <p style="margin:0 18px 18px"><button type="button" class="vx-btn" @click="go('events')">{{ t.backToEvents }}</button></p>
      </template>
      <template v-else-if="detail">
        <span class="vx-eyebrow" style="margin:16px 18px 0">VELIX / {{ t.events }}</span>
        <h3>{{ detail.title ?? detail.id ?? '—' }}</h3>
        <p style="margin:0 18px 6px" class="text-sm text-subdued">{{ t.category }}: {{ (detail.data as Record<string, unknown> | undefined)?.category ?? '—' }} · {{ t.status }}: {{ detail.status ?? '—' }}</p>
        <p style="margin:0 18px 18px">{{ detail.body ?? '—' }}</p>
        <p style="margin:0 18px 18px" class="flex flex-wrap gap-3">
          <button type="button" class="vx-btn vx-btn-accent" :disabled="joinState === 'joined'" @click="joinCampaign">{{ joinState === 'joined' ? t.joinedCampaign : t.joinCampaign }}</button>
          <button type="button" class="vx-btn" @click="go('events')">{{ t.backToEvents }}</button>
        </p>
        <p v-if="joinState && joinState !== 'joined'" style="margin:0 18px 18px" class="text-sm text-subdued">{{ joinState }}</p>
      </template>
    </div>

    <!-- V20: per-slug spec columns. Events: Campaign / Eligibility /
         Ends UTC / Status (+ View campaign). Careers: Role / Location /
         Employment type / Posted. Community: Channel / Purpose / Status.
         Fields come from the published record's data map when staff
         publish them, else an honest dash. -->
    <div v-else-if="['demo-trading', 'download', 'community', 'buy-crypto', 'reserves', 'events', 'careers'].includes(slug)" class="vx-tablecard mt-5">
      <h3>{{ slug === 'community' ? t.community : slug === 'download' ? t.tradeOnTheGo : t[current.key] ?? current.slug }}</h3>
      <p v-if="slug === 'reserves'" style="margin:0 18px 12px" class="flex flex-wrap gap-3">
        <button type="button" class="vx-btn vx-btn-accent" @click="go('reserve-inclusion')">{{ t.reserveInclusion }}</button>
      </p>
      <div v-if="slug === 'events'" class="vx-filters">
        <label>{{ t.category }}<input v-model="category" :placeholder="t.category" /></label>
        <label>{{ t.search }}<input v-model="query" :placeholder="t.search" /></label>
      </div>
      <p v-if="slug === 'download'" style="margin:0 18px 12px" class="flex flex-wrap gap-3">
        <a class="vx-btn vx-btn-accent" href="#trade">{{ t.trade }}</a>
        <button type="button" class="vx-btn" @click="go('announcements')">{{ t.announcements }}</button>
      </p>
      <p v-if="slug === 'events'" style="margin:0 18px 12px" class="flex flex-wrap gap-3">
        <button type="button" class="vx-btn" @click="goCoverage('rewards')">{{ t.rewards }}</button>
      </p>
      <table v-if="slug === 'events'">
        <thead><tr><th>{{ t.events }}</th><th>Eligibility</th><th>Ends UTC</th><th>{{ t.status }}</th><th>{{ t.action }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b>{{ row.title ?? row.id ?? '—' }}</b><p v-if="row.body" class="text-subdued">{{ row.body }}</p></td>
            <td>{{ (row.data as Record<string, unknown> | undefined)?.eligibility ?? '—' }}</td>
            <td>{{ String((row.data as Record<string, unknown> | undefined)?.ends_at ?? (row.data as Record<string, unknown> | undefined)?.ends ?? '—').slice(0, 16) }}</td>
            <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
            <td><a class="vx-btn" :href="`#/event-detail/${row.id}`">{{ t.viewCampaign }}</a></td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="5"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
      <table v-else-if="slug === 'careers'">
        <thead><tr><th>Role</th><th>Location</th><th>Employment type</th><th>Posted</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b>{{ (row.data as Record<string, unknown> | undefined)?.role ?? row.title ?? row.id ?? '—' }}</b></td>
            <td>{{ (row.data as Record<string, unknown> | undefined)?.location ?? '—' }}</td>
            <td>{{ (row.data as Record<string, unknown> | undefined)?.employment_type ?? '—' }}</td>
            <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="4"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
      <table v-else-if="slug === 'community'">
        <thead><tr><th>Channel</th><th>Purpose</th><th>{{ t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b>{{ (row.data as Record<string, unknown> | undefined)?.channel ?? row.title ?? row.id ?? '—' }}</b></td>
            <td>{{ (row.data as Record<string, unknown> | undefined)?.purpose ?? row.body ?? '—' }}</td>
            <td><span class="vx-status warn">{{ row.status ?? '—' }}</span></td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="3"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
      <table v-else>
        <thead><tr><th>{{ t.asset }}</th><th>{{ t.status }}</th><th>{{ t.updated }}</th></tr></thead>
        <tbody>
          <tr v-for="(row, i) in visibleRows" :key="i">
            <td><b>{{ row.display ?? row.title ?? row.symbol ?? row.handle ?? row.asset_id ?? row.id ?? '—' }}</b>
              <p v-if="row.body" class="text-subdued">{{ row.body }}</p></td>
            <td><span class="vx-status warn">{{ row.status ?? row.deposit_status ?? row.network ?? '—' }}</span></td>
            <td>{{ String(row.updated_at ?? '—').slice(0, 10) }}</td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="3"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
    </div>

    <!-- V20 DCA page: markets-based table (spec columns Asset /
         Reference price / Local market status) from real markets. -->
    <div v-else-if="slug === 'dca'" class="vx-tablecard mt-5">
      <h3>{{ t.dca }}</h3>
      <p style="margin:0 18px 12px" class="flex flex-wrap gap-3">
        <button type="button" class="vx-btn vx-btn-accent" @click="goTrader('strategies')">{{ t.createDcaPlan }}</button>
        <button type="button" class="vx-btn" @click="goTrader('strategies')">{{ t.dcaPlans }}</button>
        <button type="button" class="vx-btn" @click="go('strategy-risk')">{{ t.readDcaGuide }}</button>
      </p>
      <table>
        <thead><tr><th>{{ t.asset }}</th><th>{{ t.referencePrice }}</th><th>{{ t.status }}</th></tr></thead>
        <tbody>
          <tr v-for="row in visibleRows" :key="String(row.symbol)">
            <td><b>{{ String(row.symbol ?? '').replace(/USDT$/, '/USDT') }}</b></td>
            <td>—</td>
            <td><span class="vx-status warn">{{ row.status }}</span></td>
          </tr>
          <tr v-if="visibleRows.length === 0"><td colspan="3"><div class="vx-directory-empty">{{ t.emptyPublished }}</div></td></tr>
        </tbody>
      </table>
    </div>

    <ul v-else-if="visibleRows.length" class="mt-4 grid gap-2 md:grid-cols-2">
      <li v-for="(row, i) in visibleRows" :key="i" class="rounded-[16px] border border-line bg-surface p-3 text-sm">
        <span class="font-semibold">
          {{ row.display ?? row.title ?? row.symbol ?? row.handle ?? row.asset_id ?? row.id ?? '—' }}
        </span>
        <span class="ms-2 text-subdued">
          {{ row.status ?? row.deposit_status ?? row.network ?? '' }}
        </span>
        <p v-if="row.body" class="mt-1 text-subdued">{{ row.body }}</p>
      </li>
    </ul>
    <p v-else-if="data && !isForm && slug !== 'markets' && !['demo-trading', 'download', 'community', 'buy-crypto', 'reserves', 'events', 'careers', 'terms', 'privacy', 'risk-disclosure', 'developer', 'event-detail', 'network-status', 'status', 'reserve-inclusion', 'referral', 'strategy-risk', 'trust-center'].includes(slug)" class="mt-4 text-sm text-subdued">{{ t.emptyPublished }}</p>

    <div v-if="isForm" class="vx-split2 mt-5">
    <form class="vx-formcard grid gap-3" @submit.prevent="submitForm">
      <h3>{{ t.enterDetails }}</h3>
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
          v-model="category"
          class="rounded-[11px] border border-line px-3 py-2"
          :placeholder="t.category"
        />
        <!-- V20: per-slug intake fields, composed into the intake
             subject/message on submit (no new endpoint). -->
        <template v-if="slug === 'affiliate'">
          <input v-model="affiliateName" required class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldName" />
          <input v-model="affiliateWebsite" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldWebsite" />
          <input v-model="affiliateAudience" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldAudience" />
        </template>
        <template v-if="slug === 'listing'">
          <input v-model="listingProject" required class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldProject" />
          <input v-model="listingSymbol" required class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldSymbol" />
          <input v-model="listingNetwork" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.network" />
          <input v-model="listingContract" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldContract" />
          <input v-model="listingWebsite" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldWebsite" />
          <textarea v-model="listingDescription" rows="3" class="rounded-[11px] border border-line px-3 py-2" :placeholder="t.fieldDescription" />
        </template>
        <input
          v-if="slug !== 'affiliate' && slug !== 'listing'"
          v-model="subject"
          :required="slug !== 'feedback'"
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
    <div class="vx-formcard">
      <h3>{{ t.beforeYouSubmit }}</h3>
      <p class="text-sm text-subdued">{{ t.foundationNotice }}</p>
      <p class="mt-2 text-sm text-subdued">{{ t.draftNotice }}</p>
      <p v-if="slug === 'feedback'" class="mt-3 flex flex-wrap gap-3">
        <button type="button" class="vx-btn" @click="go('help-public')">{{ t.helpCenter }}</button>
      </p>
      <p v-if="slug === 'support-inquiry'" class="mt-3 flex flex-wrap gap-3">
        <a class="vx-btn" href="#auth">{{ t.signInToViewTickets }}</a>
      </p>
    </div>
    </div>
  </section>
</template>
