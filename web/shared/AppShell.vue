<script setup lang="ts">
import { computed, ref, watchEffect } from 'vue'
import { LOCALES, lookupLocale } from './i18n/registry'
import messages from './i18n/messages.json'
import logoUrl from './assets/velix-logo.svg'
import tradeArt from './assets/trade.webp'
import tradeSmall from './assets/trade-small.webp'
import identityArt from './assets/identity.webp'
import identitySmall from './assets/identity-small.webp'
import securitySmall from './assets/security-small.webp'
import walletSmall from './assets/wallet-small.webp'
import walletArt from './assets/wallet.webp'
import securityArt from './assets/security.webp'
import AuthPanel from './AuthPanel.vue'
import TraderPanel from './TraderPanel.vue'
import FinancePanel from './FinancePanel.vue'
import AdminPanel from './AdminPanel.vue'
import SupportPanel from './SupportPanel.vue'
import CoveragePanel from './CoveragePanel.vue'
import ReferralPanel from './ReferralPanel.vue'
import PublicPanel from './PublicPanel.vue'
import DemoPanel from './DemoPanel.vue'
import UserDashboard from './UserDashboard.vue'
import NavIcon from './NavIcon.vue'
import ActionPanel from './ActionPanel.vue'
import HomeMarketing from './HomeMarketing.vue'

// Shell layout per pack previews: customer = editorial top nav + hero
// (home.webp) + shortcut cards + auth split (login.webp, identity art);
// staff = console rail + top bar (admin-overview/cs-overview.webp).
// Brand art is the exact supplied WebP (SHA-verified, asset inventory).
// Markets/withdrawals disabled by default; no fake data is ever shown.
const props = defineProps<{ workspace: 'trader' | 'admin' | 'support' }>()

const stored =
  new URLSearchParams(location.search).get('locale') ??
  (typeof localStorage !== 'undefined' ? localStorage.getItem('velix-locale') : null)
const localeId = ref(lookupLocale(stored).id)
const locale = computed(() => lookupLocale(localeId.value))
const t = computed<Record<string, string>>(
  () => (messages as Record<string, Record<string, string>>)[localeId.value] ?? messages.en,
)

// Dark theme: pack editorial dark tokens (style.css html[data-theme]).
// Default light editorial; ?theme=dark|light overrides, choice persists.
const storedTheme =
  new URLSearchParams(location.search).get('theme') ??
  (typeof localStorage !== 'undefined' ? localStorage.getItem('velix-theme') : null)
const theme = ref<'light' | 'dark'>(storedTheme === 'dark' ? 'dark' : 'light')
const menuOpen = ref(new URLSearchParams(location.search).get('menu') === '1')
watchEffect(() => {
  document.documentElement.dataset.theme = theme.value
  try {
    localStorage.setItem('velix-theme', theme.value)
  } catch {
    /* anonymous preference only; failure is non-fatal */
  }
})

watchEffect(() => {
  document.documentElement.lang = locale.value.id
  document.documentElement.dir = locale.value.direction
  try {
    localStorage.setItem('velix-locale', locale.value.id)
  } catch {
    /* anonymous preference only; failure is non-fatal */
  }
})
</script>

<template>
  <!-- Customer surface -->
  <div v-if="props.workspace === 'trader'">
    <header class="vx-nav">
      <a class="vx-logo" href="#top"><img :src="logoUrl" alt="Velix" /></a>
      <nav class="vx-links" :aria-label="t.markets">
        <a href="#public"><NavIcon name="buyCrypto" />{{ t.buyCrypto }}</a>
        <a href="#public"><NavIcon name="markets" />{{ t.markets }}</a>
        <a href="#trade"><NavIcon name="trade" />{{ t.trade }}</a>
        <a href="#trade"><NavIcon name="strategies" />{{ t.strategies }}</a>
        <a href="#public"><NavIcon name="events" />{{ t.events }}</a>
        <a href="#referral"><NavIcon name="referral" />{{ t.referral }}</a>
        <a href="#dashboard"><NavIcon name="userDashboard" />{{ t.userDashboard }}</a>
      </nav>
      <div class="vx-nav-right">
        <span class="vx-sandbox"><i></i>{{ t.sandboxPreview }}</span>
        <label class="flex items-center gap-2 text-sm">
          <span class="sr-only">{{ t.language }}</span>
          <select v-model="localeId" :aria-label="t.language">
            <option v-for="l in LOCALES" :key="l.id" :value="l.id">{{ l.nativeName }}</option>
          </select>
        </label>
        <button
          type="button" class="vx-theme-toggle"
          :aria-label="theme === 'dark' ? t.lightTheme : t.darkTheme"
          :title="theme === 'dark' ? t.lightTheme : t.darkTheme"
          @click="theme = theme === 'dark' ? 'light' : 'dark'"
        ><NavIcon :name="theme === 'dark' ? 'sun' : 'moon'" /></button>
        <a href="#auth" class="vx-signin text-sm font-semibold"><NavIcon name="signIn" />{{ t.signIn }}</a>
        <a href="#auth" class="vx-btn vx-btn-dark">{{ t.signUp }}</a>
        <button
          type="button" class="vx-hamburger" :aria-label="t.menu"
          :aria-expanded="menuOpen" @click="menuOpen = !menuOpen"
        ><NavIcon name="menu" /></button>
      </div>
    </header>
    <nav v-if="menuOpen" class="vx-mobile-menu" :aria-label="t.menu">
      <a href="#public" @click="menuOpen = false"><NavIcon name="buyCrypto" />{{ t.buyCrypto }}</a>
      <a href="#public" @click="menuOpen = false"><NavIcon name="markets" />{{ t.markets }}</a>
      <a href="#trade" @click="menuOpen = false"><NavIcon name="trade" />{{ t.trade }}</a>
      <a href="#trade" @click="menuOpen = false"><NavIcon name="strategies" />{{ t.strategies }}</a>
      <a href="#public" @click="menuOpen = false"><NavIcon name="events" />{{ t.events }}</a>
      <a href="#referral" @click="menuOpen = false"><NavIcon name="referral" />{{ t.referral }}</a>
      <a href="#auth" @click="menuOpen = false"><NavIcon name="signIn" />{{ t.signIn }}</a>
    </nav>

    <main id="top" class="vx-content">
      <section class="vx-hero" :aria-label="t.heroKicker">
        <div class="vx-hero-copy">
          <span class="vx-eyebrow">{{ t.heroKicker }}</span>
          <h1>{{ t.heroTitleA }} <em>{{ t.heroTitleB }}</em></h1>
          <p>{{ t.heroSub }}</p>
          <div class="flex flex-wrap gap-3">
            <a href="#auth" class="vx-btn vx-btn-accent">{{ t.createAccount }}</a>
            <a href="#public" class="vx-btn">{{ t.exploreMarkets }}</a>
          </div>
          <div class="vx-hero-foot"><span></span>{{ t.foundationNotice }}</div>
        </div>
        <div class="vx-hero-art">
          <img :src="tradeArt" alt="" />
          <span class="vx-art-tag">VELIX / 01</span>
        </div>
      </section>

      <div class="vx-shortcuts">
        <a class="vx-shortcut" href="#trade">
          <span><b>{{ t.trade }}</b><small>{{ t.spotTitle }}</small></span>
          <img :src="tradeSmall" alt="" />
        </a>
        <a class="vx-shortcut" href="#trade">
          <span><b>{{ t.copyTrading }}</b><small>{{ t.strategyRisk }}</small></span>
          <img :src="securitySmall" alt="" />
        </a>
        <a class="vx-shortcut" href="#trade">
          <span><b>{{ t.dca }}</b><small>{{ t.dcaPlans }}</small></span>
          <img :src="walletSmall" alt="" />
        </a>
        <a class="vx-shortcut" href="#referral">
          <span><b>{{ t.referral }}</b><small>{{ t.affiliate }}</small></span>
          <img :src="identitySmall" alt="" />
        </a>
      </div>
      <p class="mb-6 text-sm text-subdued">{{ t.riskWarning }}</p>
      <HomeMarketing :t="t" :locale="localeId" />

      <div id="auth" class="vx-authwrap">
        <div class="vx-authart">
          <img :src="identityArt" alt="" />
          <div class="vx-caption">
            <h2>{{ t.makeItYours }}</h2>
            <p class="text-sm">{{ t.foundationNotice }}</p>
          </div>
        </div>
        <div class="vx-authform">
          <AuthPanel :workspace="props.workspace" :t="t" :locale="localeId" />
        </div>
      </div>

      <div class="vx-shortcuts" style="grid-template-columns: repeat(2, 1fr)">
        <a class="vx-shortcut" href="#trade">
          <span><b>{{ t.wallet }}</b><small>{{ t.balances }}</small></span>
          <img :src="walletArt" alt="" style="width: 160px; height: 90px" />
        </a>
        <a class="vx-shortcut" href="#auth">
          <span><b>{{ t.securityCenter }}</b><small>{{ t.mfaRequired }}</small></span>
          <img :src="securityArt" alt="" style="width: 160px; height: 90px" />
        </a>
      </div>
      <div id="public"><PublicPanel :t="t" :locale="localeId" /></div>
      <DemoPanel :t="t" />
      <div id="dashboard"><UserDashboard :t="t" /></div>
      <div id="trade"><TraderPanel :t="t" /></div>
      <CoveragePanel :t="t" workspace="trader" />
      <div id="referral"><ReferralPanel :t="t" workspace="trader" /></div>
      <ActionPanel :t="t" workspace="trader" />
    </main>
  </div>

  <!-- Staff console (admin / support) -->
  <div v-else class="vx-console">
    <aside class="vx-rail">
      <div class="vx-rail-brand">
        <img :src="logoUrl" alt="" />
        <span>Velix {{ props.workspace }}<small>Design handoff · sandbox</small></span>
      </div>
      <nav :aria-label="props.workspace">
        <h5>{{ props.workspace === 'admin' ? t.operationsOverview : t.support }}</h5>
        <a href="#console-main" class="active">
          <NavIcon :name="props.workspace === 'admin' ? 'adminTitle' : 'ticketQueue'" />
          {{ props.workspace === 'admin' ? t.adminTitle : t.ticketQueue }}
        </a>
        <a href="#coverage"><NavIcon name="coverage" />{{ t.coverage }}</a>
        <a href="#growth"><NavIcon :name="props.workspace === 'admin' ? 'growth' : 'referral'" />{{ props.workspace === 'admin' ? t.growth : t.referral }}</a>
        <a v-if="props.workspace === 'admin'" href="#finance"><NavIcon name="financeTitle" />{{ t.financeTitle }}</a>
      </nav>
      <div class="vx-rail-foot">{{ t.foundationNotice }}</div>
    </aside>
    <div>
      <div class="vx-console-top">
        <span class="text-sm text-subdued">
          {{ props.workspace === 'admin' ? 'Admin / Operations' : 'CS / Workspace' }}
        </span>
        <span class="ms-auto vx-demo-badge">DEMO / NO LIVE FUNDS</span>
        <button
          type="button" class="vx-theme-toggle"
          :aria-label="theme === 'dark' ? t.lightTheme : t.darkTheme"
          :title="theme === 'dark' ? t.lightTheme : t.darkTheme"
          @click="theme = theme === 'dark' ? 'light' : 'dark'"
        ><NavIcon :name="theme === 'dark' ? 'sun' : 'moon'" /></button>
        <label class="flex items-center gap-2 text-sm">
          <span class="sr-only">{{ t.language }}</span>
          <select v-model="localeId" :aria-label="t.language">
            <option v-for="l in LOCALES" :key="l.id" :value="l.id">{{ l.nativeName }}</option>
          </select>
        </label>
      </div>
      <main id="console-main" class="vx-console-main">
        <span class="vx-eyebrow">
          {{ props.workspace === 'admin' ? 'Admin / Operations' : 'CS / Workspace' }}
        </span>
        <h1>{{ props.workspace === 'admin' ? t.operationsOverview : t.support }}</h1>
        <p class="mb-6 text-sm text-subdued">{{ t.riskWarning }}</p>
        <AuthPanel :workspace="props.workspace" :t="t" :locale="localeId" />
        <template v-if="props.workspace === 'admin'">
          <AdminPanel :t="t" class="mb-6 mt-6" />
          <div id="finance"><FinancePanel :t="t" class="mb-6" /></div>
        </template>
        <SupportPanel v-else :t="t" class="mb-6 mt-6" />
        <div id="coverage"><CoveragePanel :t="t" :workspace="props.workspace" /></div>
        <div id="growth"><ReferralPanel :t="t" :workspace="props.workspace" /></div>
        <ActionPanel :t="t" :workspace="props.workspace" />
      </main>
    </div>
  </div>
</template>
