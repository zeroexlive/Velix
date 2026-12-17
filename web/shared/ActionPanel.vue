<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { api, ApiFailure } from './api'
import NavIcon from './NavIcon.vue'
import { formatAssetAtomic } from './format'
import { marketOptions, type MarketLike } from './markets'

// GUI-parity tranche: every create/review/approve mutation that was
// API-only now has a wired control here, grouped by workspace. The
// server still enforces RBAC, maker-checker, step-up and CS denials;
// errors are shown as returned, never as fake success. CS workspace
// contains only CS actions (no admin/financial mutations).
const props = defineProps<{ t: Record<string, string>; workspace: 'trader' | 'admin' | 'support' }>()

type FieldType = 'text' | 'number' | 'bool' | 'select' | 'textarea' | 'csv' | 'map' | 'picker'
type PickerSource = 'adjustments' | 'evidence' | 'feePolicies' | 'markets'
interface Field { name: string; type?: FieldType; options?: string[]; required?: boolean; param?: boolean; picker?: PickerSource }
interface Action {
  id: string; label: string; method: string; path: string
  fields?: Field[]; stepUp?: boolean; confirm?: boolean
}
const F = (name: string, extra: Partial<Field> = {}): Field => ({ name, ...extra })
const P = (name: string): Field => ({ name, param: true, required: true })
const ID = P('id')
const PICK = (picker: PickerSource): Field => ({ name: 'id', param: true, required: true, type: 'picker', picker })
const UID = P('uid')
const REASON = F('reason', { required: true })
const APPROVE = F('approve', { type: 'bool', required: true })
const SYMBOL = F('symbol', { type: 'select', options: ['ETHUSDT', 'SOLUSDT'], required: true })

const trader: Action[] = [
  { id: 'mfa-disable', label: 'Disable MFA', method: 'POST', path: '/api/v1/auth/mfa/disable', stepUp: true, confirm: true, fields: [F('code', { required: true })] },
  { id: 'order-cancel', label: 'Cancel order', method: 'POST', path: '/api/v1/orders/{id}/cancel', confirm: true, fields: [ID, SYMBOL] },
  { id: 'order-replace', label: 'Replace order', method: 'POST', path: '/api/v1/orders/{id}/replace', fields: [ID, SYMBOL,
    F('side', { type: 'select', options: ['buy', 'sell'], required: true }),
    F('type', { type: 'select', options: ['limit', 'market'], required: true }),
    F('time_in_force', { type: 'select', options: ['GTC', 'IOC', 'FOK'] }),
    F('price'), F('quantity'), F('quote_budget'), F('client_order_id', { required: true })] },
  { id: 'withdrawal-quote', label: 'Withdrawal quote', method: 'POST', path: '/api/v1/wallet/withdrawal-quote', fields: [
    F('network', { required: true }), F('asset_id', { required: true }), F('amount', { required: true })] },
  { id: 'withdrawal-cancel', label: 'Cancel withdrawal', method: 'POST', path: '/api/v1/wallet/withdrawals/{id}/cancel', stepUp: true, confirm: true, fields: [ID] },
  { id: 'address-delete', label: 'Remove address-book entry', method: 'DELETE', path: '/api/v1/wallet/address-book/{id}', stepUp: true, confirm: true, fields: [ID] },
  { id: 'copy-subscribe', label: 'Subscribe to copy leader', method: 'POST', path: '/api/v1/copy/subscriptions', fields: [
    F('leader_id', { required: true }), SYMBOL, F('allocation_quote_atomic', { required: true }),
    F('fixed_quote_atomic'), F('ratio_bps', { type: 'number' }), F('max_order_quote_atomic'),
    F('daily_cap_quote_atomic'), F('loss_limit_quote_atomic'), F('slippage_bps', { type: 'number' }),
    F('consent_version', { required: true }), F('idempotency_key', { required: true })] },
  { id: 'copy-pause', label: 'Pause copy subscription', method: 'POST', path: '/api/v1/copy/subscriptions/{id}/pause', fields: [ID] },
  { id: 'copy-resume', label: 'Resume copy subscription', method: 'POST', path: '/api/v1/copy/subscriptions/{id}/resume', fields: [ID] },
  { id: 'copy-stop', label: 'Stop copy subscription', method: 'POST', path: '/api/v1/copy/subscriptions/{id}/stop', confirm: true, fields: [ID] },
  { id: 'leader-pause', label: 'Pause leader profile', method: 'POST', path: '/api/v1/copy/leader-profile/pause' },
  { id: 'leader-resume', label: 'Resume leader profile', method: 'POST', path: '/api/v1/copy/leader-profile/resume' },
  { id: 'dca-preview', label: 'Preview DCA slots', method: 'POST', path: '/api/v1/dca/preview', fields: [
    F('symbol', { type: 'picker', picker: 'markets', required: true }), F('interval', { type: 'select', options: ['daily', 'weekly', 'monthly'], required: true }),
    F('anchor_utc', { required: true }), F('amount_quote_atomic'), F('total_cap_quote_atomic')] },
  { id: 'dca-create', label: 'Create DCA plan', method: 'POST', path: '/api/v1/dca/plans', fields: [
    F('symbol', { type: 'picker', picker: 'markets', required: true }), F('interval', { type: 'select', options: ['daily', 'weekly', 'monthly'], required: true }),
    F('anchor_utc', { required: true }), F('end_at'), F('amount_quote_atomic', { required: true }),
    F('total_cap_quote_atomic', { required: true }), F('slippage_bps', { type: 'number' }),
    F('consent_version', { required: true }), F('idempotency_key', { required: true })] },
  { id: 'dca-pause', label: 'Pause DCA plan', method: 'POST', path: '/api/v1/dca/plans/{id}/pause', fields: [ID] },
  { id: 'dca-resume', label: 'Resume DCA plan', method: 'POST', path: '/api/v1/dca/plans/{id}/resume', fields: [ID] },
  { id: 'dca-stop', label: 'Stop DCA plan', method: 'POST', path: '/api/v1/dca/plans/{id}/stop', confirm: true, fields: [ID] },
  { id: 'mm-kill', label: 'Market-maker kill switch (own)', method: 'POST', path: '/api/v1/market-maker/programme/kill-switch', confirm: true },
  { id: 'verification-case', label: 'Record verification case (records only)', method: 'POST', path: '/api/v1/account/verification/cases', fields: [
    F('document_type', { required: true }), F('reference', { required: true })] },
]

const admin: Action[] = [
  { id: 'staff-provision', label: 'Provision staff', method: 'POST', path: '/staff/v1/admin/staff', stepUp: true, fields: [
    F('email', { required: true }), F('roles', { type: 'csv', required: true }), F('locale')] },
  { id: 'adjustment-propose', label: 'Propose adjustment', method: 'POST', path: '/staff/v1/admin/finance/adjustments', stepUp: true, fields: [
    F('owner_uid', { required: true }), F('asset_id', { required: true }),
    F('direction', { type: 'select', options: ['credit', 'debit'], required: true }),
    F('amount_atomic', { required: true }), REASON, F('idempotency_key', { required: true })] },
  { id: 'adjustment-approve', label: 'Approve adjustment', method: 'POST', path: '/staff/v1/admin/finance/adjustments/{id}/approve', stepUp: true, confirm: true, fields: [PICK('adjustments'), F('idempotency_key', { required: true })] },
  { id: 'adjustment-reject', label: 'Reject adjustment', method: 'POST', path: '/staff/v1/admin/finance/adjustments/{id}/reject', stepUp: true, confirm: true, fields: [PICK('adjustments')] },
  { id: 'wd-review', label: 'Review withdrawal (maker)', method: 'POST', path: '/staff/v1/admin/finance/withdrawals/{id}/review', stepUp: true, fields: [ID, F('note')] },
  { id: 'wd-approve', label: 'Approve withdrawal (checker)', method: 'POST', path: '/staff/v1/admin/finance/withdrawals/{id}/approve', stepUp: true, confirm: true, fields: [ID] },
  { id: 'wd-reject', label: 'Reject withdrawal', method: 'POST', path: '/staff/v1/admin/finance/withdrawals/{id}/reject', stepUp: true, confirm: true, fields: [ID, REASON] },
  { id: 'wd-dispatch', label: 'Dispatch withdrawal', method: 'POST', path: '/staff/v1/admin/finance/withdrawals/{id}/dispatch', stepUp: true, confirm: true, fields: [ID] },
  { id: 'wd-poll', label: 'Poll withdrawal custody state', method: 'POST', path: '/staff/v1/admin/finance/withdrawals/{id}/poll', fields: [ID] },
  { id: 'recon-snapshot', label: 'Store reconciliation snapshot', method: 'POST', path: '/staff/v1/admin/finance/reconciliation/snapshot', stepUp: true },
  { id: 'sweep-create', label: 'Create sweep job (no destination)', method: 'POST', path: '/staff/v1/admin/treasury/sweeps', stepUp: true, fields: [
    F('wallet_id', { required: true }), F('network', { required: true }), F('asset_id', { required: true })] },
  { id: 'user-wd-freeze', label: 'Freeze user withdrawals', method: 'POST', path: '/staff/v1/admin/users/{uid}/withdrawal-freeze', stepUp: true, confirm: true, fields: [UID, REASON] },
  { id: 'user-wd-unfreeze', label: 'Clear withdrawal freeze', method: 'DELETE', path: '/staff/v1/admin/users/{uid}/withdrawal-freeze', stepUp: true, fields: [UID] },
  { id: 'fee-policy-propose', label: 'Propose network-fee policy', method: 'POST', path: '/staff/v1/admin/finance/fee-policies', stepUp: true, fields: [
    F('network', { required: true }), F('asset_id', { required: true }), F('flat', { required: true }),
    F('min'), F('max'), F('bps', { type: 'number' }), REASON] },
  { id: 'fee-policy-approve', label: 'Approve network-fee policy', method: 'POST', path: '/staff/v1/admin/finance/fee-policies/{id}/approve', stepUp: true, confirm: true, fields: [PICK('feePolicies'), F('reason')] },
  { id: 'fee-policy-reject', label: 'Reject network-fee policy', method: 'POST', path: '/staff/v1/admin/finance/fee-policies/{id}/reject', stepUp: true, confirm: true, fields: [PICK('feePolicies'), F('reason')] },
  { id: 'user-freeze', label: 'Freeze customer', method: 'POST', path: '/staff/v1/admin/users/{uid}/freeze', stepUp: true, confirm: true, fields: [UID, REASON] },
  { id: 'user-unfreeze', label: 'Unfreeze customer', method: 'POST', path: '/staff/v1/admin/users/{uid}/unfreeze', stepUp: true, fields: [UID, F('reason')] },
  { id: 'user-sessions-revoke', label: 'Revoke customer sessions', method: 'POST', path: '/staff/v1/admin/users/{uid}/sessions/revoke', stepUp: true, confirm: true, fields: [UID] },
  { id: 'market-halt', label: 'Halt market', method: 'POST', path: '/staff/v1/admin/markets/{symbol}/halt', stepUp: true, confirm: true, fields: [P('symbol'), REASON] },
  { id: 'market-resume', label: 'Resume market (to configured status)', method: 'POST', path: '/staff/v1/admin/markets/{symbol}/resume', stepUp: true, fields: [P('symbol'), REASON] },
  { id: 'staff-roles', label: 'Assign staff roles', method: 'POST', path: '/staff/v1/admin/staff/{uid}/roles', stepUp: true, confirm: true, fields: [
    UID, F('roles', { type: 'csv', required: true }), REASON] },
  { id: 'announcement-create', label: 'Create announcement draft', method: 'POST', path: '/staff/v1/admin/content/announcements', stepUp: true, fields: [
    F('slug', { required: true }), F('category', { type: 'select', options: ['listing', 'delisting', 'maintenance', 'policy', 'general'] }), F('titles', { type: 'map', required: true }), F('bodies', { type: 'map', required: true })] },
  { id: 'announcement-category', label: 'Change announcement category', method: 'POST', path: '/staff/v1/admin/content/announcements/{id}/category', stepUp: true, fields: [
    ID, F('category', { type: 'select', options: ['listing', 'delisting', 'maintenance', 'policy', 'general'], required: true })] },
  { id: 'announcement-status', label: 'Publish/archive announcement', method: 'POST', path: '/staff/v1/admin/content/announcements/{id}/status', stepUp: true, fields: [
    ID, F('status', { type: 'select', options: ['draft', 'published', 'archived'], required: true })] },
  { id: 'leader-review', label: 'Review copy leader', method: 'POST', path: '/staff/v1/admin/copy/leaders/{id}/review', stepUp: true, fields: [ID, APPROVE] },
  { id: 'mm-upsert', label: 'Upsert market-maker programme', method: 'POST', path: '/staff/v1/admin/market-maker/programmes', stepUp: true, fields: [
    F('id'), F('owner_uid', { required: true }), SYMBOL,
    F('status', { type: 'select', options: ['active', 'paused', 'killed'], required: true }),
    F('fee_schedule_version'), F('maker_fee_bps', { type: 'number' }), F('taker_fee_bps', { type: 'number' }),
    F('max_open_orders', { type: 'number' }), F('max_order_notional_atomic'),
    F('min_quote_lots', { type: 'number' }), F('max_spread_ticks', { type: 'number' }),
    F('rate_limit_per_min', { type: 'number' })] },
  { id: 'mm-kill-admin', label: 'Market-maker kill switch (admin)', method: 'POST', path: '/staff/v1/admin/market-maker/programmes/{id}/kill-switch', stepUp: true, confirm: true, fields: [ID] },
  { id: 'strategy-halt', label: 'Halt strategies', method: 'POST', path: '/staff/v1/admin/strategies/halt', stepUp: true, confirm: true, fields: [
    F('scope', { required: true }), REASON] },
  { id: 'strategy-resume', label: 'Resume strategies', method: 'POST', path: '/staff/v1/admin/strategies/resume', stepUp: true, fields: [
    F('scope', { required: true }), REASON] },
  { id: 'strategy-process', label: 'Process copy/DCA (sandbox)', method: 'POST', path: '/staff/v1/admin/strategies/process', stepUp: true },
  { id: 'evidence-submit', label: 'Submit launch-gate evidence', method: 'POST', path: '/staff/v1/admin/launch-gates/evidence', stepUp: true, fields: [
    F('gate_id', { required: true }),
    F('kind', { type: 'select', options: ['external', 'synthetic', 'tabletop', 'internal'], required: true }),
    F('title', { required: true }), F('reference', { required: true }),
    F('approver_name', { required: true }), F('approver_org', { required: true }),
    F('evidence_date', { required: true })] },
  { id: 'evidence-review', label: 'Review launch-gate evidence', method: 'POST', path: '/staff/v1/admin/launch-gates/evidence/{id}/review', stepUp: true, fields: [PICK('evidence'), APPROVE, F('note')] },
  { id: 'kb-status-admin', label: 'Knowledge article status', method: 'POST', path: '/staff/v1/admin/content/knowledge/{id}/status', stepUp: true, fields: [
    ID, F('status', { type: 'select', options: ['draft', 'published', 'archived'], required: true })] },
  { id: 'incident-status', label: 'Incident status', method: 'POST', path: '/staff/v1/admin/incidents/{id}/status', stepUp: true, fields: [
    ID, F('status', { type: 'select', options: ['investigating', 'identified', 'monitoring', 'resolved'], required: true }), F('note')] },
  { id: 'blacklist-review', label: 'Review blacklist entry', method: 'POST', path: '/staff/v1/admin/blacklist/{id}/review', stepUp: true, fields: [ID, APPROVE] },
  { id: 'blacklist-revoke', label: 'Revoke blacklist entry', method: 'POST', path: '/staff/v1/admin/blacklist/{id}/revoke', stepUp: true, confirm: true, fields: [ID] },
  { id: 'verification-status', label: 'Verification case status (records only)', method: 'POST', path: '/staff/v1/admin/verification-queue/{id}/status', stepUp: true, fields: [
    ID, F('status', { type: 'select', options: ['submitted', 'under_review', 'needs_information', 'closed_undecided'], required: true }), F('note')] },
  { id: 'policy-propose', label: 'Propose risk policy', method: 'POST', path: '/staff/v1/admin/policies', stepUp: true, fields: [
    F('key', { required: true }), F('value', { required: true }), REASON] },
  { id: 'policy-review', label: 'Review risk policy', method: 'POST', path: '/staff/v1/admin/policies/{id}/review', stepUp: true, fields: [ID, APPROVE] },
  { id: 'content-record-propose', label: 'Propose CMS record', method: 'POST', path: '/staff/v1/admin/content/records', stepUp: true, fields: [
    F('kind', { type: 'select', options: ['event', 'job', 'verified_channel', 'download_release'], required: true }),
    F('title', { required: true }), F('body', { type: 'textarea' }), F('locale'), F('data', { type: 'map' })] },
  { id: 'content-record-review', label: 'Review CMS record', method: 'POST', path: '/staff/v1/admin/content/records/{kind}/{id}/review', stepUp: true, fields: [
    F('kind', { param: true, required: true, type: 'select', options: ['event', 'job', 'verified_channel', 'download_release'] }), ID, APPROVE] },
  { id: 'webhook-retry', label: 'Retry failed webhook event', method: 'POST', path: '/staff/v1/admin/webhooks/{event_id}/retry', stepUp: true, confirm: true, fields: [P('event_id')] },
  { id: 'quarantine-release', label: 'Release quarantine (discard altered duplicate)', method: 'POST', path: '/staff/v1/admin/webhooks/quarantine/release', stepUp: true, confirm: true, fields: [
    F('provider', { required: true }), F('event_id', { required: true }), F('body_hash', { required: true }), REASON] },
]

const support: Action[] = [
  { id: 'ticket-assign', label: 'Assign ticket', method: 'POST', path: '/staff/v1/cs/tickets/{id}/assign', fields: [ID, F('assignee_uid')] },
  { id: 'ticket-status', label: 'Ticket status', method: 'POST', path: '/staff/v1/cs/tickets/{id}/status', fields: [
    ID, F('status', { type: 'select', required: true, options: ['open', 'assigned', 'waiting_customer', 'waiting_internal', 'resolved', 'closed', 'reopened'] })] },
  { id: 'ticket-escalate', label: 'Escalate ticket', method: 'POST', path: '/staff/v1/cs/tickets/{id}/escalate', fields: [
    ID, F('target', { type: 'select', options: ['admin', 'finance', 'security'], required: true }), F('note')] },
  { id: 'ticket-freeze-request', label: 'Request freeze (security decides)', method: 'POST', path: '/staff/v1/cs/tickets/{id}/freeze-request', confirm: true, fields: [ID, F('note', { required: true })] },
  { id: 'macro-create', label: 'Create reply template', method: 'POST', path: '/staff/v1/cs/macros', fields: [
    F('title', { required: true }), F('body', { type: 'textarea', required: true }), F('locale')] },
  { id: 'macro-delete', label: 'Delete reply template', method: 'DELETE', path: '/staff/v1/cs/macros/{id}', confirm: true, fields: [ID] },
  { id: 'kb-status-cs', label: 'Knowledge article status', method: 'POST', path: '/staff/v1/cs/knowledge/{id}/status', fields: [
    ID, F('status', { type: 'select', options: ['draft', 'published', 'archived'], required: true })] },
  { id: 'sla-policy-create', label: 'Create SLA policy', method: 'POST', path: '/staff/v1/cs/sla/policies', stepUp: true, fields: [
    F('priority', { type: 'select', options: ['low', 'normal', 'high', 'urgent'], required: true }),
    F('first_response_minutes', { type: 'number', required: true }),
    F('resolution_minutes', { type: 'number', required: true })] },
  { id: 'cs-profile-update', label: 'Update CS profile locale', method: 'PATCH', path: '/staff/v1/cs/profile', fields: [
    F('locale', { type: 'select', required: true, options: ['en', 'fa', 'zh-CN', 'ar', 'tr', 'ru', 'de', 'vi', 'ja'] })] },
]

const catalog = computed(() =>
  props.workspace === 'admin' ? admin : props.workspace === 'support' ? support : trader)
const selectedId = ref(catalog.value[0]?.id ?? '')
const selected = computed(() => catalog.value.find((a) => a.id === selectedId.value) ?? catalog.value[0]!)
const values = ref<Record<string, string | boolean>>({})
const stepPassword = ref('')
const stepMfa = ref('')
const busy = ref(false)
const error = ref('')
const result = ref('')

// Pickers replace ID typing for adjustment/evidence/fee-policy review:
// options come from the real list endpoints (proposed/pending only).
const pickerOptions = ref<Record<PickerSource, { value: string; label: string; disabled?: boolean }[]>>({
  adjustments: [], evidence: [], feePolicies: [], markets: [],
})
async function loadPickers() {
  if (props.workspace === 'trader') {
    // V24: DCA market picker from the real markets API; disabled and
    // halted markets are listed with their status, never selectable.
    try {
      const m = await api<{ markets: MarketLike[] }>('/api/v1/public/markets')
      pickerOptions.value.markets = marketOptions(m.markets ?? []).map((o) => ({
        value: o.symbol, label: o.label, disabled: !o.selectable,
      }))
    } catch { pickerOptions.value.markets = [] }
    return
  }
  if (props.workspace !== 'admin') return
  try {
    const a = await api<{ adjustments: Record<string, unknown>[] }>(
      '/staff/v1/admin/finance/adjustments?status=proposed')
    pickerOptions.value.adjustments = (a.adjustments ?? []).map((r) => ({
      value: String(r.id),
      label: `${String(r.id).slice(0, 12)} · ${r.direction} ${formatAssetAtomic(r.amount_atomic, r.asset_id)} ${r.asset_id} · ${r.reason ?? ''}`,
    }))
  } catch { pickerOptions.value.adjustments = [] }
  try {
    const e = await api<{ evidence: Record<string, unknown>[] }>(
      '/staff/v1/admin/launch-gates/evidence?status=pending')
    pickerOptions.value.evidence = (e.evidence ?? []).map((r) => ({
      value: String(r.id),
      label: `${String(r.id).slice(0, 12)} · ${r.gate_id} · ${r.kind} · ${r.title ?? ''}`,
    }))
  } catch { pickerOptions.value.evidence = [] }
  try {
    const f = await api<{ fee_policies: Record<string, unknown>[] }>(
      '/staff/v1/admin/finance/fee-policies')
    pickerOptions.value.feePolicies = (f.fee_policies ?? [])
      .filter((r) => r.status === 'proposed')
      .map((r) => ({
        value: String(r.id),
        label: `${String(r.id).slice(0, 12)} · ${r.network}:${r.asset_id} v${r.version} · flat ${formatAssetAtomic(r.flat_atomic, r.asset_id)} + ${r.bps}bps`,
      }))
  } catch { pickerOptions.value.feePolicies = [] }
}
onMounted(loadPickers)
watch(selectedId, loadPickers)

function human(name: string) {
  return name.replace(/_/g, ' ')
}
function fieldValue(f: Field): string | boolean {
  const v = values.value[f.name]
  if (v !== undefined) return v
  if (f.type === 'bool') return false
  if (f.type === 'select') return f.options?.[0] ?? ''
  return ''
}
async function stepUp() {
  error.value = ''
  result.value = ''
  busy.value = true
  try {
    const base = props.workspace === 'trader' ? '/api/v1/auth/step-up' : '/staff/v1/auth/step-up'
    const res = await api<Record<string, unknown>>(base, {
      method: 'POST',
      body: JSON.stringify({ password: stepPassword.value, mfa_code: stepMfa.value }),
    })
    stepPassword.value = ''
    stepMfa.value = ''
    result.value = JSON.stringify(res, null, 2)
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  } finally { busy.value = false }
}
async function submit() {
  const action = selected.value
  if (!action) return
  if (action.confirm && !window.confirm(`${action.label}?`)) return
  error.value = ''
  result.value = ''
  busy.value = true
  try {
    let path = action.path
    const body: Record<string, unknown> = {}
    for (const f of action.fields ?? []) {
      const raw = fieldValue(f)
      if (f.param) {
        path = path.replace(`{${f.name}}`, encodeURIComponent(String(raw).trim()))
        continue
      }
      if (f.type === 'bool') { body[f.name] = raw === true; continue }
      const text = String(raw).trim()
      if (text === '' && !f.required) continue
      if (f.type === 'number') body[f.name] = Number(text)
      else if (f.type === 'csv') body[f.name] = text.split(',').map((s) => s.trim()).filter(Boolean)
      else if (f.type === 'map') {
        const map: Record<string, string> = {}
        for (const line of text.split('\n')) {
          const i = line.indexOf('=')
          if (i > 0) map[line.slice(0, i).trim()] = line.slice(i + 1).trim()
        }
        body[f.name] = map
      } else body[f.name] = text
    }
    const init: RequestInit = { method: action.method }
    if (!(action.method === 'DELETE' && Object.keys(body).length === 0)) init.body = JSON.stringify(body)
    const res = await api<Record<string, unknown>>(path, init)
    result.value = JSON.stringify(res, null, 2)
  } catch (e) {
    error.value = e instanceof ApiFailure ? `${e.message} (${e.code})` : 'unavailable'
  } finally { busy.value = false }
}
</script>

<template>
  <section class="mb-10 rounded-[24px] border border-line bg-surface p-5" id="actions" data-testid="action-panel">
    <h2 class="text-lg font-bold"><NavIcon name="action" />{{ props.t.guiActions }}</h2>
    <p class="mt-1 text-sm text-subdued">{{ props.t.guiActionsNote }} · {{ props.t.foundationNotice }}</p>

    <form class="vx-formcard mt-4 grid gap-3" @submit.prevent="stepUp">
      <h3>{{ props.t.stepUp }}</h3>
      <div class="flex flex-wrap gap-2">
        <input v-model="stepPassword" type="password" required autocomplete="current-password"
          class="rounded-[11px] border border-line px-3 py-2 text-sm" :placeholder="props.t.password" :aria-label="props.t.password" />
        <input v-model="stepMfa" autocomplete="one-time-code"
          class="rounded-[11px] border border-line px-3 py-2 text-sm" :placeholder="props.t.mfaCode" :aria-label="props.t.mfaCode" />
        <button type="submit" class="vx-btn vx-btn-accent" :disabled="busy">{{ props.t.stepUp }}</button>
      </div>
    </form>

    <form class="vx-formcard mt-4 grid gap-3" @submit.prevent="submit">
      <label class="grid gap-1 text-sm">{{ props.t.action }}
        <select v-model="selectedId" class="rounded-[11px] border border-line bg-surface px-3 py-2">
          <option v-for="a in catalog" :key="a.id" :value="a.id">{{ a.label }}{{ a.stepUp ? ` · ${props.t.stepUp}` : '' }}</option>
        </select>
      </label>
      <p class="font-mono text-xs text-subdued">{{ selected.method }} {{ selected.path }}</p>
      <div v-for="f in selected.fields ?? []" :key="f.name" class="grid gap-1 text-sm">
        <label v-if="f.type === 'bool'" class="flex items-center gap-2">
          <input type="checkbox" :checked="fieldValue(f) === true"
            @change="values[f.name] = ($event.target as HTMLInputElement).checked" />
          {{ human(f.name) }}
        </label>
        <template v-else>
          <label :for="`vx-action-${f.name}`">{{ human(f.name) }}{{ f.required ? ' *' : '' }}{{ f.type === 'csv' ? ' (comma-separated)' : f.type === 'map' ? ' (key=value per line)' : '' }}</label>
          <select v-if="f.type === 'picker'" :id="`vx-action-${f.name}`"
            class="rounded-[11px] border border-line bg-surface px-3 py-2" required
            :value="String(fieldValue(f))"
            @change="values[f.name] = ($event.target as HTMLSelectElement).value">
            <option value="" disabled>{{ pickerOptions[f.picker!].length ? props.t.selectRecord : props.t.noPendingRecords }}</option>
            <option v-for="o in pickerOptions[f.picker!]" :key="o.value" :value="o.value" :disabled="o.disabled">{{ o.label }}</option>
          </select>
          <select v-else-if="f.type === 'select'" :id="`vx-action-${f.name}`"
            class="rounded-[11px] border border-line bg-surface px-3 py-2"
            :value="String(fieldValue(f))"
            @change="values[f.name] = ($event.target as HTMLSelectElement).value">
            <option v-for="o in f.options" :key="o" :value="o">{{ o }}</option>
          </select>
          <textarea v-else-if="f.type === 'textarea' || f.type === 'map'" :id="`vx-action-${f.name}`" rows="3"
            class="rounded-[11px] border border-line px-3 py-2" :required="f.required"
            :value="String(fieldValue(f))"
            @input="values[f.name] = ($event.target as HTMLTextAreaElement).value" />
          <input v-else :id="`vx-action-${f.name}`"
            :type="f.type === 'number' ? 'number' : 'text'"
            class="rounded-[11px] border border-line px-3 py-2" :required="f.required"
            :value="String(fieldValue(f))"
            @input="values[f.name] = ($event.target as HTMLInputElement).value" />
        </template>
      </div>
      <button type="submit" class="vx-btn vx-btn-dark w-fit" :disabled="busy">{{ props.t.submit }}</button>
    </form>

    <div v-if="props.workspace === 'admin'" class="mt-4 flex flex-wrap gap-2 text-sm">
      <a v-for="kind in ['operations', 'trial_balance', 'reconciliation', 'journals']" :key="kind"
        class="vx-btn" :href="`/staff/v1/admin/reports?type=${kind}&format=csv`">
        {{ props.t.downloadCsv }} · {{ kind }}
      </a>
    </div>
    <p v-if="error" role="alert" class="mt-3 text-sm font-semibold text-red-700">{{ error }}</p>
    <pre v-if="result" class="mt-3 overflow-auto whitespace-pre-wrap rounded-[11px] border border-line p-3 text-xs">{{ result }}</pre>
  </section>
</template>
