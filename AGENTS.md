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

## Next
Phase 1 remainder: auth (register/verify/login/MFA/sessions, staff realm),
migration runner + real PostgreSQL CI, Docker Compose dev, observability.
Phase 2: assets/networks, exact ledger/holds/journals/outbox with
concurrent PostgreSQL conservation tests. Push/PR awaits Lucas.
