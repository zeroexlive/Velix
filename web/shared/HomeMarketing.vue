<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from './api'
import tradeArt from './assets/trade.webp'
import walletArt from './assets/wallet.webp'
import securityArt from './assets/security.webp'
import identityArt from './assets/identity.webp'

// Home marketing sequence per home-full/mobile-home previews:
// announcements strip, markets, trust cards, community, access,
// FAQ, CTA and footer. Real published/local data only: prices,
// change and volume stay dash without local trades, FAQ/events/
// channels show honest empty states, no testimonials or user counts.
const props = defineProps<{ t: Record<string, string>; locale: string }>()

const announcements = ref<Record<string, unknown>[]>([])
const markets = ref<Record<string, unknown>[]>([])
const faq = ref<Record<string, unknown>[]>([])
const events = ref<Record<string, unknown>[]>([])
const channels = ref<Record<string, unknown>[]>([])

async function load() {
  const get = async (path: string, key: string) => {
    try {
      const res = await api<Record<string, unknown>>(path)
      return Array.isArray(res[key]) ? (res[key] as Record<string, unknown>[]) : []
    } catch { return [] }
  }
  announcements.value = await get(`/api/v1/public/announcements?locale=${props.locale}`, 'announcements')
  markets.value = await get('/api/v1/public/markets', 'markets')
  faq.value = await get(`/api/v1/public/faq?locale=${props.locale}`, 'faq')
  events.value = await get('/api/v1/public/events', 'events')
  channels.value = await get('/api/v1/public/community', 'channels')
}
onMounted(load)

const footerCols: { title: string; links: [string, string][] }[] = [
  { title: 'company', links: [['about', 'about'], ['announcements', 'announcements'], ['careers', 'careers'], ['terms', 'legal'], ['privacy', 'legal'], ['risk-disclosure', 'legal']] },
  { title: 'products', links: [['buy-crypto', 'buyCrypto'], ['markets', 'markets'], ['demo-trading', 'demoTrading'], ['copy-trading', 'copyTrading'], ['dca', 'dca'], ['referral', 'referral']] },
  { title: 'services', links: [['download', 'downloadApp'], ['fees', 'fees'], ['affiliate', 'affiliate'], ['developer', 'developer'], ['listing', 'listing']] },
  { title: 'events', links: [['events', 'events'], ['community', 'community']] },
  { title: 'trustSupport', links: [['help-public', 'helpCenter'], ['faq', 'faq'], ['support-inquiry', 'inquiry'], ['feedback', 'feedback'], ['official-verify', 'officialVerify'], ['network-status', 'networkStatus'], ['status', 'systemStatus'], ['trust-center', 'trustCenter'], ['reserves', 'reserves']] },
]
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
      <div class="vx-faq">
        <details v-for="(row, i) in faq" :key="i">
          <summary>{{ row.title ?? row.id }}</summary>
          <p>{{ row.body ?? '' }}</p>
        </details>
        <p v-if="faq.length === 0" class="text-subdued">{{ props.t.emptyPublished }}</p>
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
        <nav v-for="col in footerCols" :key="col.title" :aria-label="props.t[col.title]">
          <h4>{{ props.t[col.title] }}</h4>
          <a v-for="[slug, key] in col.links" :key="slug" :href="`#/${slug}`">
            {{ props.t[key] ?? slug }}{{ key === 'legal' ? ` (${slug})` : '' }}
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
