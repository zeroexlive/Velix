<script setup lang="ts">
import { computed, onMounted, ref, watchEffect } from 'vue'
import { LOCALES, lookupLocale } from './i18n/registry'
import messages from './i18n/messages.json'
import logoUrl from './assets/velix-logo.svg'
import tradeArt from './assets/trade.svg'
import tradeSmall from './assets/trade.svg'
import identityArt from './assets/identity.svg'
import identitySmall from './assets/identity.svg'
import securitySmall from './assets/security.svg'
import walletSmall from './assets/wallet.svg'
import walletArt from './assets/wallet.svg'
import securityArt from './assets/security.svg'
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
import { NAV_MENU, NAV_PRIMARY, HERO_CTAS, PRODUCT_SHORTCUTS } from './publicNav'
import { api } from './api'

// Shell layout per pack previews: customer = editorial top nav + hero
// (home.webp) + shortcut cards + auth split (login.webp, identity art);
// staff = console rail + top bar (admin-overview/cs-overview.webp).
// Brand art is original Velix SVG illustration (V15), tracked in
// web/shared/assets/*.svg; the pack's untracked .webp renders are gone.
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

// V10: referral shortcut/nav is gated by program config. The public fees
// endpoint reports referral_commission.enabled (default off); until the
// fetch confirms it is enabled, the referral shortcut stays hidden.
// The referral panel itself remains reachable by its own anchor.
const referralEnabled = ref(false)
async function loadReferralConfig() {
  try {
    const res = await api<{ referral_commission?: { enabled?: boolean } }>('/api/v1/public/fees')
    referralEnabled.value = res.referral_commission?.enabled === true
  } catch {
    referralEnabled.value = false
  }
}
// V23: the trader header showed a static "Sign in" link even with a
// live session. Derive the header state from the real session endpoint
// (GET /api/v1/auth/me): signed-in identity + sign-out when a session
// exists, "Sign in" only when anonymous. Re-checked on mount, on
// hash navigation and on window focus so a sign-in/out in the auth
// form below is reflected without a page reload.
const me = ref<{ uid: string; email: string } | null>(null)
async function loadMe() {
  if (props.workspace !== 'trader') return
  try {
    const res = await api<{ account: { uid: string; email: string } }>('/api/v1/auth/me')
    me.value = res.account
  } catch {
    me.value = null
  }
}
async function signOut() {
  try {
    await api('/api/v1/auth/logout', { method: 'POST', body: '{}' })
  } catch {
    // Already anonymous; the header still returns to signed-out state.
  }
  me.value = null
}
onMounted(() => {
  loadMe()
  window.addEventListener('hashchange', loadMe)
  window.addEventListener('focus', loadMe)
})
const visibleShortcuts = computed(() =>
  PRODUCT_SHORTCUTS.filter((s) => s.key !== 'referral' || referralEnabled.value),
)
const visibleNavMenu = computed(() =>
  NAV_MENU.map((g) => ({
    ...g,
    links: g.links.filter((l) => l.key !== 'referral' || referralEnabled.value),
  })).filter((g) => g.links.length > 0),
)
onMounted(loadReferralConfig)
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
        <a v-for="link in NAV_PRIMARY" :key="link.route" :href="link.href">
          <NavIcon :name="link.key" />{{ t[link.key] ?? link.route }}
        </a>
        <!-- V10 grouped menus: native <details> is keyboard accessible;
             each link resolves to a real shell section, never '#'. -->
        <details
          v-for="group in visibleNavMenu.slice(2)"
          :key="group.titleKey"
          class="vx-nav-menu"
        >
          <summary>{{ t[group.titleKey + 'Menu'] ?? t[group.titleKey] ?? group.titleKey }}</summary>
          <div class="vx-nav-menu-items">
            <a v-for="link in group.links" :key="link.route" :href="link.href">
              {{ t[link.key] ?? link.route }}<small>{{ link.route }}</small>
            </a>
          </div>
        </details>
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
        <template v-if="me">
          <a href="#dashboard" class="vx-signin text-sm font-semibold" :title="me.email"><NavIcon name="signIn" />{{ me.email || me.uid }}</a>
          <button type="button" class="vx-btn vx-btn-dark" @click="signOut">{{ t.signOut }}</button>
        </template>
        <template v-else>
          <a href="#auth" class="vx-signin text-sm font-semibold"><NavIcon name="signIn" />{{ t.signIn }}</a>
          <a href="#auth" class="vx-btn vx-btn-dark">{{ t.signUp }}</a>
        </template>
        <button
          type="button" class="vx-hamburger" :aria-label="t.menu"
          :aria-expanded="menuOpen" @click="menuOpen = !menuOpen"
        ><NavIcon name="menu" /></button>
      </div>
    </header>
    <nav v-if="menuOpen" class="vx-mobile-menu" :aria-label="t.menu">
      <template v-for="group in visibleNavMenu" :key="group.titleKey">
        <span class="vx-mobile-menu-group">{{ t[group.titleKey + 'Menu'] ?? t[group.titleKey] ?? group.titleKey }}</span>
        <a
          v-for="link in group.links"
          :key="link.route"
          :href="link.href"
          @click="menuOpen = false"
        ><NavIcon :name="link.key" />{{ t[link.key] ?? link.route }}</a>
      </template>
      <a v-if="me" href="#dashboard" @click="menuOpen = false"><NavIcon name="signIn" />{{ me.email || me.uid }}</a>
      <a v-if="me" href="#auth" @click="menuOpen = false; signOut()"><NavIcon name="signIn" />{{ t.signOut }}</a>
      <a v-else href="#auth" @click="menuOpen = false"><NavIcon name="signIn" />{{ t.signIn }}</a>
    </nav>

    <main id="top" class="vx-content">
      <section class="vx-hero" :aria-label="t.heroKicker">
        <div class="vx-hero-copy">
          <span class="vx-eyebrow">{{ t.heroKicker }}</span>
          <h1>{{ t.heroTitleA }} <em>{{ t.heroTitleB }}</em></h1>
          <p>{{ t.heroSub }}</p>
          <div class="flex flex-wrap gap-3">
            <!-- V10 hero CTAs: Create account -> /register (shell auth
                 section), Explore markets -> /markets (public panel). -->
            <a :href="HERO_CTAS.createAccount.href" class="vx-btn vx-btn-accent">{{ t.createAccount }}</a>
            <a :href="HERO_CTAS.exploreMarkets.href" class="vx-btn">{{ t.exploreMarkets }}</a>
          </div>
          <div class="vx-hero-foot"><span></span>{{ t.foundationNotice }}</div>
        </div>
        <div class="vx-hero-art">
          <img :src="tradeArt" alt="" />
          <span class="vx-art-tag">VELIX / 01</span>
        </div>
      </section>

      <div class="vx-shortcuts">
        <!-- V10 product shortcuts from the nav registry. Referral is
             gated by program config (hidden while commission is off). -->
        <a
          v-for="link in visibleShortcuts"
          :key="link.route"
          class="vx-shortcut"
          :href="link.href"
        >
          <span><b>{{ t[link.key] ?? link.route }}</b><small>{{ link.route }}</small></span>
          <img
            :src="link.key === 'copyTrading' ? securitySmall : link.key === 'dca' ? walletSmall : link.key === 'referral' ? identitySmall : tradeSmall"
            alt=""
          />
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
