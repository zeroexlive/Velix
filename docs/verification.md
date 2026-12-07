# Verification — 2026-12-08 (v11-verification, main `feb4eb1`)

What was actually run on this cell against `main` `feb4eb1` (V10 merged),
and what was not. Nothing here is claimed from a run that did not happen.

## Run and passing

| Check | Command | Result |
| --- | --- | --- |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| Go tests | `go test ./...` (also `-count=1`) | pass, exit 0; 23 packages ok, **144 `func Test…`** |
| gofmt | `gofmt -l cmd internal sdk` | clean (one pre-existing trailing blank line in `internal/platform/web/email_handlers.go` fixed in this commit) |
| govulncheck | `govulncheck ./...` (installed via `go install golang.org/x/vuln/cmd/govulncheck@latest`) | **No vulnerabilities found**, exit 0 — first time this has been run for Velix; Phase 9 recorded it as not run |
| Frontend build | `cd web && npm run build` (`vue-tsc --noEmit` + Vite, Node v24.22.1 / npm 10.9.4) | pass, exit 0; 3 entries (trader/admin/support) |
| API smoke | `go run ./cmd/api` (in-memory sandbox) + `curl /healthz`, `/readyz`, `/api/v1/public/home?locale=en`, `/api/v1/public/faq?locale=fa`, `/api/v1/public/markets?tab=losers` / `?tab=bogus` | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`; home 200 (markets disabled, 7 seeded FAQ); faq fa 200 (`faq:[]`, `seeded_faq` 7, `locale_fallback_en:true`); markets losers 200, bogus 400 |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.11.0-sandbox, 256 paths |

## Screenshots — real app, 2026-12-08

Captured from the running app (Go API on 127.0.0.1:8080 + Vite dev on
127.0.0.1:5173, both in-memory sandbox), saved outside the repo in
`~/workspace/your_files/velix-v10-screenshots/`:

- `velix-v10-home.png` (1440×900) — homepage: V10 nav menus (Buy crypto,
  Markets, Trade, Strategies, Events, More, User dashboard), hero
  "Built for what's next.", "Sandbox only — markets are disabled …
  No real funds.", product shortcuts.
- `velix-v10-markets.png` (1440×900, cropped from a 1440×2600 capture)
  — markets tabs Hot / New / Gainers / Losers / 24h volume; ETH/USDT
  and SOL/USDT, all values "—", status disabled; "Sparkline
  unavailable — no local candles yet."
- `velix-v10-faq.png` (1440×900, cropped from a 1440×8000 capture) —
  FAQ panel with all public-route chips (FAQ highlighted), "published
  FAQ articles only in faq; seeded_faq is the pack's static English
  copy", FAQ table "Nothing published yet."
- `velix-v10-network-status.png` (1440×900, cropped from a 1440×8000
  capture) — Network status table (BNB/USDT/ETH/SOL/TON/TRX, all
  disabled / withdrawal unavailable), Refresh + View system status.

Why crops, not plain 1440×900 shots for the last three: the app is one
long single page — hero + HomeMarketing + PublicPanel + sign-in +
dashboard stacked — so a 1440×900 viewport only ever shows the hero.
The panel for a hash route (`#/markets`, `#/faq`, `#/network-status`)
sits below the fold. The crops are 1440×900 windows cut from taller
full-page captures of the same running app; nothing was staged or
edited into them.

How the screenshots were taken: the Hatch Chromium at
`/opt/meta-chromium/chrome` refuses to start here ("Hatch WebGL domain
policy is required for browser startup"), as recorded in AGENTS.md
since Phase 0/1. The working route was a vanilla Chrome Headless Shell
161.0.8207.0 downloaded from Chrome for Testing
(`chrome-headless-shell-linux64`), kept in `/tmp/chs/` (not in the
repo). No pack preview `.webp` was used as an app screenshot.

## Not run (honest)

- **Live PostgreSQL:** no `psql`, Docker, or Podman on this cell, so
  the `VELIX_TEST_DATABASE_URL` integration tests (auth, ledger
  conservation, trading, withdrawals, account, coverage, etc.) still
  skip locally. They are wired to run in the new CI (postgres:17
  service, migrations applied twice). This is the largest remaining
  verification gap.
- **GitHub CI:** `.github/workflows/ci.yml` is added in this commit,
  but no Actions run has happened yet — see below.
- **Live Custodium / Ourbit / SMTP:** not called, no real funds.
- **9-locale E2E / native-speaker review:** not run; seeded FAQ is
  English-only with fallback flagged.

## CI (new in this commit)

`.github/workflows/ci.yml` runs on push/PR to `main`: Go job
(`gofmt`, `go vet`, migrations applied twice, `go test ./...` against
a postgres:17 service with `VELIX_TEST_DATABASE_URL`, `govulncheck`),
web job (`npm ci`, `npm run build`), and an OpenAPI parse job.

**Warning, carried from AGENTS.md:** the repo has long recorded that
the GitHub App workflow permission "may block pushing" workflow files.
This file is committed on branch `v11-verification`; after merge,
confirm a run appears in the Actions tab before claiming CI is live.
If the push is refused for workflow permission, keep the file in the
branch and record the refusal here instead of claiming CI works.

## Brand art — decision recorded

A fresh clone **cannot build the frontend** without 8 `.webp` files in
`web/shared/assets/`: `identity`, `identity-small`, `security`,
`security-small`, `trade`, `trade-small`, `wallet`, `wallet-small`.
They are in the local clone only as untracked files, copied from the
Velix agent pack, whose README describes them as "original static
Chrome & Glass renders retained from V7". The only licence file in
the pack is the Tailwind MIT licence, which does not cover the art,
so the art is **not tracked** in this repo. A builder must copy the
files from the pack into `web/shared/assets/` first (documented in
`README.md` too). Do not claim a fresh clone builds until either a
licence for the art is confirmed or the art is replaced.

## Stale-text fixed in this commit

- `docs/public-site-v10.md` header: "branch `v10-public-site`, not
  pushed" → merged PR #1, main `feb4eb1`.
- `AGENTS.md` V10 section heading/closing line: same fix.
- Known remaining staleness (not fixed here): most `AGENTS.md` phase
  headings still say "(local only, not pushed)" even though each phase
  was pushed on 2026-12-07 — the "Update:" lines under them record the
  pushes. Fixing all of those headings is a separate docs-only pass.
