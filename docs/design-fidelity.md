# Design fidelity pass — 2026-12-07

Reference: pack `Velix-Exchange/` previews (151), `editorial-theme.css`,
`bento-theme.css`, `ui-prototype.html`, DESIGN-SYSTEM-v7/v8.
Previews contain synthetic balances/prices: layout/style matched, their
data never imported. Screenshots (outside repo):
`~/workspace/your_files/velix-fidelity/` incl. side-by-side home/admin.

## Tokens
Exact editorial light tokens in `web/shared/style.css`: canvas `#f4f4ef`,
surface `#fff`, surface2 `#eeefe9`, border `#dfe3d9`, text `#131a15`,
muted `#626d62`, green `#246344`, accent `#b7f99b`, red `#a92d45`;
panel radius 22px, hero/auth 32px, input 11px, pill buttons, content
1390px, nav 80px, hero type clamp(56px,6.1vw,96px)/-.079em, eyebrow
10px/.15em, table cell 16px 18px. Staff rail 248px + 65px top bar from
`ui-prototype.html`. Font: pack stack Inter/system (no licensed font
supplied — deviation remains).

## Assets
Integrated exactly (SHA-256 verified): logo, trade + trade-small,
identity + identity-small (auth), wallet + wallet-small
(portfolio/shortcuts), security + security-small (security/shortcuts).
Binary WebP are local-only for snapshot push (like trade.webp).
`art-atlas.png` stays reference-only: original generated source atlas,
not a shipped screen asset (DESIGN-SYSTEM-v7).

## Per surface
- Public home: matched — top nav, editorial hero (exact art, headline,
  CTAs, VELIX/01 tag), 4 shortcut cards with small art. Deviations:
  locale selector added; shortcut labels use existing i18n keys;
  announcements/markets sections are the functional PublicPanel below,
  not the preview's separate page.
- Auth: matched structure — split card, identity art + caption,
  form column. Deviation: form fields/tabs are the functional
  AuthPanel (more states than preview sign-in).
- Trader spot (round 2): terminal grid per preview — trade bar
  (local last/24h change/high/low/volume + labelled Ourbit reference),
  order book column (real depth, depth shading, cumulative total, mid),
  chart column (SVG candles from real local klines; labelled Ourbit
  reference candles only when local empty; honest empty state),
  order entry below chart (round 3: dual buy/sell panels each with
  price/quantity, % slider + 0/25/50/75/100 over real available balance,
  disabled when signed out/zero/market disabled; advanced fields kept
  shared below), favorites star + filter (localStorage), depth
  aggregation toggle (0.01/0.1/1/10 grouping),
  markets column (search, real tickers) + recent local trades.
  Responsive: 2-col <=1023px, 1-col <=760px. No fake prices/balances:
  disabled market shows dashes/empty states, unlike preview fixtures.
  Chart (round 3): price axis labels + gridlines, time axis labels,
  volume bars from real local klines only (reference candles draw no
  volume — provider volume is not Velix volume).
- Admin/CS: matched console chrome — rail, top bar, DEMO badge,
  eyebrow + heading. Deviation: rail lists implemented panels only
  (preview lists all 122 screens). Round 2: overview metric cards +
  activity bars from real aggregates only (customers/orders/tickets/
  reconciliation; zero/empty honest). Round 3: 14-day time-series
  grouped bars (orders/trades/tickets per UTC day) from real stored
  timestamps via overview `activity_series`; zero days stay zero.
  Preview numbers are synthetic, not used.
- Mobile/RTL: hero stacks, fa RTL mirrors (verified screenshot).
  Round 2: hamburger menu <=760px with nav links; dark theme toggle
  (exact pack dark tokens, persisted localStorage, ?theme= override,
  RTL-safe) in trader nav + staff top bar. Portfolio donut (round 2)
  on dashboard/balances from real balances valued in USDT via local
  last trade only; unpriced assets listed valuation-unavailable;
  zero portfolio = empty ring, no fake allocation.

## Remaining deviations
Superseded by the final summary at the end of this document (batch 8):
all 151 preview files audited; licensed font and the other listed
deviations remain.

## Per-screen audit batch 1 (12 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity4/` (preview left, ours right).
Common pattern applied: page head (large title + subtitle + pill
actions), split-art banner, table card with filters/status pills.
Audited so far: home, spot, admin overview (rounds 1-3) + batch 1
below = 15 of 151 previews; remaining screens not yet audited.

- markets: close — cards + directory table (Spot/Favorites/USDT,
  search, Trade pill); only ETH/SOL markets exist, disabled, prices
  dash (preview BNB/TRX/TON + prices are synthetic, not imported);
  public section chip nav is extra chrome.
- fees: close — banner (trade art) + filter + maker/taker % table
  from real market policy; no network-fee/effective-date columns
  (no approved network-fee policy to publish).
- about: close — identity banner + summary; extra chip nav and
  empty-published line below.
- help-public: close — identity banner + directory search/category
  + Article/Category/Updated table; empty (nothing published).
- overview (dashboard): close — Account overview head + actions,
  portfolio card (wallet art, dash total, no balances), allocation
  donut empty ring, Available/In orders/Pending cards, asset table;
  trader tab bar is extra chrome; Pending has no real source (dash).
- balances: close — Wallet balances head + Deposit/Withdraw/Hide
  zero/View history, portfolio + allocation, metric cards, search +
  hide-zero table; statement section below is extra.
- order-history: close — filters (pair/status, CSV export) + table
  ID/Pair/Side/Price/Quantity/Filled%/Status pill; empty (no orders);
  price/qty are ticks/lots as stored, date-range filter absent.
- security: close — banner (security art) + method/status table
  from real security summary; change-password form + login history
  below (preview actions are separate screens).
- profile (settings): deviation — banner (identity art) + profile
  card, but display-name/time-zone/save are not implemented (only
  language/settings note); recorded, not faked.
- referral-dashboard: close — wallet banner + copy-link action +
  masked referral table (ID/Updated/Status); commission/verify/
  affiliate forms below are extra functional sections.
- login: close — identity split, "Make it yours.", eyebrow, large
  Sign in, email/password placeholders, dark submit, Create account
  + Forgot password pills; MFA field + verify link are extra states.
- register: close — same split, Create account, confirm password +
  accept-terms added to match preview, Sign in pill; referral-code
  field is extra.

## Per-screen audit batch 2 (13 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity5/` (preview left, ours right).
Audited so far: 15 (rounds 1-3 + batch 1) + 13 below = 28 of 151
previews; remaining screens not yet audited. Honest empty/disabled
states throughout; no preview balances/prices/records imported.

- deposit: close — page head, wallet banner "Fund your spot account",
  select-route card + deposit-information KV card, history table;
  networks disabled, no address/QR shown until Custodium active.
- withdraw: close — page head, wallet banner, request form +
  review-before-confirmation KV (destination/memo/amount/fee/net),
  withdrawals disabled, fee unavailable without approved policy.
- address-book: close — wallet banner "Manage destinations" +
  table (network/address/memo/usable date); empty, no sample rows;
  label/edit/remove actions absent (add via withdraw form).
- transfers: close — wallet banner + filter form (recipient 10-digit
  UID/asset/amount) + transfer table; empty, sandbox-only.
- buy-crypto (convert): close — identity banner + directory table of
  real assets; fiat not in scope, no conversion quote faked.
- demo-trading: close — DEMO banner kept, identity banner, virtual
  balances/orders tables; synthetic demo data labelled DEMO only.
- copy-trading: close — identity banner, real leader cards only
  (empty directory, no illustrative profiles), activity table;
  strategies disabled by default.
- dca: close — trade banner, ETH/SOL cards only (preview BTC card
  excluded: no BTC in Velix), plans table; disabled by default.
- api-keys: close — page head, security banner, filter/create row +
  table (label/scopes/updated/status/revoke); secret shown once only.
- notifications: close — page head, table (event/category/time/
  status/action), mark-all-read, preferences card below; empty.
- tickets: close — page head, identity banner, filter + table
  (ID/subject/priority/status/open), new-ticket + thread cards; empty.
- download: close — identity banner + directory table; no native
  release published, honest empty (no fake download links).
- community: close — identity banner + directory table; no channels
  published, honest empty.

## Per-screen audit batch 3 (14 screens, admin + CS)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity6/` (preview left, ours right;
screenshot session unauthenticated staff, honest sign-in/no-results,
populated tables API-tested). Audited so far: 28 + 14 below = 42 of
151 previews. Admin overview was already counted in rounds 1-3;
email-health has no pack preview (deviation: metric cards + masked
recent table in console pattern, SMTP unconfigured = unavailable).
CS redaction preserved (masked email/UID, memo_present only upstream);
no preview records imported.

- users: close — filter row + table UID/masked email/verification/
  created/status pill + row count; no export/open-customer action.
- admin-markets: close — table pair/tick/lot/min-notional (atomic as
  stored)/status; create/edit absent (operator config, halt/resume API).
- staff: close — new Staff tab, table masked email/roles/MFA/status;
  invite/role-edit forms absent in GUI (API + step-up only).
- audit: close — table actor/action/target/time; filter/export absent.
- content (announcements): close — table title/slug/updated/status;
  create/publish forms absent in GUI (API maker-checker only).
- journals: close — table ID/operation/actor/created from real ledger
  journals; debit/credit columns absent (lines not in list payload).
- admin-withdrawals: close — finance table ID/UID/network/asset/
  amount/status + reconciliation/treasury cards; review actions API-only.
- admin-growth: close — table category/subject/status/action for
  policy/affiliate/payout review; stats/abuse remain JSON detail.
- monitoring: deviation — key/value table of real monitoring payload,
  not preview chart layout.
- cs-queue: close — amber CS notice + table ID/subject/priority/
  assignee/status/Open ticket + row count; queue filter absent.
- cs-ticket: close — case workspace split: conversation (internal
  notes highlighted, never customer-visible) + case-information KV;
  escalate/resolve actions API-only in GUI.
- lookup: close — filter row + redacted key/value result table;
  exact-match only, no sample results.
- knowledge: close — table subject/category/updated/status + create
  form below; empty (nothing published/seeded).
- sla: close — table priority/status/overdue-breach count from real
  tickets + operator policies; no policy = honest empty, median
  response not computed.

## Per-screen audit batch 4 (15 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity7/` (preview left, ours right).
Audited so far: 42 + 15 below = 57 of 151 previews. Honest
draft/unavailable states throughout; no preview records imported.
7 new i18n keys x9 locales (317/locale, unreviewed).

- terms/privacy/risk-disclosure: close — identity banner + information
  card with draft notice; legal text draft-only, not approved.
- reserves: close — security banner + directory table; evidence
  unavailable, no reserve figures shown.
- events: close — wallet banner + directory table; nothing published.
- careers: close — identity banner + directory table; no jobs published.
- listing: close — identity banner + enter-details/before-you-submit
  split form; submission does not guarantee listing.
- official-verify: close — identity banner + split verify form;
  exact-match only, registry may be empty.
- verification: close — identity banner + records table; KYC
  undecided, records-only, no false approval.
- account-closure: close — identity banner + split form requiring
  typed CLOSE confirmation + before-you-submit card.
- statements: close — statements & exports table card + CSV download
  from own journal lines; empty when no entries.
- rewards: close — wallet banner + directory table from real referral
  records; commission policy disabled by default, no fake rewards.
- recover: close — auth split, recover-account request view separate
  from reset; email delivery state shown honestly.
- reset: close — auth split, token + new-password confirm view.
- mfa: close — two-factor verification heading/label on enrolment and
  login code field; recovery codes shown once after enrolment.

## Per-screen audit batch 5 (20 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity8/` (preview left, ours right).
Audited so far: 57 + 20 below = 77 of 151 previews. Honest
empty/disabled states throughout; no preview records imported.
17 new i18n keys x9 locales (334/locale, unreviewed; fa translated,
other locales English pending native review).

- adjustments/approval-detail: close — table card + approval-detail/
  guardrails split; no list endpoint, honest empty (maker-checker
  actions API-only).
- admin-copy/admin-dca/admin-strategy-runs: close — strategy tab now
  copy/DCA/runs table cards from real overview counts (JSON dump
  removed); strategies disabled by default.
- admin-deposits/admin-orders/admin-trades: close — new surveillance
  tabs, table card + guardrails, real staff APIs, empty honest.
- admin-login: close — existing staff sign-in split (mandatory MFA);
  no separate preview chrome reproduced.
- affiliate: close — identity banner + enter-details/before-you-submit
  split; public interest via inquiry intake, commission disabled.
- announcements/announcement-detail: close — stay-informed banner,
  category/search filters, table + detail card; empty published.
- assets: close — assets & networks tab table from real registry;
  USDT unverified/enable-refused, variants disabled.
- blacklist: close — manual blacklist table card (subject/reason/
  status) replacing list/JSON; maker-checker propose form kept.
- copy-detail/copy-history/copy-portfolio/copy-setup/copy-trader:
  close — activity-records table cards per sub-screen from real
  subscriptions; disabled/empty honest, no illustrative profiles.
- cs-deposit: close — deposit investigation tab, exact-ID lookup,
  redacted KV result; CS financial mutations still denied.

## Per-screen audit batch 6 (25 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity9/` (preview left, ours right;
staff screenshot session unauthenticated, honest sign-in/no-results,
populated tables API-tested). Audited so far: 77 + 25 below = 102 of
151 previews. Honest empty/disabled/draft states throughout; no
preview records imported. 16 new i18n keys x9 locales (350/locale,
unreviewed; fa translated, other locales English pending review).

- cs-login: close — existing staff sign-in split, mandatory MFA;
  no separate preview chrome reproduced.
- cs-overview: close — new Support workspace tab: metric cards from
  real CS overview counts, queue table, priority-queue counts;
  ticket-volume chart absent (no time-series source claimed).
- cs-new: close — create-support-case split form (UID/category/
  subject/body/priority) wired to POST /staff/v1/cs/tickets +
  before-you-submit guardrails card.
- cs-order/cs-user/cs-withdrawal/cs-strategy: close — investigation
  tabs, exact-ID/UID lookup against redacted CS endpoints,
  restricted-evidence KV result; CS financial mutations still denied.
- cs-profile: close — support-profile tab from real CS profile API
  (account/active sessions KV); preference editing API-only.
- custody-health: close — Custodium integration table card
  (network/asset/status) + guardrails/health line; unknown never green.
- gas: close (V16) — dedicated gas endpoint (per native network:
  network/asset/status/threshold/top-up amount/top-up) + policy
  proposal form; native balances stay `unknown` and top-ups
  `unavailable` without deployed Custodium, none faked.
- fee-tiers: close — fee-schedules table (pair/maker/taker/status)
  from real market fee policy; version/effective-date columns absent
  (no versioned schedule published).
- dca-create/dca-detail/dca-history/dca-plans: close — activity
  table cards per sub-screen from real plans; strategies disabled by
  default, ETH/SOL only, no BTC card.
- deposit-detail: close — record-summary KV + restricted-evidence
  card from selected real deposit; event timeline absent.
- deposit-history: close — history table with view-detail action;
  confirmations column absent (not in payload).
- developer: close — identity banner + information card; API keys
  remain in trader panel, no fake docs links.
- escalations: close — escalation table already in CS panel
  (subject/status/assignee); team filter absent.
- event-detail: close — campaign-detail banner + information card
  from real events API; empty when nothing published.
- faq: close — identity banner + search/category article table;
  empty published, no seeded questions.
- feedback: close — identity banner + enter-details/before-you-submit
  split form with consent-gated intake.
- help/help-article: close — help-center banner + directory/article
  table from published help records; empty honest.
- home-full: deviation — hero/shortcuts/auth/public sections exist
  as stacked panels, not the preview's single full-page marketing
  sequence (markets/community/FAQ sections are panels below).

## Per-screen audit batch 7 (26 screens)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity10/` (preview left, ours right;
staff/trader screenshot sessions unauthenticated, honest sign-in/empty,
populated tables API-tested). Audited so far: 102 + 26 below = 128 of
151 previews. Honest empty/disabled/draft states throughout; no
preview records imported. 16 new i18n keys x9 locales (366/locale,
unreviewed; fa translated, other locales English pending review).

- incidents: close — incidents & maintenance table card + guardrails
  from real admin incidents API; create form kept below.
- lead-apply: close — become-a-lead-trader split form/guardrails in
  strategy panel; strategies disabled by default, no fake approval.
- lead-dashboard/lead-earnings: close — activity table cards from
  real leader-dashboard/earnings APIs; performance unavailable,
  no profit share, empty/disabled honest.
- macros: close — reply-templates table + row count + CS guardrails.
- market-maker: close — new admin market-maker-controls tab, table
  card + guardrails from real programmes API; disabled honest.
- network-status: close — identity banner + directory table
  (asset/network/deposit/withdrawal status); unknown never green.
- open-orders: close — open-orders table card from real orders
  (open/partial/pending-trigger only); empty honest.
- order-detail: close — record-summary split + restricted-evidence
  card from selected real order; event timeline absent.
- policies: close — risk & withdrawal policies table card +
  guardrails from real maker-checker policies API.
- reconciliation: close — finance reconciliation table (asset/
  status/severity) already in console pattern; unknown fail-closed,
  no auto-adjustment, break detail columns absent.
- referral: close — wallet banner "Invite friends" + information
  card; commission disabled (rate 0), no promised rewards.
- reports: close — financial-reports table card + guardrails from
  real operations report; export actions API-only in GUI.
- reserve-inclusion: close — security banner + directory card;
  evidence unavailable, no inclusion proof shown (external gate).
- roles: close — new admin roles & permissions tab, table from real
  RBAC catalogue + guardrails; role editing API/step-up only.
- sessions: close — sessions & devices table card (id/created/
  status/revoke) from real session API; device/location absent.
- status: close — security banner + operational-transparency
  component table from real public status; disabled stays disabled.
- strategy-risk: close — trade banner + information card; draft
  risk disclosure, copy/DCA disabled by default.
- support-inquiry: close — identity banner + enter-details/
  before-you-submit split form, consent-gated intake.
- sweeps: close — sweeps & destinations table card in finance
  panel from real sweep jobs; no destination field shown/accepted.
- ticket-detail: close — support-conversation card + case-
  information KV from selected real ticket; internal notes absent.
- trade-history: close — trade-history table card from real local
  fills only; empty when no local trades.
- treasury: close — treasury & vaults KV card + guardrails from
  real treasury API; balances unknown without Custodium, not faked.
- trust-center: close — security banner + information card; gates
  BLOCKED, no audit badge or reserve claim made.
- user-detail: close — customer-detail split KV + guardrails from
  real admin user API via users-table view-detail; balances shown
  as stored atomic values, freeze actions API/step-up only.
- verification-queue: close — verification-queue table card +
  guardrails; KYC undecided, records-only, no false approval.

## Per-screen audit batch 8 — final (23 preview files)
Screenshots + side-by-side vs preview (outside repo):
`~/workspace/your_files/velix-fidelity11/` (preview left, ours right;
mobile 390px and dark-theme captures included; staff/trader screenshot
sessions unauthenticated, honest sign-in/empty/disabled states,
populated tables API-tested). Audited so far: 128 + 23 below = 151 of
151 preview files. Honest empty/disabled states throughout; no
preview balances/prices/records imported. 12 new i18n keys x9 locales
(378/locale, unreviewed; fa translated, other locales English
pending native review).

- mobile-home: close — stacked hero (copy then exact trade art),
  2-column shortcut cards (fixed this batch; was 1-column), hamburger
  nav; deviation: announcements/markets/trust/community/FAQ/footer
  sequence is the functional stacked panels below, not the preview's
  single marketing page (same deviation as home-full), and the
  locale selector stays in the mobile nav.
- mobile-spot: close — trade bar, chart, then spot entry in one
  column (terminal centre column orders first <=1023px), book/markets
  below; disabled market shows dashes/empty, no preview prices;
  deviation: dual buy/sell panels stack instead of the preview's
  Buy/Sell toggle, and advanced fields follow below.
- spot-dark: close — dark theme with exact pack dark tokens over the
  same terminal grid (trade bar/book/chart/dual entry/markets/trades);
  deviation: empty/disabled local data vs preview synthetic book,
  chart and balances.
- verify-email: close — identity split, VELIX / ACCOUNT eyebrow,
  "Verify email", single-use-token subtitle, Verification code
  label/placeholder, dark Verify pill, outline Resend pill (labels
  fixed this batch); deviation: email field also shown so Resend
  works when arriving fresh, and delivery state is honest
  (unconfigured SMTP = unavailable, never "sent").
- webhooks: close — webhook inbox & events table card (event ID/
  type/received/status/action) with event-ID + status filters and
  view-detail, from real custody-event inbox (table fixed this
  batch; was a JSON dump); bodies never exposed, altered duplicates
  quarantined; deviation: no attempts column or retry/quarantine
  actions in GUI (API/operator only), empty when no events received.
- withdrawal-detail: close — record-summary + event-timeline split
  from the selected real withdrawal (destination/memo/gross/fee/net/
  status/created/updated, Custodium ID/TxID only when present);
  deviation: timeline shows only real created/updated timestamps,
  not the preview's illustrative policy/upstream/reconciled events,
  and cancel/copy-TxID actions are absent (cancel is API-only).
- withdrawal-history: close — asset/network/status filters + table
  (ID/asset/network/amount/fee/status/action, view-detail opens the
  detail split above, row count); amounts are atomic as stored;
  empty honest, withdrawals disabled by default.
- duplicate-format variants (16 files): admin-copy, admin-overview,
  balances, copy-setup, copy-trading, cs-strategy, cs-ticket,
  dca-create, dca-plans, dca, deposit, home, login, markets,
  security, spot — each exists as both .png and .webp at identical
  1440x1000 dimensions; the .webp was audited in rounds 1-3/batches
  1-7 and the .png is the same screen in the other format, so the
  earlier per-screen verdict applies unchanged. No separate layout
  exists to fix.

## Final fidelity summary (151/151 preview files audited)
All 151 preview files in the pack have now been audited against the
implementation (135 unique screens; 16 screens present in both .png
and .webp). Layout/style/tokens and supplied brand art are matched
per surface as recorded above; preview synthetic data (balances,
prices, book depth, records, people) was never imported — screens
show real local data or honest empty/disabled/draft/unavailable
states instead, which is the single largest visual difference from
the previews and is intentional.

Remaining deviations (not pixel-exact):
- Licensed display font not bundled (no licensed font supplied);
  pack Inter/system stack used.
- Home/home-full/mobile-home: marketing sequence + footer added in
  the GUI-parity tranche (announcements/markets/trust/community/
  access/FAQ/CTA/footer, real data only, dashes/empty states);
  functional panels still follow below, so it is not only the
  preview's single marketing page.
- Authenticated populated panels (donut, admin/CS tables, strategy,
  referral) are API-shaped and API-tested; screenshot sessions were
  unauthenticated, so populated states are not screenshot-verified.
- Create/review/approve actions that were API-only are wired in
  the GUI-parity tranche (see docs/gui-parity.md: 69 actions +
  step-up + report CSV export). Backend-gaps tranche added webhook
  retry/quarantine-release endpoints + GUI and adjustment/evidence
  list endpoints + pickers.
- Missing columns closed where a real source exists (backend-gaps):
  journals debit/credit totals, SLA median first-response/resolution,
  fee-policy version/effective (decided_at) table. Observability/
  session tranche: sessions table shows browser/OS/device class +
  masked IP prefix (labelled no location lookup; no geo-IP),
  monitoring tab has a 14-day activity chart + per-day table from
  stored timestamps, deposit detail shows confirmations/required,
  block number, tx hash and from/to. Still missing (no backend
  source, not faked): gas native balances (no Custodium
  contract field; stays unknown), cs-overview ticket-volume chart.
- Amounts in tables are human-formatted exactly from atomic strings
  (string arithmetic, no float) where the asset/decimals are known;
  tick/lot/price atomic values without a decimal source remain as
  stored.
- Donut valuation uses local last trade only; spot % slider uses
  available balance only (holds excluded); admin series is daily
  counts.
- New strings x9 locales are unreviewed (fa translated; other
  locales partly English pending native review).
- Coverage is unchanged by fidelity work: 122/131 route concepts
  (~93%), 9 partials need Lucas/external decisions; launch gates
  0/8, pilot NO-GO, markets/deposits/withdrawals/copy/DCA disabled
  by default, USDT enable-refused, no BTC.
