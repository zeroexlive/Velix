<script setup lang="ts">
import NavIcon from './NavIcon.vue'
import { computed, onMounted, ref } from 'vue'
import { api } from './api'
import avatar01 from './assets/avatars/avatar-01.svg'
import avatar02 from './assets/avatars/avatar-02.svg'
import avatar03 from './assets/avatars/avatar-03.svg'
import avatar04 from './assets/avatars/avatar-04.svg'
import avatar05 from './assets/avatars/avatar-05.svg'
import avatar06 from './assets/avatars/avatar-06.svg'
import avatar07 from './assets/avatars/avatar-07.svg'
import avatar08 from './assets/avatars/avatar-08.svg'

// Pre-provided preset avatars only — no user upload.
const presetAvatars: Record<string, string> = {
  'avatar-01': avatar01, 'avatar-02': avatar02, 'avatar-03': avatar03,
  'avatar-04': avatar04, 'avatar-05': avatar05, 'avatar-06': avatar06,
  'avatar-07': avatar07, 'avatar-08': avatar08,
}

// User dashboard inspired by Lucas's Ourbit profile screenshot layout
// (left section nav + account/identification/fees/referral cards),
// rendered in Velix editorial style with real account data only.
// Extracted sections: Profile, Vouchers, Security, Identification,
// Referral, Withdrawal Addr./Contacts, Sub-Account Management,
// API Management, Settings. No personal data from the screenshot is
// used. Spot fees only — Velix has no futures. Vouchers and
// sub-accounts have no backend: gated unavailable, never faked.
const props = defineProps<{ t: Record<string, string> }>()

type Section =
  | 'profile' | 'vouchers' | 'security' | 'identification' | 'referral'
  | 'addresses' | 'subAccounts' | 'api' | 'settings'
const section = ref<Section>('profile')
const sections: { id: Section; key: string }[] = [
  { id: 'profile', key: 'profile' },
  { id: 'vouchers', key: 'vouchers' },
  { id: 'security', key: 'securityCenter' },
  { id: 'identification', key: 'identification' },
  { id: 'referral', key: 'referral' },
  { id: 'addresses', key: 'withdrawalAddresses' },
  { id: 'subAccounts', key: 'subAccounts' },
  { id: 'api', key: 'apiManagement' },
  { id: 'settings', key: 'settings' },
]

interface Account {
  uid: string; email: string; status: string; locale: string
  nickname?: string; avatar_id?: string
  mfa_enabled: boolean; email_verified: boolean; created_at?: string
}
const account = ref<Account | null>(null)
const lastLogin = ref('')
const fees = ref<{ symbol: string; maker_fee_bps: number; taker_fee_bps: number; status: string }[]>([])
const referral = ref<Record<string, unknown> | null>(null)
const verification = ref<Record<string, unknown>[]>([])
const verificationNote = ref('')
const addresses = ref<Record<string, unknown>[]>([])
const apiKeys = ref<Record<string, unknown>[]>([])
const security = ref<Record<string, unknown>>({})
const notice = ref('')
const nicknameInput = ref('')
const avatarInput = ref('avatar-01')

const maskedEmail = computed(() => {
  const email = account.value?.email ?? ''
  const [name, domain] = email.split('@')
  if (!name || !domain) return '—'
  return `${name.slice(0, 2)}***${name.slice(-1)}@${domain}`
})
const spotFee = computed(() => fees.value[0])
const displayName = computed(() => account.value?.nickname || maskedEmail.value)
const avatarSrc = computed(() => presetAvatars[account.value?.avatar_id ?? 'avatar-01'] ?? avatar01)

async function saveProfile() {
  try {
    const r = await api<{ account: Account }>('/api/v1/account/profile', {
      method: 'PATCH',
      body: JSON.stringify({ nickname: nicknameInput.value, avatar_id: avatarInput.value }),
    })
    account.value = r.account
    notice.value = props.t.saveProfile ?? ''
  } catch (e) {
    notice.value = e instanceof Error ? e.message : String(e)
  }
}

async function load() {
  try {
    account.value = (await api<{ account: Account }>('/api/v1/auth/me')).account
    nicknameInput.value = account.value.nickname ?? ''
    avatarInput.value = account.value.avatar_id ?? 'avatar-01'
  } catch {
    account.value = null
    return
  }
  const jobs: Promise<void>[] = [
    api<{ login_events: { success: boolean; created_at: string }[] }>('/api/v1/account/login-history?limit=20')
      .then((r) => { lastLogin.value = r.login_events.find((e) => e.success)?.created_at ?? '' })
      .catch(() => {}),
    api<{ trading_fees: typeof fees.value }>('/api/v1/public/fees')
      .then((r) => { fees.value = r.trading_fees }).catch(() => {}),
    api<Record<string, unknown>>('/api/v1/referral/dashboard')
      .then((r) => { referral.value = r }).catch(() => {}),
    api<{ cases?: Record<string, unknown>[]; note?: string }>('/api/v1/account/verification')
      .then((r) => { verification.value = r.cases ?? []; verificationNote.value = r.note ?? '' })
      .catch(() => {}),
    api<{ address_book?: Record<string, unknown>[]; entries?: Record<string, unknown>[] }>('/api/v1/wallet/address-book')
      .then((r) => { addresses.value = r.address_book ?? r.entries ?? [] }).catch(() => {}),
    api<{ api_keys: Record<string, unknown>[] }>('/api/v1/account/api-keys')
      .then((r) => { apiKeys.value = r.api_keys }).catch(() => {}),
    api<Record<string, unknown>>('/api/v1/account/security')
      .then((r) => { security.value = r }).catch(() => {}),
  ]
  await Promise.all(jobs)
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notice.value = props.t.copyCode ?? ''
  } catch {
    notice.value = text
  }
}

onMounted(load)
</script>

<template>
  <section class="mb-10" :aria-label="t.userDashboard">
    <div class="vx-pagehead">
      <div>
        <h2>{{ t.userDashboard }}</h2>
        <p>{{ t.foundationNotice }}</p>
      </div>
      <div class="vx-pageactions">
        <button type="button" class="vx-btn" @click="load"><NavIcon name="refresh" />{{ t.refresh }}</button>
      </div>
    </div>
    <p v-if="!account" class="text-sm text-subdued">{{ t.signInRequired }}</p>
    <div v-else class="vx-userdash">
      <nav class="vx-usernav" :aria-label="t.userDashboard">
        <button
          v-for="s in sections" :key="s.id" type="button"
          :class="{ active: section === s.id }" @click="section = s.id"
        >
          <NavIcon :name="s.id" />{{ t[s.key] ?? s.id }}
        </button>
      </nav>

      <div class="vx-usermain">
        <p v-if="notice" class="text-sm font-semibold" role="status">{{ notice }}</p>

        <template v-if="section === 'profile'">
          <div class="vx-tablecard" style="padding: 24px">
            <div class="flex flex-wrap items-center gap-3">
              <img class="vx-avatar" :src="avatarSrc" alt="" />
              <div>
                <b class="text-lg">{{ displayName }}</b>
                <span class="vx-status warn ms-2">{{ account.email_verified ? account.status : t.unverified }}</span>
                <p class="text-sm text-subdued">{{ account.status }} · {{ account.locale }}</p>
              </div>
            </div>
            <div class="vx-accountgrid">
              <div><small>{{ t.email }}</small><b>{{ maskedEmail }}</b></div>
              <div><small>UID</small><b class="font-mono">{{ account.uid }}</b></div>
              <div><small>{{ t.signUpTime }}</small><b>{{ account.created_at ? String(account.created_at).replace('T', ' ').slice(0, 19) : '—' }}</b></div>
              <div><small>{{ t.lastLogin }}</small><b>{{ lastLogin ? lastLogin.replace('T', ' ').slice(0, 19) : '—' }}</b></div>
              <div><small>{{ t.dailyWithdrawalLimit }}</small><b>—</b><small>{{ t.withdrawalDisabled }}</small></div>
            </div>
          </div>

          <div class="vx-tablecard" style="padding: 24px">
            <h3 style="margin: 0 0 14px">{{ t.profile }}</h3>
            <label class="text-sm">{{ t.nickname }}
              <input v-model="nicknameInput" maxlength="24" class="ms-2 rounded-[11px] border border-line px-2 py-1" />
            </label>
            <p class="mt-4 text-sm font-semibold">{{ t.chooseAvatar }}</p>
            <p class="text-sm text-subdued">{{ t.presetAvatarsOnly }}</p>
            <div class="mt-2 flex flex-wrap gap-2" role="radiogroup" :aria-label="t.chooseAvatar">
              <button
                v-for="(src, id) in presetAvatars" :key="id" type="button"
                class="vx-avatarpick" :class="{ active: avatarInput === id }"
                :aria-checked="avatarInput === id" role="radio" @click="avatarInput = id"
              >
                <img :src="src" :alt="id" />
              </button>
            </div>
            <button type="button" class="vx-btn vx-btn-accent mt-4" @click="saveProfile">{{ t.saveProfile }}</button>
          </div>

          <div class="vx-tablecard" style="padding: 24px">
            <div class="flex flex-wrap items-center justify-between gap-3">
              <h3 style="margin: 0">{{ t.identification }}</h3>
              <button type="button" class="vx-btn vx-btn-accent" @click="section = 'identification'">{{ t.verifyNow }}</button>
            </div>
            <p class="mt-2 text-sm text-subdued">
              {{ verificationNote || t.foundationNotice }}
            </p>
          </div>

          <div class="vx-tablecard" style="padding: 24px">
            <h3 style="margin: 0 0 14px">{{ t.tradingFees }}</h3>
            <div class="vx-feegrid">
              <div>
                <b>Spot</b>
                <p class="text-sm text-subdued">
                  {{ t.maker }}: {{ spotFee ? (spotFee.maker_fee_bps / 100).toFixed(3) + '%' : '—' }}
                  · {{ t.taker }}: {{ spotFee ? (spotFee.taker_fee_bps / 100).toFixed(3) + '%' : '—' }}
                  <span v-if="spotFee">({{ spotFee.symbol }} · {{ spotFee.status }})</span>
                </p>
              </div>
            </div>
          </div>

          <div class="vx-tablecard" style="padding: 24px">
            <h3 style="margin: 0 0 8px">{{ t.referral }}</h3>
            <p class="text-sm text-subdued">{{ t.inviteFriends }}</p>
            <p v-if="referral" class="mt-2 text-sm">
              <code>{{ referral.link_path }}</code>
              <button type="button" class="vx-btn ms-2" @click="copyText(String(referral.link_path))">{{ t.copyCode }}</button>
            </p>
            <p v-else class="mt-2 text-sm text-subdued">{{ t.noResults }}</p>
          </div>
        </template>

        <div v-else-if="section === 'vouchers' || section === 'subAccounts'" class="vx-tablecard" style="padding: 24px">
          <h3 style="margin: 0 0 8px">{{ section === 'vouchers' ? t.vouchers : t.subAccounts }}</h3>
          <p class="text-sm text-subdued">{{ t.gatesBlocked }} · {{ t.pilotNoGo }}</p>
          <p class="mt-2 text-sm text-subdued">{{ t.emptyPublished }}</p>
        </div>

        <div v-else-if="section === 'security'" class="vx-tablecard" style="padding: 24px">
          <h3 style="margin: 0 0 14px">{{ t.securityCenter }}</h3>
          <table>
            <thead><tr><th>{{ t.securityCenter }}</th><th>{{ t.status }}</th></tr></thead>
            <tbody>
              <tr><td>MFA</td><td><span class="vx-status" :class="account.mfa_enabled ? 'ok' : 'warn'">{{ account.mfa_enabled ? 'enabled' : t.unverified }}</span></td></tr>
              <tr v-for="(v, k) in security" :key="k"><td>{{ k }}</td><td><span class="vx-status">{{ String(v) }}</span></td></tr>
            </tbody>
          </table>
          <a class="vx-btn mt-4" href="#trade">{{ t.securityCenter }}</a>
        </div>

        <div v-else-if="section === 'identification'" class="vx-tablecard" style="padding: 24px">
          <h3 style="margin: 0 0 8px">{{ t.identification }}</h3>
          <p class="text-sm text-subdued">{{ verificationNote || t.foundationNotice }}</p>
          <table class="mt-3">
            <thead><tr><th>ID</th><th>{{ t.status }}</th><th>{{ t.updated }}</th></tr></thead>
            <tbody>
              <tr v-for="(c, i) in verification" :key="i">
                <td class="font-mono">{{ String(c.id ?? '—').slice(0, 8) }}</td>
                <td><span class="vx-status warn">{{ c.status ?? '—' }}</span></td>
                <td>{{ String(c.updated_at ?? c.created_at ?? '—').slice(0, 10) }}</td>
              </tr>
              <tr v-if="verification.length === 0"><td colspan="3" class="text-subdued">{{ t.noResults }}</td></tr>
            </tbody>
          </table>
        </div>

        <div v-else-if="section === 'referral'" class="vx-tablecard" style="padding: 24px">
          <h3 style="margin: 0 0 8px">{{ t.referral }}</h3>
          <p class="text-sm text-subdued">{{ t.inviteFriends }} · {{ t.commissionDisabled }}</p>
          <p v-if="referral" class="mt-3 text-sm">
            {{ t.referralCode }}: <strong>{{ referral.code }}</strong> ·
            {{ t.referredUsers }}: {{ referral.referred_count }} ·
            {{ t.activeReferrals }}: {{ referral.active_count }}<br />
            <code>{{ referral.link_path }}</code>
            <button type="button" class="vx-btn ms-2" @click="copyText(String(referral.link_path))">{{ t.copyCode }}</button>
          </p>
          <a class="vx-btn mt-4" href="#referral">{{ t.referral }}</a>
        </div>

        <div v-else-if="section === 'addresses'" class="vx-tablecard">
          <h3>{{ t.withdrawalAddresses }}</h3>
          <table>
            <thead><tr><th>{{ t.asset }}</th><th>{{ t.network ?? 'Network' }}</th><th>{{ t.status }}</th></tr></thead>
            <tbody>
              <tr v-for="(a, i) in addresses" :key="i">
                <td><b>{{ a.asset_id ?? '—' }}</b></td>
                <td>{{ a.network ?? '—' }}</td>
                <td><span class="vx-status">{{ a.status ?? '—' }}</span></td>
              </tr>
              <tr v-if="addresses.length === 0"><td colspan="3" class="text-subdued">{{ t.noResults }} · {{ t.withdrawalDisabled }}</td></tr>
            </tbody>
          </table>
          <a class="vx-btn m-4" href="#trade">{{ t.withdraw }}</a>
        </div>

        <div v-else-if="section === 'api'" class="vx-tablecard">
          <h3>{{ t.apiManagement }}</h3>
          <table>
            <thead><tr><th>{{ t.apiKeys }}</th><th>{{ t.scopes ?? 'Scopes' }}</th><th>{{ t.status }}</th></tr></thead>
            <tbody>
              <tr v-for="(k, i) in apiKeys" :key="i">
                <td><b>{{ k.name ?? '—' }}</b> <span class="font-mono text-subdued">{{ k.prefix }}…</span></td>
                <td>{{ Array.isArray(k.scopes) ? k.scopes.join(',') : '—' }}</td>
                <td><span class="vx-status" :class="k.revoked_at ? 'warn' : 'ok'">{{ k.revoked_at ? 'revoked' : 'active' }}</span></td>
              </tr>
              <tr v-if="apiKeys.length === 0"><td colspan="3" class="text-subdued">{{ t.noResults }}</td></tr>
            </tbody>
          </table>
          <a class="vx-btn m-4" href="#trade">{{ t.createApiKey }}</a>
        </div>

        <div v-else class="vx-tablecard" style="padding: 24px">
          <h3 style="margin: 0 0 8px">{{ t.settings }}</h3>
          <p class="text-sm">{{ t.language }}: {{ account.locale }}</p>
          <p class="mt-2 text-sm text-subdued">{{ t.emailDeliveryUnavailable }}</p>
          <a class="vx-btn mt-4" href="#trade">{{ t.settings }}</a>
        </div>
      </div>
    </div>
  </section>
</template>
