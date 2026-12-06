# Velix

Independent crypto-to-crypto spot exchange (in development, Phase 0/1
foundation only). Go backend, Vue 3/TypeScript frontend, PostgreSQL,
Custodium as sole MPC custody provider, Ourbit for reference price/candles
only. Sandbox/testnet only: no real funds, mainnet signing or public
launch before independent security/legal review and written sign-off.

Current state: Phase 1 complete locally — fail-closed config, nine-locale
and 131-route registries, customer+staff auth (Argon2id, email-verification
and reset tokens, TOTP MFA + recovery codes, hashed sessions, CSRF, rate
limits, step-up, mandatory staff MFA), default-deny RBAC, PostgreSQL
store + migration runner, Docker Compose sandbox, metrics/redacted logs,
and a three-entry web shell with wired auth UI. Email delivery is honestly
unavailable (outbox intent only). No ledger, matching, custody integration
or trading yet — readiness reports `trade_ready: false`. See `AGENTS.md`
for phase evidence/limitations and `docs/auth.md` for the auth design.

## Run (local sandbox)
```sh
go run ./cmd/api            # 127.0.0.1:8080, in-memory store (sandbox dev)
curl localhost:8080/healthz
curl localhost:8080/readyz
docker compose up --build   # api + postgres + redis + nats sandbox
cd web && npm ci && npm run build   # vite dev proxies /api,/staff to :8080
```
