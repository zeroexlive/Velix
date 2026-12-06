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

## Next
Phase 3: Custodium adapter, webhook inbox wiring, address provisioning,
deposits, polling/reconciliation against sandbox/contract double.
Push of Phase 2 awaits Lucas (`trade.webp` + `ci.yml` remain local-only).
