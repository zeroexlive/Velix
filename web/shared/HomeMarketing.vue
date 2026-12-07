<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from './api'
import tradeArt from './assets/trade.webp'
import walletArt from './assets/wallet.webp'
import securityArt from './assets/security.webp'
import identityArt from './assets/identity.webp'
import { FOOTER_GROUPS } from './publicNav'

// Home marketing sequence per PUBLIC-SITE-V10.md: announcement strip,
// markets (V10 tabs), trust cards, community, app, FAQ, CTA, footer.
// Real published/local data only: prices, change and volume stay dash
// without local trades, FAQ/events/channels show honest empty states,
// no testimonials, user counts, audit badges or reserve claims.
// Homepage data comes from GET /api/v1/public/home (one aggregate) plus
// the markets tab endpoint; the seeded FAQ is the pack's static English
// copy, flagged as such, never presented as CMS content.
const props = defineProps<{ t: Record<string, string>; locale: string }>()

const announcements = ref<Record<string, unknown>[]>([])
const markets = ref<Record<string, unknown>[]>([])
const faq = ref<Record<string, unknown>[]>([])
const seededFaq = ref<Record<string, unknown>[]>([])
const events = ref<Record<string, unknown>[]>([])
const channels = ref<Record<string, unknown>[]>([])
const marketTab = ref('hot')
const rankingNote = ref('')
const marketError = ref('')

const TABS = ['hot', 'new', 'gainers', 'losers', 'volume'] as const

async function loadHome() {
  try {
    const res = await api<Record<string, unknown>>(`/api/v1/public/home?locale=${props.locale}`)
    announcements.value = Array.isArray(res.announcements) ? (res.announcements as Record<string, unknown>[]) : []
    markets.value = Array.isArray(res.markets) ? (res.markets as Record<string, unknown>[]) : []
    seededFaq.value = Array.isArray(res.seeded_faq) ? (res.seeded_faq as Record<string, unknown>[]) : []
    events.value = Array.isArray(res.events) ? (res.events as Record<string, unknown>[]) : []
    channels.value = Array.isArray(res.channels) ? (res.channels as Record<string, unknown>[]) : []
  } catch {
    announcements.value = []
    markets.value = []
    seededFaq.value = []
    events.value = []
    channels.value = []
  }
  try {
    const res = await api<Record<string, unknown>>(`/api/v1/public/faq?locale=${props.locale}`)
    faq.value = Array.isArray(res.faq) ? (res.faq as Record<string, unknown>[]) : []
  } catch {
    faq.value = []
  }
}

async function loadTab(tab: string) {
  marketTab.value = tab
  marketError.value = ''
  try {
    const res = await api<Record<string, unknown>>(`/api/v1/public/markets?tab=${tab}`)
    rankingNote.value = String(res.ranking ?? '')
    markets.value = Array.isArray(res.tab_rows) ? (res.tab_rows as Record<string, unknown>[]) : []
  } catch {
    marketError.value = props.t.emptyPublished ?? ''
  }
}

onMounted(async () => {
  await loadHome()
  await loadTab('hot')
})
</script>

<template>
  <div data-testid="home-marketing">
    <div class="vx-announce-strip">
      <b>{{ props.t.announcements }}</b>
      <span>{{ announcements[0]?.title ?? announcements[0]?.slug ?? props.t.emptyPublished }}</span>
      <a href="#/announcements">{{ props.t.allAnnouncements }} ↗</a>
    </div>

    <section class="vx-home-section" aria-label="markets">
      <span class="vx-eyebrow">01 / {{ props.t.markets }}</span>
      <h2>{{ props.t.homeMarketsTitle }}</h2>
      <p>{{ props.t.referenceOnly }} · {{ props.t.foundationNotice }}</p>
      <div class="vx-subtabs" role="tablist" aria-label="markets">
        <button
          v-for="tab in TABS"
          :key="tab"
          type="button"
          role="tab"
          :aria-selected="marketTab === tab"
          :class="{ active: marketTab === tab }"
          @click="loadTab(tab)"
        >{{ props.t['marketTab' + tab[0]!.toUpperCase() + tab.slice(1)] ?? tab }}</button>
      </div>
      <p class="text-sm text-subdued">{{ rankingNote || props.t.marketsRankingNote }}</p>
      <p v-if="marketError" class="text-sm text-red-700" role="alert">{{ marketError }}</p>
      <div class="vx-tablecard">
        <table>
          <thead><tr>
            <th>{{ props.t.pair }}</th><th>{{ props.t.localLastTrade }}</th>
            <th>{{ props.t.change24h }}</th><th>{{ props.t.volume }} (USDT)</th>
            <th>{{ props.t.status }}</th><th>{{ props.t.action }}</th>
          </tr></thead>
          <tbody>
            <tr v-for="m in markets" :key="String(m.symbol)">
              <td><b>{{ String(m.symbol ?? '').replace(/USDT$/, '/USDT') }}</b></td>
              <td>—</td><td>—</td><td>—</td>
              <td><span class="vx-status warn">{{ m.status }}</span></td>
              <td><a class="vx-btn" href="#trade">{{ props.t.trade }}</a></td>
            </tr>
            <tr v-if="markets.length === 0"><td colspan="6" class="text-subdued">{{ props.t.emptyPublished }}</td></tr>
          </tbody>
        </table>
        <p class="text-sm text-subdued">{{ props.t.sparklineUnavailable }}</p>
      </div>
      <a class="vx-btn" href="#/markets">{{ props.t.viewAll }} · {{ props.t.markets }} ↗</a>
    </section>

    <section class="vx-home-section" aria-label="trust">
      <span class="vx-eyebrow">02 / {{ props.t.trustCenter }}</span>
      <h2>{{ props.t.homeTrustTitle }}</h2>
      <p>{{ props.t.foundationNotice }}</p>
      <div class="vx-cardgrid3">
        <article class="vx-homecard">
          <img :src="tradeArt" alt="" />
          <h3>{{ props.t.independentExecution }}</h3>
          <p>{{ props.t.spotTitle }} · {{ props.t.foundationNotice }}</p>
          <a class="vx-btn" href="#/markets">{{ props.t.learnMore }} ↗</a>
        </article>
        <article class="vx-homecard">
          <img :src="walletArt" alt="" />
          <h3>{{ props.t.knowCosts }}</h3>
          <p>{{ props.t.fees }} · {{ props.t.foundationNotice }}</p>
          <a class="vx-btn" href="#/fees">{{ props.t.learnMore }} ↗</a>
        </article>
        <article class="vx-homecard">
          <img :src="securityArt" alt="" />
          <h3>{{ props.t.custodyTransparency }}</h3>
          <p>{{ props.t.reserves }} · {{ props.t.gatesBlocked }}</p>
          <a class="vx-btn" href="#/trust-center">{{ props.t.learnMore }} ↗</a>
        </article>
      </div>
      <a class="vx-btn" href="#/trust-center">{{ props.t.trustCenter }} ↗</a>
    </section>

    <section class="vx-home-section" aria-label="community">
      <span class="vx-eyebrow">03 / {{ props.t.community }}</span>
      <h2>{{ props.t.homeCommunityTitle }}</h2>
      <div class="vx-splitcard">
        <img :src="identityArt" alt="" />
        <div>
          <h3>{{ props.t.updatesEvents }}</h3>
          <p v-if="events.length || channels.length">
            {{ [...events, ...channels].map((r) => r.title ?? r.display ?? r.id).join(' · ') }}
          </p>
          <p v-else>{{ props.t.emptyPublished }}</p>
          <div class="flex flex-wrap gap-3">
            <a class="vx-btn" href="#/events">{{ props.t.events }} ↗</a>
            <a class="vx-btn" href="#/community">{{ props.t.community }} ↗</a>
          </div>
        </div>
      </div>
    </section>

    <section class="vx-splitcard" aria-label="access">
      <img :src="walletArt" alt="" />
      <div>
        <span class="vx-eyebrow">04 / {{ props.t.downloadApp }}</span>
        <h2>{{ props.t.homeAccessTitle }}</h2>
        <p>{{ props.t.emptyPublished }} · {{ props.t.foundationNotice }}</p>
        <a class="vx-btn vx-btn-accent" href="#/download">{{ props.t.appAvailability }} ↗</a>
      </div>
    </section>

    <section class="vx-home-section" aria-label="faq">
      <span class="vx-eyebrow">05 / {{ props.t.helpCenter }}</span>
      <h2>{{ props.t.homeFaqTitle }}</h2>
      <p class="text-sm text-subdued">{{ props.t.homeFaqSeedNote }}</p>
      <div class="vx-faq">
        <details v-for="(row, i) in (faq.length ? faq : seededFaq)" :key="i">
          <summary>{{ row.title ?? row.question ?? row.id }}</summary>
          <p>{{ row.body ?? row.answer ?? '' }}</p>
        </details>
        <p v-if="faq.length === 0 && seededFaq.length === 0" class="text-subdued">{{ props.t.emptyPublished }}</p>
      </div>
      <a class="vx-btn" href="#/help-public">{{ props.t.viewAll }} · {{ props.t.helpCenter }} ↗</a>
    </section>

    <section class="vx-homecta">
      <h2>{{ props.t.homeCtaTitle }}</h2>
      <p>{{ props.t.foundationNotice }}</p>
      <div class="flex flex-wrap justify-center gap-3">
        <a href="#auth" class="vx-btn vx-btn-accent">{{ props.t.createAccount }}</a>
        <a href="#/markets" class="vx-btn">{{ props.t.exploreMarkets }}</a>
      </div>
    </section>

    <footer class="vx-footer">
      <div class="vx-footer-grid">
        <nav v-for="group in FOOTER_GROUPS" :key="group.titleKey" :aria-label="props.t[group.titleKey]">
          <h4>{{ props.t[group.titleKey] }}</h4>
          <a v-for="link in group.links" :key="link.route" :href="link.href">
            {{ props.t[link.key] ?? link.route }}{{ link.key === 'legal' ? ` (${link.route.replace(/^\//, '')})` : '' }}
          </a>
        </nav>
        <div>
          <h4>{{ props.t.tradeOnTerms }}</h4>
          <p>Velix · {{ props.t.spotOnly }}</p>
          <a href="#auth" class="vx-btn vx-btn-accent">{{ props.t.createAccount }}</a>
          <p><a href="#/download">{{ props.t.appAvailability }}</a></p>
        </div>
      </div>
      <div class="vx-footer-base">
        <b>velix.</b>
        <span>{{ props.t.sandboxPreview }} · {{ props.t.noLiveFunds }} · {{ props.t.gatesBlocked }}</span>
        <a href="#/community">{{ props.t.community }}</a>
        <a href="#/privacy">{{ props.t.legal }} (privacy)</a>
      </div>
    </footer>
  </div>
</template>
