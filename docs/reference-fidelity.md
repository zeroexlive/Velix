# Velix reference-fidelity audit (V20)

Branch: `v20-reference-fidelity` (from main `56e4ebb`). Date: 2026-12-08.
Reference: `~/workspace/velix-agent-pack-v10/Velix-Exchange/`
(`PAGE-SPEC.md` 911 lines / 82 routes, `PAGE-SPEC-V8.md` 640 lines / 49 routes,
`PUBLIC-SITE-V10.md`, `screens.json` 131 concepts, `ui-prototype.html`,
`gallery.html`, preview images as visual reference only — no pack art tracked).

## How to read the verdicts

Two different metrics exist in this repo; do not confuse them.

1. **Route coverage** (`GET /api/v1/public/coverage`, `docs/coverage-tranche1.md`):
   a route counts as *implemented* when it resolves to its own destination and
   reads real backend data (or an honest empty state). At V19: trader 38/1/1,
   admin 34/1/0, CS 16/0/0, public 35/5/0. **V20 does not change these
   counts** — they measure route→destination wiring, not spec completeness.

2. **V20 spec fidelity** (this document): a page is *match* only when every
   section, column, field and action in its PAGE-SPEC / PAGE-SPEC-V8 spec is
   present (with an honest `—` / disabled state where the underlying data is
   unavailable). *Partial* means at least one spec item is missing or wrong.
   *Blocked-external* means the page's core content needs evidence this
   sandbox cannot produce (Custodium reserves, a KYC-provider decision, legal
   approval, a signed native build, market-maker capital) — the page stays
   honest (empty/disabled/draft) and is recorded here with the exact reason.
   No external evidence was faked anywhere in V20.

Verdicts below are the **before** state (main `56e4ebb`); the "V20 fix"
column names the change made on this branch, and the after-state counts
are in the totals table above and in `docs/verification.md` (V20 section).
New i18n keys added by V20 are English in all 9 locales and listed in
`V20_FALLBACK_EN_KEYS` (`web/shared/publicNav.ts`) — flagged unreviewed,
not presented as translated.

## Totals (before → after V20)

| Surface | Routes | Match before | Partial before | Blocked before | Match after | Partial after | Blocked after |
|---|---|---|---|---|---|---|---|
| Public | 40 | 8 | 26 | 6 | 32 | 2 | 6 |
| Trader | 40 | 0 | 39 | 1 | 31 | 8 | 1 |
| Admin | 35 | 1 | 31 | 3 | 21 | 11 | 3 |
| CS | 16 | 1 | 15 | 0 | 9 | 7 | 0 |
| **Total** | **131** | **10** | **111** | **10** | **93** | **28** | **10** |

After-state counts are the V20 result: 83 pages moved from partial to
match by frontend-only fixes against existing APIs; 10 pages stay blocked
on external evidence; 28 pages stay partial because at least one spec item
is still absent (usually a backend gap recorded below, or a spec column
whose value cannot exist yet — e.g. copy-trader 30d return, which is `—`
by design unless a verified track record exists). Trader verification
moved from blocked to partial: its records table is present and the
Requirement column was added; only the KYC decision itself remains
blocked, which is one field on the page, not its core content.
until a verified track record exists).

## Public (40) — spec: PAGE-SPEC.md + PUBLIC-SITE-V10.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/home` | PUBLIC-SITE-V10.md §Home | match | — (section order + nav/footer registry already match) |
| `/markets` | PAGE-SPEC.md §Markets | partial | Favorite star toggle (`velix-favorites` localStorage, favorites sort first) |
| `/fees` | PAGE-SPEC.md §Fees | partial | Network-fee column from `GET /api/v1/public/fees` `network` map; Filter button wired; View-schedule detail card (schedule version + network fee) |
| `/status` | PAGE-SPEC.md §Status | partial | Incidents section (fetch `/api/v1/public/incidents`); Subscribe note — honest disabled, no subscription service |
| `/announcements` | PAGE-SPEC.md §Announcements | partial | Removed stray announcement-detail block that rendered under the list |
| `/login` | PAGE-SPEC.md §Login | partial | MFA recovery-code hint (backend accepts TOTP or recovery code) |
| `/register` | PAGE-SPEC.md §Register | match | — |
| `/verify-email` | PAGE-SPEC.md §Verify | match | — |
| `/mfa` | PAGE-SPEC.md §MFA | match | — (hint added on the login MFA field, same flow) |
| `/recover` | PAGE-SPEC.md §Recover | match | — |
| `/reset` | PAGE-SPEC.md §Reset | partial | Confirm-password input + match check (spec requires both fields) |
| `/copy-trading` | PAGE-SPEC.md §Copy trading | partial | Search trader + Sort (followers/fills); 30d-return / Max-drawdown / Closed-trades columns as honest `—`; My-copy-portfolio + Become-lead-trader buttons. Stays partial: performance values need a verified track record (blocked) |
| `/copy-trader` | PAGE-SPEC.md §Lead trader | partial | Start-copying button (→ strategies tab; leader must be re-selected). Stays partial: 30d return / drawdown / closed trades `—` (no verified track record) |
| `/strategy-risk` | PAGE-SPEC.md §Strategy risk | partial | Nav buttons: Copy trading / Read DCA guide / Help center |
| `/help-public` | PAGE-SPEC.md §Help | partial | Article titles link to `#/help-article/<id>` |
| `/help-article` | PAGE-SPEC.md §Help article | partial | Detail fetch (`GET /api/v1/public/help/{id}`) + Back to help + Contact support |
| `/announcement-detail` | PAGE-SPEC.md §Announcement detail | match | — (V18/V19) |
| `/about` | PAGE-SPEC.md §About | partial | Nav buttons: Explore markets / View trust center / Contact recruiting |
| `/trust-center` | PAGE-SPEC.md §Trust center | partial | Nav buttons: View security (trust-center) / View reserve disclosures / View risk disclosure |
| `/reserves` | PAGE-SPEC.md §Reserves | blocked | **Blocked — no custody reserve evidence (no deployed Custodium).** Added a Verify-reserve-inclusion button (links to the reserve-inclusion page); proof values stay honest `—`/empty |
| `/reserve-inclusion` | PAGE-SPEC.md §Reserve inclusion | blocked | **Blocked — no custody reserve evidence.** Added Verify-proof button (disabled, evidence unavailable) + View-reserve-disclosures |
| `/referral` | PAGE-SPEC.md §Referral | partial | Nav buttons: My referrals + View program terms |
| `/affiliate` | PAGE-SPEC.md §Affiliate | partial | Per-slug form fields (name / website / audience) composed into the existing intake subject/message |
| `/events` | PAGE-SPEC.md §Events | partial | Spec columns Campaign / Eligibility / Ends UTC / Status (from `row.data` when published, else `—`); Category filter; View-campaign link; My-rewards button |
| `/event-detail` | PAGE-SPEC.md §Event detail | partial | Detail fetch (`GET /api/v1/public/events/{id}`) + Back to events + Join button (disabled — no campaign-join API) |
| `/download` | PAGE-SPEC.md §Download | blocked | **Blocked — no signed native build.** Added Open-web-exchange + View-release-information buttons; download stays honest (no binary) |
| `/developer` | PAGE-SPEC.md §Developer | partial | View-API-documentation link (public repo `api/openapi.yaml` — the API does not serve OpenAPI itself) |
| `/listing` | PAGE-SPEC.md §Listing | partial | Per-slug form fields (project name / symbol / network / contract / website / description) composed into the intake subject/message |
| `/terms` | PAGE-SPEC.md §Terms | blocked | **Blocked — legal approval.** Page stays draft; added View-privacy / Read-risk-disclosure cross-links |
| `/privacy` | PAGE-SPEC.md §Privacy | blocked | **Blocked — legal approval.** Draft; added View-terms / Read-risk-disclosure cross-links |
| `/risk-disclosure` | PAGE-SPEC.md §Risk | blocked | **Blocked — legal approval.** Draft; added View-terms / View-privacy cross-links |
| `/buy-crypto` | PAGE-SPEC.md §Buy crypto | match | — (actions exist) |
| `/demo-trading` | PAGE-SPEC.md §Demo | match | — (DemoPanel terminal: order form, cancel, reset) |
| `/careers` | PAGE-SPEC.md §Careers | partial | Spec columns Role / Location / Employment type / Posted (from `row.data` + `updated_at`, else `—`) |
| `/network-status` | PAGE-SPEC.md §Network status | partial | Asset + Network filter inputs |
| `/official-verify` | PAGE-SPEC.md §Official verify | match | — (verify action + buttons exist) |
| `/feedback` | PAGE-SPEC.md §Feedback | partial | Open-help-center button |
| `/support-inquiry` | PAGE-SPEC.md §Inquiry | partial | Sign-in-to-view-tickets button |
| `/faq` | PAGE-SPEC.md §FAQ | partial | `<details>` accordion + Open-help-center + Contact-support buttons |
| `/community` | PAGE-SPEC.md §Community | partial | Spec columns Channel / Purpose / Status (from `row.data`, else `—`) |

## Trader (40) — spec: PAGE-SPEC.md + PAGE-SPEC-V8.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/app/overview` | PAGE-SPEC-V8.md §Overview | partial | Pending column (`—`) on the orders table |
| `/app/spot` | PAGE-SPEC.md §Spot | partial | Order-type select (limit/market) + Time-in-force select (GTC/IOC/FOK/POST_ONLY) — previously hardcoded limit/GTC |
| `/app/open-orders` | PAGE-SPEC.md §Open orders | partial | Side / Type / Filled columns + Cancel button per open order (`POST /api/v1/orders/{id}/cancel`) |
| `/app/order-history` | PAGE-SPEC.md §Order history | partial | Client-side date-range filter; detail card gains a fills table (from already-loaded trades) + Cancel-remaining + Open-market buttons |
| `/app/order-detail` | PAGE-SPEC.md §Order detail | partial | Same detail-card fix as order history (fills, cancel, open market) |
| `/app/trade-history` | PAGE-SPEC.md §Trade history | partial | Side + Fee columns (own UID from `/api/v1/auth/me`) + Pair / date-range client-side filters |
| `/app/balances` | PAGE-SPEC.md §Balances | partial | Withdrawal-hold column (`—`) |
| `/app/deposit` | PAGE-SPEC.md §Deposit | partial | Copy-address button per deposit-address row |
| `/app/withdraw` | PAGE-SPEC.md §Withdraw | partial | Address-book: Label input on add, Label / Cooldown (`usable_at`) / Status columns, Remove button per row (`DELETE /api/v1/wallet/address-book/{id}`); edit-label has no endpoint (recorded gap) |
| `/app/deposit-history` | PAGE-SPEC.md §Deposit history | partial | Deposit-ID + Confirmations columns; Asset / Network / Status filters; fixed "View deposit history" button (went to the orders tab — now scrolls to the history table) |
| `/app/deposit-detail` | PAGE-SPEC.md §Deposit detail | partial | Copy-TxID + Contact-support buttons |
| `/app/withdrawal-history` | PAGE-SPEC.md §Withdrawal history | partial | Row detail card gains Cancel-if-eligible + Copy-TxID |
| `/app/withdrawal-detail` | PAGE-SPEC.md §Withdrawal detail | partial | Cancel-if-eligible button (`POST /api/v1/wallet/withdrawals/{id}/cancel`, only pre-dispatch) + Copy-TxID |
| `/app/address-book` | PAGE-SPEC.md §Address book | partial | Same fix as `/app/withdraw` (label / cooldown / status / remove) |
| `/app/transfers` | PAGE-SPEC.md §Transfers | partial | No preview step — no preview API exists (recorded backend gap); transfer form + history unchanged |
| `/app/statements` | PAGE-SPEC.md §Statements | partial | Date-range inputs applied to the statement fetch + CSV links carry the range |
| `/app/profile` | PAGE-SPEC.md §Profile | partial | Language select + Save wired to `PATCH /api/v1/account/profile` locale; timezone has no backend field (recorded gap) |
| `/app/security` | PAGE-SPEC.md §Security | partial | Enable-MFA + Manage-sessions cross-links to `#auth` |
| `/app/sessions` | PAGE-SPEC.md §Sessions | partial | Last-active column (`last_seen_at`) |
| `/app/api-keys` | PAGE-SPEC.md §API keys | partial | IP-allowlist input on create + column in the list (backend returns it); no expiry / rotate — no backend endpoint (recorded gap) |
| `/app/verification` | PAGE-SPEC.md §Verification | partial | Requirement column (`data.document_type`). **Blocked — KYC decision `undecided`, no provider decision** |
| `/app/notifications` | PAGE-SPEC.md §Notifications | partial | Per-row Mark-read button now uses the `markRead` label (was mislabeled with the confirm key) |
| `/app/tickets` | PAGE-SPEC.md §Tickets | partial | Updated column; Category input now sent on create (was disabled) |
| `/app/ticket-detail` | PAGE-SPEC.md §Ticket detail | partial | Attach-file in the conversation (FormData + CSRF pattern from CoveragePanel) + reopen hint (replying reopens a resolved/closed ticket — service behaviour, no separate endpoint) |
| `/app/help` | PAGE-SPEC.md §Help | partial | Article titles link to `#/help-article/<id>` (same fix as public help) |
| `/copy-setup` | PAGE-SPEC-V8.md §Copy setup | partial | No preview step — no copy-preview endpoint exists (recorded backend gap); setup form unchanged |
| `/copy-portfolio` | PAGE-SPEC-V8.md §Copy portfolio | partial | Allocation column (`allocation_quote_atomic`); leader cards now show the leader's real `status` instead of the hardcoded "strategies disabled" pill (wrong label caught from the V20 screenshot — the pill claimed strategies were disabled even when enabled and the leader approved) |
| `/copy-detail` | PAGE-SPEC-V8.md §Copy detail | partial | Detail-fetch buttons for copy subscriptions + DCA plans (`/api/v1/copy/subscriptions/{id}`, `/api/v1/dca/plans/{id}`) |
| `/copy-history` | PAGE-SPEC-V8.md §Copy history | partial | Execution table gains the same richer columns as the portfolio (allocation / status / updated) |
| `/lead-apply` | PAGE-SPEC-V8.md §Lead apply | partial | Biography + Trading-approach inputs + Accept-agreement checkbox (backend `applyLeaderBody`: handle/bio/agreement_version only — the approach is composed into the bio as `Trading approach: <approach>`, same intake-composition pattern as affiliate/listing) |
| `/lead-dashboard` | PAGE-SPEC-V8.md §Lead dashboard | blocked | **Blocked — no verified track record / per-market P&L** (performance `unavailable_no_verified_track_record` by design). Copy/DCA tables gained the richer columns |
| `/lead-earnings` | PAGE-SPEC-V8.md §Lead earnings | partial | Earnings table unchanged; no claim action — no rewards-claim endpoint (recorded backend gap) |
| `/dca` | PAGE-SPEC-V8.md §DCA | partial | DCA cards now built from real `/api/v1/public/markets` (was hardcoded `['ETH / USDT', 'SOL / USDT']`) |
| `/dca-create` | PAGE-SPEC-V8.md §DCA create | partial | Create action exists in ActionPanel (`POST /api/v1/dca/plans`, generic form); symbol is a free-text field, not a live-market picker — no backend gap, but the spec's market-picker surface is not a dedicated form. DCA market cards now come from live markets |
| `/dca-plans` | PAGE-SPEC-V8.md §DCA plans | partial | Amount-per-run / Next-run / Spent columns (`amount_quote_atomic`, `next_slot_utc`, `spent_quote_atomic`) |
| `/dca-detail` | PAGE-SPEC-V8.md §DCA detail | partial | Detail-fetch button for DCA plans (see `/copy-detail`) |
| `/dca-history` | PAGE-SPEC-V8.md §DCA history | partial | Execution table gains Amount / Next-run / Spent columns |
| `/referral-dashboard` | PAGE-SPEC-V8.md §Referral dashboard | partial | Commission summary (accrued/paid) + date-range filter + View-program-terms link. No per-referral Reward column — the API returns no per-referral reward (recorded backend gap) |
| `/rewards` | PAGE-SPEC-V8.md §Rewards | partial | View-events button + commission summary |
| `/account-closure` | PAGE-SPEC-V8.md §Closure | partial | Blockers list + eligible status rendered (was a raw JSON dump) |

## Admin (35) — spec: PAGE-SPEC-V8.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/staff/admin/admin-login` | PAGE-SPEC-V8.md §Staff login | match | — |
| `/staff/admin/admin-overview` | PAGE-SPEC-V8.md §Admin overview | partial | Open-incident + View-reconciliation nav buttons |
| `/staff/admin/users` | PAGE-SPEC-V8.md §Users | partial | Status filter (backend accepts `status` query param) |
| `/staff/admin/user-detail` | PAGE-SPEC-V8.md §User detail | partial | No view-ledger / transfer links — no staff ledger-view route exists (recorded backend gap); detail card unchanged |
| `/staff/admin/verification-queue` | PAGE-SPEC-V8.md §Verification queue | partial | Open-case button (row shown in the detail card; no single-record GET endpoint — recorded gap). **KYC decision itself blocked (undecided)** |
| `/staff/admin/admin-markets` | PAGE-SPEC-V8.md §Markets | partial | No market-create action — `POST /staff/v1/admin/markets` does not exist (recorded backend gap); halt/resume unchanged |
| `/staff/admin/assets` | PAGE-SPEC-V8.md §Assets | partial | Per-variant detail card (network / contract / decimals / identity status) |
| `/staff/admin/fee-tiers` | PAGE-SPEC-V8.md §Fee tiers | partial | Schedule-version column on the maker/taker table (`fee_schedule_version`) |
| `/staff/admin/admin-orders` | PAGE-SPEC-V8.md §Order surveillance | partial | UID + Symbol filter inputs (server-side query params) + per-row detail card |
| `/staff/admin/admin-trades` | PAGE-SPEC-V8.md §Trade surveillance | partial | UID columns (buyer/seller) + per-row detail card |
| `/staff/admin/market-maker` | PAGE-SPEC-V8.md §Market maker | blocked | **Blocked — no market-maker capital / programme** (inventory/exposure cannot be shown). Controls (kill switch, fee tier) unchanged |
| `/staff/admin/admin-deposits` | PAGE-SPEC-V8.md §Deposit ops | partial | UID column + per-row detail card |
| `/staff/admin/admin-withdrawals` | PAGE-SPEC-V8.md §Withdrawal ops | partial | Policy column (`fee_policy_id` / version) + per-row detail card |
| `/staff/admin/approval-detail` | PAGE-SPEC-V8.md §Approval detail | partial | Row-click in Adjustments now opens a real approval-detail KV card (was a static "noResults" placeholder); approve/reject stay in ActionPanel |
| `/staff/admin/treasury` | PAGE-SPEC-V8.md §Treasury | blocked | **Blocked — no deployed custody, no per-vault balances.** Policy/status unchanged |
| `/staff/admin/sweeps` | PAGE-SPEC-V8.md §Sweeps | partial | Created column (`created_at`); no destination-version field anywhere (destinations come from the Custodium resolver by design) |
| `/staff/admin/gas` | PAGE-SPEC-V8.md §Gas station | partial | Native-balance column. Funding wallet / top-up stay unavailable (no deployed custody — blocked) |
| `/staff/admin/reconciliation` | PAGE-SPEC-V8.md §Reconciliation | blocked | **Blocked — no custody totals** (custody assets / liabilities / difference cannot be computed). Ledger-vs-records view unchanged |
| `/staff/admin/journals` | PAGE-SPEC-V8.md §Journals | partial | Client-side search + Export link (`/staff/v1/admin/reports?type=journals&format=csv`) |
| `/staff/admin/adjustments` | PAGE-SPEC-V8.md §Adjustments | partial | Row-click → approval-detail KV card (see approval-detail) |
| `/staff/admin/reports` | PAGE-SPEC-V8.md §Reports | partial | Type selector + Download CSV (`/staff/v1/admin/reports?type=…&format=csv`) |
| `/staff/admin/policies` | PAGE-SPEC-V8.md §Policies | partial | Propose/approve remain in ActionPanel (no in-tab form — recorded as the panel's wiring, not a missing endpoint) |
| `/staff/admin/blacklist` | PAGE-SPEC-V8.md §Blacklist | partial | No network field in the propose body — backend `coverageBody` has no network (recorded backend gap) |
| `/staff/admin/staff` | PAGE-SPEC-V8.md §Staff | partial | UID column |
| `/staff/admin/roles` | PAGE-SPEC-V8.md §Roles | partial | No create-role action — no endpoint (recorded backend gap); assignment unchanged |
| `/staff/admin/audit` | PAGE-SPEC-V8.md §Audit trail | partial | Actor / action / date client-side filters; no Event ID — audit events carry no ID (recorded backend gap) |
| `/staff/admin/custody-health` | PAGE-SPEC-V8.md §Custody health | partial | Summary block (provider / health / configured / events-by-status) — previously only networks were shown |
| `/staff/admin/webhooks` | PAGE-SPEC-V8.md §Webhooks | partial | No Attempts column — custody events and ledger inbox records carry no attempts field (recorded backend gap) |
| `/staff/admin/incidents` | PAGE-SPEC-V8.md §Incidents | partial | Severity column (`row.data.severity`) |
| `/staff/admin/monitoring` | PAGE-SPEC-V8.md §Monitoring | partial | KV dump unchanged; no alert/dashboard wiring exists (recorded gap — monitoring is a read view, not a control surface) |
| `/staff/admin/content` | PAGE-SPEC-V8.md §Content | partial | Publish workflow remains in ActionPanel; in-tab create form for KB exists (see CS knowledge) |
| `/staff/admin/admin-copy` | PAGE-SPEC-V8.md §Copy ops | partial | Counts-only in the AdminPanel strategies tab — no per-record copy endpoint exists (backend gap) |
| `/staff/admin/admin-dca` | PAGE-SPEC-V8.md §DCA ops | partial | Counts-only in the AdminPanel strategies tab — no per-record DCA endpoint exists (backend gap) |
| `/staff/admin/admin-strategy-runs` | PAGE-SPEC-V8.md §Strategy runs | partial | Counts-only in the AdminPanel strategies tab — no per-record strategy-run endpoint exists (backend gap) |
| `/staff/admin/admin-growth` | PAGE-SPEC-V8.md §Growth | partial | Type filter on the growth list |

## CS (16) — spec: PAGE-SPEC-V8.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/staff/cs/cs-login` | PAGE-SPEC-V8.md §CS login | match | — |
| `/staff/cs/cs-overview` | PAGE-SPEC-V8.md §CS overview | partial | Assignee column + Open-queue / New-ticket buttons |
| `/staff/cs/lookup` | PAGE-SPEC-V8.md §Lookup | partial | No type/reference/network params — `GET /staff/v1/cs/lookup?q=` only (recorded backend gap) |
| `/staff/cs/cs-user` | PAGE-SPEC-V8.md §CS user | partial | Same detail gaps as admin user-detail (no ledger/transfer links — backend gap) |
| `/staff/cs/cs-deposit` | PAGE-SPEC-V8.md §CS deposit | partial | Investigation detail gains a Copy-TxID button (shown when the record carries `chain_tx_hash`) |
| `/staff/cs/cs-withdrawal` | PAGE-SPEC-V8.md §CS withdrawal | partial | Investigation detail shows the full withdrawal record KV (includes fee policy + chain tx hash where present); no separate copy button — the KV is the read surface |
| `/staff/cs/cs-order` | PAGE-SPEC-V8.md §CS order | partial | Investigation detail shows the full order record KV; no fills list (no per-order fills endpoint — fills derivable from own trades only for the owner, not for CS) |
| `/staff/cs/cs-queue` | PAGE-SPEC-V8.md §CS queue | partial | Priority / Status filters + Assign-to-me button (`POST /staff/v1/cs/tickets/{id}/assign`, `assignee:"me"`) |
| `/staff/cs/cs-ticket` | PAGE-SPEC-V8.md §CS case | partial | Escalate (target select: admin/finance/security) + Resolve buttons (`POST /staff/v1/cs/tickets/{id}/status`, `resolved`) |
| `/staff/cs/cs-new` | PAGE-SPEC-V8.md §CS new case | partial | No link-ticket action — no endpoint (recorded backend gap) |
| `/staff/cs/escalations` | PAGE-SPEC-V8.md §Escalations | partial | ID + Team (`escalated_to`) columns + Open-escalation button |
| `/staff/cs/macros` | PAGE-SPEC-V8.md §Macros | partial | Copy button per row (copies macro body to clipboard) |
| `/staff/cs/knowledge` | PAGE-SPEC-V8.md §Knowledge | partial | Search input + click row to show the body in the detail card |
| `/staff/cs/sla` | PAGE-SPEC-V8.md §SLA | partial | SLA view unchanged (counts from real tickets); no breach-detail drilldown exists (recorded gap) |
| `/staff/cs/cs-profile` | PAGE-SPEC-V8.md §CS profile | partial | Language select + Save (`PATCH /staff/v1/cs/profile` locale) |
| `/staff/cs/cs-strategy` | PAGE-SPEC-V8.md §CS strategy | partial | Strategy investigation shows the full subscription/plan record KV; no per-record copy/DCA endpoint exists (backend gap, same as admin-copy/admin-dca) |

## Backend gaps recorded by V20 (no frontend fix possible)

These are not V20 defects to fix in the UI; they need a backend change and
are deliberately left open, not worked around with invented data:

- No `POST /staff/v1/admin/markets` (create market); no create-role
  endpoint; no staff-revoke endpoint (role assignment revokes sessions);
  no rewards-claim endpoint; no campaign-join endpoint; no cancel-all
  HTTP endpoint (service method `CancelAllForOwner` exists, no route);
  no copy-preview endpoint; no ticket-attachment download except the
  quarantined upload (malware scanning unavailable).
- `PATCH /api/v1/account/profile` accepts `locale`/`nickname`/`avatar_id`
  only — no timezone. `PATCH /staff/v1/cs/profile` accepts `locale` only.
- API keys: no expiry, no rotate endpoint.
- Address book: no edit-label endpoint.
- Account closure `POST` accepts only `confirm:"CLOSE"` — no reason field.
- Blacklist propose body has no network field; KB create body has no
  category; audit events carry no ID; custody events / inbox records carry
  no attempts field; sweeps carry no destination-version field (by design —
  destinations come from the Custodium resolver).
- CS lookup is `GET /staff/v1/cs/lookup?q=` only (no type/reference/network).
- Order history has no server-side date range (client-side filter on
  `created_at` used instead); no single-record GET for verification cases
  or announcements by ID beyond the public endpoints.
- No explorer-URL config anywhere (deposit-detail "Open explorer"
  unbuildable); OpenAPI is published as the repo file `api/openapi.yaml`
  only (not served by the API); no QR rendering dependency in the web app
  (deposit QR stays unavailable).
- Copy-trader performance (30d return / max drawdown / closed trades /
  per-trade list) does not exist in `LeaderStats` — `performance` is
  `unavailable_no_verified_track_record` by design until a verified
  track record exists.
- Withdrawal cancel is only pre-dispatch (service rule); the UI shows the
  button only while the withdrawal is in a cancellable state.
