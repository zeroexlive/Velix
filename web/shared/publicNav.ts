// V10 navbar / footer route registry (PUBLIC-SITE-V10.md).
// Single source of truth for the homepage header menus and footer groups.
// Every entry carries the canonical registry route; `href` is how the
// single-page shell resolves it today:
//   - public routes  -> hash route `#/<slug>`, rendered by PublicPanel
//   - trader routes  -> `#trade`, the trader section (TraderPanel is one
//     shell section, not hash-routed per page)
//   - register/login -> `#auth`, the shell auth section
// No `#` placeholder links: every href resolves to a real shell section.
// Trader routes are NOT faked as public pages; the canonical route is
// kept in `route` so a future per-page router can use it directly.

export interface NavLink {
  route: string
  key: string
  href: string
}

export interface NavGroup {
  titleKey: string
  links: NavLink[]
}

const pub = (route: string, key: string): NavLink => ({
  route,
  key,
  href: `#/${route.replace(/^\//, '')}`,
})
const trader = (route: string, key: string): NavLink => ({ route, key, href: '#trade' })
const auth = (route: string, key: string): NavLink => ({ route, key, href: '#auth' })

export const NAV_MENU: NavGroup[] = [
  { titleKey: 'buyCrypto', links: [pub('/buy-crypto', 'buyCrypto')] },
  { titleKey: 'markets', links: [pub('/markets', 'markets')] },
  {
    titleKey: 'trade',
    links: [trader('/app/spot', 'spotTrading'), pub('/demo-trading', 'demoTrading')],
  },
  {
    titleKey: 'strategies',
    links: [
      pub('/copy-trading', 'copyTrading'),
      pub('/dca', 'dca'),
      trader('/copy-portfolio', 'copyPortfolio'),
      trader('/dca-plans', 'dcaPlans'),
      trader('/lead-dashboard', 'leadDashboard'),
    ],
  },
  {
    titleKey: 'events',
    links: [
      pub('/events', 'events'),
      pub('/referral', 'referral'),
      pub('/affiliate', 'affiliate'),
    ],
  },
  {
    titleKey: 'more',
    links: [
      pub('/download', 'downloadApp'),
      pub('/fees', 'fees'),
      pub('/affiliate', 'affiliate'),
      pub('/referral', 'referral'),
      pub('/developer', 'developer'),
      pub('/listing', 'listing'),
      pub('/about', 'about'),
      pub('/announcements', 'announcements'),
      pub('/careers', 'careers'),
      pub('/terms', 'legal'),
      pub('/privacy', 'legal'),
      pub('/risk-disclosure', 'legal'),
      pub('/help-public', 'helpCenter'),
      pub('/faq', 'faq'),
      pub('/support-inquiry', 'inquiry'),
      pub('/feedback', 'feedback'),
      pub('/official-verify', 'officialVerify'),
      pub('/network-status', 'networkStatus'),
      pub('/status', 'systemStatus'),
      pub('/trust-center', 'trustCenter'),
      pub('/reserves', 'reserves'),
      pub('/community', 'community'),
    ],
  },
]

// Header primary links: Buy crypto, Markets, plus the grouped menus.
export const NAV_PRIMARY: NavLink[] = [pub('/buy-crypto', 'buyCrypto'), pub('/markets', 'markets')]

// Hero CTAs (V10): Create account -> /register, Explore markets -> /markets.
export const HERO_CTAS = {
  createAccount: auth('/register', 'createAccount'),
  exploreMarkets: pub('/markets', 'exploreMarkets'),
}

// Product shortcuts (V10): Spot, Copy, DCA, Referral. Referral is shown
// only when the referral program is enabled; the shell checks the public
// fees endpoint's referral_commission.enabled flag before rendering it.
export const PRODUCT_SHORTCUTS: NavLink[] = [
  trader('/app/spot', 'spotTrading'),
  pub('/copy-trading', 'copyTrading'),
  pub('/dca', 'dca'),
  pub('/referral', 'referral'),
]

export const FOOTER_GROUPS: NavGroup[] = [
  {
    titleKey: 'company',
    links: [
      pub('/about', 'about'),
      pub('/announcements', 'announcements'),
      pub('/careers', 'careers'),
      pub('/terms', 'legal'),
      pub('/privacy', 'legal'),
      pub('/risk-disclosure', 'legal'),
    ],
  },
  {
    titleKey: 'products',
    links: [
      pub('/buy-crypto', 'buyCrypto'),
      pub('/markets', 'markets'),
      trader('/app/spot', 'spotTrading'),
      pub('/copy-trading', 'copyTrading'),
      pub('/dca', 'dca'),
      pub('/demo-trading', 'demoTrading'),
    ],
  },
  {
    titleKey: 'services',
    links: [
      pub('/download', 'downloadApp'),
      pub('/fees', 'fees'),
      pub('/affiliate', 'affiliate'),
      pub('/referral', 'referral'),
      pub('/developer', 'developer'),
      pub('/listing', 'listing'),
    ],
  },
  {
    titleKey: 'events',
    links: [pub('/events', 'events'), pub('/community', 'community')],
  },
  {
    titleKey: 'trustSupport',
    links: [
      pub('/help-public', 'helpCenter'),
      pub('/faq', 'faq'),
      pub('/support-inquiry', 'inquiry'),
      pub('/feedback', 'feedback'),
      pub('/official-verify', 'officialVerify'),
      pub('/network-status', 'networkStatus'),
      pub('/status', 'systemStatus'),
      pub('/trust-center', 'trustCenter'),
      pub('/reserves', 'reserves'),
    ],
  },
]

// New i18n keys added by V18 whose non-English values are English pending
// native review. The frontend falls back to English for them; they are
// never presented as translated. See docs/public-site.md.
// New i18n keys added by V19 whose non-English values are English pending
// native review. The frontend falls back to English for them; they are
// never presented as translated. See docs/verification.md (V19).
export const V19_FALLBACK_EN_KEYS = [
  'announcementCategoryListing',
  'announcementCategoryDelisting',
  'announcementCategoryMaintenance',
  'announcementCategoryPolicy',
  'announcementCategoryGeneral',
]

export const V20_FALLBACK_EN_KEYS = [
  'markRead',
  'lastActive',
  'copyTxId',
  'cancelOrder',
  'backToHelp',
  'backToEvents',
  'viewCampaign',
  'joinCampaign',
  'verifyProof',
  'startCopying',
  'searchTrader',
  'sortBy',
  'mfaRecoveryHint',
  'reopenHint',
  'subscribeUnavailable',
  'viewSchedule',
  'networkFee',
  'contactSupport',
  'viewProgramTerms',
  'myReferrals',
  'viewApiDocs',
  'viewSecurity',
  'viewReserveDisclosures',
  'readStrategyRisks',
  'readDcaGuide',
  'signInToViewTickets',
  'assignToMe',
  'resolveCase',
  'escalate',
  'attachFile',
  'removeAddress',
  'copyAddress',
  'ipAllowlist',
  'dateFrom',
  'dateTo',
  'copyText',
  'viewEvents',
  'nativeBalance',
  'scheduleVersion',
  'severity',
  'team',
  'requirement',
  'cooldown',
  'label',
  'policy',
  'biography',
  'tradingApproach',
  'acceptAgreement',
  'nextRun',
  'spent',
  'amountPerRun',
  'fieldName',
  'fieldWebsite',
  'fieldAudience',
  'fieldProject',
  'fieldSymbol',
  'fieldContract',
  'fieldDescription',
  'copied',
  'saved',
  'side',
  'withdrawalHold',
  'orderType',
  'timeInForce',
]

export const V21_FALLBACK_EN_KEYS = [
  'createMarket',
  'marketSymbol',
  'baseAsset',
  'quoteAsset',
  'tickAtomic',
  'lotAtomic',
  'minNotionalAtomic',
  'joinedCampaign',
  'claimEarnings',
  'noClaimableEarnings',
  'claimRecorded',
  'cancelAllOrders',
  'cancelledOrders',
  'previewTransfer',
  'previewCopy',
  'previewResult',
  'timezone',
  'keyExpiry',
  'rotateKey',
  'keyRotated',
  'expiresAt',
  'editLabel',
  'saveLabel',
  'closureReason',
  'lookupType',
  'lookupReference',
  'lookupNetwork',
  'linkTicket',
  'ticketLinked',
  'slaBreaches',
  'viewBreaches',
  'kbCategory',
  'blacklistNetwork',
  'reward',
  'viewOpenApi',
  'openExplorer',
  'marketCreated',
]

// V22 fallback keys: English in all 9 locales, unreviewed.
export const V22_FALLBACK_EN_KEYS = [
  'viewLedger',
  'viewTransfers',
  'createRole',
  'roleName',
  'roleReason',
  'editRole',
  'deleteRole',
  'assignRoles',
  'acknowledge',
  'acknowledgedBy',
  'alerts',
  'attempts',
  'fills',
  'ledgerEntries',
  'roleCreated',
  'roleUpdated',
  'roleDeleted',
  'roleAssigned',
  'customRole',
  'builtInRole',
  'customRoleNote',
]

// V24 fallback keys: English in all 9 locales, unreviewed.
export const V24_FALLBACK_EN_KEYS = [
  'selectMarket',
  'dcaInterval',
  'dcaAnchorUtc',
  'dcaTotalCap',
  'dcaPlanCreated',
  'noSelectableMarkets',
]

export const V18_FALLBACK_EN_KEYS = [
  'copyTraderDetail',
  'leaderNotFound',
  'announcementNotFound',
  'notFoundHint',
  'backToAnnouncements',
  'backToCopyTrading',
  'followers',
  'localFills',
  'performance',
  'performanceUnavailable',
  'riskDisclosure',
  'viewRiskDisclosure',
  'volumeAtomic',
  'earningsAtomic',
  'publishedAt',
  'localeFallbackEn',
]

// New i18n keys added by V10 whose non-English values are English pending
// native review. The frontend falls back to English for them; they are
// never presented as translated. See docs/public-site-v10.md.
export const V10_FALLBACK_EN_KEYS = [
  'spotTrading',
  'marketTabHot',
  'marketTabNew',
  'marketTabGainers',
  'marketTabLosers',
  'marketTabVolume',
  'marketsRankingNote',
  'sparklineUnavailable',
  'openDemoTerminal',
  'resetDemoBalance',
  'demoResetConfirm',
  'viewDepositGuide',
  'exploreSpotMarkets',
  'contactRecruiting',
  'recruitingUnavailable',
  'refreshNetworkStatus',
  'viewSystemStatus',
  'verifyChannelAction',
  'viewAnnouncements',
  'homeFaqSeedNote',
  'more',
  'tradeMenu',
  'strategiesMenu',
  'eventsMenu',
  'moreMenu',
]
