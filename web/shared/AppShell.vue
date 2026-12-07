<script setup lang="ts">
import { computed, ref, watchEffect } from 'vue'
import { LOCALES, lookupLocale } from './i18n/registry'
import messages from './i18n/messages.json'
import logoUrl from './assets/velix-logo.svg'
import tradeArt from './assets/trade.webp'
import AuthPanel from './AuthPanel.vue'
import TraderPanel from './TraderPanel.vue'
import FinancePanel from './FinancePanel.vue'
import AdminPanel from './AdminPanel.vue'
import SupportPanel from './SupportPanel.vue'
import CoveragePanel from './CoveragePanel.vue'
import ReferralPanel from './ReferralPanel.vue'
import PublicPanel from './PublicPanel.vue'
import DemoPanel from './DemoPanel.vue'

// Shell: navigation chrome, locale/RTL switching, auth, trader spot +
// withdrawal panels and the admin finance panel, wired to real APIs.
// Markets/withdrawals are disabled by
// default; no fake balances/prices/liquidity are ever shown.
const props = defineProps<{ workspace: 'trader' | 'admin' | 'support' }>()

const stored =
  new URLSearchParams(location.search).get('locale') ??
  (typeof localStorage !== 'undefined' ? localStorage.getItem('velix-locale') : null)
const localeId = ref(lookupLocale(stored).id)
const locale = computed(() => lookupLocale(localeId.value))
const t = computed<Record<string, string>>(
  () => (messages as Record<string, Record<string, string>>)[localeId.value] ?? messages.en,
)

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
  <div class="mx-auto flex min-h-screen max-w-6xl flex-col px-5">
    <header class="flex flex-wrap items-center gap-4 border-b border-line py-4">
      <img :src="logoUrl" alt="Velix" class="h-9 w-auto" />
      <span class="rounded-full border border-line bg-white px-3 py-1 text-sm text-subdued">
        {{ props.workspace }}
      </span>
      <nav class="ms-auto flex items-center gap-4 text-sm" :aria-label="t.markets">
        <span>{{ t.markets }}</span>
        <span>{{ t.trade }}</span>
        <span>{{ t.support }}</span>
        <label class="flex items-center gap-2">
          <span>{{ t.language }}</span>
          <select
            v-model="localeId"
            class="rounded-[11px] border border-line bg-white px-2 py-1"
            :aria-label="t.language"
          >
            <option v-for="l in LOCALES" :key="l.id" :value="l.id">{{ l.nativeName }}</option>
          </select>
        </label>
      </nav>
    </header>

    <main class="grid flex-1 items-center gap-8 py-10 md:grid-cols-2">
      <section>
        <h1 class="text-4xl font-extrabold tracking-tight md:text-6xl">Velix</h1>
        <p class="mt-4 max-w-md text-base text-subdued">{{ t.foundationNotice }}</p>
        <p class="mt-3 text-sm text-subdued">{{ t.riskWarning }}</p>
        <p class="mt-6 inline-block rounded-full bg-accent px-4 py-2 text-sm font-semibold">
          {{ t.noResults }}
        </p>
      </section>
      <div class="space-y-6">
        <AuthPanel :workspace="props.workspace" :t="t" :locale="localeId" />
        <img
          :src="tradeArt"
          alt=""
          class="w-full rounded-[32px] border border-line bg-white object-cover"
        />
      </div>
    </main>
    <PublicPanel v-if="props.workspace === 'trader'" :t="t" :locale="localeId" />
    <DemoPanel v-if="props.workspace === 'trader'" :t="t" />
    <TraderPanel v-if="props.workspace === 'trader'" :t="t" />
    <CoveragePanel v-if="props.workspace === 'trader'" :t="t" workspace="trader" />
    <ReferralPanel v-if="props.workspace === 'trader'" :t="t" workspace="trader" />
    <template v-if="props.workspace === 'admin'">
      <AdminPanel :t="t" class="mb-6" />
      <FinancePanel :t="t" class="mb-6" />
      <CoveragePanel :t="t" workspace="admin" />
      <ReferralPanel :t="t" workspace="admin" />
    </template>
    <SupportPanel v-if="props.workspace === 'support'" :t="t" class="mb-6" />
    <CoveragePanel v-if="props.workspace === 'support'" :t="t" workspace="support" />
    <ReferralPanel v-if="props.workspace === 'support'" :t="t" workspace="support" />
  </div>
</template>
