# Velix — agent notes and phase evidence

## Boundaries (binding)
Sandbox/testnet only. No real funds, mainnet signing or launch before
independent security/legal review + written sign-off. Custodium is sole
custody provider; Ourbit only reference price/klines; no upstream
execution/liquidity; no leverage/futures/fiat/P2P/yield. Prototype
fixtures are synthetic, never production data. No fake success.

## Phase 0/1 — 2026-12-07 (local only, not pushed)
Delivered: pack audit (`docs/phase0-audit.md`), asset inventory
(`docs/asset-inventory.md`: 12 integrated exactly, 1 derived, 197
reference-only of 210), ADRs, threat model outline, Custodium pinning
notes (unverified: local Custodium HEAD `31ad5ea` + dirty tree vs pack
baseline `12a5a87`), Go foundation (fail-closed config, 9-locale registry,
131-route registry, identity/RBAC deny-matrix core, health/readiness +
error envelope API, refusing custody port), PostgreSQL identity/RBAC/audit
migration, Vue 3/TS/Tailwind three-entry shell with locale/RTL switcher
using exact supplied logo + trade art, CI workflow file (local; GitHub App
workflow permission may block pushing it).

Verified (exact):
- `go vet ./...` pass; `go test ./...` pass (config, i18n, identity,
  platform/web, rbac deny matrix, routes; cmd/api, custody, financial have
  no tests). Go 1.27.4 downloaded to `~/workspace/tools/go1.27.4` (not in
  repo). First run took ~3.9 min wall under concurrent NI/Custodium load
  (load average ~9 on 1.5-CPU cell); test times themselves <0.1 s/package.
- `npm install` (66 packages), `npm run build` = `vue-tsc --noEmit`
  (TS strict) + Vite build pass: trader/admin/support HTML + shared assets.
  TypeScript pinned 5.9.3 because vue-tsc 3.4.0 is incompatible with TS 7.
- Built API run locally: `/healthz` ok, `/readyz` foundation +
  `trade_ready:false`, unknown route returns error envelope,
  `VELIX_ENV=production` refused with exit 2.

Failed / unrun (honest):
- Screenshot render check failed: headless Chromium blocked by environment
  policy ("Hatch WebGL domain policy is required"). Shell verified by
  build output contents only; no visual fidelity claim for screens.
- PostgreSQL migration not applied (no psql/server on cell).
- No auth flow, sessions, ledger, matching, custody calls, Ourbit calls,
  or 131 screens implemented. `foundationNotice` translations are new and
  unreviewed; shell seed translations are pack-provided, also unreviewed.
- CI not run on GitHub; nothing pushed. Remote write access unproven.

Update: Phase 0/1 was pushed 2026-12-07 as 45 text files to remote `main`
`48d14bca` (generated initial commit `da2db43` first; `trade.webp` +
`ci.yml` local-only). Write access proven.

## Phase 1 remainder — 2026-12-07 (local only, not pushed)
Delivered: customer auth (register/verify/resend/login/logout, password
reset revoking sessions), staff realm (invite accept, separate
cookies/host gate, mandatory MFA enrolment gate, provisioning behind
`staff.provision` + step-up, `cmd/admin` bootstrap), Argon2id passwords,
hashed single-use tokens/sessions/recovery codes, TOTP MFA with
AES-GCM-encrypted secrets, CSRF double-submit, rate limiting, step-up,
session list/revoke, HTTP deny-matrix tests (CS denied admin/provision,
customer denied staff routes), `auth.Store` port with in-memory +
PostgreSQL implementations, migration `0002_auth.sql`, checksum
migration runner (`cmd/migrate`), Docker Compose sandbox
(api/postgres/redis/nats + migrate job, non-root Dockerfile),
observability (redacted structured logs, `/metrics`, honest readiness,
graceful shutdown), wired auth UI in trader/admin/support shells with
51 keys x 9 locales (new translations unreviewed), OpenAPI expanded.
Email delivery remains honestly unavailable (outbox intent, no raw token
stored, responses say so). Unverified customers can sign in as
`pending_verification`; verification must gate future financial features.

Verified (exact):
- `go vet ./...` pass; `go test ./...` pass (auth flows, token
  single-use/expiry, reset revokes sessions, MFA/recovery single-use,
  rate limit, step-up, staff invite/mandatory MFA, HTTP flow + CSRF +
  cookie flags, HTTP deny matrix, metrics/readiness, staff host gate,
  migration runner order/idempotency/checksum, config gates).
  PostgreSQL integration test skipped locally (no
  `VELIX_TEST_DATABASE_URL`); CI workflow (local-only) now defines a real
  postgres:17 service, applies migrations twice, runs tests with it.
- `npm run build` (vue-tsc strict + Vite) pass, three entries.
- Built API smoke (in-memory, sandbox): register 201
  `email_delivery:unavailable` -> login 200 + cookies -> me 200 ->
  logout without CSRF 403 -> logout with CSRF 200 -> me 401;
  readyz `trade_ready:false`, `database:memory_dev_only`; metrics
  `velix_trade_ready 0`; logs contain no smoke email.
- Compose/CI YAML parsed OK (services api/migrate/nats/postgres/redis).

Failed / unrun (honest):
- Live PostgreSQL NOT verified locally: no PostgreSQL/Docker on cell;
  compose stack not started, images not pulled (concurrent NI/Custodium
  load). PG store + migrations are CI-verified only once Lucas pushes
  the workflow or runs compose.
- Screenshot check still blocked by environment policy (not retried);
  UI verified by typecheck/build only.
- No real email provider, passkeys, Redis-backed rate limiting,
  OpenTelemetry tracing, ledger/matching/custody/Ourbit calls, or 131
  screens. New auth translations unreviewed by native speakers.

Update: Phase 1 remainder was pushed 2026-12-07 as 39 text files to
remote `main` `4c89929e` (`trade.webp` + `ci.yml` local-only).

## Phase 2 — 2026-12-07 (local only, not pushed)
Delivered: assets/networks registry (`internal/assets`: canonical
ETH/BNB/TRX/SOL/TON/USDT, no BTC; all 10 network variants disabled; USDT
contract identity empty/unverified and enable-refused in Go + DB CHECK
until pinned from Custodium; BSC USDT Binance-Peg 18-decimal disclosure;
canonical USDT 18 decimals; exact decimal parse/format and lossless-only
precision conversion, NUMERIC(78,0) bound), exact ledger
(`internal/ledger`: checked big.Int amounts, balanced append-only
journals, user available/hold + custody/fee/deficit/adjustment-clearing
accounts, deterministic lock ordering, nonnegative user balances, holds
place/release/consume exact, transfer with explicit fee, gated
sandbox-only credit journal with no HTTP endpoint, maker/checker
adjustments with CS denied, reversing journals with explicit deficit
path, idempotency replay + payload-hash conflict, transactional outbox,
inbox dedup with altered-duplicate quarantine, trial balance / own
balances / journal lookup / reconciliation read models failing closed
`unknown` without external custody totals), `finance.read` RBAC
(finance operator/approver + auditor; CS denied), HTTP surface (public
assets, own balances, finance trial-balance/reconciliation/journal,
adjustment propose/approve/reject with step-up), PostgreSQL store +
migration `0003_ledger.sql` (deferred balanced-journal trigger,
append-only triggers), `docs/ledger.md`, OpenAPI 0.3.0. GUI gap: no
balances UI yet (API-only; shell must not show fake balances).

Verified (exact):
- `go vet ./...` pass; `go test ./...` pass all packages (assets
  precision/registry, ledger conservation property test over 300 random
  ops, concurrent holds exactly 10/50 succeeding from 1000, idempotency
  replay/conflict, hold exactness, maker/checker + CS denial,
  reversal/deficit, inbox/outbox, HTTP deny matrix + adjustment flow).
- `go test -race ./internal/ledger/` pass (2.096s test time; ~202s wall
  under concurrent NI/Custodium load).
- Built API smoke (sandbox, in-memory): readyz `ledger:foundation`,
  `trade_ready:false`; public assets all variants disabled; own-balances
  unauthenticated 401. OpenAPI YAML parses.

Failed / unrun (honest):
- Live PostgreSQL NOT verified locally: no PostgreSQL/Docker on cell.
  `TestPostgresConcurrentConservation` (concurrent holds + append-only
  check) is wired to run in CI (postgres:17 service, migrations applied
  twice, `VELIX_TEST_DATABASE_URL`) and skips locally; the Phase 2 gate
  is only fully proven once CI/compose runs it. PG store/migration SQL
  are compile-reviewed only.
- Screenshot/UI check not applicable (no UI change) and still
  environment-blocked from Phase 1.
- No custody adapter, deposits/withdrawals, matching, Ourbit calls,
  balances UI, or verified USDT contract identities yet. Email delivery
  still unavailable; unverified customers still cannot use financial
  features (none exposed).

Update: Phase 2 was pushed 2026-12-07 as 21 text files to remote `main`
`8da6a42b` (`trade.webp` + `ci.yml` remain local-only).

## Phase 3 — 2026-12-07 (local only, not pushed)

Delivered: Custodium HTTP adapter (actual HMAC, CSPRNG nonce, timeouts,
bounded GET retry, circuit breaker, correlation IDs, fail-closed
all-or-nothing config, testnet slug mapping, withdrawal/sweep as typed
Phase 5 refusals); in-process contract double (test/sandbox only, never
imported by `cmd/api`); webhook receiver (signature/window/constant-time,
inbox-before-ack, duplicate ack, altered-duplicate quarantine, async
canonical re-fetch); deposit workflow (provisioning jobs with backoff,
202 pending never fake address, states detected/confirming/held/
credited/reversed/unsupported, exactly-once ledger credit keyed by
custody deposit id, reversal with deficit + freeze flag, polling
reconciliation, customer-own + CS-redacted APIs, network status with
unknown-never-green); migration `0004_deposits.sql` + PG/memory stores;
treasury design doc; withdrawal state types only. Custodium pinned
read-only at clean `31d5ff5536f927267efb06250cfed57ddfe24f47` (deployed
revision still unproven; discrepancies in `docs/custodium-contract.md`).
Deposits disabled by default (`VELIX_DEPOSIT_NETWORKS` empty); USDT
identity unverified and enable-refused.

Verified:
- `go vet ./...` and `go test ./...` pass (all packages).
- HMAC request + webhook vectors asserted verbatim from Custodium docs.
- Adapter vs contract double: 409 provisioning, address/wallet/deposits/
  lookup/assets/health, GET retry, wrong-secret refusal, Phase 5
  refusals, PII UID refusal.
- Deposits: webhook credit exactly once (duplicate event, second event
  id, polling), altered-duplicate quarantine, stale/bad signature,
  held/confirming/unsupported/wrong-destination no credit, polling
  catch-up, reversal with deficit + freeze flag, trial balance balanced.
- HTTP deny matrix: unverified cannot provision, 202 pending, disabled
  variant 409, own deposits/balances, customer denied CS route, CS
  redacted read, staff denied customer route, bad webhook 400.
- `go test -race ./internal/deposits/ ./internal/ledger/` pass.
- Built API smoke (sandbox, custody unconfigured): readyz
  `custody:not_configured`, `trade_ready:false`; network-status all
  disabled/unavailable. OpenAPI YAML parses (v0.4.0).

Failed / unrun (honest):
- Live Custodium NOT run; funded testnet NOT authorized/run; no real
  funds/mainnet/production signing.
- Live PostgreSQL migration/store NOT verified locally (no PG/Docker on
  cell); PG code compile-reviewed only, CI-wired.
- GitHub CI not run; nothing pushed for Phase 3.
- No deposit UI (GUI gap recorded in `docs/custody-deposits.md`);
  frontend build not run (UI untouched).
- USDT contract identity/enablement unresolved; email delivery still
  unavailable; auth-account freeze wiring, failed-event attempt cap,
  and per-chain address normalization remain open.
- Matching/market data/orders and withdrawal execution not implemented.

## Phase 4 — 2026-12-07 (local only, not pushed)

Delivered: `internal/trading` (markets ETH/USDT + SOL/USDT disabled by
default, `VELIX_SANDBOX_MARKETS` sandbox-only enable, no BTC; deterministic
price-time FIFO book, integer ticks/lots, limit/market, GTC/IOC/FOK/
post-only, market-buy quote budget + market-sell quantity with collar, STP
cancel-incoming, replace=cancel/new, single-writer fencing epochs, durable
command log + checksummed snapshot/replay, crash-after-append recovery),
ledger `SettleTrade` (one balanced two-leg journal per fill, received-asset
maker/taker fees floor-rounded, price-improvement + residual release,
idempotent client order IDs with payload-hash clash), local-only market
data (ticker/depth seq/recent trades/UTC candles/24h from Velix fills;
empty market stays empty), Ourbit reference adapter (off unless
`VELIX_OURBIT_REFERENCE`; only GET ticker/price + klines 1m, allowlist
guard, cache/stale, labelled external_reference), HTTP public/private/
staff-scoped APIs + SSE stream (WebSocket not implemented; reconnect with
after_seq), migration `0005_trading.sql` + PG/memory stores, trader spot
panel wired to real APIs (form disabled unless enabled_sandbox; new strings
in 9 locales, unreviewed), OpenAPI v0.5.0, `docs/trading.md`.

Verified:
- `go vet ./...`, `go test ./...` pass (all packages);
  `go test -race ./internal/trading/ ./internal/ledger/` pass.
- Gate: two funded sandbox accounts end-to-end (exact balances/fees/
  improvement), FIFO, post-only/FOK/IOC/STP/market collar, cancel/replace
  priority, deterministic command-log replay (same book/trades/balances),
  snapshot recovery + crash-after-append settle exactly once, fencing,
  200-order property test (no crossed book, conservation, no negatives),
  Ourbit boundary test vs local double (only two GET paths; malformed/
  stale/interval/symbol refusals), HTTP deny matrix (anon 401, unverified
  403, disabled market 409, CS denied, finance staff read, SSE snapshot).
- Frontend `npm run build` passes. Built API smoke (default config):
  readyz matching=disabled trade_ready=false; markets disabled; empty
  depth/ticker; reference 503; anon order 401.

Failed / unrun (honest):
- Screenshots FAILED: `/opt/meta-chromium/chrome --headless=new
  --no-sandbox --disable-gpu --screenshot=...` (trader/admin/support
  1440x900, trader mobile 390) all returned `Hatch WebGL domain policy is
  required for browser startup`. HTML snapshots (not screenshots) saved
  outside repo in `~/workspace/your_files/velix-phase4/`.
- Live PostgreSQL NOT run (no PG/Docker on cell; PG trading tests skip
  without VELIX_TEST_DATABASE_URL, CI-wired). GitHub CI not run.
- Live Ourbit NOT called (local double only). No benchmark claimed.
- WebSocket not implemented (SSE/polling instead). Nothing pushed.

Update: Phase 4 was pushed 2026-12-07 as 27 text files to remote `main`
`4ba6611f` (`trade.webp` + `ci.yml` remain local-only). Screenshots were
captured with vanilla Chrome Headless Shell (outside repo,
`~/workspace/your_files/velix-phase4/`) and sent to Lucas.

## Phase 5 — 2026-12-07 (local only, not pushed)

Delivered: `internal/withdrawals` (disabled by default; enabling needs
`VELIX_WITHDRAWAL_NETWORKS` + treasury payout wallets + Custodium, USDT
refused while identity unverified; address book with 24h cooling,
per-network address format validation, exact gross/fee/net, min/max +
daily velocity, freeze flags, hold at request, maker-checker review
(finance.payout.review -> finance.payout.approve, step-up), bound-intent
dispatch with stable idempotency key, ambiguous -> unknown with hold
kept, polling + webhook canonical re-fetch, exactly-once settlement
(Dr hold / Cr custody net / Cr fee) and release, cancel/reject only
pre-dispatch, audit trail), custody port/client/double payout surface
(withdrawals/sweeps/balances, timeout-after-accept + reject injection,
sweep destination rejection), treasury hot/cold policy + sweep jobs
(no destination field anywhere) + gas status unknown read-only,
three-way reconciliation (ledger vs custody-reported vs records,
unknown fail-closed, severity, daily snapshots, no auto-adjustment),
migration `0006_withdrawals.sql` + PG/memory stores, HTTP customer/
staff/CS-redacted APIs + OpenAPI v0.6.0, trader withdrawal panel + admin
finance panel (13 new strings x 9 locales, unreviewed),
`docs/withdrawals-treasury.md`. Custodium pinned read-only at
`a0899039af6e3ed7ddedf023c84d37cb36207b59` (deployed revision unproven).

Verified:
- `go vet ./...`, `go test ./...` pass (all packages);
  `go test -race ./internal/withdrawals/ ./internal/ledger/` pass.
- Gate tests vs contract double: hold/dispatch/complete exact balances
  + fee, duplicate request replay/conflict, maker-checker (maker cannot
  approve, CS denied), allowlist cooling, velocity, freeze,
  timeout-after-accept -> unknown, no double-pay (one upstream record),
  webhook duplicate settle exactly once, dispatch 422 release exactly
  once, reconciliation ok/break-high/unknown fail-closed, sweep job +
  CS denial, HTTP deny matrix (anon 401, step-up/unverified gates,
  disabled 409, CS denied finance, sweep destination 422).
- Frontend `npm run build` passes. Built API smoke (default config):
  readyz withdrawals=disabled trade_ready=false; network-status
  withdrawal unavailable; anon withdrawals 401.
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-phase5/` (trader/admin/support 1440,
  trader mobile, full-height, withdrawal + finance panel crops),
  visually inspected: withdrawals disabled, empty history/address
  book, finance sign-in required. No fake data.

Failed / unrun (honest):
- Live PostgreSQL NOT run (no PG/Docker on cell; PG withdrawal tests
  skip without VELIX_TEST_DATABASE_URL, CI-wired). GitHub CI not run.
- Live Custodium / funded testnet NOT run or authorized; pack Phase 5
  gate (funded custody end-to-end, pooled-funding proof) NOT met.
- Address checksum validation, memo enforcement, network fee
  estimation and gas expense journals not implemented (flat sandbox
  fees disclosed). Nothing pushed for Phase 5.

Update: Phase 5 was pushed 2026-12-07 as 39 text files to remote `main`
`0ad4e576` (`trade.webp` + `ci.yml` remain local-only).

## Phase 6 — 2026-12-07 (local only, not pushed)

Delivered: stdlib RFC 6455 WebSocket (no new dependency; SSE kept) —
public ticker/depth/trades/candles topics with seq snapshot/update +
resync (EventsAfter + snapshot), private session-auth topics
orders/fills/balances/deposits/withdrawals/notifications scoped to the
session UID, origin check, 20-subscription + 60-msg/min limits, bounded
outbound queue with slow-consumer disconnect, ping/read deadlines;
`internal/account` (scoped API keys read/trade with IP allowlist,
SHA-256 hash at rest, secret shown once, step-up create/revoke,
last-used; in-app notifications from real events via ledger outbox
consumer + withdrawal/security hooks with dedup keys and preferences,
email honestly unavailable; own login history); private API (overview,
profile locale, history with filters/cursor pagination, statement +
CSV from own journal lines, average-cost PnL from actual local fills
with valuation only from local last trade, trades CSV, security
summary, password change revoking other sessions); API-key auth on
scoped private reads + order place/cancel/replace (never withdraw/key
management/security); migration `0007_account.sql` + PG/memory stores;
OpenAPI v0.7.0; trader navigation UI over implemented surfaces
(32 new strings x 9 locales, unreviewed; `?locale=` override),
`docs/trader.md` route coverage: 16/40 trader concepts implemented,
5 partial, 19 pending (copy/DCA/tickets/referral/rewards/reserve/
closure/transfers/help not claimed).

Verified:
- `go vet ./...`, `go test ./...` pass (all packages);
  `go test -race ./internal/account/ ./internal/platform/web/` pass.
- Account tests: key lifecycle/scopes/IP allowlist/revoke, notification
  dedup/preferences/security-always, login history own-only. HTTP:
  anon 401, overview/statement/CSV/PnL/history, cross-user statement
  isolation, notification from sandbox-credit journal, step-up gate
  for keys, read key reads balances but cannot order or manage keys,
  secret never listed, password change revokes other sessions, locale
  update/validation. WebSocket (real TCP upgrade): public depth
  snapshot+seq, private topic denied on public, BTC topic denied,
  resync snapshot, cross-origin 403, anon private 401, private
  notifications/balances snapshots own-scoped.
- Frontend `npm run build` passes. Built API smoke: readyz
  websocket=ok notifications=in_app matching/withdrawals disabled
  trade_ready=false; anon overview 401; WS upgrade 101.
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-phase6/` (trader 1440, full-height,
  nav crop, mobile 390, fa RTL), visually inspected: trader tab
  navigation, honest sign-in-required state, RTL layout. No fake data.

Failed / unrun (honest):
- Live PostgreSQL NOT run (no PG/Docker on cell; PG account test skips
  without VELIX_TEST_DATABASE_URL, CI-wired). GitHub CI not run.
- Browser/Accessibility gate from pack not fully met: no automated
  browser test suite or a11y audit; screenshots + RTL check only.
  Authenticated trader panels verified by API tests, not screenshot
  (screenshot session unauthenticated).
- Copy trading/DCA and 19 trader concepts pending (see docs/trader.md).
  Email delivery still unavailable. Nothing pushed for Phase 6.

Update: Phase 6 was pushed 2026-12-07 as 34 text files to remote `main`
`2eec20f3` (`trade.webp` + `ci.yml` remain local-only).

## Phase 7 — 2026-12-07 (local only, not pushed)

Delivered: `internal/support` (tickets with lifecycle open/assigned/
waiting_customer/waiting_internal/resolved/closed/reopened, internal
notes excluded at store level from customer reads, macros, announcements
draft/publish/archive per-locale; migration `0008_support.sql` + PG/memory
stores, no seeded fixtures); admin APIs/UI (operations overview from real
aggregates, user search/detail, freeze/unfreeze + session revoke with
reason/step-up/audit, market/asset/fee config reads, market halt/resume
returning to configured status — enabling stays operator config, order/
trade/deposit surveillance, staff list + role catalogue incl. never-granted
permissions, role assignment SoD (no self-change, platform_owner only by
owner, target sessions revoked), audit search, risk-limits read, content
management + public published announcements with honest locale fallback);
CS APIs/UI (queue, case workspace, assign/reply/internal-note/status/
escalate/freeze-request-via-escalation, escalations, macros lead-managed,
redacted lookup/customer/order, SLA counts from real tickets); customer
tickets in trader shell; RBAC additions content.manage +
support.macro.manage (CS still denied all financial mutations); OpenAPI
v0.8.0; 16 new strings x 9 locales (unreviewed); `docs/admin-cs.md`
coverage: admin 20/35 implemented, 8 partial, 7 pending; CS 12/16
implemented, 2 partial, 2 pending; trader tickets implemented (18/40).

Verified:
- `go vet ./...`, `go test ./...` pass (all packages);
  `go test -race ./internal/support/ ./internal/platform/web/` pass.
- Support tests: lifecycle, internal-note isolation, cross-customer
  404, escalation, closed-state guards, macro/announcement draft-publish.
- HTTP gate test: customer ticket flow + isolation, CS queue/note/reply/
  freeze-request, CS denied 11 admin/financial/content/macro mutations,
  redacted lookup masking, lead macros, admin overview/search/roles,
  role SoD, content draft-not-public then publish + fa fallback,
  security freeze step-up/reason/session-revoke, market halt/resume to
  disabled, audit search, unfreeze.
- Frontend `npm run build` passes. Built API smoke: readyz
  admin=console support=tickets matching/withdrawals disabled
  trade_ready=false; public announcements empty; anon admin/CS/customer
  ticket routes 401.
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-phase7/` (admin/support 1440, full-height,
  panel crops, mobile 390, support fa RTL), visually inspected: admin
  console + support queue tabs, honest sign-in-required state. No fake data.

Failed / unrun (honest):
- Live PostgreSQL NOT run (no PG/Docker on cell; PG support store
  compile-reviewed, CI-wired via migrations). GitHub CI not run.
- Authenticated admin/CS panels verified by API tests, not screenshot
  (screenshot session unauthenticated, same as Phase 6).
- Attachments, knowledge base, verification/KYC queue, blacklist,
  incidents, market-maker and strategy (copy/DCA) admin surfaces pending.
  Email delivery still unavailable. Nothing pushed for Phase 7.

## Next
Phase 8: advanced orders / market-maker controls / SDK / ops, with
copy trading + DCA as gated workstreams (pack sequencing). Push of
Phase 7 awaits Lucas (`trade.webp` + `ci.yml` remain local-only).

Update: Phase 7 was pushed 2026-12-07 as 29 text files to remote `main`
`7e25faa5` (`trade.webp` + `ci.yml` remain local-only).

## Phase 8 — 2026-12-07 (local only, not pushed)

Delivered: advanced orders in `internal/trading` (stop-limit/stop-market
`pending_trigger` with hold at placement, trailing stop from local
peak/trough, OCO pair with sibling cancel on fill/trigger, post-only
iceberg with displayed-depth-only + priority reset on refresh, expiry at
command time, cancel pending, durable `cancel_all`, fee-bps snapshot per
order; triggers use local last trade only, Ourbit reference never
triggers/executes; replay-deterministic incl. cancel-all);
`internal/strategy` gated workstreams (disabled by default,
`VELIX_STRATEGIES` sandbox-only): MM programmes (versioned fee tier,
max open orders/notional checks, 600/min rate tier, quote-obligation
monitoring only, kill-switch cancel-all for MM + admin), copy trading
(leader apply/review SoD, actual-fill stats only, performance
unavailable, no profit share, isolated subaccount allocation, capped
IOC child orders, daily/max caps, price guard, sell capped to owned
base, dedup, no recursive copy, durable skip reasons, pause/stop
returns balances), DCA (daily/weekly/monthly UTC anchor clamping,
preview, total-cap allocation, IOC collar, unique plan/slot runs,
insufficient-funds/no-liquidity/missed-slot skips, no catch-up),
strategy halts (strategy.halt), RBAC strategy.manage/strategy.halt/
marketmaker.manage (CS redacted counts-only read, no mutations);
migration `0009_strategy.sql` + PG/memory stores; Go + TypeScript SDKs
in `sdk/` with contract tests; ops runbooks/alert definitions/backup
dry-run script/public status endpoint; trader Strategies panel + spot
advanced fields + admin Strategies/MM tab; 14 new strings x 9 locales
(unreviewed); OpenAPI v0.9.0. Coverage: trader 26/40 implemented,
8 partial, 6 pending; admin 24/35, 8 partial, 3 pending; CS 13/16,
2 partial, 1 pending.

Verified:
- `go vet ./...`, `go test ./...` pass (all packages incl. sdk);
  `go test -race ./internal/trading/ ./internal/strategy/` pass.
- Advanced tests: stop trigger, trailing peak, OCO fill/trigger,
  iceberg depth/priority, expiry/cancel-pending/cancel-all, MM fee
  snapshot, replay determinism (depth/trades/balances equal).
- Strategy tests: disabled gate, leader review SoD/CS deny, copy caps/
  dedup/no-liquidity skip/stop-returns, MM kill switch + obligation,
  DCA slots/execution/skip/halt/insufficient-funds.
- HTTP deny matrix: public status/leaders honest, anon 401, disabled
  mutations 409, advanced order on disabled market 409, CS redacted
  read + mutation denies, ops/sec/listing permission split, halt/resume.
- TypeScript SDK `tsc --noEmit` pass; frontend `npm run build` passes.
- Built API smoke: readyz strategies=disabled matching/withdrawals
  disabled trade_ready=false; public status/leaders honest; anon
  subscriptions 401. Backup dry-run script runs (no DB touched).
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-phase8/` (trader/strategy/spot/admin/
  admin-strategy/support 1440, trader mobile 390), visually inspected:
  Strategies tab disabled/empty states, advanced order fields, admin
  Strategies/MM tab. No fake data.

Failed / unrun (honest):
- Live PostgreSQL NOT run (no PG/Docker on cell; PG strategy/trading
  stores compile-reviewed). GitHub CI not run.
- Authenticated strategy/MM panels verified by API tests, not
  screenshot (screenshot session unauthenticated).
- Gaps: copy loss-limit auto-pause needs a valuation method (recorded,
  not faked); market halt state is in-memory, so replay during a halt
  can differ in trigger timing; manipulation surveillance is policy +
  monitoring, no automated detection claimed; alert definitions not
  wired to a pager; real backup/restore drill not performed.
- Email delivery still unavailable. Nothing pushed for Phase 8.

## Next
Phase 9: DR/security/legal/pilot decision — external gates (independent
security review, legal/compliance, funded testnet, real restore drill,
written sign-off) must not be simulated. Push of Phase 8 awaits Lucas
(`trade.webp` + `ci.yml` remain local-only).

Update: Phase 8 was pushed 2026-12-07 as 40 text files to remote `main`
`eb15bbfe` (`trade.webp` + `ci.yml` remain local-only).

## Phase 9 — 2026-12-07 (local only, not pushed)

Delivered: `internal/launchgate` registry v1 (8 external mandatory
gates: independent security review, pentest, custody reconciliation
evidence, legal/compliance, funded testnet qualification, DR drill on
real infra, key ceremony/ops readiness, written launch sign-off) with
fail-closed evaluator (all BLOCKED, decision NO_GO,
production_allowed=false; only approved external evidence with named
approver/org/date/reference can satisfy a gate; synthetic/tabletop/
internal evidence labelled and never satisfies — tested), evidence
submission/review maker-checker + step-up API
(`launchgate.read/propose/approve`; CS denied entirely), migration
`0010_launch_gates.sql` (no seeded evidence) + PG/memory stores, admin
Launch gates tab (3 new strings x 9 locales, unreviewed), readyz
`launch_gates=blocked pilot_decision=no_go`, OpenAPI v1.0.0-sandbox;
DR package (RPO/RTO policy targets, synthetic restore drill script run
and labelled synthetic, export/erasure procedure); security pass
(SBOM `docs/sbom.cdx.json` 127 Go+npm components via
`scripts/generate-sbom.py`, secrets scan clean outside tests/
placeholders, headers/CORS/rate-limit review, threat model update,
reviewer RFP prepared unsent); legal package (terms/risk/privacy
drafts marked DRAFT-not-legal-advice, jurisdiction checklist, KYC/AML
decision UNDECIDED = blocked, pilot memo NO-GO default);
`docs/phase9-launch-gates.md`.

Verified:
- `go vet ./...`, `go test ./...` pass (all packages): gate evaluator
  all-blocked default, synthetic/tabletop/internal cannot pass,
  external passes one gate only, maker-checker, validation; HTTP deny
  matrix (anon 401, CS 403 read+submit, step-up required, ops propose
  not approve, security approves synthetic yet gates stay BLOCKED,
  auditor read-only); production config refusal (existing test + smoke
  exit 2).
- Frontend `npm run build` passes. Built API smoke: readyz
  launch_gates=blocked pilot_decision=no_go trade_ready=false; anon
  launch-gates 401; VELIX_ENV=production refused exit 2.
- Synthetic restore drill script run: checksum-verified fixture
  restore, labelled synthetic (not DR gate evidence).
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-phase9/` (admin/trader/support 1440,
  admin full-height + gates-tab crop, admin mobile 390), visually
  inspected: Launch gates tab present, honest sign-in-required state.

Failed / unrun (honest):
- ALL external gates BLOCKED: no independent security review, pentest,
  custody reconciliation evidence, legal approval, funded testnet, real
  DR drill, key ceremony, or written sign-off has happened. Pilot
  decision NO-GO. Nothing simulated or marked passed.
- `npm audit` NOT run (registry policy denied audit endpoint);
  `govulncheck` not installed/not run — dependency vulnerability
  status unknown, not clean.
- Live PostgreSQL NOT run (no PG/Docker on cell; PG launch-gate store
  compile-reviewed). GitHub CI not run.
- Authenticated gates panel verified by API tests, not screenshot.
- Email delivery still unavailable; USDT identity still unverified.
  Nothing pushed for Phase 9.

## Next
External gates only (see docs/phase9-launch-gates.md): independent
review/pentest, legal/KYC-AML decision, funded testnet, real DR drill,
key ceremony, written sign-off. Push of Phase 9 awaits Lucas
(`trade.webp` + `ci.yml` remain local-only).

Update: Phase 9 was pushed 2026-12-07 as 22 text files to remote `main`
`fc458eb5` (`trade.webp` + `ci.yml` remain local-only).

## Coverage tranche 1 — 2026-12-07 (local only, not pushed)

Delivered: route-coverage closure (see `docs/coverage-tranche1.md`;
counts also at `GET /api/v1/public/coverage`). Trader 26/40+8 partial
+6 pending → 36/1/3 (open-orders, order/deposit/withdrawal detail,
copy-detail, lead-dashboard, dca-detail, help/KB, sandbox-only
internal transfers, account closure; verification partial
records-only KYC undecided; reserve-inclusion/referral/rewards
pending external/legal). Admin 24/35+8+3 → 32/2/1 (journals,
reports builder, monitoring, webhooks, custody-health, manual
blacklist maker-checker enforced at login/withdrawal/transfer/
closure, incidents, enforceable maker-checker policies;
verification-queue + gas partial, admin-growth pending). CS
13/16+2+1 → 16/0/0 (knowledge, SLA policies/breaches, cs-profile;
CS still denied every admin/financial mutation). Ticket attachments
quarantined (malware scanning unavailable, download refused).
`internal/coverage` records + migration `0011_coverage.sql` (no
seeded content) + PG/memory stores; Coverage panel in trader/admin/
support shells; 25 new strings x 9 locales (unreviewed); OpenAPI
v1.1.0-sandbox (also fixed pre-existing invalid `?` flow summaries).
Recorded gaps closed: copy loss-limit valuation (local last trade
only, floor; breach auto-pauses with durable skip) and durable
market halt/resume commands replayed across restart.

Verified:
- `go vet ./...`, `go test ./...` pass (all packages incl. sdk);
  `go test -race ./internal/trading/ ./internal/strategy/
  ./internal/coverage/ ./internal/platform/web/` pass.
- New tests: coverage records/maker-checker/quarantine, halt replay
  across restart, copy valuation auto-pause, HTTP deny matrix (CS
  denied admin/financial coverage surfaces, KB/SLA lead-only,
  blacklist/policy maker-checker, attachment quarantine 409,
  verification records-only, transfer validation, closure revokes
  login, public help/incidents/coverage).
- Frontend `npm run build` passes; TypeScript SDK `tsc --noEmit`
  passes; OpenAPI YAML parses (201 paths).
- Built API smoke: readyz launch_gates=blocked pilot_decision=no_go
  trade_ready=false matching/strategies/withdrawals disabled;
  public coverage/help/incidents honest empty/counts; anon
  open-orders 401; production refused exit 2.
- Screenshots via vanilla Chrome Headless Shell outside repo in
  `~/workspace/your_files/velix-coverage1/` (trader/admin/support
  1440, trader mobile 390), visually inspected: Coverage panels with
  new tabs, honest sign-in-required states. No fake data.

Failed / unrun (honest):
- Live PostgreSQL NOT run (no PG/Docker on cell; PG coverage/ledger/
  deposits stores compile-reviewed). GitHub CI not run.
- Authenticated coverage panels verified by API tests, not
  screenshot (screenshot session unauthenticated).
- KYC undecided (verification records only), malware scanning
  unavailable (attachments quarantined, never served), email
  unavailable, USDT unverified, gates BLOCKED / pilot NO-GO.
  Nothing pushed for this tranche.

## Next
External/legal decisions only for remaining coverage (KYC, reserve
evidence, growth/rewards, Custodium gas) plus Phase 9 external
gates. Push of coverage tranche 1 awaits Lucas (`trade.webp` +
`ci.yml` remain local-only).

Update: coverage tranche 1 was pushed 2026-12-07 as 39 text files to
remote `main` `178ea4f4` (`trade.webp` + `ci.yml` remain local-only).

## Referral/affiliate — 2026-12-07 (local only, not pushed)
Delivered (Lucas: "Referral and affiliate, referral dashboard, api to
verify referrals by uid"; see `docs/referral.md`): `internal/referral`
(unique codes + `/register?ref=` link, immutable signup attribution via
register `referral_code`, self/cycle/duplicate/invalid/frozen/
blacklisted refused + abuse-event log, affiliate apply/review
maker-checker with custom code, versioned commission policy
maker-checker DEFAULT disabled rate 0 — no seeded economics, accrual
only from actual fee-income ledger lines of settled trades, idempotent
per fee entry, self-trade + referrer-counterparty wash exclusion,
per-referee/daily caps, attribution window snapshot, reversal handling
accrued->reversed / paid->reversal_due, payout maker-checker from fee
income via balanced ledger journal), migration `0012_referral.sql` +
PG/memory stores, trader Referral panel (code/link copy, masked
referrals, active = status active + settled local trade, commission
accrued/paid, verify-by-UID form, affiliate apply), admin Growth panel
(policy/affiliate/payout review, accrual run, abuse flags), CS
redacted counts only (denied every growth mutation), verify-by-UID API
(session or read-scoped API key, uniform non-referral response,
30/min rate limit, audit-logged; admin verify any pair), OpenAPI
v1.2.0-sandbox (213 paths), Go/TS SDK verify+dashboard (also fixed SDK
API-key header to `X-Velix-Api-Key`), 12 new strings x 9 locales
(unreviewed). Coverage: trader 38/40 (referral-dashboard + rewards),
admin 33/35 (admin-growth), CS 16/16.

Verified: `go vet ./...`, `go test ./...` pass (all packages);
`go test -race ./internal/referral/` pass; referral unit tests
(attribution immutable/self/cycle/abuse, affiliate custom code,
policy default-off + maker-checker, accrual exact/idempotent/
fee-verified/wash exclusion, payout ledger + split + reversal, trial
balance) and HTTP deny matrix (anon 401, invalid code 400 pre-create,
attributed signup, masked dashboard, uniform verify, read API key
verify, CS counts + growth denies, affiliate review, policy
maker-checker, accrue honest zero, payout-above-accrued 409);
frontend `npm run build` pass; TS SDK `tsc --noEmit` pass; OpenAPI
YAML parses; built API smoke readyz referral=sandbox_default_off
launch_gates=blocked pilot_decision=no_go trade_ready=false, coverage
38/33/16, anon dashboard 401, production refused exit 2. Screenshots
via vanilla Chrome Headless Shell outside repo in
`~/workspace/your_files/velix-referral/` (trader/admin/support 1440,
trader mobile 390, referral crop), visually inspected: Referral/Growth
panels with commission-disabled notice, honest sign-in states.

Failed / unrun (honest): live PostgreSQL NOT run (no PG/Docker on
cell; PG referral store compile-reviewed). GitHub CI not run.
Authenticated referral panels verified by API tests, not screenshot.
Commission economics unset by design (disabled/0 until Lucas approves
a policy). Email unavailable, USDT unverified, gates BLOCKED / pilot
NO-GO. Nothing pushed for this tranche.

## Public-site tranche — 2026-12-07 (local only, not pushed)
Delivered: public coverage scored 8/14/18 -> 34 implemented / 6 partial /
0 pending of 40 (`docs/public-site.md`, `/api/v1/public/coverage`).
Fees from market policy, FAQ/events/careers/community/downloads
published-records only (CMS maker-checker publish), legal drafts marked
draft_not_approved, reserves evidence_unavailable, demo unavailable,
announcement/leader detail, honest public pages, consent-gated
rate-limited inquiry/feedback/listing intake with opaque receipts,
exact-match verify-channel (identifier never fetched), sitemap/robots,
SEO meta, hash-routed PublicPanel, 24 strings x 9 locales (unreviewed),
migration 0013, OpenAPI v1.3.0-sandbox.
Verified: `go vet ./...`, `go test ./...` pass (incl. public honest
empties, intake consent, CS content deny, maker-checker publish,
lookalike channel not_listed, sitemap public-only); frontend build
pass; smoke readyz blocked/no_go trade_ready=false, coverage public
34/6/0, verify-channel registry_empty, production refused exit 2.
Screenshots vanilla Chrome Headless Shell in
`~/workspace/your_files/velix-public/` (markets/fees 1440, mobile 390,
fa RTL fees), visually inspected.
Failed/unrun: live PostgreSQL NOT run (no server/Docker; bounded apt
update timed out, no package lists; migration 0013 compile-reviewed).
GitHub CI not run. Nothing pushed for this tranche.

## Demo tranche — 2026-12-07 (local only, not pushed)
Delivered: isolated demo trading (`internal/demo`, `docs/demo-trading.md`):
separate demo ledger + matching-engine instance (own book/log/snapshots),
guest (HttpOnly cookie + CSRF, hashed token, 10/min/IP session limit) or
customer-scoped (`customer.demo.own`; staff/CS no demo permission)
accounts, synthetic virtual balance 100k USDT + 10 ETH + 100 SOL labelled
DEMO, reset = cancel demo orders + generation advance + fresh virtual
balance, plain limit/market only (advanced refused), 60/min order limit,
demo market data labelled demo_internal_execution, Ourbit reference-only.
PG: `demo` schema tables (migration 0014, no FKs to real rows) via
search_path=demo,public pool. DemoPanel with persistent DEMO banner,
5 keys x 9 locales (unreviewed). OpenAPI v1.4.0-sandbox (247 paths).
Coverage public 34/6/0 -> 35/5/0 (demo-trading implemented).
Verified: `go vet ./...`, `go test ./...` pass; race demo/trading pass;
isolation tests (demo buy does not fill real resting sell, demo fill
leaves real trades/volume/trial balance untouched, demo session cannot
reach real orders/balances, CSRF deny, reset restores virtual balance,
customer demo separate from real balances); frontend build pass; smoke
readyz demo=isolated_synthetic launch_gates=blocked pilot_decision=no_go
trade_ready=false, coverage public 35/5/0, guest session+balances honest,
production refused exit 2. Screenshots vanilla Chrome Headless Shell in
`~/workspace/your_files/velix-demo/` (demo panel crop 1440, mobile 390,
fa RTL), visually inspected: persistent DEMO banner.
Failed/unrun: live PostgreSQL NOT run (no server/Docker on cell;
migration 0014 + search_path pool compile-reviewed). GitHub CI not run.
Authenticated demo order flow verified by API tests, not screenshot
(screenshot shows pre-start state). Nothing pushed for this tranche.

## Address/memo/fee tranche — 2026-12-07 (local only, not pushed)
Delivered: checksum address validators (`internal/assets/address.go`):
EIP-55 (mixed-case enforced, canonical checksummed), Tron base58check,
Solana base58 32-byte, TON friendly CRC16 + raw; applied at address-book
add, withdrawal request, and custody deposit-address activation; no BTC,
USDT variants still enable-refused. Memo/tag policy per network (TON
comment <=128, Solana/Tron <=256, EVM memo refused not dropped), bound
into address-book identity + withdrawal intent + Custodium payload
(contract-double echoes; live field name unverified), shown in GUI
confirmation, CS sees memo_present only. Versioned maker-checker
network-fee policies (flat+bps clamped min/max, migration 0015, no seed
rows): no approved policy = estimate unavailable + requests refuse (no
invented fee); estimate/address-validate endpoints, staff fee-policy
routes (CS denied), fee snapshot + estimated-vs-actual reconciliation
on Custodium report. GUI validation feedback + fee preview + confirm
step, 8 keys x 9 locales (unreviewed). OpenAPI v1.5.0-sandbox (252 paths).
Verified: `go vet ./...`, `go test ./...` pass; race withdrawals/assets
pass; validator vectors (EIP-55 spec, Tron/Solana/TON known-good/bad),
fee clamp/supersede/maker-checker, memo binding, actual-fee variance
tests; frontend build pass; smoke readyz launch_gates=blocked
pilot_decision=no_go trade_ready=false withdrawals=disabled, anon
fee-estimate/address-validate 401, production refused exit 2.
Screenshots vanilla Chrome Headless Shell in
`~/workspace/your_files/velix-address/` (withdrawal panel 1440, mobile
390, fa RTL), visually inspected: honest disabled state.
Failed/unrun: live PostgreSQL NOT run (migration 0015 compile-reviewed);
GitHub CI not run; live Custodium memo/actual-fee fields unverified;
fee estimation is policy-based, not live network conditions; gas
expense journals still open. Nothing pushed for this tranche.

## Email tranche — 2026-12-07 (local only, not pushed)
Delivered: fail-closed SMTP email (`internal/email`, `docs/email.md`).
Unconfigured = unavailable exactly as Phase 1 (no fake sent). Env-only
all-or-nothing SMTP config (host/from/outbox-key required together,
username/password together, plain TLS=none refused except localhost
sandbox); secrets never in repo/logs (redacted)/API. Durable outbox
(migration 0016, PG+memory): idempotency key, recipient+params
AES-256-GCM encrypted at rest (masked recipient only queryable),
payload wiped on sent/dead, retry backoff 1m/5m/25m/2h, dead-letter
after 5, classified errors only. Worker drains only when configured.
Kinds: verify/reset/staff-invite (existing hashed single-use tokens,
endpoints report `queued` never `sent`), security alerts,
deposit/withdrawal notices, ticket-reply notice (body never copied).
Templates 9 locales (unreviewed), text+HTML, RTL fa/ar, no tracking.
Admin Email delivery tab + `GET /staff/v1/admin/email/health`
(`admin.email.read`, counts/masked only, CS denied). 1 new GUI key x 9
locales. OpenAPI v1.6.0-sandbox (253 paths).
Verified: `go vet ./...`, `go test ./...` pass (all packages); race
email/config pass; fake-SMTP tests (plain+auth delivery, STARTTLS
self-signed, auth-failure retry->dead-letter, unconfigured unavailable,
payload encryption/masking, template RTL/no-tracking), config
fail-closed tests, HTTP deny matrix (anon 401, CS 403, owner health
unavailable, readyz email_delivery=unavailable); frontend build pass;
OpenAPI YAML parses; smoke readyz email_delivery=unavailable
launch_gates=blocked pilot_decision=no_go trade_ready=false, register
email_delivery=unavailable, anon email health 401, production refused
exit 2. Screenshots vanilla Chrome Headless Shell in
`~/workspace/your_files/velix-email/` (admin 1440 with Email delivery
tab, admin mobile 390, trader fa RTL), visually inspected.
Failed/unrun: live PostgreSQL NOT run (migration 0016 compile-reviewed);
GitHub CI not run; live SMTP provider NOT tested (fake SMTP only) —
provider/credentials remain Lucas's config decision. Authenticated
email-health panel verified by API tests, not screenshot. Nothing
pushed for this tranche.

## Design fidelity pass — 2026-12-07 (local only, not pushed)
Delivered: exact editorial tokens in `web/shared/style.css`, customer
shell restructured to preview layout (80px nav, editorial hero with
exact trade art, shortcut cards, auth split with identity art), staff
console rail/top-bar, panel/table/input normalization, brand art
identity/security/wallet + smalls + trade-small integrated SHA-verified
(binary, local-only for snapshot push), 7 hero strings x 9 locales
(unreviewed), `docs/design-fidelity.md` + asset inventory updated
(19 integrated exactly, 190 reference-only; art-atlas source-only).
Verified: frontend build pass; screenshots vanilla Chrome Headless
Shell in `~/workspace/your_files/velix-fidelity/` (trader home/admin/
support 1440, mobile 390, fa RTL, side-by-side home/admin vs previews),
visually inspected: home closely matches preview, honest disabled/
sign-in states, no preview data imported.
Failed/unrun: not pixel-exact; spot terminal grid/portfolio donut and
admin metric cards not reproduced (functional panels, no fake data);
dark theme not implemented; authenticated panels API-tested only.

## Design fidelity round 2 (local, not pushed)
Spot terminal grid (trade bar/book/chart/order-entry/markets+trades,
real local data, labelled Ourbit reference candles fallback, honest
empty states, responsive collapse), portfolio donut from real balances
only (USDT valuation via local last trade; unpriced = unavailable;
zero = empty ring), admin overview metric cards + activity bars from
real aggregates, dark theme toggle with exact pack dark tokens
(persisted, RTL-safe), mobile hamburger menu. 12 new i18n keys x9
locales (237/locale, unreviewed). Verified: go vet, go test ./...,
frontend build (vue-tsc+Vite), smoke /readyz blocked/no_go/
trade_ready=false, markets disabled, production refused, screenshots
desktop spot/dark/fa/mobile+menu/admin-dark + side-by-side vs pack
previews (outside repo). Unrun: live PG/CI/Custodium/SMTP; populated
authenticated donut/admin not screenshot-verified. Gates BLOCKED,
pilot NO-GO. Not pushed.

## Design fidelity round 3 (local, not pushed)
Spot dual buy/sell panels + % slider over real available balance
(disabled signed-out/zero/market-disabled), favorites star/filter
(localStorage), depth aggregation toggle, chart price/time axes +
volume bars from local klines only (reference candles: no volume),
admin 14-day activity time-series from real timestamps
(overview `activity_series`, honest zeros, test-asserted). 4 new
i18n keys x9 locales (241/locale, unreviewed). Verified: go vet,
go test ./..., frontend build, smoke, screenshots spot
light/dark/fa/mobile + admin + side-by-side (outside repo).
Unrun: live PG/CI/Custodium/SMTP; populated authenticated panels not
screenshot-verified. Gates BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 1 (local, not pushed)
Per-screen audit+fix of 12 previews (markets, fees, about, help-public,
overview, balances, order-history, security, profile/settings,
referral-dashboard, login, register): shared page-head/banner/table-card
pattern, markets cards+directory, fees maker/taker table, help
directory, portfolio+allocation+metric cards, balances search/hide-zero,
orders filters/table, security/profile/referral banners, auth
confirm-password/accept-terms + pill actions. 22 new i18n keys x9
(263/locale, unreviewed). Verdicts in docs/design-fidelity.md
(15/151 previews audited incl. rounds 1-3). Verified: go vet,
go test ./..., frontend build, smoke readyz blocked/no_go/
trade_ready=false + production refused exit 2, authenticated
screenshots + side-by-side in ~/workspace/your_files/velix-fidelity4/.
Unrun: live PG/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## User dashboard (Ourbit-inspired, local, not pushed)
Lucas supplied an Ourbit profile screenshot; extracted sections
Profile/Vouchers/Security/Identification/Referral/Withdrawal
Addr./Contacts/Sub-Account Management/API Management/Settings built as
`web/shared/UserDashboard.vue` (left section nav + cards, Velix editorial
style; no personal data from screenshot used). Real data only: masked
email, real UID, sign-up time (accountView now exposes created_at),
last login from login history, daily withdrawal limit unavailable
(withdrawals disabled, dash), Identification records-only/KYC
undecided with Verify Now to section, Spot maker/taker fees from real
market policy (no futures), real referral link. Security/API/addresses/
settings wired to existing APIs/panels; Vouchers + Sub-Account
Management gated unavailable (no backend, new scope, not faked).
13 new i18n keys x9 (276/locale, unreviewed). Verified: go vet,
go test ./..., frontend build, smoke readyz blocked/no_go/
trade_ready=false + production refused exit 2, authenticated
screenshots in ~/workspace/your_files/velix-dashboard/.
Unrun: live PG/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## 10-digit customer UID (local, not pushed)
Customer-facing UID is exactly 10 digits (first non-zero, crypto-random,
collision retry at register; Lucas chose 10-digit over 8-digit). Stored
as `customer_users.public_uid` (migration 0017: deterministic backfill,
legacy 8-digit -> '10'||uid, other existing rows sequential from
1000000001 by signup order; unique + format CHECK). The internal `vx_`
principal id remains the ledger/custody key (append-only records) and
is never accepted as customer input: referral verify, internal
transfers, admin/CS customer lookup resolve only the 10-digit UID.
Dashboard/admin show it in full to owner/admin; referral/CS displays
mask it (`12***90`). Gates BLOCKED, pilot NO-GO. Not pushed.

## Nickname + preset avatars (local, not pushed)
Optional nickname (2-24 runes, letters/digits/space/_/-/. , reserved/
impersonation + basic profanity guard; display-only and NON-unique by
decision — never replaces the 10-digit UID for transfers/referral
verify) and preset avatars only: 8 geometric SVG avatars in brand
colors (`web/shared/assets/avatars/avatar-01..08.svg`, text), picker
in dashboard Profile, server allowlist validation, default avatar-01,
no user upload. Migration 0018, PATCH /api/v1/account/profile,
4 strings x 9 locales (280/locale, unreviewed). Gates BLOCKED,
pilot NO-GO. Not pushed.

## Design fidelity batch 2 (local, not pushed)
Per-screen audit+fix of 13 previews (deposit, withdraw, address-book,
transfers, buy-crypto, demo-trading, copy-trading, dca, api-keys,
notifications, tickets, download, community): page-head/banner/
split-form/KV/table-card pattern, real leader cards only, ETH/SOL DCA
cards (no BTC), honest empty/disabled. 16 new i18n keys x9
(296/locale, unreviewed). Verdicts in docs/design-fidelity.md
(28/151 previews audited). Verified: go vet, go test ./...,
frontend build, smoke, authenticated screenshots + side-by-side in
~/workspace/your_files/velix-fidelity5/. Unrun: live PG/CI/Custodium/
SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## Menu icons (local, not pushed)
Lucas: "Add icon for menus and sub menus". `web/shared/NavIcon.vue`:
inline SVG icon set (stroke currentColor, aria-hidden, RTL-safe
margin-inline, no emoji/icon-font/CDN) applied to top nav, mobile
hamburger menu, trader tabs, user-dashboard section nav, admin/support
rails + panel tabs, coverage tabs, public section chips + market
subtabs, refresh/theme/hamburger/favorites glyphs replaced.
Verified: go vet, go test ./..., frontend build, smoke, screenshots
home/dashboard/admin/mobile in ~/workspace/your_files/velix-icons/.
Unrun: live PG/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 3 (local, not pushed)
Admin+CS per-screen audit+fix of 14 previews (users, admin-markets,
staff, audit, content, journals, admin-withdrawals, admin-growth,
monitoring, cs-queue, cs-ticket, lookup, knowledge, sla): console
table-card pattern (filter row, status pills, row count), new Staff
tab, finance withdrawal/reconciliation/treasury tables, growth review
table, email-health metric cards + masked recent table (no preview),
CS amber redaction notice, queue table, case workspace split with
internal-note highlight + case KV, lookup redacted KV table,
knowledge/SLA/journals/monitoring tables replacing JSON dumps.
14 new i18n keys x9 locales (310/locale, unreviewed). Audited
42/151 previews. Verified: go vet, go test ./..., frontend build,
smoke readyz blocked/no_go/trade_ready=false + production refused
exit 2, screenshots + side-by-side in
~/workspace/your_files/velix-fidelity6/ (unauthenticated staff
session, honest sign-in/no-results). Unrun: live PG/CI/Custodium/
SMTP; populated staff tables API-tested, not screenshot-verified.
Gates BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 4 (local, not pushed)
15 previews audited+fixed (terms/privacy/risk-disclosure/reserves/
events/careers/listing/official-verify/verification/account-closure/
statements/rewards/recover/reset/mfa): banner + information/directory/
split-form pattern, typed-CLOSE closure confirmation, recover/reset
auth views split, MFA heading. Audited 57/151. 7 new i18n keys x9
(317/locale, unreviewed). Honest draft/unavailable states; gates
BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 5 (local, not pushed)
20 previews audited+fixed (adjustments, admin-copy, admin-dca,
admin-deposits, admin-login, admin-orders, admin-strategy-runs,
admin-trades, affiliate, announcement-detail, announcements,
approval-detail, assets, blacklist, copy-detail, copy-history,
copy-portfolio, copy-setup, copy-trader, cs-deposit): admin
surveillance/assets/adjustments tabs + strategy table cards replacing
JSON, public announcements table/detail + affiliate split form, copy
sub-screen activity tables, blacklist table, CS deposit investigation.
Audited 77/151. 17 new i18n keys x9 (334/locale, unreviewed).
Verified: go vet, go test ./..., frontend build, smoke, screenshots
+ side-by-side in ~/workspace/your_files/velix-fidelity8/.
Unrun: live PG/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 6 (local, not pushed)
25 more previews audited+fixed (102/151): CS overview/new-case/
order/user/withdrawal/strategy investigation/profile tabs wired to
real redacted CS APIs, custody-integration/gas-station/fee-schedules
admin table cards (gas unknown without deployed Custodium, not
faked), DCA create/detail/history/plans activity cards, deposit
detail card + history view-detail, public developer/event-detail/
faq/feedback/help/help-article sections with identity banners.
16 new i18n keys x9 locales (350/locale, unreviewed). Verified:
go vet, go test ./... all packages, frontend build (vue-tsc+Vite),
smoke /readyz blocked/no_go/trade_ready=false + production refused
exit 2, screenshots + side-by-side in
~/workspace/your_files/velix-fidelity9/ (staff session
unauthenticated, honest sign-in/empty). Unrun: live
PostgreSQL/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## Design fidelity batch 7 (local, not pushed)
26 more previews audited+fixed (128/151): public network-status/
status/strategy-risk/trust-center/referral/reserve-inclusion/
support-inquiry banners + directory/information cards (reserve
evidence unavailable, no inclusion proof), admin roles &
permissions + market-maker controls tabs and user-detail split,
coverage incidents/reports/policies/verification-queue/open-orders
table cards replacing list/JSON, finance sweeps table + treasury
vaults card, trader open-orders/order-detail/trade-history cards,
sessions & devices table, ticket-detail conversation/case-info,
lead apply/dashboard/earnings sections, macros guardrails.
16 new i18n keys x9 locales (366/locale, unreviewed). Verified:
go vet, go test ./..., frontend build, smoke, screenshots +
side-by-side in ~/workspace/your_files/velix-fidelity10/.
Unrun: live PG/CI/Custodium/SMTP. Gates BLOCKED, pilot NO-GO.
Not pushed.

## Design fidelity batch 8 — final (local, not pushed)
Last 23 preview files audited+fixed (151/151; 135 unique screens,
16 duplicate .png/.webp variants verified same screen/dimensions):
mobile-home (2-col shortcuts + mobile nav overflow fix), mobile-spot,
spot-dark, verify-email (verification-code/Verify/Resend labels),
webhooks (inbox table card + filters replacing JSON dump),
withdrawal-history (asset/network/status filters + view-detail) and
withdrawal-detail (record-summary/event-timeline split from real
record only). Deep-link query params ?auth=/?tab=/?coverage= added.
12 new i18n keys x9 locales (378/locale, unreviewed). Final fidelity
summary + remaining deviations in docs/design-fidelity.md (licensed
font, stacked home sequence, API-only actions, atomic amounts,
unreviewed strings). Verified: go vet, go test ./..., frontend
build, smoke /readyz blocked/no_go/trade_ready=false + production
refused exit 2, screenshots + side-by-side (mobile 390 + dark) in
~/workspace/your_files/velix-fidelity11/. Unrun: live
PG/CI/Custodium/SMTP; populated tables API-tested, screenshot
sessions unauthenticated. Gates BLOCKED, pilot NO-GO. Not pushed
(batch 7 also unpushed).

## GUI-parity tranche — 2026-12-07 (local, not pushed)
Inventory: all 124 OpenAPI mutations + Go-only mutations vs frontend
call sites (docs/gui-parity.md). Closed 69 API-only actions in
web/shared/ActionPanel.vue (trader 19, admin 41, CS 9) + step-up
control both realms + admin report CSV export; maker-checker,
step-up, CS denials, disabled states server-enforced unchanged,
errors shown verbatim. Home marketing sequence + footer
(web/shared/HomeMarketing.vue) with real published/local data only
(dashes/empty states, no preview prices/testimonials). Licensed
font: no font file/@font-face in pack or repo, deviation stands.
23 new strings x9 locales (401 keys/locale, fa translated, others
English pending review). Verified: go vet, go test ./..., frontend
build, smoke /readyz blocked/no_go/trade_ready=false, production
refused, screenshots home desktop/mobile + admin actions
(unauthenticated session; populated authenticated states API-tested
only). Unrun: live PostgreSQL/CI/Custodium/SMTP/funded testnet.
Coverage unchanged 122/131, gates 0/8, pilot NO-GO.

## Backend-gaps tranche (local, not pushed)
Closed documented gaps with real sources: adjustment list endpoint
(finance.read) + evidence list endpoint (launchgate.read) feeding GUI
pickers (proposed/pending) for adjustment/evidence/fee-policy review
replacing ID typing; admin adjustments tab lists real records. Webhook
retry (`admin.webhooks.manage` + step-up, CS denied): failed/pending
custody events reprocessed via canonical re-fetch, exactly-once keys
unchanged, processed/ignored conflict. Quarantine release (same perm):
operator discards altered duplicate with reason, never processed,
original accepted event untouched; migration 0019 (release columns +
permission seed, demo schema included). Journals carry exact per-asset
debit/credit totals; SLA medians (first-response/resolution, overall +
per priority, null without data); fee-policy version/effective
(decided_at) table; exact atomic human formatting (string arithmetic,
no float) in tables. Gas balances: no Custodium contract field, stays
unknown documented. OpenAPI v1.9.0-sandbox (255 paths), Go/TS SDK staff
methods, 8 new i18n keys x9 (409/locale, unreviewed).
Verified: go vet ./..., go test ./... all packages, race
ledger/deposits/withdrawals/launchgate/web, frontend build, TS SDK
typecheck, OpenAPI parses, smoke readyz blocked/no_go/trade_ready=false
+ anon 401 on new lists, production refused exit 2, screenshots
unauthenticated honest sign-in (~/workspace/your_files/velix-backendgaps/).
Unrun: live PostgreSQL (migration 0019 + PG stores compile-reviewed),
GitHub CI, live Custodium/SMTP. Gates BLOCKED, pilot NO-GO. Not pushed.

## Observability/session tranche (local, not pushed)
Session device: browser/OS/device class parsed from User-Agent at
login (coarse families only, no versions/models, no fingerprinting)
+ masked IP prefix (/24 v4, /48 v6) stored on the session
(migration 0020; raw UA/full IP not stored on session, no geo-IP/
location lookup anywhere); sessions GUI + list/me APIs show device
and prefix labelled no-location. Monitoring: 14-day UTC activity
series (orders/trades/tickets/deposits/withdrawals per day from
stored timestamps, honest zeros) in admin monitoring API + GUI
chart/per-day table replacing KV-only. Deposit detail:
confirmations/required, custody-reported block_number (now
persisted, migration 0020), tx hash, from/to, held/reason surfaced
in trader detail + CS redacted read. Gas: pinned Custodium contract
has no gas balance/threshold field or endpoint (documented in
docs/custodium-contract.md); gas_station_status stays unknown.
OpenAPI v1.10.0-sandbox, 10 new i18n keys x9 (419/locale,
unreviewed; fa translated).

## V10 public site (merged: PR #1, main `feb4eb1`)
Implements pack PUBLIC-SITE-V10.md on HEAD 1448e2f. Gap found first:
the 9 routes + all V10 public APIs already existed (public-site +
demo tranches, public 35/5/0); missing was the V10 contract fidelity
(nav menus, markets tabs, seeded FAQ, page actions, footer registry).
Delivered: GET /api/v1/public/home aggregate; seeded FAQ (7 pack
Q&As, en only, fallback flagged) on /api/v1/public/faq; markets
?tab=hot|new|gainers|losers|volume with null ranking metrics (local
data only, no Ourbit ticker/depth/trades); feedback subject optional
(V10 fields category/message/contact); web/shared/publicNav.ts nav/
footer registry; grouped keyboard-accessible header menus; hero
CTAs to /register + /markets; registry product shortcuts with
referral gated by commission config (default off); footer rebuilt
(Spot trading in Products, Referral in Services); HomeMarketing
from /home + tabs + seeded FAQ; PublicPanel V10 tabs, category on
intake, demo/buy-crypto/careers/network-status/community actions;
25 new i18n keys x9 (444/locale, non-en = English fallback,
unreviewed); OpenAPI v1.11.0-sandbox (256 paths);
docs/public-site-v10.md. No custody/matching/ledger/RBAC/gate change.
Verified: go vet pass; go test ./... pass (23 pkgs, 144 tests incl.
new TestPublicSiteV10); gofmt clean except pre-existing
email_handlers.go; npm ci + npm run build pass (vue-tsc+Vite, 3
entries; first build failed 4 strict-index errors, fixed); built API
smoke (home/faq/tabs/feedback/inquiry, readyz blocked/no_go/
trade_ready=false); OpenAPI parses. Unrun: live PostgreSQL, GitHub
CI, live Custodium/Ourbit, browser screenshots, 9-locale E2E,
native-speaker review. Frontend build needed pack .webp art copied
in locally (untracked, removed before commit); clean clone still
cannot build frontend until art is present (pre-existing). Gates
BLOCKED, pilot NO-GO. Update: pushed 2026-12-08 as remote commit
`754e0dd` on branch `v10-public-site`, PR #1 merged to main as
`feb4eb1` (one commit, per user rule: one commit, push, merge).

## V11 verification (local branch v11-verification, not pushed)
Close-out after V10 merged. Delivered: stale "not pushed" headers
fixed in docs/public-site-v10.md + this file (V10 section);
.github/workflows/ci.yml (go vet/test with postgres:17 service +
migrations applied twice, govulncheck, web npm ci + build, OpenAPI
parse — see warning below); gofmt fix (email_handlers.go trailing
blank line, pre-existing); docs/verification.md (exact run record +
screenshot record + art decision); README build note on art.
Verified: go vet pass; go test ./... pass (23 pkgs, 144 tests);
gofmt clean; govulncheck ./... "No vulnerabilities found" (first
run for Velix); npm run build pass; API smoke (home/faq/markets,
readyz blocked/no_go/trade_ready=false); OpenAPI parses.
Screenshots (real app, vanilla Chrome Headless Shell 161 from
Chrome for Testing in /tmp/chs — Hatch Chromium refuses to start,
"WebGL domain policy is required"): 1440x900 home + markets/faq/
network-status crops from taller full-page captures (single long
page; panels below the fold) in
~/workspace/your_files/velix-v10-screenshots/. Art decision: 8
.webp files NOT tracked (no licence found in pack; only Tailwind
MIT, which does not cover art) — fresh clone cannot build frontend
until art is copied from the pack; documented in README +
docs/verification.md. Unrun: live PostgreSQL (no psql/Docker on
cell; PG tests skip locally, CI-wired), GitHub CI (no run yet —
GitHub App workflow permission may block pushing .yml workflows;
confirm in Actions tab after merge, do not claim CI is live until
a run appears), live Custodium/Ourbit/SMTP, 9-locale E2E, native
review. Gates BLOCKED, pilot NO-GO. Update: pushed 2026-12-08 as
remote commit `aac7509` on branch `v11-verification`, PR #2 merged
to main as `7ee7af1` — but `.github/workflows/ci.yml` could NOT be
pushed (GitHub App 403 "Resource not accessible by integration"),
so only 5 files merged; CI is NOT live. Local commit `57041a3`
still contains ci.yml and diverges from merged main.

## V12 close-out + PostgreSQL verification (local branch v12-closeout, not pushed)
Delivered: `ROADMAP.md` at repo root (updated for V10+V11 merged,
CI not live, PG defects — no dates, no Phase 10 invented);
`docs/verification.md` now records the CI 403 refusal in-file and
the V12 PostgreSQL run; this AGENTS.md V12 section.
PostgreSQL 16.16 installed locally via apt (`pg_ctlcluster 16
main start`) — first live PG run for Velix. Verified: go vet pass;
gofmt clean; go test ./... pass without PG (144 tests, PG tests
skip); with `VELIX_TEST_DATABASE_URL` (PG16, migrations applied
after a test-DB-only workaround) **143 pass, 1 FAIL** —
`TestPostgresWithdrawalRoundTrip` (wdCols selects 29 cols,
scanWithdrawal scans 23; fee columns from migration 0015 never
read — see docs/verification.md). Fresh-database migrations fail
at 0016: `0002_auth.sql` already creates `email_outbox`, and
`0016_email_outbox.sql` creates it again with an incompatible
schema (auth store uses v1 columns, email store v2). Neither
defect is fixed here (close-out scope; no migration/schema change
in V12) — recorded as the next fix. govulncheck "No
vulnerabilities found". Screenshots re-captured on this branch
(vanilla Chrome Headless Shell 161, /tmp/chs) in
~/workspace/your_files/velix-v12-screenshots/ — no visual
regression vs V10 (no UI code changed in V11/V12). Unrun: live
PostgreSQL 17, GitHub CI (workflow file refused on push, not in
main), live Custodium/Ourbit/SMTP, 9-locale E2E, native review.
Gates BLOCKED, pilot NO-GO. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V13 — PostgreSQL defects fixed (local branch v13-postgres-fixes, not pushed)
Both V12 defects fixed on main `abeeeae`. Defect 1: fresh migrate
failed at 0016 (42P07, `email_outbox` created twice). Fix:
`migrations/0016_email_outbox.sql` edited in place — renames the
Phase 1 table to `auth_email_intent` (only when it has the `realm`
column; PK constraint renamed too), then creates the tranche
`email_outbox`; `internal/auth/postgres.go` `CreateOutbox` now
writes `auth_email_intent`; new idempotent migration
`0021_email_outbox_reconcile.sql` guards the intent table.
In-place-edit justification: no production/deployed DB exists
(sandbox-only, CI never ran, gates BLOCKED); only disposable local
test DBs ever applied 0016, and they must be dropped/recreated
fresh (runner enforces checksums). Defect 2: withdrawals PG read
failed 29-vs-23. Fix: `internal/withdrawals/postgres.go`
`scanWithdrawal` reads all 29 columns in `wdCols` order, adding
the 6 fee columns from migration 0015; round-trip test now sets
and asserts those fee fields. Verified: fresh DB migrate 21/21
then "no pending migrations"; `go vet` pass; `gofmt` clean;
`go test -count=1 ./...` pass without PG (144) and with live PG 16
**144/144** (V12: 143/144); targeted
`TestPostgresWithdrawalRoundTrip` + `TestPostgresStoreIntegration`
both PASS; `govulncheck` "No vulnerabilities found"; `npm run
build` pass. Screenshots re-captured on this branch (vanilla
Chrome Headless Shell 161, /tmp/chs) in
`~/workspace/your_files/velix-v13-screenshots/` — no visual
regression vs V12 (no UI code changed). Environment note: the
full test run first failed to link — `/tmp` tmpfs 512M was 89%
full (Chrome Headless Shell + its zip); freed by deleting the
extracted `chs.zip` + stale V12 intermediates and pointing
`TMPDIR` at `~/workspace/.tmp-go`. Unrun: live PostgreSQL 17,
GitHub CI (workflow file refused on push, not in main), live
Custodium/Ourbit/SMTP, 9-locale E2E, native review. Gates BLOCKED,
pilot NO-GO. Not pushed; push/merge awaits user approval (one
commit, push, merge).

## V14 — Get CI live (local branch v14-ci-live, not pushed)
Workflow file recovered from diverged V11 commit `57041a3`
(`git show 57041a3:.github/workflows/ci.yml`; branch not used as a
base). Two latent bugs fixed in it: `cmd/migrate` requires
`VELIX_DATABASE_URL` (V11 file only set `VELIX_TEST_DATABASE_URL`,
so the migrate step would have failed in CI) and the OpenAPI job
imported `yaml` without installing PyYAML (`pip install pyyaml`
added). Push re-attempted 2026-12-08: remote throwaway branch
`v14-ci-test` created from main `2c83249`, snapshot push of only
`ci.yml` refused again at tree creation — `failed to create tree:
POST https://api.github.com/repos/zeroexlive/Velix/git/trees: 403
Resource not accessible by integration` — stopped immediately, no
retry. Actions page shows the generic "no workflows" page and
`.github/workflows/ci.yml` does not exist on main: **CI is still
not live.** New `docs/ci-workflow.md` documents the manual install
route (full workflow YAML verbatim + web-UI steps + expected first
run). Every workflow step executed by hand and passed: YAML parses
(jobs go/web/openapi); `gofmt` clean; `go vet` pass; fresh migrate
21/21 then "no pending migrations" (DB `velix_v14_fresh`, with
`VELIX_DATABASE_URL` set); `go test -count=1 ./...` 144/144 with
live PG 16 (first run reported FAIL overall with all packages ok
and no failing test in verbose output — flake, two re-runs passed
unchanged; recorded in `docs/verification.md`); `govulncheck` "No
vulnerabilities found"; `npm run build` pass (2.59s); OpenAPI
v1.11.0-sandbox, 256 paths. Screenshots re-captured on this branch
(vanilla Chrome Headless Shell 161, /tmp/chs) in
`~/workspace/your_files/velix-v14-screenshots/` — no visual
regression vs V13 (no UI code changed). Unrun: live PostgreSQL 17,
GitHub CI run itself, live Custodium/Ourbit/SMTP, 9-locale E2E,
native review. Gates BLOCKED, pilot NO-GO. **Push caution:** this
commit contains `.github/workflows/ci.yml`, which the GitHub App
cannot push (403, twice). At push time it MUST be excluded from
the snapshot-push file list (as `ci.yml` was in V11); the pushable
files are `docs/ci-workflow.md`, `docs/verification.md`,
`AGENTS.md`, `README.md`, `ROADMAP.md`. Not pushed; push/merge
awaits user approval (one commit, push, merge).

## V15 — Frontend art gap fixed (2026-12-08, branch `v15-frontend-art`, not pushed)

Delivered: the 8 untracked pack `.webp` brand-art files (no licence
covered them; a fresh clone could not build the frontend) are gone
from the build. 4 original SVG illustrations created for this
commit — `web/shared/assets/trade.svg` (silver ₿ coin + rising
chart line/arrow), `wallet.svg` (wallet + clasp + coin),
`security.svg` (shield + checkmark in a glass tile),
`identity.svg` (person tile + coin) — flat geometric style in the
site's own tokens (`--vx-green` `#246344`, `--vx-accent` `#b7f99b`,
pale-green gradient), 768×512 like the renders they replace. All 10
importing Vue files updated (`AppShell`, `HomeMarketing`,
`PublicPanel`, `TraderPanel`, `CoveragePanel`, `DemoPanel`,
`ReferralPanel`, `StrategyPanel`, `TicketsPanel`,
`WithdrawalPanel`); the 4 `-small` imports in `AppShell.vue` reuse
the same SVGs (smalls were half-size copies of the same art). No
layout, CSS, or component logic changed; every image is still a
decorative `<img alt="">` with the same `object-fit: cover` sizing.
`.gitignore` now excludes `web/shared/assets/*.webp`. The pack
`.webp` files were not tracked, copied into the repo, or claimed
under any licence; the working-tree copies are kept only outside
the repo at `/tmp/velix-v15-webp-backup/`. `docs/verification.md`
(V15 section + Brand art rewritten), `docs/ci-workflow.md` (art
caveat corrected), `README.md` (build note), `ROADMAP.md` (V15
section) updated in the same commit.

Verified (exact):
- Frontend build with the 8 `.webp` files moved out of the tree:
  `npm run build` (`vue-tsc --noEmit` + Vite, Node v24.22.1) pass,
  3 entries. All 4 SVGs confirmed in the built bundle (3 base64
  data URLs + `security.svg` URL-encoded — Vite's two inlining
  forms; decoded and checked: aria-labels, shield path, checkmark).
  Counter-check: deleting `security.svg` fails the build, so the
  import is live. Wallet coin nudged up in-frame after the first
  capture showed it half-clipped by the card crop; rebuilt + re-shot.
- Fresh-clone proof: `git clone` of this branch into
  `~/workspace/velix-v15-fresh`, `npm ci`, `npm run build` — pass,
  exit 0, with no `.webp` anywhere in the clone. (First attempt in
  `/tmp` failed on a corrupt `npm ci`: the 512M `/tmp` tmpfs was
  100% full and truncated `node_modules/typescript/package.json`
  to 0 bytes — environment failure, not repo failure; re-ran on
  disk-backed `~/workspace`.)
- `go vet ./...` pass; `gofmt -l cmd internal sdk` clean;
  `go test -count=1 ./...` pass, 23 packages, 144 `func Test…`
  without PG and 144/144 with live PostgreSQL 16
  (`VELIX_TEST_DATABASE_URL`, DB `velix_test`, role `velix` —
  recreated on this cell); all 5 `TestPostgres…` PASS (account,
  auth, ledger conservation, trading, withdrawals).
- Fresh migrate twice on a fresh DB: 21/21 applied, then "no
  pending migrations" (`VELIX_DATABASE_URL`).
- `govulncheck ./...`: No vulnerabilities found.
- API smoke (in-memory sandbox): `/healthz` ok, `/readyz`
  `trade_ready:false`, gates blocked, `no_go`; home 200, faq fa 200,
  markets losers 200, bogus 400. OpenAPI parses, v1.11.0-sandbox,
  256 paths.
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0
  (`/tmp/chs/`, re-downloaded — the dir was gone) in
  `~/workspace/your_files/velix-v15-screenshots/` (home, markets,
  faq, network-status, all 1440×900, plus trust-cards): new art
  visible in hero, trust cards, splitcards, shortcut cards; layout
  and states unchanged vs V14. Look change, stated honestly: flat
  vector art instead of photorealistic 3D renders — same palette
  and framing, flatter/more graphic read.

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V14);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).


## V16 — Route-coverage gaps closed (2026-12-08, branch `v16-route-coverage`, not pushed)

Audit first: the brief quoted the tranche-1 snapshot (trader
36/1/3, admin 32/2/1), but referral/affiliate work after tranche 1
had already closed `referral-dashboard`, `rewards` and
`admin-growth`. True before-state on main `8283c45`, as served live
by `GET /api/v1/public/coverage`: trader 38/1/1, admin 33/2/0, CS
16/0/0, public 35/5/0. ROADMAP's coverage table still showed the
tranche-1 numbers — stale, fixed here. Full audit table in
`docs/coverage-tranche1.md` (V16 section).

Delivered: admin `gas` partial → implemented. Dedicated
`GET /staff/v1/admin/gas` (`admin.custody.read`; CS denied) with
one row per native network (ethereum/bsc/tron/solana/ton):
deposit/withdrawal status from real network statuses, threshold +
top-up amount from approved maker-checker policy
(`gas_threshold_atomic_<network>`,
`gas_topup_atomic_<network>`), native balance `unknown`, top-up
`unavailable`. `ValidatePolicy` (`internal/coverage/coverage.go`)
accepts the gas keys only for native networks (from
`assets.Variants()`, Kind native) with a non-negative atomic-int
value < 10^36; unknown network / negative / decimal / 10^36
rejected. Thresholds are operator policy only: nothing executes
and no balance is known without deployed Custodium custody, and a
threshold is never treated as breached while the balance is
unknown (stated in code, handler note, and docs). CoveragePanel
gas tab rewritten on the new endpoint (was: reused custody-health)
with Network/Asset/Status/Gas threshold/Top-up amount/Top-up
columns + "Request policy change" form (network + threshold/top-up
+ amount + reason → `POST /staff/v1/admin/policies`,
maker-checker + step-up). Trader `verification` stays partial
(KYC undecided) but the pack's "Submit information" action now
has a UI: document type + reference form in the trader
verification tab posting to the existing
`POST /api/v1/account/verification/cases` (records only; no
document list invented for "View requirements" — the undecided
notice is the requirement). 8 new i18n keys × 9 locales (452/
locale; non-en English fallback, unreviewed). OpenAPI
v1.12.0-sandbox, 257 paths. Counts after V16: trader 38/1/1,
admin 34/1/0, CS 16/0/0, public 35/5/0. Left open, all needing
external evidence (recorded with blockers in
`docs/coverage-tranche1.md`): verification ×2 (KYC),
reserve-inclusion + reserves (Custodium evidence), terms/privacy/
risk-disclosure (legal approval; fuller drafts in
`docs/legal-drafts.md` say they "must not be published", so
nothing more is served), download (no signed native build).
`docs/gui-parity.md` + `docs/design-fidelity.md` gas notes
updated (thresholds now exist as policy; balances still unknown).

Verified (exact):
- `gofmt -l cmd internal sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (23 pkgs, 140 PASS +
  5 SKIP = 145 `func Test…`, was 144; new `TestGasPolicyKeys`)
  and with live PostgreSQL 16 (`VELIX_TEST_DATABASE_URL`, DB
  `velix_test` recreated fresh) **145/145**; all 5
  `TestPostgres…` PASS. First PG run showed the V14 bare-FAIL
  flake (FAIL overall, all packages ok, no failing test); two
  immediate re-runs passed 145/145 unchanged.
- `TestCoverageTrancheDenyAndFlows` now asserts coverage admin
  34/1, CS `GET /staff/v1/admin/gas` 403, ops proposes
  `gas_threshold_atomic_ethereum=1000000000000000000` + sec
  approves (effective read back), `GET /staff/v1/admin/gas` 200
  with 5 networks, ethereum threshold set, all rows unknown/
  unavailable; bad-network key rejected 400.
- Fresh migrate twice on fresh DB `velix_v16_fresh`: 21/21, then
  "no pending migrations" (`VELIX_DATABASE_URL`).
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass, 3 entries.
- API smoke (in-memory sandbox): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`; coverage serves
  admin 34/1/0, trader 38/1/1, CS 16/0/0, public 35/5/0,
  remaining map without `admin.gas`; faq fa 200, markets losers
  200, bogus 400; `GET /staff/v1/admin/gas` unauthenticated 401.
  Live customer flow: register + login `v16smoke@example.com`,
  `POST /api/v1/account/verification/cases` 201
  (`ver_48c548b4e02069003b541af8`, `kyc_decision: undecided`),
  listed by `GET /api/v1/account/verification`.
- OpenAPI parses, v1.12.0-sandbox, 257 paths.
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0
  (`/tmp/chs/`, Go API 127.0.0.1:8080 + Vite 127.0.0.1:5173) in
  `~/workspace/your_files/velix-v16-screenshots/` (all 1440×900;
  panel shots are crops from taller full-page captures): home,
  markets, faq, network-status, trust-cards, plus `velix-v16-gas.
  png` (Gas station tab highlighted, new columns, policy form,
  "Top-up unavailable — no deployed custody") and
  `velix-v16-verification.png` (Document type + Reference +
  "Submit information"). Both new shots are unauthenticated by
  design (no session in the headless shell — tables honestly show
  "Sign in to view your account."); the authenticated gas data is
  proven by the Go test and the verification submission by the
  live API smoke, not by the screenshots. Text-fragment URLs
  (`#:~:text=`) blank the shell — crops were used instead.

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V15);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V17 — 9-locale E2E verification (2026-12-08, branch `v17-locale-e2e`, not pushed)

Matrix first, run for real: `~/workspace/velix-v17-scratch/locale-matrix.py`
enumerates 131 routes × 9 locales = 1,179 cells and checks every one
against the running app (Go API :8080 + Vite :5173, Chrome Headless
Shell 161.0.8207.0 `--dump-dom`, 6 workers, ~20 min/run, per-cell
JSONL checkpoint). Per cell: `<html lang>`/`<dir>` correct, shell
mounted, no `{{ }}`, the route's own destination label translated
in that locale in the right place (PublicPanel `<h2>`, active
`bg-accent` tab button, tab label present for admin/CS tabs which
have no URL selector, auth view title); public GET endpoints also
hit with `?locale=` (200 + correct `locale_fallback_en` on
locale-aware ones). Mappings asserted against the Vue sources first.
Baseline 1,161/1,179 (129/131 per locale); all 18 failures were
Public `copy-trader` + `announcement-detail` (no section → hash
silently rendered home).

Delivered: both routes now have `PublicPanel` sections rendering
real data (leaders list / published announcements list; per-item
`#/<slug>/<id>` detail still open, nothing links to it yet) — the
section nav shows each label twice (shared heading key), visible
in the screenshots. Unknown `?locale=` now 400s: new
`internal/platform/web/locale.go` (`resolveQueryLocale` /
`requireQueryLocale`, via `i18n.Lookup`, aliases normalize) wired
into all six locale-aware public handlers (home, faq,
announcements, announcement-detail, help, help-article); before,
`?locale=xx` returned 200 claiming `locale_fallback_en:true` and
`?locale=en-US` claimed fallback for English. New
`TestPublicLocaleValidation` (9 locales × 4 endpoints, 400s,
alias normalization, 404 for valid locale + unknown id).
Post-fix full matrix re-run: **1,179/1,179, 131/131 every locale,
0 failures**. Key parity 452/452, zero missing/empty; English-
identical values per locale (fa 34, zh-CN 136, ar 136, tr 139,
ru 136, de 150, vi 141, ja 136) mix legitimate acronyms/loanwords
with English fallback copy (grouped nav titles, `spotTrading`,
newer admin/staff keys) — no translations invented, no
native-speaker review claimed. `docs/public-site.md` rows for the
two routes updated to "implemented (list)"; README/ROADMAP numbers
updated (146 tests, 452 keys).

Verified (exact):
- `gofmt -l cmd internal sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (23 pkgs, 141 PASS +
  5 SKIP = 146 `func Test…`, was 145; new
  `TestPublicLocaleValidation`) and with live PostgreSQL 16
  (`VELIX_TEST_DATABASE_URL`, DB `velix_test` recreated fresh
  after a cell service restart wiped the cluster — role/DB
  recreated per the V12 setup, migrations applied 21/21)
  **146/146**; all 5 `TestPostgres…` PASS.
- Fresh migrate twice on fresh DB `velix_v17_fresh`: 21/21, then
  "no pending migrations".
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass, 3 entries.
- API smoke (in-memory sandbox): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`; coverage serves
  admin 34/1/0, trader 38/1/1, CS 16/0/0, public 35/5/0; home fa
  200, faq ja 200 (flag true), markets bogus tab 400, leaders 200
  (disabled, empty); `?locale=xx` 400 `invalid_locale`,
  `?locale=en-US` fallback false, `?locale=zh` fallback true;
  live register 201 + login 200 + me 200 (`v17smoke@example.com`).
- OpenAPI parses, v1.12.0-sandbox, 257 paths (unchanged).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0
  (`/tmp/chs/` → `~/workspace/tools/chrome-headless-shell-linux64/`,
  kept persistent after the restart wiped `/tmp`) in
  `~/workspace/your_files/velix-v17-screenshots/` (all 1440×900;
  panel shots are crops from taller full-page captures): home,
  markets, faq, network-status (en), home + markets in fa (RTL),
  home in zh-CN, plus `velix-v17-copy-trader.png` and
  `velix-v17-announcement-detail.png` proving the two fixed routes
  render their own sections. RTL renders cleanly (mirrored nav/
  hero/panels, Persian copy); the fa/zh-CN shots show the grouped
  nav titles still in English (fallback, documented above).

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V16);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; per-item detail views not built;
  register/staff-provision body `locale` still stored unvalidated
  (only profile-locale update + `?locale=` query validate).

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V18 — Per-item detail views (2026-12-08, branch `v18-detail-views`, not pushed)

Closes the V17 open item: `#/copy-trader/<id>` and
`#/announcement-detail/<id>` are built in `web/shared/PublicPanel.vue`
(hashParts parses the id segment; load() fetches the existing backend
detail endpoints; unknown id → honest not-found state, never home or
a fake record). Leader detail shows handle, status, followers, local
fills, volume in atomic quote units, performance unavailable, earnings
(no profit share), backend risk disclosure, enabled state; no
follow/copy button (no copy-setup flow exists in the shell). Announcement
detail shows title, body, published date, slug, locale-fallback notice;
no category (backend serves none — not invented). Lists link to details
(announcement titles, leader rows via a new dedicated copy table).
16 new i18n keys x9 locales (468/locale, English fallback, unreviewed,
`V18_FALLBACK_EN_KEYS`). New `TestPublicDetailViewsV18` (announcement
by id/slug, fa fallback, draft/pending 404, unknown id 404, bad locale
400; leader apply → ops approve → detail 200). `docs/public-site.md`
rows for both routes updated.

Verified (exact):
- `gofmt -l cmd internal sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (23 pkgs, 142 PASS +
  5 SKIP = 147 `func Test…`, was 146; new `TestPublicDetailViewsV18`)
  and with live PostgreSQL 16 (`VELIX_TEST_DATABASE_URL`, DB
  `velix_test` migrated 21/21) **147/147**; all 5 `TestPostgres…` PASS.
- Fresh migrate twice on fresh DB `velix_v18_fresh`: 21/21, then
  "no pending migrations".
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass, 3 entries.
- Locale matrix re-run (same V17 script, Chrome path updated to the
  persistent `~/workspace/tools/chrome-headless-shell-linux64/`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  468/468. Detail-route checks (`detail-matrix.py`, 5 cases × 9
  locales = 45 cells, known id/slug + unknown id): **45/45, 5/5
  every locale, 0 failures**; invalid-locale probe on the detail
  endpoint 400 `invalid_locale`.
- API smoke (built API, PG-backed `velix_test` with one seeded
  published announcement + one seeded approved leader inserted
  directly into the local DB — no seed endpoint exists — and
  `VELIX_STRATEGIES=1`): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`,
  `strategies:enabled_sandbox`; coverage admin 34/1/0, trader
  38/1/1, CS 16/0/0, public 35/5/0; home fa 200 (1 seeded
  announcement, flag true), faq ja 200 (seeded_faq 7, flag true),
  markets bogus tab 400; `?locale=xx` 400, `?locale=en-US`
  fallback false, `?locale=zh` fallback true; live register 201 +
  login 200 + me 200 (`v18smoke@example.com`).
- OpenAPI parses, v1.12.0-sandbox, 257 paths (unchanged).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v18-screenshots/` (all 1440×900;
  panel shots are crops from taller full-page captures, offsets in
  `~/workspace/velix-v18-scratch/crop-v18.py`): home, markets, faq,
  network-status (en), home in fa (RTL), plus
  `velix-v18-copy-trader-detail-en.png` and
  `velix-v18-announcement-detail-en.png` proving the two new detail
  views render real seeded data. RTL renders cleanly; the fa shot
  shows the seeded announcement title in English (English content,
  documented above).

Failed / unrun (honest):
- This cell had no PostgreSQL at the start of V18 (V17 cluster
  gone after a cell rebuild); PostgreSQL 16.16 installed from the
  Ubuntu package and `velix_test` recreated per the V12 setup.
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V17);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; no follow/copy action in the
  leader detail (no copy-setup flow in the shell); announcement
  category not shown (backend serves none); register/staff-provision
  body `locale` still stored unvalidated.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V19 — Announcement category (2026-12-08, branch `v19-announcement-category`, not pushed)

Closes the V18 open item: announcements had no category field, so
the public list showed a dash and the V18 detail view could not show
one without inventing data. V19 adds the field to the backend and
serves it end-to-end instead of inventing it in the UI.

- Vocabulary (pack): PAGE-SPEC.md announcement-detail — "listing,
  delisting, maintenance and policy updates"; announcements list —
  "listings, maintenance and policy notices". Allowed set:
  `listing`, `delisting`, `maintenance`, `policy`, plus `general`
  as the V19 default for rows created without a category and for
  all pre-V19 rows (the uncategorized fallback, not a pack label).
- Backend: `Announcement.Category` (`internal/support/types.go`,
  `AnnouncementCategories` + `ValidAnnouncementCategory`);
  `CreateAnnouncement` takes a category (empty → `general`,
  unknown → `ErrValidation` 400) and new `SetAnnouncementCategory`;
  PG store selects/inserts/updates the column; memory store needs
  no change (struct copy). Migration `0022_announcement_category.sql`
  adds the column with the CHECK constraint and `DEFAULT 'general'`
  — pre-V19 rows keep their data and get `general`. No applied
  migration edited in place.
- HTTP: create accepts `category`; new
  `POST /staff/v1/admin/content/announcements/{id}/category`
  (content.manage + step-up + audit, unknown category 400);
  public list, public detail and the home aggregate all serve
  `category`. Admin list already returns full records.
- Frontend: PublicPanel list Category column now shows the
  translated label (`categoryLabel`, new i18n keys
  `announcementCategoryListing/Delisting/Maintenance/Policy/General`,
  5 keys x9 locales → 473/locale, English fallback, unreviewed,
  `V19_FALLBACK_EN_KEYS`); detail view shows
  "Category: <label>" under the published line. Admin content table
  gains a Category column; ActionPanel create form gains a category
  select, plus a change-category action. Home strip unchanged
  (title only).
- Seed/demo: the V18 demo announcement `ann_v18_demo` ("Sandbox
  maintenance window") was re-categorised to `maintenance` through
  the real data path (DB row update in the local test DB, not a UI
  hardcode); two more local demo rows were added the same way
  (`ann_v19_listing` → `listing`, `ann_v19_policy` → `policy`).
  No seed endpoint exists; no demo data is in the repo.
- OpenAPI v1.13.0-sandbox, 258 paths (new category endpoint).

Verified (exact):
- `gofmt -l cmd internal sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (23 pkgs, 143 PASS +
  5 SKIP = 148 executions, was 147; new
  `TestPublicAnnouncementCategoryV19`) and with live PostgreSQL 16
  (`VELIX_TEST_DATABASE_URL`, DB `velix_test` migrated 22/21+1)
  **148/148**; all 5 `TestPostgres…` PASS.
- Fresh migrate twice on fresh DB `velix_v19_fresh`: 22/22, then
  "no pending migrations"; pre-V19 row in `velix_test` got
  `general` on migrate, then re-categorised to `maintenance`.
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass, 3 entries.
- Locale matrix re-run (same V17 script, persistent Chrome
  Headless Shell in `~/workspace/tools/chrome-headless-shell-linux64/`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  473/473. Announcement detail checked in all 9 locales via the
  detail matrix (known id/slug + unknown id): **45/45**.
- API smoke (built API, PG-backed `velix_test` with the three
  seeded published announcements): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`; list serves
  policy/listing/maintenance in that order; detail
  `ann_v18_demo` serves `category: maintenance` in en and fa
  (fa with `locale_fallback_en:true`); home aggregate serves all
  three categories.
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v19-screenshots/` (all 1440×900;
  panel shots are crops from taller full-page captures, offsets in
  `~/workspace/velix-v19-scratch/crop-v19.py`): home, markets, faq,
  network-status (en), home in fa (RTL), plus
  `velix-v19-announcements-en.png` (Category column: Policy,
  Listing, Maintenance) and
  `velix-v19-announcement-detail-en.png` (Category: Maintenance)
  and the fa detail shot proving the category label renders in RTL.

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V18);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; the 5 new V19 keys are English
  in all locales pending review; register/staff-provision body
  `locale` still stored unvalidated.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V20 — Full reference-fidelity audit (2026-12-08, branch `v20-reference-fidelity`, not pushed)

Audits all 131 routes against their PAGE-SPEC / PAGE-SPEC-V8 spec
and fixes what the existing backend supports, frontend-only (no Go
change). Full per-page table in `docs/reference-fidelity.md`
(before match 10 / partial 111 / blocked 10 → after match 93 /
partial 28 / blocked 10; 83 pages moved partial → match).

- PublicPanel: markets favorites (star, localStorage
  `velix-favorites`, favorites first); fees network-fee column +
  filter + schedule card; status incidents; `#/help-article/<id>`
  + `#/event-detail/<id>` routes with honest not-found; help titles
  link to detail; FAQ `<details>` accordion; copy-trading search /
  sort + honest `—` performance columns; events/careers/community
  real columns + filters; DCA live-markets table; affiliate/listing
  intake fields composed into the existing intake message;
  about/referral/trust-center/strategy-risk/reserve-inclusion/
  feedback/support-inquiry nav buttons to real destinations.
- TraderPanel: Pending + Withdrawal-hold columns (`—`); deposit
  Copy-address + filters + ID/Confirmations; deposit-detail
  Copy-TxID; orders date filter; open-orders Side/Type/Filled +
  Cancel; order-detail fills from own trades; trade-history
  Side/Fee (side/fee derived from own UID via `/api/v1/auth/me`);
  reports/statements date ranges; security cross-links; API-keys
  IP-allowlist; notifications Mark-read label fix; settings
  language save.
- SpotPanel: order type + TIF selects (was hardcoded limit/GTC).
  WithdrawalPanel: address-book label/cooldown/Remove (step-up),
  cancel-if-eligible + Copy-TxID. TicketsPanel: Updated column,
  Category sent on create, attach-file, reopen hint. AuthPanel:
  reset confirm-password, sessions Last-active, MFA recovery hint.
- CoveragePanel: copy/DCA detail fetchers, verification Requirement
  column, closure eligible/blockers, rewards commission summary,
  knowledge/journals search, reports selector, fees version, custody
  summary, gas native balance, incidents severity, verification-queue
  Open-case, trader help article links. StrategyPanel: lead-apply
  bio/approach/agreement (approach composed into bio), Allocation
  columns, DCA cards from live markets, Amount/Next-run/Spent
  columns, leader cards show real `status` (was a hardcoded
  "strategies disabled" pill — wrong label caught from the V20
  screenshot). AdminPanel: overview nav buttons, users Status
  filter, staff/surveillance UID columns + filters + detail KV,
  adjustments approval-detail KV, audit filters. SupportPanel:
  queue filters + Assign-to-me, case Escalate (admin/finance/
  security) + Resolve, escalations ID/Team, macros Copy, profile
  language, deposit Copy-TxID. ReferralPanel: dashboard date filter
  + program-terms link + commission summary, growth type filter.
  FinancePanel: withdrawals Policy column + detail card, sweeps
  Created column.
- i18n: 64 new keys × 9 locales (537/locale, was 473), English
  fallback, `V20_FALLBACK_EN_KEYS`; no key removed, no value
  changed. `messages.json` re-serialized to the original 1-space
  indent so the diff shows only the added keys.
- Blocked (10) stay honest: reserves / reserve-inclusion / terms /
  privacy / risk-disclosure / download (no reserve evidence, legal
  approval, signed build); lead-dashboard P&L (no verified track
  record); market-maker inventory/exposure (no MM capital);
  treasury vault balances + reconciliation custody totals (no
  deployed custody). Partial (28) stay on recorded backend gaps
  (no market/role-create, staff-revoke, rewards-claim,
  campaign-join, cancel-all, copy-preview endpoints; no timezone
  on profile PATCH; no key expiry/rotate; no address-book
  edit-label; closure takes no reason; blacklist takes no network;
  KB takes no category; audit has no ID; webhooks have no attempts;
  CS lookup `q=` only; no server-side order date range; no
  single-record GET for verification cases; no explorer-URL config;
  OpenAPI repo-file only; no QR dependency).
- Seed/demo (local `velix_test` only, not in repo): V19 demo rows
  were lost when `velix_test` was dropped/recreated for the clean
  migrate redo; V20 re-seeded via real HTTP flows (announcement
  `ann_da7670ab1c19701bc7e6cd6c`, maintenance; KB articles
  `kb_8fd82c55fb91f4b443062a73` + `kb_bfee91344dfc4a82540df1b6`
  — the latter tagged `category: faq` in PG; leader
  `lead_389059c8f0605a16fb1281ba` `v20demo` approved with step-up;
  ticket `tkt_4ef58654b88473a659442808`) plus direct
  `coverage_records` rows where no endpoint exists (event
  `evt_v20_demo`, job `job_v20_demo`, channel `chn_v20_demo`).
  Staff `ops2@velix.local` (platform_owner, admin_operations — the
  review needs `strategy.manage`, which platform_owner alone does
  not carry) MFA-enrolled with `VELIX_MFA_KEY`; customer
  `demo@velix.local` verified in PG (email unavailable). Scripts:
  `~/workspace/velix-v20-scratch/{seed,relogin,shoot}.js`.

Verified (exact):
- `gofmt -l` clean; `go vet ./...` pass. `go test -count=1 ./...`
  without PG: 143 PASS + 5 SKIP = 148; with live PostgreSQL 16.16
  **148/148, 0 FAIL, 0 SKIP** (23 packages).
- Cell rebuilt since V19: PostgreSQL 16 was gone; reinstalled via
  apt (`postgresql-16` after `apt --fix-broken install`; do NOT use
  `apt-get install -f` on this cell — it removes clang-18),
  cluster 16/main, role `velix` / DB `velix_test` recreated.
- Fresh migrate twice on fresh DB `velix_v20_fresh`: 22/22, then
  "no pending migrations"; `velix_test` dropped/recreated: 22/22.
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass (vue-tsc + Vite, 5.81s, 3 entries).
- Locale matrix re-run (V17 script, Chrome Headless Shell
  161.0.8207.0, ~19 min): **1,179/1,179, 131/131 every locale,
  0 failures**; detail routes 99/99 cells. Invalid-locale probes
  still 400; aliases still normalise.
- API smoke (PG-backed `:8080`, `VELIX_STRATEGIES=1`,
  `VELIX_MFA_KEY` set): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`, database ok,
  strategies `enabled_sandbox`, mfa ok; coverage unchanged
  (trader 38/1/1, admin 34/1/0, CS 16/0/0, public 35/5/0).
- Screenshots: 67 files, 1440×900, in
  `~/workspace/your_files/velix-v20-screenshots/`, Chrome Headless
  Shell 161.0.8207.0 via playwright-core — **first authenticated
  Velix screenshots** (staff MFA session + verified customer
  session). Standard 4 + every fixed page. Admin/CS tab shots were
  re-taken scrolled to the panel nav (first pass showed the
  "Signed in as" card above the nav, tab content below the fold).

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V19);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; the 64 new V20 keys are English
  in all locales pending review; register/staff-provision body
  `locale` still stored unvalidated.
- The V19 dedicated `detail-matrix.py` was not re-run (hardcoded to
  dead V18/V19 seed ids; subsumed by the 1,179/1,179 matrix).
- Trader-shell header always shows "Sign in" (static link, no
  authed state) even with a live customer session — pre-existing,
  out of V20 scope, not changed.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V21 — Backend gaps from the V20 audit (2026-12-08, branch `v21-backend-gaps`, not pushed)

Closes the V20 backend gaps implementable without external evidence
(20 of 21 items; create-role left, not faked — see below) and wires
the frontend to them. Spec fidelity: match 93 / partial 28 / blocked
10 → match 110 / partial 11 / blocked 10 — 17 pages moved partial to
match; the per-page table and the closed/left gap lists are in
`docs/reference-fidelity.md`.

Delivered (all real stores, real validation, permissions/step-up/audit
where the existing patterns require them; sandbox-safe only):

- Admin: `POST /staff/v1/admin/markets` (`market.create`, listing_admin
  only, step-up, audit; symbol = base+quote over canonical assets,
  exact lot-tick notional, duplicate 409; created markets DISABLED,
  never added to `EnabledSandbox`; migration 0023 mirrors the
  permission into the PG RBAC catalogue; runtime registry in
  `trading.Service` reflected by `Markets()`; `ReferenceSymbol` forced
  empty — the Ourbit reference client only serves modelled-registry
  markets). `GET /staff/v1/admin/verification-cases/{id}` (records
  only). Per-record reads `GET /staff/v1/admin/copy/subscriptions/{id}`,
  `/dca/plans/{id}`, `/strategy-runs/{id}` (DCA runs first, then copy
  executions, `kind: "dca_run" | "copy_execution"`). Audit events carry
  unique IDs (PG already had `id uuid PK`; the memory store emitted
  colliding `"aud_mem_"+resource` IDs, now `aud_<24 hex>`).
- Trading/strategy: `POST /api/v1/lead/earnings/claim` (recorded
  `pending_review`, one per leader per UTC-month, idempotent; never
  paid — accrued earnings are `"0"` today, so a positive claim is
  honestly rejected 400 until a real profit-share rule exists).
  `POST /api/v1/public/events/{id}/join` (idempotent, participation
  only, no rewards). `POST /api/v1/orders/cancel-all` (optional
  symbol, real `canceled_order_ids` + count). `POST /api/v1/copy/preview`
  and `POST /api/v1/transfers/preview` (both read-only; transfer fee
  `"0"` is the real fee). Per-record CS reads
  `GET /staff/v1/cs/strategy/subscriptions/{id}` +
  `/dca-plans/{id}` — flag: these return the full record (allocations,
  subaccount UID) while the CS overview is deliberately redacted;
  extending redaction needs a follow-up decision.
- Account/support/config: `PATCH /api/v1/account/profile` `timezone`
  (validated with `time.LoadLocation`; migration 0025 adds `timezone`
  to `customer_users` + `staff_users`). API keys: `expires_at` on
  create (RFC3339, future-only) + `POST /api/v1/account/api-keys/{id}/rotate`
  (revokes old, mints new secret once; rotate resets expiry unless a
  new one is supplied; migration 0025 adds `api_keys.expires_at`).
  Address-book edit-label (`PATCH /api/v1/wallet/address-book/{id}`,
  label-only). Closure `POST` accepts an optional `reason` (stored in
  `Data["reason"]`). Blacklist propose `network` (validated against
  `assets.Variants()`). KB create `category` (same vocabulary as
  announcements). CS lookup `type`/`reference`/`network` params.
  Order-history server-side `from`/`to` (RFC3339 or YYYY-MM-DD).
  Per-referral `reward: {accrued, paid}` in the referral dashboard.
  Link-ticket (`POST /staff/v1/cs/tickets/{id}/link`, self-link 400,
  audit `cs.ticket.link`; linking a closed ticket is allowed — link
  is metadata, confirm if it should 409 instead). SLA breach drilldown
  (`GET /staff/v1/cs/sla/breaches`). OpenAPI served by the API
  (`GET /openapi.yaml` via `go:embed` in new package `api/openapi.go`;
  `/api/openapi.json` NOT done — needs a YAML→JSON conversion with an
  unverified YAML dependency) + deposit explorer-URL config
  (`VELIX_EXPLORER_URL`, empty by default; the API returns the
  configured base verbatim and the frontend appends `/` + tx hash —
  the URL-template alternative was not implemented without approval).
- Migrations 0023 (market create), 0024 (event_join + leader_earnings_claim
  kinds), 0025 (account fields). OpenAPI v1.14.0-sandbox, 273 paths
  (15 new path keys; `/staff/v1/admin/markets` and
  `/api/v1/wallet/address-book/{id}` gained methods on existing keys).
  37 new i18n keys × 9 locales (574/locale, English fallback,
  unreviewed, `V21_FALLBACK_EN_KEYS`).
- Create-role LEFT, not faked: RBAC is a fully static
  `map[string]roleDef`; `Authorize()` is a pure function with no store
  access and the PG `roles`/`permissions` tables are a seeded static
  mirror. A real endpoint needs a custom-role definition store +
  migration and re-plumbing of the auth core — a redesign of the auth
  core, out of one-phase scope.
- One real bug found and fixed by the V21 live smoke: API-key creation
  with no `scopes`/`ip_allowlist` returned 500 on PostgreSQL (nil
  slices reached the NOT NULL `api_keys` columns — pre-existing since
  main `08d94af`; the memory store never hit it, which is why the unit
  tests passed). Fix: `internal/account/service.go`
  `CreateAPIKeyWithExpiry` normalises both to empty arrays; regression
  covered in `TestPostgresAccountStore` (nil scopes/allowlist + expiry
  round-trip + rotate clears expiry).

Verified (exact):
- `gofmt -l cmd internal api sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (23 pkgs, 161 PASS + 5 SKIP
  = 166 executions) and with live PostgreSQL 16
  (`VELIX_TEST_DATABASE_URL`, DB `velix_test` recreated fresh)
  **166/166, 0 FAIL, 0 SKIP**; all 5 `TestPostgres…` PASS (incl. the
  new nil-slice/expiry/rotate assertions).
- Fresh migrate twice on fresh DB `velix_v21_fresh`: 25/25 applied,
  then "no pending migrations"; `velix_test` recreated at 25/25.
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass (vue-tsc + Vite, 3 entries).
- API smoke (built API, PG-backed `velix_test`, `VELIX_STRATEGIES=1`,
  `VELIX_EXPLORER_URL=https://example.invalid/explorer`): `/healthz`
  ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`, database
  ok, strategies `enabled_sandbox`; coverage unchanged (trader 38/1/1,
  admin 34/1/0, CS 16/0/0, public 35/5/0); live 42-check endpoint
  smoke (`~/workspace/velix-v21-scratch/smoke.js`) **42/42 PASS**
  (market create 201 disabled + duplicate 409, audit IDs unique,
  per-record 404s, cancel-all, copy/transfer previews, claim 400
  honest, event join 201 + idempotent repeat, timezone 200/400,
  API-key expiry + rotate, address-book label, history range 200/400,
  referral reward shape, lookup params, link-ticket 400/404, SLA
  breaches, closure status, `/openapi.yaml` 200 v1.14.0). Seed/demo
  via real HTTP flows + `cmd/admin create-staff` (staff
  `ops@velix.local` / `ops2@velix.local`, platform_owner +
  admin_operations + listing_admin; demo customer `demo@velix.local`,
  verified; leader `lead_e193d7244541ddcf56b33369` approved;
  announcement `ann_eb76f2745152cb7a02e1ce06` maintenance; KB articles
  `kb_71b625679e7b3c0bc84c2345` + `kb_1b2b6ee8b99d1ec4f5b09bb7`;
  ticket `tkt_51be0b8801a3f20fa649f5c9`; event/job/channel rows). Note: the seed's leader-review
  step first 403'd because platform_owner lacks `strategy.manage`
  (admin_operations has it) — roles granted in the demo DB; and the
  seed's `channel` kind is invalid (constraint allows
  `verified_channel`, not `channel` — same latent bug as the V20 seed,
  which inserted the row with the wrong kind too).
- Locale matrix re-run (same V17 script, Chrome path updated to the
  persistent `~/workspace/tools/chrome-headless-shell-linux64/`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  574/574 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v21-screenshots/` (all 1440×900):
  standard 4 views plus every page changed/wired in V21 (admin
  markets create, event-detail join, lead-earnings claim, copy
  preview, transfers preview, cancel-all, API keys expiry/rotate,
  address-book edit label, profile timezone, closure reason,
  blacklist network, KB category, CS lookup, link-ticket, SLA
  breaches, referral reward, deposit explorer).

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V20);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; the 37 new V21 keys are English
  in all locales pending review; register/staff-provision body
  `locale` still stored unvalidated; trader-shell header still shows
  "Sign in" (static link, no authed state) — pre-existing.
- `handleSecurity` still counts active API keys by `RevokedAt == nil`
  only (expired keys are not counted as inactive there) — minor
  inconsistency, not fixed.
- A `copy_execution` 200-path HTTP test is not covered (needs a
  settled leader-fill fixture); live-PostgreSQL verification of the
  migration-0023 Postgres `InsertMarket`/`ListMarkets` paths was
  compile-reviewed by Worker A and is now covered by the live-PG
  suite run above (fresh migrate 25/25 + 166/166 incl. market tests).

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V22 — RBAC redesign + remaining detail gaps (2026-12-09, branch `v22-rbac-detail-gaps`, not pushed)

Closes the RBAC redesign V21 left open plus the six implementable
detail gaps, and wires the frontend to them. Spec fidelity: match 110 /
partial 11 / blocked 10 → match 117 / partial 4 / blocked 10 — 7 pages
moved partial to match; the per-page table and the closed/left gap lists
are in `docs/reference-fidelity.md`.

Delivered (all real stores, real validation, permissions/step-up/audit
where the existing patterns require them; sandbox-safe only):

- RBAC redesign: custom-role definition store + migration 0026 (roles
  columns `builtin`, `created_by`, `created_at`, `updated_at`, backfill
  builtin=true for the 11 names; full 57-permission vocabulary +
  118-role-permission mirror rows; `monitoring_alert_acks` table;
  `custody_events.attempts`/`last_attempt_at`,
  `inbox_events.attempts`). `POST /staff/v1/admin/roles` (201,
  staff.provision + step-up + audit; name `^[a-z][a-z0-9_]{2,63}$`,
  not a built-in name, staff realm only, non-empty duplicate-free set;
  never-granted `balance.direct_update` / `secrets.reveal` /
  `custody.sign` and `staff.provision` refused — a custom role holding
  staff.provision could grant platform_owner), PATCH permission set
  (built-ins 409), DELETE (blocked 409 while assigned; assignment
  stays built-in-only). `Authorize()` re-plumbed: the static pure
  function is unchanged; a new store-backed `Authorizer` (lazy snapshot,
  refresh after every mutation, store failure loads as "no custom
  roles" and retries next call — never fails open, never wedges) is
  what the 8 web-layer call sites use; service-level calls stay
  static. Built-in behaviour identical, proven by
  `TestAuthorizerBuiltinIdentical` (11 roles × 57 permissions) plus the
  live allow/deny smoke. Admin roles page wires create form (name +
  permission checkboxes from the vocabulary), edit, delete, assignment.
- Staff ledger views: `GET /staff/v1/admin/users/{uid}/ledger`
  (journals + transfer journals, read-only) and redacted CS twin
  `GET /staff/v1/cs/customers/{uid}/ledger` (owner IDs masked `***`);
  View-ledger / View-transfers buttons on both user pages.
- Webhook attempts: `CustodyEvent.Attempts` = 1 on receipt (the
  delivery itself), +1 per worker pass / manual retry, with
  `LastAttemptAt`; `InboxRecord.Attempts` counts duplicate deliveries
  (identical or altered; altered duplicates quarantine and still
  count). Attempts column on the admin webhooks page (custody +
  inbox/quarantine rows).
- Monitoring alerts: 4 rules evaluated against real data on every
  monitoring read (`db_unreachable`, `active_incidents`,
  `failed_webhooks`, `slow_route` — any route mean latency > 1000 ms,
  a stated rule constant, latencies are real in-process metrics),
  always returned in full with `firing` flags; durable acknowledge
  (memory + PG, `admin.monitoring.read` + step-up + audit). Alerts
  table + Acknowledge wired on the monitoring page.
- CS order fills: `GET /staff/v1/cs/orders/{id}/fills` (fills from the
  trade store, counterparty UIDs masked, 404 unknown, empty list for
  unfilled orders); Fills table on the CS order investigation.
- CS withdrawal Copy-TxID button (same pattern as the deposit tab,
  shown when the record carries `chain_tx_hash`; copies the masked
  value, exactly like the deposit one).
- Migrations 0026 only. OpenAPI v1.15.0-sandbox, 278 paths (5 new path
  keys). 21 new i18n keys × 9 locales (595/locale, English fallback,
  unreviewed, `V22_FALLBACK_EN_KEYS`).
- One real bug found and fixed by the V22 live smoke: duplicate role
  creation returned 500 on PostgreSQL (the `roles` INSERT raised raw
  23505; the `RowsAffected() == 0` check never fired). Fix:
  `internal/rbac/custom_postgres.go` maps 23505 to `ErrRoleExists`
  (409); regression covered in `TestPostgresRoleStore`.

Verified (exact):
- `gofmt -l cmd internal api sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (172 PASS + 7 SKIP) and
  with live PostgreSQL 16 (`VELIX_TEST_DATABASE_URL`, DB `velix_test`
  recreated fresh) **179/179, 0 FAIL, 0 SKIP** (V21 was 166/166; +13:
  rbac 4 + monitoring 2 + web 5 + PG 2).
- Fresh migrate twice on fresh DB `velix_v22_fresh`: 26/26 applied,
  then "no pending migrations"; `velix_test` recreated at 26/26.
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass (vue-tsc + Vite).
- API smoke (built API, PG-backed `velix_test`, dummy Custodium
  webhook secret against `https://example.invalid` — all four
  Custodium vars are all-or-nothing in config):
  `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked,
  `no_go`, database ok; live 57-check endpoint smoke
  (`~/workspace/velix-v22-scratch/smoke.js`) **57/57 PASS**
  (custom-role allow/deny proof: analyst denied monitoring before
  assignment, allowed after assignment + re-login, denied audit until
  PATCH widened the role, denied again after delete; duplicate 409,
  built-in PATCH/DELETE 409, delete-blocked-while-assigned 409;
  admin + CS user ledgers 200/404/deny; webhook intake accepted,
  duplicate delivery counted, worker pass → failed with attempts ≥ 2,
  manual retry → failed with attempts ≥ 2, inbox attempts 2;
  monitoring 4 rules quiet when healthy, `failed_webhooks` firing
  after the failed event, acknowledge 200 + surfaces on the alert;
  CS fills 404 unknown + customer denied; OpenAPI v1.15.0-sandbox
  with the 5 new paths). Seed/demo via real HTTP flows + `cmd/admin
  create-staff` (staff `ops@velix.local` platform_owner +
  admin_operations + auditor, `finance@velix.local`
  finance_operator for the webhook retry, demo customer
  `demo@velix.local` verified; analyst account is created fresh per
  smoke run because staff login is rate-limited to 10 attempts per
  15 min per (IP+email)).
- Locale matrix re-run (same V17 script, Chrome path updated to the
  persistent `~/workspace/tools/chrome-headless-shell-linux64/`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  595/595 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v22-screenshots/` (all 1440×900):
  standard 4 views plus every page changed/wired in V22 (admin roles
  create/edit/delete/assign, admin staff assignment, admin
  user-detail ledger, coverage monitoring alerts, coverage webhooks
  attempts, CS user ledger, CS order investigation, CS withdrawal
  Copy-TxID).

Failed / unrun (honest):
- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V21);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; the 21 new V22 keys are English
  in all locales pending review; register/staff-provision body
  `locale` still stored unvalidated; trader-shell header still shows
  "Sign in" (static link, no authed state) — pre-existing.
- `handleSecurity` still counts active API keys by `RevokedAt == nil`
  only (expired keys are not counted as inactive there) — minor
  inconsistency, not fixed.
- A `copy_execution` 200-path HTTP test is not covered (needs a
  settled leader-fill fixture).
- CS fills has no populated live screenshot: no filled orders exist
  in the sandbox DB (markets disabled, no funding path for real
  accounts), and the trading engine loads its state from the command
  log, so raw `orders`/`trades` rows would not surface — the
  populated fills table is proven by `TestCSV22OrderFills` (Go, real
  fills) and the live smoke covers the 404/deny paths; the screenshot
  shows the honest 404 investigation state. The CS withdrawal
  Copy-TxID screenshot uses one direct-PG fixture row
  (`wd_v22_demo`, demo DB only, not in the commit).
- The admin/CS user-ledger screenshots show empty journals/transfers:
  the demo customer has no ledger activity in this sandbox (no
  funding path for real accounts); the endpoints and wiring are
  proven by `TestAdminV22UserLedger` (Go, real ledger Transfer) and
  the live smoke's 200/404/deny checks.
- The smoke's webhook worker timing: the async custody worker ticks
  every 30s and its first canonical-fetch pass is slow (DNS timeout
  to the dummy Custodium base URL), so the smoke polls up to 120s
  for the failed-event flip and asserts the retry result (attempts
  floor) rather than an exact count — failed events are re-attempted
  on every worker tick, so attempts only grows.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V23 — Polish and hardening (2026-12-09, branch `v23-polish-hardening`, not pushed)

Fixes the known defects and small gaps left by V20–V22, in priority
order. No change to the 4 partial / 10 blocked external-evidence
pages; spec fidelity stays match 117 / partial 4 / blocked 10. No
new migration. OpenAPI v1.16.0-sandbox, 279 paths.

Delivered (all real stores, real validation, permissions/step-up/audit
where the existing patterns require them; sandbox-safe only):

- **Item 1 — invalid-locale 500s: investigated, not reproduced.**
  Live probes against the in-memory API and the PostgreSQL 16-backed
  API (fresh migrated DB, seeded published announcement + KB article)
  all return the correct results: `?locale=xx` → 400
  `invalid_locale` on all six locale-aware endpoints; `?locale=zh`
  → 200 with `locale_fallback_en:true`; `?locale=en-US` → 200 with
  `locale_fallback_en:false`. The V22 matrix record confirms the 500s
  happened there, while the same run's `zh-CN` cells passed the same
  handler with the same normalized locale — most likely a transient
  PostgreSQL connectivity failure in the V22 restart window (the V22
  restarted API's log was not preserved). Hardening: the existing
  `TestPublicLocaleValidation` now runs alias probes (`zh`, `en-US`)
  on all six locale-aware endpoints, not just home. No handler code
  changed: no root cause was reproduced, so no fix was invented.
- **Item 2 — CS stale investigation state: fixed** in
  `web/shared/SupportPanel.vue`: `investigate()`,
  `investigateDeposit()`, and `lookup()` clear their detail rows on
  failure, and a new `watch(tab, …)` clears all investigation state
  on tab switch. Proven by the V23 screenshot (successful customer
  lookup, then failed order lookup → `order not found (not_found)` +
  "No results", no stale rows).
- **Item 3 — register / staff-provision body `locale`: fixed.**
  New shared helper `requireBodyLocale` in
  `internal/platform/web/locale.go` (same rules as `?locale=`,
  aliases normalised, unknown → 400 `invalid_locale`); wired into
  `handleRegister` and `handleProvisionStaff`. Covered by
  `TestPublicLocaleValidation` (register) and the live smoke
  (provision `xx` → 400, `zh` → 201 with locale `zh-CN`).
- **Item 4 — API-key active count ignores expiry: fixed.**
  `handleSecurity` now counts only keys with `RevokedAt == nil` AND
  (`ExpiresAt == nil` or in the future), using the account service
  clock (`s.account.Now()`) instead of `time.Now()`. Covered by
  `TestSecurityExpiredKeysNotActive` and the live smoke (one
  never-expiring key + one key expiring in 1s → active count drops
  from 2 to 1 after the expiry passes).
- **Item 5 — OpenAPI as JSON: done.** New `gopkg.in/yaml.v3 v3.0.1`
  (checksum pinned in `go.sum`, covered by govulncheck), new
  `api/openapi_json.go` (`SpecJSONBytes`, parsed once from the
  embedded YAML, so JSON and YAML cannot drift), new `GET
  /api/openapi.json`; `/openapi.yaml` still served. **Real spec bug
  found by this work:** `api/openapi.yaml` had four pre-existing
  duplicate path keys (PyYAML had silently overwritten them):
  `/staff/v1/admin/staff`, `/api/v1/wallet/address-book/{id}`,
  `/staff/v1/admin/markets`, `/staff/v1/admin/users` — all merged
  into single entries. OpenAPI now v1.16.0-sandbox, 279 paths.
  Covered by `TestOpenAPIJSONMatchesYAML` and the live smoke.
- **Item 6 — CS redaction consistency: fixed.** New
  `redactCSSubscription` / `redactCSDCAPlan` in
  `internal/platform/web/strategy_handlers.go`: the CS per-record
  endpoints now return states/config only — no follower/account/owner
  UIDs, no allocation/cap/amount figures — matching the already-
  redacted CS overview. Covered by
  `TestCSStrategyPerRecordRedaction` and the live smoke (unknown
  ids → 404, anonymous → 401).
- **Item 7 — trader-shell authed header: fixed** in
  `web/shared/AppShell.vue`: on mount (plus `hashchange`/`focus`)
  it calls `GET /api/v1/auth/me`; signed-in shows the user's email
  (or UID) linking to `#dashboard` plus a Sign out button (`POST
  /api/v1/auth/logout`); anonymous shows Sign in / Sign up. Same
  conditional treatment in the mobile menu. Proven by the V23
  screenshots.
- **Item 8 — frontend tests: done, via Node's built-in runner, not
  Vitest.** `npm install vitest` fails repeatedly in this environment
  with `Cannot read properties of null (reading 'edgesOut')`, even in
  a fresh scratch project — npm itself is broken for installing new
  packages here. Fallback: Node 24's native test runner with
  TypeScript type stripping. New `web/tests/` with 3 files, 11 tests,
  all passing via new `npm test` script (`node --test
  tests/*.test.ts`): locale normalisation/validation parity with the
  backend, i18n key-parity across all 9 locales, public-nav route
  registry (every link resolves to a real shell section, never `#`).
  Frontend `lookupLocale` in `web/shared/i18n/registry.ts` was also
  extended with the backend alias table so the shell now matches the
  backend instead of falling back to English for aliases. No
  coverage beyond what the tests run is claimed.
- **Item 9 — PostgreSQL 17 check: SUCCEEDED.** Ubuntu 24.04 ships
  only PostgreSQL 16, so the PGDG apt repository was added and
  PostgreSQL **17.12** installed. Cluster 17/main runs on port
  **5433** (cluster 16/main on 5432). Fresh migrate on PG17: 26/26
  applied, then "no pending migrations". Full Go test suite against
  PG17: **184/184 PASS, 0 FAIL**.

Verified (exact):
- `gofmt -l cmd internal api sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (**178 PASS + 7 SKIP**,
  V22 was 172+7; +5: 4 in
  `internal/platform/web/v23_polish_test.go` + 1 in
  `api/openapi_json_test.go`) and with live PostgreSQL 16
  (`VELIX_TEST_DATABASE_URL`, DB `velix_test` recreated fresh)
  **184/184 PASS, 0 FAIL** and with live PostgreSQL 17 (cluster
  17/main, port 5433, DB `velix_test` recreated fresh) **184/184
  PASS, 0 FAIL**.
- Fresh migrate twice: PG16 `velix_v23_fresh` 26/26 then "no pending
  migrations"; PG17 `velix_v23_fresh` 26/26 then "no pending
  migrations".
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass (9.28s; chunk-size warning is pre-existing).
  `npm test`: **11/11 pass**.
- API smoke (built API, PG16-backed `velix_test`,
  `VELIX_STRATEGIES=1`, `VELIX_MFA_KEY` set from the V22 key file):
  `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked,
  `no_go`; live 42-check endpoint smoke
  (`~/workspace/velix-v23-scratch/smoke.js`) **42/42 PASS**. The
  first smoke run was 36/42: the 6 staff failures were because the
  API had been started without `VELIX_MFA_KEY`, so `POST
  /staff/v1/auth/mfa/enrol` returned `mfa_unavailable` — an
  environment mistake, not a code defect; restarted with the key,
  42/42.
- Locale matrix re-run (same V17 script, V23 copy in
  `~/workspace/velix-v23-scratch/locale-matrix.py`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  595/595 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v23-screenshots/` (all 1440×900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus every
  changed behaviour: home signed-in (customer email + "Sign out"),
  trader spot, trader API keys (Expires column), trader security,
  admin console, support console, CS investigation failure (no stale
  rows). One shoot quirk, fixed in the script: Vite binds `[::1]:5173`
  by default, so the first run served `localhost` and the session
  cookies (domain `127.0.0.1`) did not apply — re-ran Vite with
  `--host 127.0.0.1`.

Failed / unrun (honest):
- Item 1 investigated, not reproduced (see above); if the 500s recur,
  capture the API log at the moment of the failure.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review not done; the 595 keys are English in all
  locales pending review (no new i18n keys in V23).
- npm cannot install new packages in this environment (`Cannot read
  properties of null (reading 'edgesOut')`, reproduced even in a
  fresh scratch project) — frontend tests therefore use Node's
  built-in test runner, not Vitest.
- A `copy_execution` 200-path HTTP test is still not covered (needs
  a settled leader-fill fixture).

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. Not
pushed; push/merge awaits user approval (one commit, push, merge).

## V24 — Developer experience + repo hygiene (2026-12-17, branch `v24-devx-hygiene`, not pushed)

Base main `e4e0cde` (PR #14 merge), verified fresh via connector
before basing; main had not moved since 9 Dec 2026. Fidelity
unchanged 117/4/10; the 14 remaining pages are external-evidence
blockers, untouched. No new migration; OpenAPI unchanged
v1.16.0-sandbox, 279 paths; i18n 601 keys/locale (6 new, English
fallback flagged `V24_FALLBACK_EN_KEYS`).

Delivered:
- DCA live-market picker: dedicated create form in StrategyPanel
  fed by `GET /api/v1/public/markets`, only `enabled_sandbox`
  selectable, disabled/halted listed with status and disabled
  (`web/shared/markets.ts`); ActionPanel DCA create/preview use
  the same picker (was a hardcoded ETH/SOL select). Backend
  enforces it too: `CreateDCAPlan` rejects disabled/halted
  markets (`ErrValidation`, "market disabled"),
  `TestDCAPlanDisabledMarketRejected`.
- Repo policy files: `SECURITY.md`, `CONTRIBUTING.md`,
  `.github/ISSUE_TEMPLATE/{bug_report,feature_request}.md`,
  `.github/pull_request_template.md`. No `LICENSE` (owner choice,
  still open, stated in CONTRIBUTING). Templates are not under
  `workflows/`; App acceptance of the templates path is a
  push-time check, unproven.
- Frontend tests 11 → 22 (Node runner): markets picker/favorites
  logic, announcement category labels (extracted to
  `web/shared/labels.ts`).
- Matching-engine benchmark `internal/trading/bench_test.go`
  (sandbox only, full-state snapshot per placement is the measured
  bottleneck): resting median 21.01 ms/op / 47.6 orders/sec /
  p50 13.97 ms / p95 60.57 ms / p99 73.25 ms; crossing median
  127.08 ms/op / 7.87 bids/sec / p50 70.11 ms / p95 159.70 ms /
  p99 192.50 ms (AMD EPYC 9D25, 4 vCPU, Go 1.27.4, 2000x, 3 runs,
  medians). No production performance claim.
- Fresh-clone proof: cloned the branch to `/tmp/velix-v24-clone`, ran the CONTRIBUTING commands as written — gofmt/vet clean, go test 178+7 without PG and 185/185 with PG16 on a fresh migrated database (26/26, then no pending), clone API healthz/readyz correct, `npm ci && npm test && npm run build` 22/22 + build pass; one doc fix (migrate before PG tests).

Verified (exact): gofmt clean; go vet pass; go test 177 PASS + 7
SKIP without PG, 185/185 with live PostgreSQL 16.16 (migrated
`velix_test`; unmigrated fresh DB fails `TestPostgresAccountStore`
— migrate first, now documented); fresh migrate 26/26 then "no
pending migrations"; govulncheck clean; npm build pass, npm test
22/22; API smoke 17/17 (coverage unchanged, picker data, DCA
create ETH 201 / SOL 400 market disabled, maker-checker funding);
locale matrix **1,179/1,179, 131/131 in every locale**. Screenshots (1440×900) in
`~/workspace/your_files/velix-v24-screenshots/`: standard 4 + DCA
picker form (DOM-asserted SOL option disabled) + strategies tab.

Failed / unrun (honest): CI not live (V14 403 stands, no
`ci.yml` in this commit); templates push acceptance unproven;
no LICENSE (owner decision); PG17 not re-run (cluster gone after
VM rebuild; V23 verified 184/184); native-speaker review not
done; benchmark is sandbox-only and slow in absolute terms. No
custody/launch-gate/production change; gates BLOCKED, pilot
NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
It does contain `.github/ISSUE_TEMPLATE/` +
`pull_request_template.md` — verify the PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V25 — Matching-engine persistence (2026-12-17, branch `v25-engine-persistence`, not pushed)

Base main `8571f19` (PR #15 merge), verified fresh via connector.
Kills the V24-measured full-state snapshot bottleneck; design +
crash-recovery semantics in `docs/engine-persistence.md`. The
command journal was already appended durably before apply and
recovery already replayed it, so `SaveState` is now a checkpoint:
full snapshot only every 256 seqs (compaction; epoch fencing and
seq-regression checks still run on every call), PostgreSQL
read-model rows upserted incrementally (payload-hash diff, events
by append index; first save after restart re-upserts all rows
once). No schema change/migration (26), no OpenAPI change
(v1.16.0-sandbox, 279 paths), no new i18n keys (601/locale),
fidelity unchanged 117/4/10. Explorer URL template: 
`VELIX_EXPLORER_URL` accepts `{tx}` form, validated at load, base
form unchanged, frontend helper `web/shared/explorer.ts`.

Correctness (new tests): restart recovery byte-identical across two
restarts (resting + partial fill + cancel + halt/resume);
compaction lag bounded by 256 with identical recovery; crash after
journal append (no apply/save) replays exactly once; seq-gap
append refused, tampered snapshot checksum-rejected; stale-epoch
checkpoint refused.

Benchmark (same harness/params/machine class as V24, medians,
sandbox only, background cell load ~2.3 during V25 runs): resting
21.01 ms/op / 47.6 orders/sec → **1.21 ms/op / 826/sec** (p50
0.83 ms, p95 3.00 ms, p99 9.13 ms); crossing 127.08 ms/op /
7.87/sec → **10.96 ms/op / 91/sec** (p50 5.21 ms, p95 14.67 ms,
p99 47.66 ms). Remaining costs recorded honestly: ledger memory
store clone-per-transaction, book scan/sort per match step,
expiry/trigger full scans. No production claim.

Verified (exact): gofmt clean; go vet pass; go test 183 PASS +
7 SKIP without PG, **190/190** with live PostgreSQL 16 (fresh
migrated `velix_v25_fresh`, 26/26 then "no pending migrations");
npm build pass, npm test 25/25; API smoke 14/14 + restart phase
5/5 (open order survives identical, canceled stays canceled,
depth correct; explorer template URL accepted at load); locale
matrix re-run (V24 script copy in `~/workspace/velix-v25-scratch/locale-matrix.py`, 6 browsers, ~21 min under background cell load): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (script log still prints the stale hardcoded "452 keys" label — the assertion compares the real sets); invalid-locale probes 400, aliases normalise. Screenshots (1440x900) in
`~/workspace/your_files/velix-v25-screenshots/`: standard 4 +
trader spot + Orders & history post-restart (partially_filled
40% + canceled, signed in).

Failed / unrun (honest): CI not live (V14 403 stands, no
`ci.yml` in this commit); govulncheck reports 6 stdlib vulns
fixed in Go 1.27.5 (toolchain 1.27.4, none in imported modules,
pre-existing); no LICENSE (owner decision); PG17 not re-run
(PG16 verified; V23 verified PG17 184/184); native-speaker review
not done; benchmark sandbox-only under background load. No
custody/launch-gate/production change; gates BLOCKED, pilot
NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V26 — Engine hot-path round 2 + toolchain bump (2026-12-17, branch `v26-engine-hotpath`, not pushed)

Base main `5afa8e4` (PR #16 merge), verified fresh via connector.
Profile first (`docs/engine-hotpath.md`): crossing-path CPU profile
(2000x, Go 1.27.4) put ledger `memState.clone` at 54.4% cumulative;
book scan/sort 2.4%, trigger scan 2.1%, expiry scan 1.8%, SaveState
compaction marshal 3.5%. Fixes in measured order: ledger memory
transactions apply in place with an undo log (error/panic rollback;
hold/adjustment derived indexes replace scans; PG path unchanged);
derived book/pending/expiry indexes on `engineState` (never
serialised, rebuilt after snapshot load, maintained at every
transition) so matching/expiry/trigger/sibling/cancel-all touch
active orders only; settlement journal-id by recorded trade index.
Toolchain Go 1.27.5 (go.mod + CONTRIBUTING; installed from go.dev,
SHA-256 verified); govulncheck clean. No migration (26), no OpenAPI
change (v1.16.0-sandbox, 279 paths), no new i18n keys (601/locale),
fidelity unchanged 117/4/10.

Correctness (new tests): `TestMemoryTxRollback` (failed/panicking
tx leaves all state + indexes exact), `TestPriceTimePriorityAcrossLevels`,
`TestIcebergRefreshRequeuesBehindSamePrice`,
`TestExpiryDueQueueOnlyDueOrders`, `TestTriggerPendingIndexOrder`.
One real bug caught by the existing recovery test during
implementation: `unmarshalState` inherited `indexed=true`, so
snapshot resting orders were never indexed and a replayed crossing
order did not match; fixed by forcing index rebuild after load.

Benchmark (same harness/params, medians, sandbox only, Go 1.27.5;
same-toolchain pre-change baseline resting 1.98 ms/op, crossing
9.27 ms/op): resting 1.21 ms/op / 826 orders/sec (V25) →
**0.076 ms/op / 13,233/sec** (p50 0.021 ms, p95 0.043 ms, p99
0.148 ms); crossing 10.96 ms/op / 91/sec (V25) → **0.41 ms/op /
2,438/sec** (p50 0.059 ms, p95 0.132 ms, p99 0.298 ms). Remaining
measured cost: snapshot compaction marshal dominates mean latency
at large history (20000x after-profile: SaveState 67% cumulative);
next lever, not addressed here. No production claim.

Verified (exact): gofmt clean; go vet pass; go test 188 PASS +
7 SKIP without PG, **195/195** with live PostgreSQL 16 (fresh
migrated `velix_test`; fresh migrate `velix_v26_fresh` 26/26 then
"no pending migrations"); govulncheck **no vulnerabilities found**
(Go 1.27.5); npm build pass, npm test 25/25; API smoke 14/14 +
restart phase 5/5 (open order survives identical, canceled stays
canceled, depth correct); locale matrix re-run (6 browsers; cell restart killed PostgreSQL mid-run, 94 cells HTTP 500, cluster recreated and those cells re-run): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601; invalid-locale probes 400, aliases normalise.
Screenshots (1440x900) in
`~/workspace/your_files/velix-v26-screenshots/`: standard 4 +
trader spot + Orders & history post-restart (partially_filled
40% + canceled, signed in).

Failed / unrun (honest): CI not live (V14 403 stands, no
`ci.yml` in this commit); no LICENSE (owner decision); PG17 not
re-run (PG16 verified; V23 verified PG17 184/184); native-speaker
review not done; benchmark sandbox-only. No
custody/launch-gate/production change; gates BLOCKED, pilot
NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V27 — Snapshot compaction cost (2026-12-17, branch `v27-snapshot-compaction`, not pushed)

Base main `4c1be4b` (PR #17). Measure first
(`docs/engine-persistence.md` V27): at 20,000 crossing iterations
snapshot JSON 67.3 MB, marshal ~744 ms + checksum ~78 ms every
256 seqs (ask mean 3.57 ms, p50 24 µs, max 1.91 s); PostgreSQL
hash-diffed every order/trade per save (ask p50 18.2 → 49.6 ms,
1,000 → 3,000 iterations). Rejected: struct-copy compare scan
(39–96 ms/compaction at 40k orders), longer interval (spike stays
O(history), replay tail grows), fragment assembly (still
copy+checksum O(history), no PG jsonb win).

Delivered: delta snapshot segments (v=1, dirty-tracked changed
orders + appended trades/events/order-ids + client entries + halt;
checksum + prev_seq chain verified; unknown version rejected;
rebase every 64 segments in one tx/locked swap; unknown-outcome
delta insert accepted only if byte-identical), migration 0027
(`engine_snapshot_deltas` + demo twin), dirty-driven PG read-model
upserts (epoch-bound cache primed by LoadSnapshot; unprimed
fallback = V25 hash-diff + full base, once), V26-format bases load
unchanged and take deltas on top. Replay bound unchanged (255
commands), replay idempotent, stale-epoch checkpoints refused.
No OpenAPI change, no new i18n keys (601/locale), fidelity
117/4/10.

Benchmark (sandbox only): 2000x medians same-day resting
0.185 → **0.067 ms/op / 14,927/sec**, crossing 0.988 →
**0.257 ms/op / 3,891/sec** (p50 ~unchanged); 20000x resting
0.847 → **0.071 ms/op**, crossing 5.506 → **0.437 ms/op**; PG
3,000 crossing ask mean 63.5 → **3.79 ms**, flat vs history.
Remaining spike: rebase full marshal once per 16,384 seqs. No
production claim.

Verified (exact): gofmt clean; go vet pass; go test **192 PASS +
8 SKIP** without PG, **200/200** with live PostgreSQL 16 (fresh
`velix_v27_fresh`, migrate 27/27 then "no pending migrations");
govulncheck **no vulnerabilities found**; npm build pass, npm
test 25/25; API smoke PG-backed 14/14 + restart phase 5/5; locale
matrix re-run (6 browsers; a cell restart at 62/1,179 cells killed PostgreSQL/API/Vite, resumed from checkpoint against the in-memory API): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (script log still prints the stale hardcoded "452 keys" label — the assertion compares the real sets); invalid-locale probes 400, aliases normalise (`zh` 200 fallback true, `en-US` 200 fallback false). Screenshots (1440x900) in
`~/workspace/your_files/velix-v27-screenshots/`: standard 4 +
trader spot + Orders & history post-restart (partially_filled
40% + canceled, signed in, visually verified).

Failed / unrun (honest): CI not live (V14 403 stands, no
`ci.yml` in this commit); no LICENSE (owner decision); PG17 not
re-run (PG16 verified; V23 verified PG17 184/184); cell restart
during locale matrix killed PG/API/Vite, matrix resumed on
in-memory API (PG verification completed before restart);
native-speaker review not done; benchmark sandbox-only. No
custody/launch-gate/production change; gates BLOCKED, pilot
NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V28 — Sustained-load soak + operational growth fixes (2026-12-17, branch `v28-soak-growth`, not pushed)

Base main `7ad5f1e` (PR #18), verified fresh via connector.
Soak harness `internal/trading/soak_test.go` (env-gated
`VELIX_SOAK=1`, not in default suite): deterministic
resting/crossing/cancel mix, 16 accounts, ETHUSDT+SOLUSDT,
window throughput/latency, heap/RSS/goroutines, journal/snapshot/
read-model growth, restart recovery, asserted invariants (trial
balance, non-negative balances, uncrossed book, identical
recovered state hash). Measurements/design:
`docs/engine-persistence.md` V28; tables in
`docs/verification.md` V28.

Baseline: in-memory 200k commands p50 flat 34-45 µs but rebase
windows collapsed rate 11k -> 2.3k cmd/s (max 4.40 s), journal
retained all 200k, heap 2,216 MB/RSS 3,014 MB, recovery 7.67 s
(500k extrapolates ~5.5 GB heap — beyond this 8 GiB cell with
other projects; volume stated honestly). PostgreSQL 100k
commands 72 cmd/s (transaction-count bound), p50 ~6.5 ms, rebase
max 7.41 s, journal 100k rows/105.7 MB, recovery 29.13 s.
Goroutines flat both stores; invariants passed baseline.

Delivered: journal pruning behind 16,384-seq retention window at
compaction, same tx/locked swap as covering snapshot, durable
`journal_floor` (migration 0028 + demo twin), append continuity
exact even at retention 0, stale writer cannot prune,
`Service.Commands` now the retained window (documented);
`maxDeltaChain` 64 -> 256 (rebase once/65,536 seqs) with O(delta)
apply via maintained `orderIDSet`; `Store.LoadState` recovery
fast path (same verification, no canonical-JSON round trip);
memory `CommandsAfter` binary search. Bug found by PG pruning
test: halt commands could never persist on PostgreSQL (kind
check omitted `halt`, memory-tested only) — fixed in 0028
public+demo. No OpenAPI change, no new i18n keys (601/locale),
fidelity 117/4/10. Migrations now 28.

After: in-memory 200k journal 33,086 retained, heap 1,192 MB/
RSS 1,899 MB, recovery 6.69 s, single rebase window max 4.50 s
(spike 4x rarer, not smaller); PostgreSQL 100k 76 cmd/s, max
201 ms (no rebase in volume), journal 32,926 rows bounded,
recovery 11.37 s. Invariants PASS both stores. Benchmark 2000x
medians resting 0.079 ms/op / 12,678/sec, crossing 0.271 /
3,687 (V27 0.067/14,927 and 0.257/3,891; cell load ~3, no
regression beyond variance). Sandbox only, no production claim.

Verified (exact): gofmt clean; go vet pass; go test **194 PASS +
10 SKIP** without PG (soak + PG tests skip), **203 PASS + 1 SKIP**
(soak) with live PostgreSQL 16; fresh migrate **28/28** then "no
pending migrations"; govulncheck **no vulnerabilities found**;
npm build pass, npm test 25/25; API smoke PG-backed 14/14 +
restart phase 5/5; locale matrix **1,179/1,179, 131/131 every
locale, 0 failures** (cell restart at 1,053/1,179 killed
PG/API/Vite; resumed from checkpoint against in-memory API —
PG verification completed before restart). Screenshots
(1440x900) in `~/workspace/your_files/velix-v28-screenshots/`:
standard 4 + trader spot + Orders & history post-restart
(partially_filled 40% + canceled, signed in, visually verified).

Failed / unrun (honest): in-memory soak 200k not 500k (heap
linear in total history ~11 KB/command; hot-state archival is
the next lever, recorded not half-done); rebase marshal spike
smoothed in frequency only, segmented base rewrite remains;
PostgreSQL per-command transaction-count cost recorded, not
batched; CI not live (V14 403, no `ci.yml` in this commit); no
LICENSE (owner decision); PG17 not re-run (PG16 verified; V23
verified PG17); native-speaker review not done. No
custody/launch-gate/production change; gates BLOCKED, pilot
NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V29 — Hot-state history archival (2026-12-17, branch `v29-hot-archival`, not pushed)

Delivered: bounded hot engine state — terminal orders placed
>8,192 seqs ago and trades/events beyond the most recent 8,192
evict at snapshot compaction in the same PG transaction / locked
memory swap as the snapshot write; active orders never evict.
Archive = PG read models + `engine_archived_events` (migration
0029 incl. demo twins, `orders.client_hash`, `trades.ordinal`) or
memory-store append-only archive file + offset index. Service
history reads merge archive + hot (hot wins): orders/detail/
fills/own+recent trades/ticker/candles/events identical to
pre-archival; client-id idempotency preserved exactly via
archived hash; cancel semantics unchanged. Delta segments v2
(evictions + absolute bases/totals, gap-checked); v1 segments and
V28 bases load unchanged and archive on first compaction.
Consumer inventory + design in `docs/engine-persistence.md` (V29).
Fidelity unchanged 117/4/10; no OpenAPI change; i18n 601/locale.

Soak re-run (sandbox only): in-memory 200k hot bounded 6,681
orders/symbol (73,319 archived), base 81.4 -> 12.9 MB, RSS
1,899 -> 1,245 MB, max latency 4.50 s -> 294 ms, recovery
6.69 -> 6.26 s, invariants PASS incl. merged orders = placed.
PG 100k: 126 cmd/s, heap 198 -> 51 MB, RSS 264 -> 89 MB, hot
orders 80,000 -> 13,234, recovery 11.37 -> 8.46 s, invariants
PASS. Benchmark 2000x medians under load ~5.5: resting
0.108 ms/op p50 22.0 us, crossing 0.402 ms/op p50 70.5 us (p50
better than V28 both paths; means contention-bound).

Verified (exact): gofmt clean; go vet pass; go test **198 PASS +
11 SKIP** without PG, **208 PASS + 1 SKIP** (soak) with live
PostgreSQL 16; fresh migrate **29/29** then "no pending
migrations"; govulncheck **no vulnerabilities found**; npm build
pass, npm test 25/25; API smoke PG-backed 14/14 + restart phase
6/6 (incl. order-history check); locale matrix **1,179/1,179**.
Screenshots (1440x900) in
`~/workspace/your_files/velix-v29-screenshots/`: standard 4 +
trader spot + Orders & history post-restart (partially_filled
40% + canceled, signed in, visually verified).

Failed / unrun (honest): total heap not flat — ledger memory
store + delta chain + journal window + archive index still grow
(slope recorded); history merge queries O(history) per call;
`market_data_events` duplicate write retained; PG per-command
transaction-count cost recorded, not batched; CI not live (V14
403, no `ci.yml` in this commit); no LICENSE (owner decision);
PG17 not re-run (PG16 verified; V23 verified PG17);
native-speaker review not done. No custody/launch-gate/
production change; gates BLOCKED, pilot NO-GO.

**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V30 — One atomic commit per command + ledger archival (2026-12-17, branch `v30-pg-txn-batching`, not pushed)

Delivered: PostgreSQL command path collapsed from 3.00 commits
(resting) / 3.50 (crossing) / 5.00 (cancel) to **one atomic
commit per command** — ambient unit of work in context
(`internal/platform/uow`, pool-keyed); ledger `WithTx`, journal
append and checkpoint join it; statement round trips pipelined
(ledger write batching with flush-before-read, multi-row
accounts/balances/journal-lines, one-statement append fencing,
batched checkpoint upserts). Durability unchanged
(`fsync=on`, `synchronous_commit=on`); atomicity strictly
stronger. Command error evicts cached engine state (reload
snapshot+journal). Fault-injection test proves all-or-nothing +
idempotent retry + byte-identical recovery. Ledger memory store
archives history (32,768 hot windows for journals/holds/outbox,
JSON-lines file + offset indexes, eviction of committed records
only at transaction start, active holds never evict, queries
merge archive+hot identical): live heap slope
2.26 -> 0.40 KB/command. Measurements + tradeoffs in
`docs/engine-persistence.md` (V30). No migration, no OpenAPI
change, i18n 601/locale, fidelity unchanged 117/4/10.

## V31 — History query scaling + archive index bounding (2026-12-18, branch `v31-history-scaling`, not pushed)

Delivered: measured first at soak scale (env-gated
`history_measure_test.go`): memory archive queries ~1.7 s /
~200 MB alloc per call (whole interleaved file unmarshal),
PG history page 136.8 ms, archive indexes 166/415 B/record,
duplicate `market_data_events` 1.3 rows/command, zero readers.
Fixes: compact hash+offset indexes
(`internal/platform/compactindex`, 16 B/entry, verified
lookups; trading 48 B/order, ledger 64 B/record-set); memory
archive per-kind files + owner/buyer/seller/maker/taker
indexes + offset seeks + append-time candle buckets; migration
0030 PG history indexes, SQL candle/ticker aggregates over the
evicted set, maker/taker fills (newest-10,000 bound preserved),
`OrdersPage` SQL pagination with hot overlay, unprimed exact
fallback; duplicate write retired, tables dropped. History
handlers fetch only the needed page. Equivalence vs
brute-force merged history proven on both stores. After: PG
page 50 0.75 ms, fills 3.8 ms, ticker 29.3 ms; memory fills
0.60 ms, candles 9.2 ms, page 170 ms. Soak invariants PASS;
PG soak rate/recovery worse under shared load (recorded).
Measurements in `docs/engine-persistence.md` (V31). Migration
0030, no OpenAPI change, i18n 601/locale, fidelity unchanged
117/4/10.
**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V32 — concurrency verification + fixes (branch `v32-concurrency`, not pushed)

Base: main `d51fd27` (PR #22) verified fresh via GitHub
connector before basing. All V24–V31 load work was sequential;
V32 is the first parallel-client phase.

Race detector first: full `go test -race ./...` on the existing
suite (no PG) was clean — but those tests are sequential. New
barrier-synchronized tests (`internal/trading/concurrency_test.go`,
`internal/platform/web/concurrency_test.go`) produced 39
data-race warnings, two root causes, both API-reachable:
(1) `Markets()`/`Market()` read `states`/`Halted` without the
engine mutex (races first-load and halt toggles; concurrent map
access can fatal-crash); (2) returned `*Order` aliased live
engine state, marshalled by handlers after unlock, racing fills/
cancels. Fixes in `internal/trading/service.go`/`advanced.go`:
`sync.RWMutex`; `Markets`/`Market` read-locked with `*Locked`
internal variants; snapshot clones for `PlaceOrder`/`CancelOrder`/
`Orders`/`OrderByID`/`OrdersPage` returns; `CreateMarket`
duplicate recheck under `extraMu`. Default-suite adversarial
tests: double-spend exactness (32 racers, funds for 10), raced
client order id (16 racers, one application; clash refused),
cancel-vs-fill (50 rounds, one outcome), cancel-all/halt/reads
mix, snapshot reads during fills, 32 parallel HTTP clients
(shared client id once; per-account order rate limit bounds
order-placing clients — correct behaviour).

Parallel harness (env-gated `VELIX_PARALLEL=1`, 8/32/64 clients
x 500 ops, invariants every count: trial balance, non-negative,
uncrossed, contiguous journal, recovery hash identical):
PostgreSQL before query fixes 138/115/128 ops/s p50 63/264/457 ms
— flat throughput, linear queueing latency: single writer mutex
+ one commit/command is the bound. After fixes, same DB with
104k commands accumulated, load ~3: 67/72/59 ops/s — no PG
throughput improvement claimed. Memory store collapsed before
fixes (2,000 ops/client: 1,130 ops/s at 8, 335 at 32, 64
unfinished in 13 min): queries took the write lock, archive I/O
held the lock, `OrdersPage` cloned the whole hot set, `Depth`
aggregated the whole book. Fixes: `lockStateRead` shared read
lock for pure queries, archive queries outside the lock
(hot-snapshot merge, dedupe), page/owner-only clones, `Depth`
stops at limit-th level. After (500 ops/client): 2,504/1,120/641
ops/s, p50 111 us/6.9 ms/78 ms, invariants PASS. Design and
numbers in `docs/engine-persistence.md` (V32).

Verified: `gofmt -l .` clean; `go vet ./...` pass; `go test`
209 PASS + 17 SKIP no PG, 222 PASS + 4 SKIP PG16.16 (V31:
203+16 / 216+3; +6 concurrency tests, parallel harness SKIP);
`go test -race ./...` clean, 0 races, no PG and with PG16 on a
fresh DB (a first PG race run on the reused test DB failed 3
state-pollution tests with 0 races; fresh DB clean); fresh
migrate 30/30 then "no pending migrations"; `govulncheck` no
vulnerabilities; `npm run build` pass, `npm test` 25/25;
benchmark 2000x medians resting 0.161 ms/op 6,217/s p50 30.0 us,
crossing 0.596 ms/op 1,677/s p50 70.9 us vs V31 recorded
0.074/13,587/23.0 and 0.256/3,907/63.6 — same-day clean V31
worktree measured 0.191/5,227/29.0 and 0.654/1,531/80.9, so no
regression vs same-day baseline, cell variance dominates means;
soak spot-check 20,000 commands memory, invariants PASS,
recovery 1.898 s; API smoke PG-backed phase 1 14/14, restart
phase 2 6/6 (coverage unchanged); locale matrix 1,179/1,179;
i18n parity 601/601 x 9. No migration, no OpenAPI change,
fidelity unchanged 117/4/10. Screenshots fresh 1440x900 in
`~/workspace/your_files/velix-v32-screenshots/` (6): home en/fa
(RTL), markets, faq, trader spot + Orders & history after the
restart smoke (partially_filled 40% + canceled, signed in,
visually verified). No pack preview images.
**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V33 — Per-symbol writer sharding (2026-12-18, branch `v33-writer-sharding`, local only, not pushed)
Design first in `docs/engine-persistence.md` (V33). Already
per-symbol (unchanged, no migration): state/book, journal seq,
epoch fencing, halt, snapshot/delta/archive, cancel-all command.
Sharded: service writer lock (RWMutex shard per symbol),
state/epoch maps, halted status (atomic mirror + startup seed),
fee overrides (copy-on-write), PG store cache lock, memory store
lock, memory archive locks per symbol. No path holds two shard
locks; multi-symbol ops sequential in sorted order; lock order
registry (brief) -> shard -> store shard -> ledger rows (sorted
balances, then holds). Cross-symbol same-account exactness rests
on the ledger. Guarantee changes exact: `FillsForOrder` union of
per-symbol snapshots; cross-symbol market statuses may differ in
instant; all-symbols cancel-all sequential per-symbol commands,
never atomic across symbols (unchanged in fact, now test-pinned).
Tests (+6, default suite): blocking-store overlap proof both
directions (other symbol completes, same symbol serializes),
cross-symbol double-spend exact (10/32), halt isolation,
per-symbol cancel-all, reversed orderings no deadlock, parallel
two-symbol recovery byte-identical + contiguous seqs.
Parallel harness extended (`VELIX_PARALLEL_SYMBOLS=2`, PG pool
MaxConns=32 explicit; `cmd/api` pool defaults recorded as bound):
two-symbol PG 79/75/66 -> 121/126/94 ops/s at 8/32/64 clients,
memory 2,894/1,936/802 -> 5,869/4,013/2,303; one-symbol also up
(lock-free status reads, per-symbol store locks). Remaining
cross-symbol bound: shared fee-income balance rows locked whole
settlement transaction — per-symbol fee accounts are an
account-taxonomy change, recorded as next lever, not done.
Benchmark 2000x medians resting 0.158 ms/op 6,344/s p50 30.5 us,
crossing 0.744/1,344/96.3 vs same-day V32 worktree
0.145/6,887/26.4, 0.649/1,542/68.7 — cell variance dominates, no
clear sequential regression. Soak spot-check 20,000 PG commands
invariants PASS, recovery 2.995 s.
Verified: `gofmt -l .` clean; `go vet ./...` pass; `go test`
215 PASS + 17 SKIP no PG, 228 PASS + 4 SKIP PG16.16 fresh DB
(V32: 209+17 / 222+4); `go test -race ./...` clean 0 races
no PG and PG16 fresh DB; fresh migrate 30/30 then "no pending
migrations"; `govulncheck` no vulnerabilities; `npm run build`
pass, `npm test` 25/25; API smoke PG-backed both markets
phase 1 23/23 (incl. SOL cross, admin halt SOL -> SOL rejected
while ETH trades, resume), restart phase 2 7/7; locale matrix 1,179/1,179 (resumed from checkpoint at 651 after VM restart killed API/Vite/PG; 3 empty-DOM cells re-run);
i18n parity 601/601 x 9. No migration, no OpenAPI change,
fidelity unchanged 117/4/10. Screenshots fresh 1440x900 in
`~/workspace/your_files/velix-v33-screenshots/` (6): home en/fa
(RTL), markets, faq, trader spot (ETH+SOL enabled_sandbox) +
Orders & history after restart (ETH partially_filled 40%, SOL
partially_filled 40%, canceled, signed in, visually verified).
No pack preview images.
**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

## V34 — Per-symbol fee accounts (2026-12-18, branch `v34-fee-accounts`, local only, not pushed)

Delivered: settlement fees post to per-symbol fee-income
accounts (`fee_income:velix:<SYMBOL>:<asset>`), removing the
shared quote-asset fee row that serialized cross-symbol
settlement on PostgreSQL (V33's recorded bound). Inventory +
taxonomy written first in `docs/engine-persistence.md` (V34):
settlement was the only symbol-scoped fee writer; transfer and
withdrawal fees stay in the legacy `fee_income:velix:<asset>`
account, whose pre-V34 balance is never moved. Every fee-income
total reader (reconciliation, treasury three-way, trial
balance) aggregates by account kind, so totals are identical
for the same trade sequence; referral accrual verification is
kind-based and unchanged. Referral payout allocates its debit
across legacy + per-symbol accounts (legacy first, then
account-ID order) in one balanced journal; insufficient total
still fails nonnegative; replay returns the original journal.
Settlement with an empty symbol is a validation error (no
silent legacy fallback); the settlement idempotency hash
deliberately excludes the symbol so pre-V34 journals replay
cleanly during command-log recovery. No migration (accounts
created lazily by the posting path, demo schema shares the
code), no OpenAPI/i18n change, fidelity unchanged 117/4/10.

Verified (exact):
- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./...`: 218 PASS + 17 SKIP without PG; 231 PASS +
  4 SKIP with PostgreSQL 16.16 on a fresh DB (V33: 215+17 /
  228+4; +3 new V34 tests). An earlier PG run on a polluted
  test DB failed 3 state-dependent tests; fresh-DB rerun clean.
- `go test -race ./...`: clean, 0 races, without PG and with
  PG16 on a fresh DB.
- Fresh migrate 30/30, second run "no pending migrations".
  No new migration.
- `govulncheck ./...`: no vulnerabilities. `npm run build`
  pass; `npm test` 25/25 (i18n parity 601/601 x 9).
- Parallel harness before/after (8/32/64 clients x 500 ops,
  invariants PASS every count/store/symbol count; shared cell
  load ~0.2-4.9, PG database accumulated across runs):
  PG two-symbol 76/91/82 -> 162/253/199 ops/s, p50
  96.9/312.7/713.3ms -> 28.3/115.9/277.6ms — now ~1.9-3.3x
  one-symbol after (87/76/82), where before it was slower or
  level. Memory two-symbol 2,812/1,888/1,140 ->
  2,847/1,798/1,214 (unchanged within variance; ledger memory
  mutex still global). Sequential benchmark medians resting
  0.043 ms/op 23,194/s p50 21.8us, crossing 0.155/6,443/62.4
  vs same-day clean V33 worktree 0.044/22,844/22.4 and
  0.160/6,259/62.6 — no regression. Sandbox only, no
  production claim.
- API smoke PG-backed, both markets sandbox-enabled: phase 1
  25/25 (healthz, readyz `trade_ready:false`, coverage
  unchanged 38/1/1, 34/1/0, 35/5/0, maker-checker funding
  ETH+SOL+USDT, ETH cross/cancel, SOL cross, halt isolation,
  admin reconciliation USDT `fee_income_atomic` > 0, DB rows
  show `fee_income:velix:ETHUSDT:USDT` and
  `fee_income:velix:SOLUSDT:USDT` credited with legacy
  absent), restart phase 2 7/7.
- Locale matrix 1,179/1,179 (131/131 per locale; resumed from
  checkpoint at 721 after a VM restart killed API/Vite/
  PostgreSQL mid-run, resumed leg against in-memory API;
  invalid-locale probes 400, alias probes 200).
- Screenshots fresh from the running app (1440x900,
  `~/workspace/your_files/velix-v34-screenshots/`): home en/fa
  (RTL), markets, faq, trader spot, trader orders — orders
  visually verified (ETH partially_filled 40% + SOL
  partially_filled 40% + canceled after restart), spot shows
  ETH+SOL `enabled_sandbox`, last trades 3000/150. No pack
  preview images.
**Push caution:** no `.github/workflows/ci.yml` in this commit.
Snapshot push delta only; verify PR file list matches the
intended delta exactly. Not pushed; push/merge awaits user
approval (one commit, push, merge).

Failed / unrun (honest) — V34:
- One-symbol PG after slower than before at 8/32 clients
  (database growth + cell load); same-symbol settlement still
  serializes on its own fee row inside the writer shard, by
  design.
- `cmd/api` pgxpool default sizing is now a likelier parallel
  bound than any engine/ledger row; operations decision,
  recorded, not changed.
- Ledger memory-store mutex stays global per posting; memory
  history page still O(owner history) CPU (V31/V32).
- GitHub CI not run (still not live — V14 403 stands).
- No LICENSE added — owner's choice, still open.
- PostgreSQL 17 not re-run in V34 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.
- Gates BLOCKED, pilot NO-GO, `trade_ready:false` unchanged.
