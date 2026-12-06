# Velix

Independent crypto-to-crypto spot exchange (in development, Phase 0/1
foundation only). Go backend, Vue 3/TypeScript frontend, PostgreSQL,
Custodium as sole MPC custody provider, Ourbit for reference price/candles
only. Sandbox/testnet only: no real funds, mainnet signing or public
launch before independent security/legal review and written sign-off.

Current state: config fail-closed gate, nine-locale registry, 131-route
registry, identity/RBAC deny-matrix core, health/readiness API, identity/
RBAC/audit migration, and a three-entry web shell (trader/admin/support).
No ledger, matching, custody integration, auth flow or trading yet —
readiness honestly reports `trade_ready: false`. See `AGENTS.md` for phase
evidence and limitations, `docs/phase0-audit.md` for the pack audit.

## Run (local sandbox)
```sh
go run ./cmd/api            # 127.0.0.1:8080, VELIX_ENV=sandbox default
curl localhost:8080/healthz
curl localhost:8080/readyz
cd web && npm ci && npm run build
```
