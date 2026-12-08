<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api, ApiFailure, type AccountView, type SessionView } from './api'

// Auth panel wired to the real Phase 1 API. States are honest: email
// delivery unavailable is shown as such, never as a sent email.
const props = defineProps<{
  workspace: 'trader' | 'admin' | 'support'
  t: Record<string, string>
  locale: string
}>()

const staff = props.workspace !== 'trader'
const base = staff ? '/staff/v1/auth' : '/api/v1/auth'

type View = 'loading' | 'login' | 'register' | 'verify' | 'recover' | 'reset' | 'invite' | 'account'
const view = ref<View>('loading')
const account = ref<AccountView | null>(null)
const sessions = ref<SessionView[]>([])
const error = ref('')
const notice = ref('')
const busy = ref(false)
const email = ref('')
const referralCode = ref(new URLSearchParams(location.search).get('ref') ?? '')
const password = ref('')
const mfaCode = ref('')
const token = ref('')
const newPassword = ref('')
const resetConfirm = ref('')
const totpSecret = ref('')
const recoveryCodes = ref<string[]>([])
const mfaEnrolmentRequired = ref(false)
const confirmPassword = ref('')
const acceptTerms = ref(false)

function fail(e: unknown) {
  error.value = e instanceof ApiFailure ? `${props.t.authFailed ?? ''}: ${e.message} (${e.code})` : (props.t.authFailed ?? '')
}

async function loadMe() {
  try {
    const res = await api<{ account: AccountView }>(`${base}/me`)
    account.value = res.account
    mfaEnrolmentRequired.value = res.account.mfa_required && !res.account.mfa_enabled
    view.value = 'account'
    await loadSessions()
  } catch {
    const wanted = new URLSearchParams(location.search).get('auth')
    view.value = !staff && (wanted === 'verify' || wanted === 'register' || wanted === 'recover' || wanted === 'reset')
      ? wanted : 'login'
  }
}

async function loadSessions() {
  try {
    const res = await api<{ sessions: SessionView[] }>(`${base}/sessions`)
    sessions.value = res.sessions
  } catch {
    sessions.value = []
  }
}

async function submit(fn: () => Promise<void>) {
  busy.value = true
  error.value = ''
  notice.value = ''
  try {
    await fn()
  } catch (e) {
    fail(e)
  } finally {
    busy.value = false
  }
}

const login = () =>
  submit(async () => {
    const res = await api<{ account: AccountView; mfa_enrolment_required: boolean }>(`${base}/login`, {
      method: 'POST',
      body: JSON.stringify({ email: email.value, password: password.value, mfa_code: mfaCode.value }),
    })
    account.value = res.account
    mfaEnrolmentRequired.value = res.mfa_enrolment_required
    password.value = ''
    mfaCode.value = ''
    view.value = 'account'
    await loadSessions()
  })

const register = () =>
  submit(async () => {
    if (password.value !== confirmPassword.value) throw new Error(props.t.confirmPassword)
    if (!acceptTerms.value) throw new Error(props.t.acceptTerms)
    const res = await api<{ email_delivery: string }>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({ email: email.value, password: password.value, locale: props.locale, referral_code: referralCode.value }),
    })
    password.value = ''
    confirmPassword.value = ''
    notice.value = (res.email_delivery === 'sent' || res.email_delivery === 'queued') ? (props.t.checkEmail ?? '') : (props.t.emailDeliveryUnavailable ?? '')
    view.value = 'verify'
  })

const verify = () =>
  submit(async () => {
    await api('/api/v1/auth/verify-email', { method: 'POST', body: JSON.stringify({ token: token.value }) })
    token.value = ''
    view.value = 'login'
  })

const resend = () =>
  submit(async () => {
    const res = await api<{ email_delivery: string }>('/api/v1/auth/resend-verification', {
      method: 'POST',
      body: JSON.stringify({ email: email.value }),
    })
    notice.value = (res.email_delivery === 'sent' || res.email_delivery === 'queued') ? (props.t.checkEmail ?? '') : (props.t.emailDeliveryUnavailable ?? '')
  })

const requestReset = () =>
  submit(async () => {
    const res = await api<{ email_delivery: string }>(`${base}/password-reset/request`, {
      method: 'POST',
      body: JSON.stringify({ email: email.value }),
    })
    notice.value = (res.email_delivery === 'sent' || res.email_delivery === 'queued') ? (props.t.checkEmail ?? '') : (props.t.emailDeliveryUnavailable ?? '')
  })

const confirmReset = () =>
  submit(async () => {
    if (newPassword.value !== resetConfirm.value) throw new Error(props.t.confirmPassword)
    await api('/api/v1/auth/password-reset/confirm', {
      method: 'POST',
      body: JSON.stringify({ token: token.value, password: newPassword.value }),
    })
    token.value = ''
    newPassword.value = ''
    resetConfirm.value = ''
    view.value = 'login'
  })

const acceptInvite = () =>
  submit(async () => {
    await api('/staff/v1/auth/invite/accept', {
      method: 'POST',
      body: JSON.stringify({ token: token.value, password: newPassword.value }),
    })
    token.value = ''
    newPassword.value = ''
    view.value = 'login'
  })

const logout = () =>
  submit(async () => {
    await api(`${base}/logout`, { method: 'POST', body: '{}' })
    account.value = null
    sessions.value = []
    view.value = 'login'
  })

const enrolMfa = () =>
  submit(async () => {
    const res = await api<{ secret: string }>(`${base}/mfa/enrol`, { method: 'POST', body: '{}' })
    totpSecret.value = res.secret
  })

const confirmMfa = () =>
  submit(async () => {
    const res = await api<{ recovery_codes: string[] }>(`${base}/mfa/confirm`, {
      method: 'POST',
      body: JSON.stringify({ code: mfaCode.value }),
    })
    recoveryCodes.value = res.recovery_codes
    totpSecret.value = ''
    mfaCode.value = ''
    mfaEnrolmentRequired.value = false
    await loadMe()
  })

const revoke = (id: string) =>
  submit(async () => {
    await api(`${base}/sessions/revoke`, { method: 'POST', body: JSON.stringify({ session_id: id }) })
    await loadSessions()
  })

const revokeOthers = () =>
  submit(async () => {
    await api(`${base}/sessions/revoke`, { method: 'POST', body: JSON.stringify({ others: true }) })
    await loadSessions()
  })

onMounted(loadMe)
</script>

<template>
  <section class="rounded-[24px] border border-line bg-surface p-6" aria-live="polite">
    <p v-if="view === 'loading'" class="text-subdued">{{ t.loadingAccount }}</p>

    <template v-else-if="view === 'account' && account">
      <h2 class="text-xl font-bold">{{ t.signedInAs }} {{ account.email }}</h2>
      <p class="mt-1 text-sm text-subdued">{{ account.uid }} · {{ account.status }} · {{ account.roles.join(', ') }}</p>
      <p v-if="mfaEnrolmentRequired" class="mt-3 rounded-[11px] bg-accent px-3 py-2 text-sm font-semibold">
        {{ t.mfaRequired }}
      </p>
      <h3 class="mt-6 font-semibold">{{ t.twoFactorVerification }}</h3>
      <div v-if="!account.mfa_enabled" class="mt-4 space-y-3">
        <button class="rounded-full bg-brand px-4 py-2 text-sm font-semibold text-white disabled:opacity-50" :disabled="busy" @click="enrolMfa">
          {{ t.enrolMfa }}
        </button>
        <p v-if="totpSecret" class="break-all text-sm">{{ t.totpSecret }}: <code>{{ totpSecret }}</code></p>
        <div v-if="totpSecret" class="flex gap-2">
          <input v-model="mfaCode" inputmode="numeric" autocomplete="one-time-code" :placeholder="t.mfaCode" class="w-full rounded-[11px] border border-line px-3 py-2" />
          <button class="rounded-full bg-brand px-4 py-2 text-sm font-semibold text-white disabled:opacity-50" :disabled="busy" @click="confirmMfa">
            {{ t.confirmMfa }}
          </button>
        </div>
      </div>
      <div v-if="recoveryCodes.length" class="mt-4">
        <p class="text-sm font-semibold">{{ t.recoveryCodes }}</p>
        <ul class="mt-2 grid grid-cols-2 gap-1 font-mono text-sm">
          <li v-for="c in recoveryCodes" :key="c">{{ c }}</li>
        </ul>
      </div>
      <div class="vx-tablecard mt-6">
        <h3>{{ t.sessionsDevices }}</h3>
        <table>
          <thead><tr><th>ID</th><th>{{ t.device }}</th><th>{{ t.ipPrefix }}</th><th>{{ t.created }}</th><th>{{ t.lastActive }}</th><th>{{ t.status }}</th><th>{{ t.action }}</th></tr></thead>
          <tbody>
            <tr v-for="s in sessions" :key="s.id">
              <td class="font-mono">{{ s.id.slice(0, 8) }}</td>
              <td>{{ [s.browser, s.os, s.device_class].filter(Boolean).join(' · ') || '—' }}</td>
              <td class="font-mono">{{ s.ip_prefix || '—' }}</td>
              <td>{{ String(s.created_at).slice(0, 16).replace('T', ' ') }}</td>
              <td>{{ String(s.last_seen_at ?? '—').slice(0, 16).replace('T', ' ') }}</td>
              <td><span :class="s.current ? 'vx-status ok' : 'vx-status warn'">{{ s.current ? t.currentSession : s.active ? t.sessions : t.revoke }}</span></td>
              <td><button v-if="s.active && !s.current" type="button" class="vx-pillbtn" :disabled="busy" @click="revoke(s.id)">{{ t.revoke }}</button></td>
            </tr>
            <tr v-if="sessions.length === 0"><td colspan="7" class="text-subdued">{{ t.noResults }}</td></tr>
          </tbody>
        </table>
        <p class="vx-rowcount"><span>{{ sessions.length }}</span><span>1 / 1</span></p>
      </div>
      <div class="mt-4 flex gap-3">
        <button class="rounded-full border border-line px-4 py-2 text-sm disabled:opacity-50" :disabled="busy" @click="revokeOthers">
          {{ t.revokeOthers }}
        </button>
        <button class="rounded-full border border-line px-4 py-2 text-sm disabled:opacity-50" :disabled="busy" @click="logout">
          {{ t.signOut }}
        </button>
      </div>
    </template>

    <form v-else class="space-y-3" @submit.prevent="view === 'login' ? login() : view === 'register' ? register() : view === 'verify' ? verify() : view === 'invite' ? acceptInvite() : view === 'recover' ? requestReset() : confirmReset()">
      <span class="vx-eyebrow">VELIX / ACCOUNT</span>
      <h2>
        {{ staff ? t.staffSignIn : view === 'register' ? t.signUp : view === 'verify' ? t.verifyEmail : view === 'recover' ? t.recoverAccount : view === 'reset' ? t.resetPassword : t.signIn }}
      </h2>
      <p class="text-sm text-subdued">{{ view === 'verify' ? t.verifySingleUse : t.foundationNotice }}</p>
      <label v-if="view === 'login' || view === 'register' || view === 'recover' || view === 'verify'" class="block text-sm">
        {{ t.email }}
        <input v-model="email" type="email" required autocomplete="email" :placeholder="t.email" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" />
      </label>
      <label v-if="view === 'login' || view === 'register'" class="block text-sm">
        {{ t.password }}
        <input v-model="password" type="password" required minlength="12" :autocomplete="view === 'register' ? 'new-password' : 'current-password'" :placeholder="t.password" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" />
      </label>
      <label v-if="view === 'register'" class="block text-sm">
        {{ t.confirmPassword }}
        <input v-model="confirmPassword" type="password" required minlength="12" autocomplete="new-password" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" :placeholder="t.confirmPassword" />
      </label>
      <label v-if="view === 'register'" class="flex items-center gap-2 text-sm">
        <input v-model="acceptTerms" type="checkbox" required /> {{ t.acceptTerms }}
      </label>
      <label v-if="view === 'register'" class="block text-sm">
        {{ t.referralCode }}
        <input v-model="referralCode" autocomplete="off" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" />
      </label>
      <label v-if="view === 'login'" class="block text-sm">
        {{ t.twoFactorVerification }} · {{ t.mfaCode }}
        <input v-model="mfaCode" autocomplete="one-time-code" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" />
        <span class="text-subdued">{{ t.mfaRecoveryHint }}</span>
      </label>
      <label v-if="view === 'verify' || view === 'reset' || view === 'invite'" class="block text-sm">
        {{ view === 'invite' ? t.inviteToken : view === 'verify' ? t.verificationCode : t.verificationToken }}
        <input v-model="token" required autocomplete="one-time-code"
          :placeholder="view === 'verify' ? t.verificationCode : ''"
          class="mt-1 w-full rounded-[11px] border border-line px-3 py-2 font-mono" />
      </label>
      <label v-if="view === 'reset' || view === 'invite'" class="block text-sm">
        {{ t.newPassword }}
        <input v-model="newPassword" type="password" required minlength="12" autocomplete="new-password" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" />
      </label>
      <label v-if="view === 'reset'" class="block text-sm">
        {{ t.confirmPassword }}
        <input v-model="resetConfirm" type="password" required minlength="12" autocomplete="new-password" class="mt-1 w-full rounded-[11px] border border-line px-3 py-2" :placeholder="t.confirmPassword" />
      </label>
      <button type="submit" class="rounded-full bg-brand px-5 py-2 text-sm font-semibold text-white disabled:opacity-50" :disabled="busy">
        {{ busy ? t.loading : view === 'register' ? t.signUp : view === 'verify' ? t.verifyAction : view === 'reset' ? t.resetPassword : view === 'invite' ? t.acceptInvite : t.signIn }}
      </button>
      <div class="flex flex-wrap gap-3 text-sm">
        <button v-if="!staff && view === 'login'" type="button" class="vx-authalt" @click="view = 'register'">{{ t.signUp }}</button>
        <button v-if="view === 'register'" type="button" class="vx-authalt" @click="view = 'login'">{{ t.signIn }}</button>
        <button v-else-if="view !== 'login'" type="button" class="underline" @click="view = 'login'">{{ t.signIn }}</button>
        <button v-if="!staff && view === 'login'" type="button" class="underline" @click="view = 'verify'">{{ t.verifyEmail }}</button>
        <button v-if="view === 'login'" type="button" class="vx-authalt" @click="view = 'recover'">{{ t.forgotPassword }}</button>
        <button v-if="staff && view === 'login'" type="button" class="underline" @click="view = 'invite'">{{ t.acceptInvite }}</button>
        <button v-if="view === 'verify'" type="button" class="vx-authalt" :disabled="busy" @click="resend">{{ t.resend }}</button>
        <button v-if="view === 'recover'" type="button" class="underline" @click="view = 'reset'">{{ t.resetPassword }}</button>
      </div>
    </form>

    <p v-if="notice" class="mt-3 text-sm text-subdued">{{ notice }}</p>
    <p v-if="error" role="alert" class="mt-3 text-sm font-semibold text-red-700">{{ error }}</p>
  </section>
</template>
