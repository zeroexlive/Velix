# Contributing to Velix

Velix is a sandbox/testnet-only crypto-to-crypto spot exchange
prototype. It is not production-ready: no real funds, no mainnet
signing, no public launch before independent security/legal review
and written sign-off. Read `AGENTS.md` and `ROADMAP.md` before
changing anything; `docs/reference-fidelity.md` records how every
page compares to the reference spec.

## Boundaries (binding)

- Sandbox/testnet only. Never enable production, markets, deposits
  or withdrawals by default, and never add a real-funds path.
- Custodium is the sole MPC custody/signing provider; the exchange
  never sees private keys or MPC shares. Ourbit is for reference
  prices/candles only — never ticker/24hr, depth, trades, volume or
  liquidity for Velix execution or markets.
- No leverage, futures, margin, perpetuals, naked shorting,
  synthetic balances, fictitious volume, wash trading, interest/Earn
  products, or fiat/card/P2P/OTC in current scope.
- No fake success, fake data, fake QR/app-store links, or
  audit/reserve/zero-fee claims without verified evidence. Pages
  blocked on external evidence (reserves, KYC decision, legal
  approval, signed builds, custody) stay in honest
  empty/disabled/draft states.
- Nine locales (`en`, `fa`, `zh-CN`, `ar`, `tr`, `ru`, `de`, `vi`,
  `ja`; RTL for `fa`/`ar`). i18n keys stay identical across all
  locales; untranslated keys are English fallback flagged
  unreviewed — never present machine translation as reviewed.
- Never commit or print secrets. Credentials are supplied
  transiently and never saved in the repo.

## Working style

- One work item per branch and pull request, **one commit per
  phase**, then push and merge only after explicit approval.
- Verify locally before calling anything done, and report exact
  gate counts. Local verification is the merge gate; CI is not
  live (see `docs/ci-workflow.md` for why and for the manual
  install route).
- Update `docs/verification.md`, `AGENTS.md`, `README.md` and
  `ROADMAP.md` in the same commit as the change they describe.
- Label results honestly: local only, pushed, merged, or blocked.

## Build and test (local sandbox)

Prerequisites: Go 1.27, Node 24, and PostgreSQL 16 or 17 for the
integration tests (both verified; the repo targets 17).

```sh
# Backend: vet, format check, unit tests (PostgreSQL tests skip
# without VELIX_TEST_DATABASE_URL)
export PATH="$HOME/workspace/tools/go1.27.4/bin:$PATH"  # if Go is not on PATH
gofmt -l .
go vet ./...
go test ./...

# Fresh-database migrations (apply twice; second run is a no-op).
# The PostgreSQL tests require a migrated database, so migrate first.
VELIX_DATABASE_URL='postgres://velix:velix@127.0.0.1:5432/velix_test?sslmode=disable' \
  go run ./cmd/migrate

# Backend with live PostgreSQL (create + migrate the test database first)
VELIX_TEST_DATABASE_URL='postgres://velix:velix@127.0.0.1:5432/velix_test?sslmode=disable' \
  go test ./...

# Run the API (in-memory sandbox store by default)
go run ./cmd/api            # 127.0.0.1:8080
curl localhost:8080/healthz
curl localhost:8080/readyz  # trade_ready: false, gates blocked

# Frontend: install, test, build
cd web
npm ci
npm test                    # Node built-in runner, tests/*.test.ts
npm run build               # vue-tsc --noEmit && vite build
```

Notes:

- `npm ci` installs from the lockfile. Installing *new* packages
  may fail in some environments; the frontend test suite therefore
  uses Node's built-in test runner with no extra dependency.
- The full 131-route × 9-locale matrix (1,179 cells) is a separate
  verification step recorded in `docs/verification.md`; it is not
  part of `npm test`.
- Docker Compose sandbox: `docker compose up --build`
  (api + postgres + redis + nats).

## Licence

No licence has been chosen for this repository yet, so no
`LICENSE` file exists. Until the owner chooses one, default
copyright applies — do not assume permission to reuse the code.
