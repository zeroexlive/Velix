# Velix

Independent crypto-to-crypto spot exchange (in development, Phase 2
ledger foundation). Go backend, Vue 3/TypeScript frontend, PostgreSQL,
Custodium as sole MPC custody provider, Ourbit for reference price/candles
only. Sandbox/testnet only: no real funds, mainnet signing or public
launch before independent security/legal review and written sign-off.

Current state: Phase 2 complete locally — fail-closed config, nine-locale
and 131-route registries, customer+staff auth (Argon2id, email-verification
and reset tokens, TOTP MFA + recovery codes, hashed sessions, CSRF, rate
limits, step-up, mandatory staff MFA), default-deny RBAC, PostgreSQL
store + migration runner, Docker Compose sandbox, metrics/redacted logs,
a three-entry web shell with wired auth UI, and the Phase 2 exact ledger
(assets/networks registry with all variants disabled, balanced append-only
journals, holds, maker/checker adjustments, transactional outbox/inbox,
finance read models). Email delivery is honestly unavailable (outbox
intent only). No matching, custody integration, deposits/withdrawals or
trading yet — readiness reports `trade_ready: false`. See `AGENTS.md`
for phase evidence/limitations, `docs/auth.md` for the auth design and
`docs/ledger.md` for the ledger design.

## Run (local sandbox)
```sh
go run ./cmd/api            # 127.0.0.1:8080, in-memory store (sandbox dev)
curl localhost:8080/healthz
curl localhost:8080/readyz
docker compose up --build   # api + postgres + redis + nats sandbox
cd web && npm ci && npm run build   # vite dev proxies /api,/staff to :8080
```
