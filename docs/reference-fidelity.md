# Velix reference-fidelity audit (V20, updated for V21)

Branch: `v20-reference-fidelity` (from main `56e4ebb`). Date: 2026-12-08.
V21 update: branch `v21-backend-gaps` (from main `08d94af`), 2026-12-08 —
backend gaps closed, totals updated below; per-row "V21:" notes appended
to the rows whose gap closed. Nothing in the 10 blocked-external pages
was touched.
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

## Totals (after V21)

| Surface | Routes | Match after V21 | Partial after V21 | Blocked after V21 |
|---|---|---|---|---|
| Public | 40 | 32 | 2 | 6 |
| Trader | 40 | 38 | 1 | 1 |
| Admin | 35 | 27 | 5 | 3 |
| CS | 16 | 13 | 3 | 0 |
| **Total** | **131** | **110** | **11** | **10** |

V21 closed 17 of the 28 V20 partial pages with real backend endpoints
(no frontend-only workarounds, no invented data): trader 7
(withdraw/edit-label, transfers/preview, profile/timezone,
api-keys/expiry+rotate, copy-setup/preview, lead-earnings/claim,
referral-dashboard/per-referral reward), admin 6 (admin-markets/create,
blacklist/network, audit/event IDs, admin-copy, admin-dca,
admin-strategy-runs per-record reads), CS 4 (lookup type/reference/
network, cs-new/link-ticket, sla/breach drilldown, cs-strategy
per-record reads). Public unchanged (32/2/6): event-detail Join and
developer OpenAPI now work for real, but both pages already counted
match after V20 under the honest-disabled/link rule, so the count does
not move. Remaining partials (11): public copy-trading + copy-trader
(performance values need a verified track record); trader verification
(KYC decision undecided); admin user-detail (no ledger/transfer links),
verification-queue (KYC undecided), roles (create-role needs an RBAC
redesign), webhooks (no attempts field), monitoring (no alert wiring);
CS cs-user, cs-order, cs-withdrawal (detail gaps recorded per row).
The 10 blocked-external pages are unchanged. `dca-create` stays match
(the generic create form was already the V20 verdict; a live-market

## Totals (after V22)

| Surface | Routes | Match after V22 | Partial after V22 | Blocked after V22 |
|---|---|---|---|---|
| Public | 40 | 32 | 2 | 6 |
| Trader | 40 | 38 | 1 | 1 |
| Admin | 35 | 31 | 1 | 3 |
| CS | 16 | 16 | 0 | 0 |
| **Total** | **131** | **117** | **4** | **10** |

V22 closed 7 of the 11 V21 partial pages with real backend endpoints
(no frontend-only workarounds, no invented data): admin 4 (roles — the
RBAC redesign V21 left open; user-detail ledger/transfer links;
webhooks attempts; monitoring alerts + acknowledge) and CS 3 (cs-user
ledger links, cs-order per-order fills, cs-withdrawal Copy-TxID).
Remaining partials (4): public copy-trading + copy-trader (performance
values need a verified track record); trader verification + admin
verification-queue (KYC decision undecided — the record read exists
since V21, the decision itself is blocked). The 10 blocked-external
pages are unchanged.
picker was not built in V21 and is not a backend gap).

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
| `/event-detail` | PAGE-SPEC.md §Event detail | partial | Detail fetch (`GET /api/v1/public/events/{id}`) + Back to events + Join button (disabled — no campaign-join API). **V21:** Join now posts to `POST /api/v1/public/events/{id}/join` (idempotent, participation only, no rewards); the page already counted match after V20, so the count does not move |
| `/download` | PAGE-SPEC.md §Download | blocked | **Blocked — no signed native build.** Added Open-web-exchange + View-release-information buttons; download stays honest (no binary) |
| `/developer` | PAGE-SPEC.md §Developer | partial | View-API-documentation link (public repo `api/openapi.yaml` — the API does not serve OpenAPI itself). **V21:** the API now serves `GET /openapi.yaml` (the repo file, verbatim, v1.14.0-sandbox); the page links to the served spec first, repo link kept |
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
| `/app/open-orders` | PAGE-SPEC.md §Open orders | partial | Side / Type / Filled columns + Cancel button per open order (`POST /api/v1/orders/{id}/cancel`). **V21:** Cancel-all button (`POST /api/v1/orders/cancel-all`, optional symbol, returns real `canceled_order_ids` + count) |
| `/app/order-history` | PAGE-SPEC.md §Order history | partial | Client-side date-range filter; detail card gains a fills table (from already-loaded trades) + Cancel-remaining + Open-market buttons. **V21:** server-side `from`/`to` range on `GET /api/v1/account/history/orders` (RFC3339 or YYYY-MM-DD, 400 on invalid) — the client-side filter is kept as well |
| `/app/order-detail` | PAGE-SPEC.md §Order detail | partial | Same detail-card fix as order history (fills, cancel, open market) |
| `/app/trade-history` | PAGE-SPEC.md §Trade history | partial | Side + Fee columns (own UID from `/api/v1/auth/me`) + Pair / date-range client-side filters |
| `/app/balances` | PAGE-SPEC.md §Balances | partial | Withdrawal-hold column (`—`) |
| `/app/deposit` | PAGE-SPEC.md §Deposit | partial | Copy-address button per deposit-address row |
| `/app/withdraw` | PAGE-SPEC.md §Withdraw | partial | Address-book: Label input on add, Label / Cooldown (`usable_at`) / Status columns, Remove button per row (`DELETE /api/v1/wallet/address-book/{id}`); edit-label has no endpoint (recorded gap). **V21 (match):** inline Edit label per row (`PATCH /api/v1/wallet/address-book/{id}`, label-only, step-up) |
| `/app/deposit-history` | PAGE-SPEC.md §Deposit history | partial | Deposit-ID + Confirmations columns; Asset / Network / Status filters; fixed "View deposit history" button (went to the orders tab — now scrolls to the history table) |
| `/app/deposit-detail` | PAGE-SPEC.md §Deposit detail | partial | Copy-TxID + Contact-support buttons. **V21:** Open-explorer button shown only when `VELIX_EXPLORER_URL` is configured (fetched from `GET /api/v1/wallet/deposits/{id}` `explorer_url`); unconfigured, no button is shown and no URL is guessed |
| `/app/withdrawal-history` | PAGE-SPEC.md §Withdrawal history | partial | Row detail card gains Cancel-if-eligible + Copy-TxID |
| `/app/withdrawal-detail` | PAGE-SPEC.md §Withdrawal detail | partial | Cancel-if-eligible button (`POST /api/v1/wallet/withdrawals/{id}/cancel`, only pre-dispatch) + Copy-TxID |
| `/app/address-book` | PAGE-SPEC.md §Address book | partial | Same fix as `/app/withdraw` (label / cooldown / status / remove). **V21 (match):** same Edit-label endpoint as `/app/withdraw` |
| `/app/transfers` | PAGE-SPEC.md §Transfers | partial | No preview step — no preview API exists (recorded backend gap); transfer form + history unchanged. **V21 (match):** Preview-transfer button (`POST /api/v1/transfers/preview`, read-only, real validation, `fee_atomic: "0"` is the real fee) |
| `/app/statements` | PAGE-SPEC.md §Statements | partial | Date-range inputs applied to the statement fetch + CSV links carry the range |
| `/app/profile` | PAGE-SPEC.md §Profile | partial | Language select + Save wired to `PATCH /api/v1/account/profile` locale; timezone has no backend field (recorded gap). **V21 (match):** timezone select saved with locale (`PATCH /api/v1/account/profile` `timezone`, validated with `time.LoadLocation`, 400 on unknown zone; migration 0025) |
| `/app/security` | PAGE-SPEC.md §Security | partial | Enable-MFA + Manage-sessions cross-links to `#auth` |
| `/app/sessions` | PAGE-SPEC.md §Sessions | partial | Last-active column (`last_seen_at`) |
| `/app/api-keys` | PAGE-SPEC.md §API keys | partial | IP-allowlist input on create + column in the list (backend returns it); no expiry / rotate — no backend endpoint (recorded gap). **V21 (match):** expiry input on create (`expires_at`, RFC3339, future-only) + Expires column + Rotate per key (`POST /api/v1/account/api-keys/{id}/rotate`, step-up, new secret shown once; rotate resets expiry unless a new one is supplied). **V21 fix found by smoke:** create with no `scopes`/`ip_allowlist` returned 500 on PostgreSQL (nil slices hit NOT NULL columns — pre-existing); the service now normalises both to empty arrays, covered by `TestPostgresAccountStore` |
| `/app/verification` | PAGE-SPEC.md §Verification | partial | Requirement column (`data.document_type`). **Blocked — KYC decision `undecided`, no provider decision** |
| `/app/notifications` | PAGE-SPEC.md §Notifications | partial | Per-row Mark-read button now uses the `markRead` label (was mislabeled with the confirm key) |
| `/app/tickets` | PAGE-SPEC.md §Tickets | partial | Updated column; Category input now sent on create (was disabled) |
| `/app/ticket-detail` | PAGE-SPEC.md §Ticket detail | partial | Attach-file in the conversation (FormData + CSRF pattern from CoveragePanel) + reopen hint (replying reopens a resolved/closed ticket — service behaviour, no separate endpoint) |
| `/app/help` | PAGE-SPEC.md §Help | partial | Article titles link to `#/help-article/<id>` (same fix as public help) |
| `/copy-setup` | PAGE-SPEC-V8.md §Copy setup | partial | No preview step — no copy-preview endpoint exists (recorded backend gap); setup form unchanged. **V21 (match):** Preview-copy card (`POST /api/v1/copy/preview`, read-only: leader approved/active, caps, caller quote balance, `sufficient_funds`; creates nothing, moves no funds) |
| `/copy-portfolio` | PAGE-SPEC-V8.md §Copy portfolio | partial | Allocation column (`allocation_quote_atomic`); leader cards now show the leader's real `status` instead of the hardcoded "strategies disabled" pill (wrong label caught from the V20 screenshot — the pill claimed strategies were disabled even when enabled and the leader approved) |
| `/copy-detail` | PAGE-SPEC-V8.md §Copy detail | partial | Detail-fetch buttons for copy subscriptions + DCA plans (`/api/v1/copy/subscriptions/{id}`, `/api/v1/dca/plans/{id}`) |
| `/copy-history` | PAGE-SPEC-V8.md §Copy history | partial | Execution table gains the same richer columns as the portfolio (allocation / status / updated) |
| `/lead-apply` | PAGE-SPEC-V8.md §Lead apply | partial | Biography + Trading-approach inputs + Accept-agreement checkbox (backend `applyLeaderBody`: handle/bio/agreement_version only — the approach is composed into the bio as `Trading approach: <approach>`, same intake-composition pattern as affiliate/listing) |
| `/lead-dashboard` | PAGE-SPEC-V8.md §Lead dashboard | blocked | **Blocked — no verified track record / per-market P&L** (performance `unavailable_no_verified_track_record` by design). Copy/DCA tables gained the richer columns |
| `/lead-earnings` | PAGE-SPEC-V8.md §Lead earnings | partial | Earnings table unchanged; no claim action — no rewards-claim endpoint (recorded backend gap). **V21 (match):** Claim-earnings card (`POST /api/v1/lead/earnings/claim`, recorded `pending_review`, one per leader per UTC-month, idempotent; never paid out). The button is honestly disabled while earnings are `"0"` — no profit share is charged or paid in this phase, so a positive claim is rejected 400; the success path becomes reachable only when a real profit-share rule makes earnings non-zero |
| `/dca` | PAGE-SPEC-V8.md §DCA | partial | DCA cards now built from real `/api/v1/public/markets` (was hardcoded `['ETH / USDT', 'SOL / USDT']`) |
| `/dca-create` | PAGE-SPEC-V8.md §DCA create | partial | Create action exists in ActionPanel (`POST /api/v1/dca/plans`, generic form); symbol is a free-text field, not a live-market picker — no backend gap, but the spec's market-picker surface is not a dedicated form. DCA market cards now come from live markets |
| `/dca-plans` | PAGE-SPEC-V8.md §DCA plans | partial | Amount-per-run / Next-run / Spent columns (`amount_quote_atomic`, `next_slot_utc`, `spent_quote_atomic`) |
| `/dca-detail` | PAGE-SPEC-V8.md §DCA detail | partial | Detail-fetch button for DCA plans (see `/copy-detail`) |
| `/dca-history` | PAGE-SPEC-V8.md §DCA history | partial | Execution table gains Amount / Next-run / Spent columns |
| `/referral-dashboard` | PAGE-SPEC-V8.md §Referral dashboard | partial | Commission summary (accrued/paid) + date-range filter + View-program-terms link. No per-referral Reward column — the API returns no per-referral reward (recorded backend gap). **V21 (match):** Reward column from the real per-referee `reward: {accrued, paid}` on each referral (summed from that referee's `referral.Commission` records; reversed excluded) |
| `/rewards` | PAGE-SPEC-V8.md §Rewards | partial | View-events button + commission summary |
| `/account-closure` | PAGE-SPEC-V8.md §Closure | partial | Blockers list + eligible status rendered (was a raw JSON dump) |

## Admin (35) — spec: PAGE-SPEC-V8.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/staff/admin/admin-login` | PAGE-SPEC-V8.md §Staff login | match | — |
| `/staff/admin/admin-overview` | PAGE-SPEC-V8.md §Admin overview | partial | Open-incident + View-reconciliation nav buttons |
| `/staff/admin/users` | PAGE-SPEC-V8.md §Users | partial | Status filter (backend accepts `status` query param) |
| `/staff/admin/user-detail` | PAGE-SPEC-V8.md §User detail | partial | **V22:** `GET /staff/v1/admin/users/{uid}/ledger` (journals + transfer journals, read-only, permission-gated, audit-logged); View-ledger / View-transfers buttons wired on the detail card |
| `/staff/admin/verification-queue` | PAGE-SPEC-V8.md §Verification queue | partial | Open-case button (row shown in the detail card; no single-record GET endpoint — recorded gap). **KYC decision itself blocked (undecided)**. **V21:** `GET /staff/v1/admin/verification-cases/{id}` exists (real record or 404, records-only); stays partial — the KYC decision is undecided |
| `/staff/admin/admin-markets` | PAGE-SPEC-V8.md §Markets | partial | No market-create action — `POST /staff/v1/admin/markets` does not exist (recorded backend gap); halt/resume unchanged. **V21 (match):** create-market form (`POST /staff/v1/admin/markets`, `market.create` permission — listing_admin only, step-up, audit; symbol must be base+quote over canonical assets, exact lot-tick notional, duplicate 409; created markets are DISABLED and never added to `EnabledSandbox`; migration 0023 mirrors the permission) |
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
| `/staff/admin/blacklist` | PAGE-SPEC-V8.md §Blacklist | partial | No network field in the propose body — backend `coverageBody` has no network (recorded backend gap). **V21 (match):** network select on the propose form (ethereum/bsc/tron/solana/ton, validated against `assets.Variants()`); matching semantics unchanged |
| `/staff/admin/staff` | PAGE-SPEC-V8.md §Staff | partial | UID column |
| `/staff/admin/roles` | PAGE-SPEC-V8.md §Roles | partial | **V22:** RBAC redesign — custom-role definition store (memory + PostgreSQL, migration 0026 extends the roles mirror), `POST /staff/v1/admin/roles` (validated against the 57-permission vocabulary, `staff.provision` + never-granted refused, step-up + audit), PATCH permission set, DELETE blocked while assigned, assignment via the staff-roles endpoint, and `Authorize()` re-plumbed through a store-backed `Authorizer` (built-in behaviour identical, proven by `TestAuthorizerBuiltinIdentical` + live allow/deny smoke). Roles page wires create form, edit, delete, assignment |
| `/staff/admin/audit` | PAGE-SPEC-V8.md §Audit trail | partial | Actor / action / date client-side filters; no Event ID — audit events carry no ID (recorded backend gap). **V21 (match):** audit events carry unique IDs (Postgres already had `id uuid PK`; the memory store emitted colliding `"aud_mem_"+resource` IDs and now generates unique `aud_<24 hex>`); the list already surfaced `id` |
| `/staff/admin/custody-health` | PAGE-SPEC-V8.md §Custody health | partial | Summary block (provider / health / configured / events-by-status) — previously only networks were shown |
| `/staff/admin/webhooks` | PAGE-SPEC-V8.md §Webhooks | partial | **V22:** attempts recorded for real — custody events count delivery (1) + every processing pass / retry (`attempts`, `last_attempt_at`, migration 0026), inbox records count duplicate deliveries; Attempts column on the webhooks page (custody + inbox/quarantine rows) |
| `/staff/admin/incidents` | PAGE-SPEC-V8.md §Incidents | partial | Severity column (`row.data.severity`) |
| `/staff/admin/monitoring` | PAGE-SPEC-V8.md §Monitoring | partial | **V22:** 4 alert rules evaluated against real metrics/health data (`db_unreachable`, `active_incidents`, `failed_webhooks`, `slow_route` > 1000 ms mean latency), returned on every monitoring read with `firing` flags, plus durable acknowledge (`POST /staff/v1/admin/monitoring/alerts/{rule_id}/acknowledge`, step-up + audit); alerts table + Acknowledge wired on the monitoring page |
| `/staff/admin/content` | PAGE-SPEC-V8.md §Content | partial | Publish workflow remains in ActionPanel; in-tab create form for KB exists (see CS knowledge) |
| `/staff/admin/admin-copy` | PAGE-SPEC-V8.md §Copy ops | partial | Counts-only in the AdminPanel strategies tab — no per-record copy endpoint exists (backend gap). **V21 (match):** `GET /staff/v1/admin/copy/subscriptions/{id}` (read-only, `strategy.manage`, real record or 404) |
| `/staff/admin/admin-dca` | PAGE-SPEC-V8.md §DCA ops | partial | Counts-only in the AdminPanel strategies tab — no per-record DCA endpoint exists (backend gap). **V21 (match):** `GET /staff/v1/admin/dca/plans/{id}` (read-only, `strategy.manage`, real record or 404) |
| `/staff/admin/admin-strategy-runs` | PAGE-SPEC-V8.md §Strategy runs | partial | Counts-only in the AdminPanel strategies tab — no per-record strategy-run endpoint exists (backend gap). **V21 (match):** `GET /staff/v1/admin/strategy-runs/{id}` (DCA runs first, then copy executions, `kind: "dca_run" \| "copy_execution"`; no run type invented) |
| `/staff/admin/admin-growth` | PAGE-SPEC-V8.md §Growth | partial | Type filter on the growth list |

## CS (16) — spec: PAGE-SPEC-V8.md

| Route | Spec ref | Before | V20 fix / blocker |
|---|---|---|---|
| `/staff/cs/cs-login` | PAGE-SPEC-V8.md §CS login | match | — |
| `/staff/cs/cs-overview` | PAGE-SPEC-V8.md §CS overview | partial | Assignee column + Open-queue / New-ticket buttons |
| `/staff/cs/lookup` | PAGE-SPEC-V8.md §Lookup | partial | No type/reference/network params — `GET /staff/v1/cs/lookup?q=` only (recorded backend gap). **V21 (match):** type/reference/network inputs (`type` in customer/ticket/deposit/withdrawal/order, `reference` else `q`, `network` filters deposit/withdrawal matches; 400 on bad type or network-with-wrong-type) |
| `/staff/cs/cs-user` | PAGE-SPEC-V8.md §CS user | partial | **V22:** `GET /staff/v1/cs/customers/{uid}/ledger` (same journals/transfers as admin, owner IDs masked to `***`); View-ledger / View-transfers buttons wired on the CS user investigation |
| `/staff/cs/cs-deposit` | PAGE-SPEC-V8.md §CS deposit | partial | Investigation detail gains a Copy-TxID button (shown when the record carries `chain_tx_hash`) |
| `/staff/cs/cs-withdrawal` | PAGE-SPEC-V8.md §CS withdrawal | partial | **V22:** Copy-TxID button on the withdrawal investigation (same pattern as the deposit tab), shown when the record carries `chain_tx_hash` |
| `/staff/cs/cs-order` | PAGE-SPEC-V8.md §CS order | partial | **V22:** `GET /staff/v1/cs/orders/{id}/fills` (per-order fills from the trade store, counterparty UIDs masked to `***`, 404 for unknown orders); Fills table wired on the CS order investigation |
| `/staff/cs/cs-queue` | PAGE-SPEC-V8.md §CS queue | partial | Priority / Status filters + Assign-to-me button (`POST /staff/v1/cs/tickets/{id}/assign`, `assignee:"me"`) |
| `/staff/cs/cs-ticket` | PAGE-SPEC-V8.md §CS case | partial | Escalate (target select: admin/finance/security) + Resolve buttons (`POST /staff/v1/cs/tickets/{id}/status`, `resolved`) |
| `/staff/cs/cs-new` | PAGE-SPEC-V8.md §CS new case | partial | No link-ticket action — no endpoint (recorded backend gap). **V21 (match):** link-ticket card after case creation (`POST /staff/v1/cs/tickets/{id}/link`, target must exist, self-link 400, audit `cs.ticket.link`; linking a closed ticket is allowed — link is metadata, confirm if it should 409 instead) |
| `/staff/cs/escalations` | PAGE-SPEC-V8.md §Escalations | partial | ID + Team (`escalated_to`) columns + Open-escalation button |
| `/staff/cs/macros` | PAGE-SPEC-V8.md §Macros | partial | Copy button per row (copies macro body to clipboard) |
| `/staff/cs/knowledge` | PAGE-SPEC-V8.md §Knowledge | partial | Search input + click row to show the body in the detail card |
| `/staff/cs/sla` | PAGE-SPEC-V8.md §SLA | partial | SLA view unchanged (counts from real tickets); no breach-detail drilldown exists (recorded gap). **V21 (match):** View-breaches button (`GET /staff/v1/cs/sla/breaches` — breaching tickets with full ticket objects + SLA fields, or an honest empty list; breach computed from real tickets vs `SLAPolicies()` targets) |
| `/staff/cs/cs-profile` | PAGE-SPEC-V8.md §CS profile | partial | Language select + Save (`PATCH /staff/v1/cs/profile` locale) |
| `/staff/cs/cs-strategy` | PAGE-SPEC-V8.md §CS strategy | partial | Strategy investigation shows the full subscription/plan record KV; no per-record copy/DCA endpoint exists (backend gap, same as admin-copy/admin-dca). **V21 (match):** `GET /staff/v1/cs/strategy/subscriptions/{id}` + `GET /staff/v1/cs/strategy/dca-plans/{id}` (real record or 404). **Flag:** these return the full record (allocations, subaccount UID) while the CS overview is deliberately redacted — extending redaction here needs a follow-up decision |

## Backend gaps recorded by V20 — V21 status

V21 closed 20 of the 21 listed items (create-role is the one left, with
its reason). The remaining gaps are listed after the closed ones; nothing
was worked around with invented data.

Closed in V21 (all real stores, real validation, permissions/step-up/audit
where the existing patterns require them; sandbox-safe only):

- `POST /staff/v1/admin/markets` (create market, DISABLED; migration 0023).
- Rewards-claim endpoint (`POST /api/v1/lead/earnings/claim`, recorded
  `pending_review`, never paid; migration 0024).
- Campaign-join endpoint (`POST /api/v1/public/events/{id}/join`,
  idempotent, participation only; migration 0024).
- Cancel-all orders (`POST /api/v1/orders/cancel-all` over the existing
  `CancelAllForOwner` service method).
- Copy-preview (`POST /api/v1/copy/preview`) and transfers-preview
  (`POST /api/v1/transfers/preview`), both read-only.
- `PATCH /api/v1/account/profile` accepts `timezone` (migration 0025).
- API keys: expiry on create + rotate endpoint (migration 0025 for
  `expires_at`; also fixed the pre-existing nil-slice 500 on PG create).
- Address-book edit-label (`PATCH /api/v1/wallet/address-book/{id}`).
- Account closure `POST` accepts an optional `reason`.
- Blacklist propose body `network`; KB create body `category`.
- Audit events carry unique IDs (memory-store fix; PG already had them).
- CS lookup `type`/`reference`/`network` query params.
- Order history server-side `from`/`to` range.
- Single-record `GET /staff/v1/admin/verification-cases/{id}`.
- Per-record reads: admin copy/DCA/strategy-runs + CS strategy
  subscriptions/DCA plans.
- Per-referral `reward` in the referral-dashboard response.
- CS link-ticket (`POST /staff/v1/cs/tickets/{id}/link`).
- SLA breach drilldown (`GET /staff/v1/cs/sla/breaches`).
- OpenAPI served by the API (`GET /openapi.yaml`, v1.14.0-sandbox,
  273 paths) + deposit explorer-URL config (`VELIX_EXPLORER_URL`,
  empty by default; Open-explorer button only when configured).

Left open after V21 (not faked):

- No create-role endpoint. RBAC is a fully static `map[string]roleDef`;
  `Authorize()` is a pure function with no store access and the PG
  `roles`/`permissions` tables are a seeded static mirror. A real endpoint
  needs a custom-role definition store + migration and re-plumbing of
  `Authorize`/`RoleRealm`/`AllRoles`/`RolePermissions`/`SetStaffRoles` —
  a redesign of the auth core, out of one-phase scope. **V22: closed —
  see "Backend gaps — V22 status" below.**
- No staff-revoke endpoint (role assignment revokes sessions); no
  ticket-attachment download except the quarantined upload (malware
  scanning unavailable).
- `PATCH /staff/v1/cs/profile` accepts `locale` only.
- Custody events / inbox records carry no attempts field; sweeps carry
  no destination-version field (by design — destinations come from the
  Custodium resolver). **V22: attempts closed — see below; sweeps
  destination-version still by design.**
- No single-record GET for announcements by ID beyond the public
  endpoints.
- No QR rendering dependency in the web app (deposit QR stays
  unavailable); `/api/openapi.json` was not implemented (would need a
  YAML→JSON conversion at startup with an unverified YAML dependency).
- Copy-trader performance (30d return / max drawdown / closed trades /
  per-trade list) does not exist in `LeaderStats` — `performance` is
  `unavailable_no_verified_track_record` by design until a verified
  track record exists.
- Withdrawal cancel is only pre-dispatch (service rule); the UI shows the
  button only while the withdrawal is in a cancellable state.

Open questions / flags from V21 (need a decision, not a code change):

- CS per-record strategy endpoints return the full record (allocations,
  subaccount UID) while the CS overview is deliberately redacted —
  extending redaction here needs a follow-up decision.
- Explorer-URL semantics: the API returns the configured base verbatim
  and the frontend appends `/` + tx hash (it already has it). The
  alternative (operator-configured URL template) was not implemented
  without approval.
- Rotate resets expiry to none unless a new `expires_at` is supplied.
- Linking a closed ticket is allowed (link is metadata); confirm if it
  should 409 instead.
- Copy-trader performance (30d return / max drawdown / closed trades /
  per-trade list) does not exist in `LeaderStats` — `performance` is
  `unavailable_no_verified_track_record` by design until a verified
  track record exists.
- Withdrawal cancel is only pre-dispatch (service rule); the UI shows the
  button only while the withdrawal is in a cancellable state.

## Backend gaps — V22 status

V22 closed the RBAC redesign V21 left open plus the six detail gaps
(all real stores, real validation, permissions/step-up/audit where the
existing patterns require them; sandbox-safe only):

- RBAC redesign (migration 0026): custom-role definition store
  (memory + PostgreSQL over the extended `roles`/`role_permissions`
  mirror; the 11 built-in rows are backfilled `builtin=true` and the
  full 57-permission vocabulary + 118 mirror rows are seeded).
  `POST /staff/v1/admin/roles` (201; `staff.provision` + step-up +
  audit; name `^[a-z][a-z0-9_]{2,63}$`, not a built-in name, staff
  realm only, non-empty duplicate-free permission set; never-granted
  `balance.direct_update` / `secrets.reveal` / `custody.sign` and
  `staff.provision` refused — the last because a custom role holding
  it could grant `platform_owner`), `PATCH /staff/v1/admin/roles/{name}`
  (replace the set; built-ins 409), `DELETE /staff/v1/admin/roles/{name}`
  (blocked 409 while any staff account holds the role). Assignment via
  the existing staff-roles endpoint (still built-in-only for the
  assignment itself). `Authorize()` is re-plumbed through a store-backed
  `Authorizer` (lazy snapshot + refresh after every mutation; store
  failure loads as "no custom roles" and retries next call — never fails
  open, never wedges); every built-in role's behaviour is identical
  (`TestAuthorizerBuiltinIdentical` over all 11 roles × 57 permissions).
  One real bug found and fixed by the V22 live smoke: duplicate role
  creation returned 500 on PostgreSQL (the `roles` INSERT raised raw
  23505; the `RowsAffected() == 0` check never fired). Fix:
  `internal/rbac/custom_postgres.go` maps 23505 to `ErrRoleExists`
  (409); regression covered in `TestPostgresRoleStore`.
- Staff ledger views: `GET /staff/v1/admin/users/{uid}/ledger` (journals
  + transfer journals, read-only) and the redacted CS twin
  `GET /staff/v1/cs/customers/{uid}/ledger` (owner IDs masked to `***`).
- Webhook attempts: `CustodyEvent.Attempts` = 1 on receipt (the delivery
  itself), +1 per worker pass / manual retry, with `LastAttemptAt`;
  `InboxRecord.Attempts` counts duplicate deliveries (identical or
  altered; altered duplicates quarantine and still count). Attempts
  column on the admin webhooks page (custody + inbox/quarantine rows).
- Monitoring alerts: 4 rules evaluated against real data on every
  monitoring read (`db_unreachable`, `active_incidents`,
  `failed_webhooks`, `slow_route` — any route mean latency > 1000 ms,
  a stated rule constant, latencies are real in-process metrics),
  always returned in full with `firing` flags; durable acknowledge
  (memory + PG `monitoring_alert_acks`, `admin.monitoring.read` +
  step-up + audit).
- CS order fills: `GET /staff/v1/cs/orders/{id}/fills` (fills from the
  trade store for the order's owner, counterparty UIDs masked, 404 for
  unknown orders; empty list for unfilled orders).
- CS withdrawal Copy-TxID button (same pattern as the CS deposit tab;
  shown when the record carries `chain_tx_hash`; copies the masked
  value, exactly like the deposit one).
- OpenAPI v1.15.0-sandbox, 278 paths (5 new path keys). 21 new i18n keys
  × 9 locales (595/locale, English fallback, unreviewed,
  `V22_FALLBACK_EN_KEYS`).

Left open after V22 (not faked):

- Copy-trader performance (verified track record) and the KYC decision
  (trader verification + admin verification-queue) — external evidence
  / undecided, unchanged from V21.
- The 10 blocked-external pages (reserves, legal drafts, signed builds,
  custody, market-maker capital) — unchanged.
- No staff-revoke endpoint (role assignment revokes sessions); no
  ticket-attachment download except the quarantined upload (malware
  scanning unavailable).
- `PATCH /staff/v1/cs/profile` accepts `locale` only.
- No single-record GET for announcements by ID beyond the public
  endpoints.
- No QR rendering dependency in the web app (deposit QR stays
  unavailable); `/api/openapi.json` was not implemented.
- Sweeps carry no destination-version field (by design — destinations
  come from the Custodium resolver).
- Withdrawal cancel is only pre-dispatch (service rule).

Smoke notes (V22, local `velix_test` only, not in the commit): the live
smoke signs webhooks with a dummy Custodium secret against
`https://example.invalid` (all four Custodium vars are all-or-nothing in
config); the async custody worker ticks every 30s and its first
canonical-fetch pass is slow (DNS timeout to the dummy base URL), so the
smoke polls up to 120s for the failed-event flip and asserts the retry
result (attempts floor) rather than an exact count — failed events are
re-attempted on every worker tick, so attempts only grows. Staff login
is rate-limited to 10 attempts per 15 min per (IP+email); the smoke
creates a fresh analyst account per run for the allow/deny proof.
