<script setup lang="ts">
import { computed } from 'vue'

// Menu/submenu icons: inline SVG only (no emoji, no icon font/CDN),
// stroke currentColor so they follow light/dark + active states,
// aria-hidden decorative (the menu label carries the meaning),
// RTL-safe (symmetric glyphs, margin-inline via .vx-navicon CSS).
const props = defineProps<{ name: string }>()

const paths: Record<string, string[]> = {
  home: ['M4 11l8-7 8 7', 'M6 9v10h12V9'],
  chart: ['M4 20V10', 'M10 20V4', 'M16 20v-8', 'M22 20H2'],
  trade: ['M4 7h13l-3-3', 'M20 17H7l3 3'],
  strategy: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18', 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8', 'M12 12h.01'],
  calendar: ['M4 6h16v14H4z', 'M4 10h16', 'M8 3v4', 'M16 3v4'],
  users: ['M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7', 'M3 20c0-3 3-5 6-5s6 2 6 5', 'M16 5a3.5 3.5 0 0 1 0 6', 'M18 15c2 .6 3 2.2 3 5'],
  grid: ['M4 4h7v7H4z', 'M13 4h7v7h-7z', 'M4 13h7v7H4z', 'M13 13h7v7h-7z'],
  wallet: ['M3 7a2 2 0 0 1 2-2h13v3', 'M3 7v10a2 2 0 0 0 2 2h15a1 1 0 0 0 1-1v-8a1 1 0 0 0-1-1H5a2 2 0 0 1-2-2', 'M16 14h.01'],
  deposit: ['M12 3v12', 'M6 10l6 6 6-6', 'M4 21h16'],
  withdraw: ['M12 15V3', 'M6 8l6-6 6 6', 'M4 21h16'],
  list: ['M8 6h13', 'M8 12h13', 'M8 18h13', 'M3.5 6h.01', 'M3.5 12h.01', 'M3.5 18h.01'],
  doc: ['M7 3h7l5 5v13H7z', 'M14 3v5h5', 'M10 13h6', 'M10 17h6'],
  shield: ['M12 3l7 3v6c0 4-3 7-7 9-4-2-7-5-7-9V6z', 'M9 12l2 2 4-4'],
  key: ['M14 10a4 4 0 1 0-4 4c.5 0 1-.1 1.4-.3L21 4', 'M17 7l3 3', 'M14 10l3 3'],
  code: ['M8 6l-6 6 6 6', 'M16 6l6 6-6 6'],
  bell: ['M6 16v-5a6 6 0 0 1 12 0v5l1.5 3h-15z', 'M10 21a2 2 0 0 0 4 0'],
  ticket: ['M4 8a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v2a2 2 0 0 0 0 4v2a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-2a2 2 0 0 0 0-4z', 'M13 6v2', 'M13 11v2', 'M13 16v2'],
  gear: ['M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6', 'M12 2v3', 'M12 19v3', 'M2 12h3', 'M19 12h3', 'M4.5 4.5l2 2', 'M17.5 17.5l2 2', 'M19.5 4.5l-2 2', 'M6.5 17.5l-2 2'],
  user: ['M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8', 'M4 21c0-4 4-6 8-6s8 2 8 6'],
  id: ['M3 6h18v12H3z', 'M7 10a2 2 0 1 0 0 4 2 2 0 0 0 0-4', 'M13 10h5', 'M13 14h5'],
  book: ['M6 3h13v18H6a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2', 'M4 17a2 2 0 0 1 2-2h13'],
  layers: ['M12 3l9 5-9 5-9-5z', 'M3 13l9 5 9-5'],
  lock: ['M6 11h12v10H6z', 'M9 11V7a3 3 0 0 1 6 0v4'],
  search: ['M11 5a6 6 0 1 0 0 12 6 6 0 0 0 0-12', 'M16 16l5 5'],
  megaphone: ['M3 11v3l4 1 11 5V5L7 10z', 'M7 15v5a1 1 0 0 0 2 0v-4'],
  mail: ['M3 6h18v12H3z', 'M3 7l9 6 9-6'],
  flag: ['M5 21V4', 'M5 5h12l-2.5 4L17 13H5'],
  refresh: ['M20 12a8 8 0 1 1-2.3-5.6', 'M20 3v5h-5'],
  menu: ['M4 7h16', 'M4 12h16', 'M4 17h16'],
  sun: ['M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8', 'M12 2v2', 'M12 20v2', 'M2 12h2', 'M20 12h2', 'M4.5 4.5l1.5 1.5', 'M18 18l1.5 1.5', 'M19.5 4.5L18 6', 'M6 18l-1.5 1.5'],
  moon: ['M20 14A8 8 0 1 1 10 4a6.5 6.5 0 0 0 10 10'],
  help: ['M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16', 'M9.5 9.5A2.5 2.5 0 1 1 12 12v2', 'M12 17h.01'],
  gift: ['M4 11h16v9H4z', 'M12 11v9', 'M4 7h16v4H4z', 'M12 7a3 3 0 1 1 3-3c0 2-3 3-3 3', 'M12 7a3 3 0 1 0-3-3c0 2 3 3 3 3'],
  download: ['M12 3v11', 'M6 10l6 6 6-6', 'M4 21h16'],
  globe: ['M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16', 'M4 12h16', 'M12 4c2.5 2.3 3.5 5 3.5 8S14.5 17.7 12 20c-2.5-2.3-3.5-5-3.5-8S9.5 6.3 12 4'],
  scale: ['M12 4v16', 'M6 20h12', 'M6 7l-3 6a3.5 3.5 0 0 0 6 0z', 'M18 7l-3 6a3.5 3.5 0 0 0 6 0z', 'M3 7h18'],
  star: ['M12 3l2.7 5.6 6.1.8-4.5 4.2 1.1 6-5.4-3-5.4 3 1.1-6L3.2 9.4l6.1-.8z'],
  play: ['M7 4l13 8-13 8z'],
  briefcase: ['M3 8h18v12H3z', 'M9 8V5h6v3', 'M3 13h18'],
  check: ['M5 13l4 4L19 7'],
  alert: ['M12 4L2 20h20z', 'M12 10v5', 'M12 18h.01'],
  ban: ['M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16', 'M6 6l12 12'],
  link: ['M10 14a4 4 0 0 0 6 0l3-3a4 4 0 0 0-6-6l-1.5 1.5', 'M14 10a4 4 0 0 0-6 0l-3 3a4 4 0 0 0 6 6L12.5 17.5'],
  pulse: ['M3 12h4l3-8 4 16 3-8h4'],
  coins: ['M9 8a5 5 0 1 0 0 10 5 5 0 0 0 0-10', 'M15 5a5 5 0 0 1 3 9'],
  eye: ['M2 12s3.5-6 10-6 10 6 10 6-3.5 6-10 6S2 12 2 12', 'M12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6'],
  clock: ['M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16', 'M12 8v4l3 2'],
}

const aliases: Record<string, string> = {
  buyCrypto: 'coins', markets: 'chart', trade: 'trade', spot: 'trade',
  strategies: 'strategy', strategyAdmin: 'strategy', copyTrading: 'users',
  dca: 'clock', events: 'calendar', referral: 'gift', userDashboard: 'grid',
  dashboard: 'grid', balances: 'wallet', wallet: 'wallet', deposits: 'deposit',
  deposit: 'deposit', withdrawals: 'withdraw', withdraw: 'withdraw',
  orders: 'list', ordersHistory: 'list', reports: 'doc', security: 'shield',
  securityCenter: 'shield', apiKeys: 'key', api: 'key', apiManagement: 'key',
  notifications: 'bell', tickets: 'ticket', ticketQueue: 'ticket',
  settings: 'gear', profile: 'user', vouchers: 'ticket',
  identification: 'id', addresses: 'book', addressBook: 'book',
  subAccounts: 'layers', overview: 'grid', operationsOverview: 'grid',
  users: 'users', staff: 'users', staffAccounts: 'users', gates: 'lock', launchGates: 'lock', audit: 'search',
  auditTrail: 'search', content: 'megaphone', announcements: 'megaphone',
  email: 'mail', emailDelivery: 'mail', queue: 'list', lookup: 'search',
  escalations: 'flag', macros: 'book', coverage: 'grid', growth: 'chart',
  finance: 'coins', financeTitle: 'coins', refresh: 'refresh', menu: 'menu',
  signIn: 'user', signUp: 'user', home: 'home', publicSite: 'home',
  fees: 'coins', systemStatus: 'pulse', status: 'pulse',
  networkStatus: 'globe', helpCenter: 'help', help: 'help', faq: 'help',
  strategyRisk: 'alert', about: 'doc', trustCenter: 'shield',
  reserves: 'coins', affiliate: 'gift', careers: 'briefcase',
  community: 'users', downloadApp: 'download', download: 'download',
  developer: 'code', listing: 'list', legal: 'scale', terms: 'scale',
  privacy: 'lock', riskDisclosure: 'alert', demoTrading: 'play',
  demo: 'play', officialVerify: 'check', feedback: 'megaphone',
  inquiry: 'mail', supportInquiry: 'mail', details: 'list',
  openOrders: 'list', verification: 'id', verificationQueue: 'id',
  closure: 'ban', accountClosure: 'ban', attachments: 'doc',
  knowledge: 'book', knowledgeBase: 'book', incidents: 'alert',
  blacklist: 'ban', journals: 'doc', monitoring: 'pulse',
  webhooks: 'link', custody: 'shield', custodyHealth: 'shield',
  policies: 'scale', sla: 'clock', csProfile: 'user', favorites: 'star',
  support: 'ticket', adminTitle: 'grid', transfers: 'trade',
  sun: 'sun', moon: 'moon',
}

const d = computed(() => paths[aliases[props.name] ?? props.name] ?? paths.grid!)
</script>

<template>
  <svg
    class="vx-navicon" viewBox="0 0 24 24" fill="none" stroke="currentColor"
    stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"
    aria-hidden="true" focusable="false"
  >
    <path v-for="(p, i) in d" :key="i" :d="p" />
  </svg>
</template>
