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

## CI (new in this commit — NOT live)

`.github/workflows/ci.yml` runs on push/PR to `main`: Go job
(`gofmt`, `go vet`, migrations applied twice, `go test ./...` against
a postgres:17 service with `VELIX_TEST_DATABASE_URL`, `govulncheck`),
web job (`npm ci`, `npm run build`), and an OpenAPI parse job.

**Recorded refusal (V12, 2026-12-08):** pushing
`.github/workflows/ci.yml` was refused by the GitHub App with
`403 Resource not accessible by integration` (`failed to create
tree: POST https://api.github.com/repos/zeroexlive/Velix/git/trees`).
The file is **not in `main`** — only the other 5 files of the V11
commit merged (remote `aac7509`, PR #2, main `7ee7af1`). The file
exists only on the local branch `v11-verification` (commit
`57041a3`, which now diverges from merged main — do not base work
on it). **CI is not live.** Do not claim it is until the workflow
file is pushed by a route the GitHub App permits and a run appears
in the Actions tab.

## V12 — PostgreSQL verification (2026-12-08, branch `v12-closeout`)

First time the PostgreSQL integration tests have run anywhere
except the (never-run) CI design: locally, on PostgreSQL **16.16**
(Ubuntu `postgresql` package, `apt-get install postgresql`,
cluster 16/main started with `pg_ctlcluster 16 main start`).
The repo targets PostgreSQL 17 in Compose/CI; no PostgreSQL 17
package was available from apt here, so the version differs — the
two defects below are schema/code mismatches, not version
behaviour, but a PostgreSQL 17 run is still unproven locally.

Setup (exact): database `velix_test` owned by role `velix`
(password `velix_test`, sandbox-only, local cell only),
`VELIX_TEST_DATABASE_URL='postgres://velix:velix_test@127.0.0.1:5432/velix_test?sslmode=disable'`.

| Check | Command | Result |
| --- | --- | --- |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go tests, no PG | `go test ./...` | pass, 23 packages, 144 `func Test…` (PG tests skip) |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=… go test -count=1 ./...` | **143 pass, 1 FAIL** — `TestPostgresWithdrawalRoundTrip`, see below |
| PG tests run | `go test -count=1 -v -run TestPostgres ./internal/...` | 5 run: account PASS, auth PASS, ledger conservation PASS, trading PASS, withdrawals FAIL |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Migrations, 2nd run | `go run ./cmd/migrate` (after full apply) | `no pending migrations`, exit 0 |

### Defect 1 — fresh-database migrations fail at 0016 (found V12)

`go run ./cmd/migrate` on a fresh database stops at
`0016_email_outbox.sql: ERROR: relation "email_outbox" already
exists (SQLSTATE 42P07)`. Root cause: `migrations/0002_auth.sql`
already creates `email_outbox` with the Phase 1 schema (uuid id,
realm, subject_uid, purpose, status
unavailable/queued/sent/failed), and `0016_email_outbox.sql`
creates the same table again with the incompatible email-tranche
schema (text id, kind, idempotency_key, payload_enc, …), with no
`IF NOT EXISTS`, rename, or drop. The two Go stores disagree too:
`internal/auth/postgres.go:387` inserts the Phase 1 columns,
`internal/email/store.go` the tranche columns — only one schema
can be live at a time. **Not fixed in V12** (task: do not change
any migration or schema). Workaround used in the test database
only, not in the repo: after the failed run, `DROP TABLE
email_outbox` (the v1 table), re-run migrate — 0016–0020 then
applied, 20/20 recorded in `schema_migrations`. Any fresh CI run
would hit the same failure unless the migration is fixed first.

### Defect 2 — withdrawals PostgreSQL read fails (found V12)

`TestPostgresWithdrawalRoundTrip` fails deterministically
(re-run twice, same result):
`round trip {…} number of field descriptions must equal number
of destinations, got 29 and 23`. Root cause:
`internal/withdrawals/postgres.go` — `wdCols` selects 29 columns
but `scanWithdrawal` scans only 23 destinations; the 6 fee
columns added by migration 0015 (`fee_policy_id`,
`fee_policy_version`, `estimated_fee_atomic`,
`actual_fee_atomic`, `fee_variance_atomic`, `fee_recon_status`)
are selected but never read. Any PostgreSQL read of a withdrawal
(`WithdrawalByID`, `WithdrawalByIdempotencyKey`,
`WithdrawalByCustodyID`, list) fails the same way. The in-memory
store is unaffected, which is why this was never caught: the PG
tests had never run. **Not fixed in V12** (close-out scope);
recorded here as the next fix.

### Screenshots — V12 (no regression)

Re-captured from the running app on this branch (same method as
V10, vanilla Chrome Headless Shell 161 in `/tmp/chs/`, Go API on
127.0.0.1:8080 + Vite dev on 127.0.0.1:5173), saved outside the
repo in `~/workspace/your_files/velix-v12-screenshots/`. No UI
code changed in V11 or V12, and the V12 shots show the same
sections/content as the V10 shots — same hero, same markets tabs
with all values "—", same FAQ and network-status panels — verified
by eye. They are not pixel-identical files: the crop offsets cut
from the tall full-page captures differ from V10's, and rendering
varies run to run. See `velix-v12-home.png`,
`velix-v12-markets.png`, `velix-v12-faq.png`,
`velix-v12-network-status.png` (all 1440×900).

## V13 — PostgreSQL defects fixed (2026-12-08, branch `v13-postgres-fixes`)

Both defects found in V12 are fixed here, on main `abeeeae`. Nothing
else changed in product behaviour: no custody, matching, ledger,
RBAC, launch-gate, or UI change.

### Defect 1 — fresh-database migrations at 0016: FIXED

Reproduced first, exactly as in V12, on a fresh database
(`velix_v13_fresh`): `go run ./cmd/migrate` stopped at
`0016_email_outbox.sql: ERROR: relation "email_outbox" already
exists (SQLSTATE 42P07)`.

Fix: `migrations/0016_email_outbox.sql` was edited in place to
rename the Phase 1 table to `auth_email_intent` — only when it has
the Phase 1 `realm` column, so a table that already has the tranche
shape is never renamed — including renaming its PK constraint to
`auth_email_intent_pkey`, and only then create the tranche
`email_outbox`. Phase 1 rows are preserved by the rename.
`internal/auth/postgres.go` `CreateOutbox` now writes to
`auth_email_intent`; `internal/email/store.go` keeps the tranche
`email_outbox`. New migration `0021_email_outbox_reconcile.sql`
is an idempotent guard creating `auth_email_intent` if it does not
exist (covers a database that reached the tranche state by hand,
e.g. the V12 test-DB workaround).

In-place-edit justification (recorded in the migration header):
the runner refuses changed files on databases that already applied
them (checksum mismatch, by design). No production/deployed
database exists for Velix — sandbox-only, CI never ran, all 8
launch gates BLOCKED — the only databases that ever applied 0016
are disposable local test databases, which must be dropped and
recreated fresh after this edit. No deployed data is migrated or
lost.

Verified: fresh database `velix_v13_fresh` — `go run ./cmd/migrate`
applied 21/21 migrations; a second run reported "no pending
migrations". The pre-existing test database `velix_test` was
dropped and recreated fresh for the same reason (it held the old
0016 checksum); the full suite then ran against it (below).

### Defect 2 — withdrawals PostgreSQL read (29 vs 23): FIXED

Reproduced first, exactly as in V12: `TestPostgresWithdrawalRoundTrip`
failed with `number of field descriptions must equal number of
destinations, got 29 and 23`.

Fix: `internal/withdrawals/postgres.go` `scanWithdrawal` now reads
all 29 columns in `wdCols` order, adding the 6 fee columns from
migration 0015 (`FeePolicyID`, `FeePolicyVersion`,
`EstimatedFeeAtomic`, `ActualFeeAtomic`, `FeeVarianceAtomic`,
`FeeReconStatus`). `internal/withdrawals/postgres_test.go`
strengthened: the round-trip test now sets those fee fields and
asserts they come back.

### Verification — V13 (PostgreSQL 16.16, same cell setup as V12)

| Check | Command | Result |
| --- | --- | --- |
| Fresh migrate | `go run ./cmd/migrate` on fresh DB `velix_v13_fresh` | 21/21 applied; 2nd run "no pending migrations" |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages ok, 144 `func Test…` |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=… go test -count=1 ./...` (PG 16, `velix_test` recreated fresh) | **pass, 144/144** (V12: 143/144) |
| PG tests, targeted | `go test -count=1 -v -run 'TestPostgresWithdrawalRoundTrip\|TestPostgresStoreIntegration'` | both PASS (`TestPostgresWithdrawalRoundTrip` 0.13s, `TestPostgresStoreIntegration` 0.47s) |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (Node v24.22.1 / npm 10.9.4) | pass, exit 0; built in 7.41s, 3 entries |
| API smoke | `go run ./cmd/api` + `curl /healthz`, `/readyz` | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go` |

Environment note: the full no-PG run first hit a disk-full link
failure (`/tmp` tmpfs 512M, 89% used — Chrome Headless Shell +
its 133M zip). Freed by deleting the already-extracted `chs.zip`
and stale V12 tall-capture intermediates from `/tmp`, and
`TMPDIR` pointed at `~/workspace/.tmp-go` for the test runs.
`/tmp` is 60% used after that; the cell's overlay disk is fine
(7% used). No code change was needed for this.

### Screenshots — V13 (no regression)

Re-captured from the running app on this branch (same method as
V10/V12: vanilla Chrome Headless Shell 161 in `/tmp/chs/`, Go API
on 127.0.0.1:8080 + Vite dev on localhost:5173 — note Vite binds
`[::1]`, so the shell used `http://localhost:5173/trader/`), saved
outside the repo in `~/workspace/your_files/velix-v13-screenshots/`:
`velix-v13-home.png`, `velix-v13-markets.png`,
`velix-v13-faq.png`, `velix-v13-network-status.png` (all
1440×900; the last three are 1440×900 crops from taller
full-page captures — the app is one long single page, panels
below the fold — same as V10/V12). Verified by eye against the
V12 shots: same hero, same markets tabs with ETH/SOL rows all
"—" and status disabled, same 7 FAQ questions, same
network-status table (BNB/USDT, disabled / withdrawal
unavailable). No UI code changed in V13, so no visual change is
expected; the header "Sign in" wrap quirk is pre-existing in V12
too. Pixel-diff numbers between V12 and V13 files are large only
because the crop offsets cut from the tall captures differ —
content matches.

## V14 — get CI live (2026-12-08, branch `v14-ci-live`)

**CI is still NOT live.** The workflow file exists only locally
(`.github/workflows/ci.yml` on this branch, recovered from the
diverged V11 commit `57041a3` — the branch was not used as a base,
only that one file's content was taken). Two checks confirmed there
is no CI on GitHub yet: `get_file_contents` for
`.github/workflows/ci.yml` on `main` returns "does not exist", and
the repo's Actions page (`github.com/zeroexlive/Velix/actions`,
crawled 2026-12-07 22:58 UTC) shows the generic "Automate your
workflow" page — no workflows, no runs.

### Re-attempt to push the workflow (2026-12-08) — refused again

- Created remote throwaway branch `v14-ci-test` from main `2c83249`
  via the GitHub connector (succeeded — branch creation is not the
  blocked operation).
- Snapshot push of **only** `.github/workflows/ci.yml` to that
  branch was refused at tree creation, same as V11:
  `failed to create tree: POST https://api.github.com/repos/zeroexlive/Velix/git/trees: 403 Resource not accessible by integration`.
  Stopped immediately; no retry, no hammering. The branch holds no
  new commit and can be deleted from the Branches page.
- Conclusion: the Muse GitHub App still lacks the workflow
  permission. Other paths push fine through the same App (V10–V13
  merged); only `.github/workflows/` is refused. The manual route
  is documented in `docs/ci-workflow.md` (new in this commit):
  the full workflow YAML verbatim, exact web-UI steps, and the
  expected first-run checks.

### Two latent bugs in the V11 workflow file — fixed in V14

1. **Migrate step would have failed in CI.** `cmd/migrate`
   requires `VELIX_DATABASE_URL` (exits 2 without it); the V11
   file only set `VELIX_TEST_DATABASE_URL` (which only the tests
   read). V14 adds `VELIX_DATABASE_URL` with the same value to the
   `go` job env. Proven by hand: the V14 migrate run below used
   `VELIX_DATABASE_URL` — without it the step exits 2.
2. **OpenAPI job imported `yaml` without installing it.**
   PyYAML is not in the Python standard library and
   `setup-python` does not include it. V14 adds a
   `pip install pyyaml` step before the parse.

### Verification — V14 (workflow steps executed by hand, PostgreSQL 16.16)

| Check | Command | Result |
| --- | --- | --- |
| Workflow YAML | `python3 -c "yaml.safe_load(open('.github/workflows/ci.yml'))"` | parses; jobs `go`, `web`, `openapi`; Go 1.27, postgres:17 service, `VELIX_DATABASE_URL` + `VELIX_TEST_DATABASE_URL` |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| Fresh migrate ×2 | `VELIX_DATABASE_URL=… go run ./cmd/migrate -dir migrations apply` twice, fresh DB `velix_v14_fresh` | 21/21 applied; 2nd run "no pending migrations" |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages ok, 144 `func Test…` |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=… go test -count=1 ./...` (PG 16, `velix_test` recreated fresh) | **pass, 144/144** (see flake note below) |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (Node v24.22.1) | pass, exit 0; built in 2.59s, 3 entries |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.11.0-sandbox, 256 paths |
| API smoke | `go run ./cmd/api` + `curl /healthz` | `/healthz` ok (`environment:sandbox`); `/readyz` `trade_ready:false`, gates blocked |

Flake note: the first live-PG full run reported FAIL overall while
its tail showed all 23 packages `ok` and a verbose re-run counted
144 `--- PASS` with no `--- FAIL` lines; the cause was not
captured. Two immediate full re-runs passed 144/144 with no
changes. Recorded here so a lone first-run failure in real CI is
treated as a flake to re-run, not a code defect, unless it
reproduces. `TMPDIR` was pointed at `~/workspace/velix-v14-tmp`
to avoid the `/tmp` tmpfs pressure seen in V13.

### Screenshots — V14 (no regression)

Re-captured from the running app on this branch (same method as
V10–V13: vanilla Chrome Headless Shell 161 in `/tmp/chs/`, Go API
on 127.0.0.1:8080 + Vite dev on 127.0.0.1:5173, entry
`/trader/`), saved outside the repo in
`~/workspace/your_files/velix-v14-screenshots/`:
`velix-v14-home.png`, `velix-v14-markets.png`,
`velix-v14-faq.png`, `velix-v14-network-status.png` (all
1440×900; the last three are 1440×900 crops from 1440×8000
full-page captures — the app is one long single page, panels
below the fold — same as V10–V13). Verified by eye against the
V13 shots: same hero, same markets tabs with ETH/SOL rows all
"—" and status disabled, same FAQ panel ("Nothing published
yet."), same network-status table (BNB/USDT/ETH/SOL/TON/TRX,
disabled / withdrawal unavailable, Refresh + View system status).
No UI code changed in V14, so no visual change is expected; the
header "Sign in" wrap quirk is pre-existing.

## V15 — Frontend art gap fixed (2026-12-08, branch `v15-frontend-art`)

**The fresh-clone frontend build gap is closed.** The 8 untracked
pack `.webp` files are no longer imported anywhere: 4 original,
licence-clean SVG illustrations created for this commit
(`web/shared/assets/trade.svg`, `wallet.svg`, `security.svg`,
`identity.svg`, each 768×512, flat geometric style in the site's own
tokens `--vx-green`/`--vx-accent`/`--vx-bg`) replace them, and the 4
`-small` imports in `AppShell.vue` now point at the same SVGs (the
smalls were half-size copies of the same art). All 10 importing Vue
files updated (`AppShell`, `HomeMarketing`, `PublicPanel`,
`TraderPanel`, `CoveragePanel`, `DemoPanel`, `ReferralPanel`,
`StrategyPanel`, `TicketsPanel`, `WithdrawalPanel`); no layout, CSS,
or component logic changed — every image is still a decorative
`<img alt="">` with the same `object-fit: cover` sizing. `.gitignore`
now excludes `web/shared/assets/*.webp` so the pack renders cannot
be re-tracked by accident. The pack `.webp` files were **not**
tracked, copied into the repo, or claimed under any licence; the
copies that were in the working tree are kept only outside the repo
at `/tmp/velix-v15-webp-backup/` (not deleted outright, in case the
comparison is needed again).

### Fresh-clone proof (no `.webp` present)

- Local build with the 8 `.webp` files moved out of the working
  tree: `cd web && npm run build` (`vue-tsc --noEmit` + Vite, Node
  v24.22.1) pass, exit 0; 3 entries (trader/admin/support). The
  bundle contains all 4 SVGs (3 base64 data URLs + `security.svg`
  URL-encoded — Vite's two inlining forms; verified by decoding the
  built `dist/assets/*.js`: all four aria-labels, shield path, and
  checkmark present).
- True fresh-clone check: `git clone` of this branch into
  `~/workspace/velix-v15-fresh` (committed state only — no untracked
  files can leak in), `npm ci` (Node v24.22.1), `npm run build`:
  pass, exit 0. `ls web/shared/assets/` in the clone shows only
  the 4 SVGs + `velix-logo.svg` + `avatars/`; no `.webp` anywhere.
  (First attempt in `/tmp/velix-v15-fresh` failed on a corrupt
  `npm ci`: the 512M `/tmp` tmpfs was 100% full and truncated
  `node_modules/typescript/package.json` to 0 bytes — an
  environment failure, not a repo failure. Re-ran on disk-backed
  `~/workspace` with `TMPDIR` pointed there; that run is the proof.
  Same tmpfs pressure was recorded in V13/V14.)
- Counter-check: deleting `security.svg` from the tree makes the
  build fail (Vite cannot resolve the import), so the import is
  live and the passing build really exercises the replacement.

### Verification — V15 (PostgreSQL 16.16)

| Check | Command | Result |
| --- | --- | --- |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages ok, 144 `func Test…` |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=<redacted>` + `go test -count=1 ./...` (PostgreSQL 16, DB `velix_test`, role `velix`) | pass, 23 packages ok, 144/144; the 5 `TestPostgres…` tests all PASS (account, auth, ledger conservation, trading, withdrawals) |
| Fresh migrate ×2 | `VELIX_DATABASE_URL=<redacted>` + `go run ./cmd/migrate` on a fresh DB | 21/21 applied, then "no pending migrations" |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (Node v24.22.1) | pass, exit 0; 3 entries |
| API smoke | `go run ./cmd/api` (in-memory sandbox) + `curl /healthz`, `/readyz`, `/api/v1/public/home?locale=en`, `/api/v1/public/faq?locale=fa`, `/api/v1/public/markets?tab=losers` / `?tab=bogus` | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`; home 200 (markets disabled); faq fa 200 (`faq:[]`, `seeded_faq` 7, `locale_fallback_en:true`); markets losers 200, bogus 400 |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.11.0-sandbox, 256 paths |

No custody, matching, ledger, RBAC, launch-gate, or production change.
No live Custodium/Ourbit calls, no real funds.

### Screenshots — V15 (new art visible)

Re-captured from the running app on this branch (same method as
V10–V14: vanilla Chrome Headless Shell 161.0.8207.0 in `/tmp/chs/`,
Go API on 127.0.0.1:8080 + Vite dev on 127.0.0.1:5173, entry
`/trader/`), saved outside the repo in
`~/workspace/your_files/velix-v15-screenshots/`:
`velix-v15-home.png`, `velix-v15-markets.png`,
`velix-v15-faq.png`, `velix-v15-network-status.png` (all 1440×900;
the last three are 1440×900 crops from 1440×2600/8000 full-page
captures — the app is one long single page, panels below the fold),
plus `velix-v15-trust-cards.png` (1440×900 crop of the homepage
trust cards, the clearest view of the new art). Verified by eye:
hero shows the new trade art (flat silver ₿ coin + rising green
chart line/arrow on pale-green gradient); trust cards show all
three new arts (trade coin/chart, wallet with clasp + coin,
shield with checkmark); community/app splitcards show the new
identity art (person tile + coin) and wallet art; shortcut cards
show the same SVGs small. Layout, copy, and states are unchanged
vs V14 (markets ETH/SOL "—" + disabled, FAQ "Nothing published
yet.", network-status all disabled/unavailable).

**Look change, stated honestly:** the old art was photorealistic
3D "Chrome & Glass" renders (glossy silver coin, translucent green
glass wallet/shield/person tile, silver ribbon). The replacements
are flat vector illustrations in the same pale-green/silver
palette and the same 3:2 framing, so the layout is identical, but
the page now reads flatter and more graphic — closer to the
editorial type-led design than to a 3D product render. The wallet
coin was nudged up inside its frame after the first capture showed
it half-clipped by the card's `object-fit: cover` crop.

## V16 — Route-coverage gaps closed (2026-12-08, branch `v16-route-coverage`)

**Audit first (against the running app and the code, not the docs).**
The brief quoted the tranche-1 snapshot (trader 36/1/3, admin
32/2/1), but referral/affiliate work after tranche 1 had already
closed `referral-dashboard`, `rewards` and `admin-growth`. The true
before-state on main `8283c45`, as served live by
`GET /api/v1/public/coverage`, was trader 38/1/1, admin 33/2/0, CS
16/0/0, public 35/5/0. The ROADMAP coverage table still showed the
tranche-1 numbers — stale, fixed in this commit. The full audit
table (per-route before → after with file/line evidence and
blockers) is in `docs/coverage-tranche1.md` (V16 section).

**Implemented.** Admin `gas` partial → implemented: dedicated
`GET /staff/v1/admin/gas` (`admin.custody.read`; CS denied, 403 in
test) with one row per native network (ethereum/bsc/tron/solana/
ton) — deposit/withdrawal status from real network statuses,
threshold + top-up amount from approved maker-checker policy
(`gas_threshold_atomic_<network>`, `gas_topup_atomic_<network>`,
validated in `internal/coverage/coverage.go` `ValidatePolicy`:
native network only, non-negative atomic integer < 10^36),
native balance `unknown`, top-up `unavailable`. Thresholds are
operator policy only: no top-up executes and no balance is known
without deployed Custodium custody, and a threshold is never
treated as breached while the balance is unknown. Gas tab in
`web/shared/CoveragePanel.vue` rewritten on the new endpoint with
a "Request policy change" form (network + threshold/top-up +
amount + reason → `POST /staff/v1/admin/policies`, maker-checker
+ step-up). Trader `verification` stays partial (KYC undecided)
but its pack action "Submit information" now has a UI: document
type + reference form in the trader verification tab posting to
the existing `POST /api/v1/account/verification/cases` (records
only). 8 new i18n keys × 9 locales (452/locale; non-en = English
fallback, unreviewed, per V10 precedent). OpenAPI v1.12.0-sandbox,
257 paths (new `/staff/v1/admin/gas`).

**Left open (all need external evidence — nothing faked):**
trader `verification` + admin `verification-queue` (KYC provider/
legal decision undecided), trader `reserve-inclusion` + public
`reserves` (Custodium reserve evidence), public `terms` / `privacy`
/ `risk-disclosure` (legal approval blocked; fuller draft outlines
in `docs/legal-drafts.md` say they "must not be published", so
nothing more is served), public `download` (no native release
published). Counts after V16: trader 38/1/1, admin **34/1/0**,
CS 16/0/0, public 35/5/0.

### Verification — V16 (PostgreSQL 16.16)

| Check | Command | Result |
| --- | --- | --- |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages ok, 140 `--- PASS` + 5 `--- SKIP` (PG tests) = 145 `func Test…` (was 144; new `TestGasPolicyKeys`) |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=… go test -count=1 ./...` (PG 16, `velix_test` recreated fresh) | **pass, 145/145** (see flake note below); the 5 `TestPostgres…` all PASS |
| Fresh migrate ×2 | `VELIX_DATABASE_URL=… go run ./cmd/migrate` on fresh DB `velix_v16_fresh` | 21/21 applied; 2nd run "no pending migrations" |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (Node v24.22.1) | pass, exit 0; 3 entries |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.12.0-sandbox, 257 paths |
| API smoke | `go run ./cmd/api` (in-memory sandbox) + curl | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`; `/api/v1/public/coverage` serves admin 34/1/0, trader 38/1/1, CS 16/0/0, public 35/5/0, remaining map without `admin.gas`; faq fa 200 (`seeded_faq` 7, `locale_fallback_en:true`); markets losers 200, bogus 400; `GET /staff/v1/admin/gas` without auth 401 |
| Live verification flow | register + login as `v16smoke@example.com`, `POST /api/v1/account/verification/cases` (CSRF) | 201, case `ver_48c548b4e02069003b541af8`, `kyc_decision: undecided`; `GET /api/v1/account/verification` lists it |
| Gas flow (Go test) | `TestCoverageTrancheDenyAndFlows` | CS `GET /staff/v1/admin/gas` 403; ops proposes `gas_threshold_atomic_ethereum=1000000000000000000`, sec approves, effective value read back; `GET /staff/v1/admin/gas` 200, 5 networks, ethereum threshold set, all rows `native_balance: unknown`, `top_up: unavailable`; bad network key rejected 400 |

Flake note: the first live-PG full run reported FAIL overall while
its tail showed all 23 packages `ok` and a verbose re-run counted
145 `--- PASS` with no `--- FAIL` lines; two immediate full re-runs
passed 145/145 with no changes. Same signature as the V14 flake,
recorded the same way: a lone first-run bare FAIL is treated as a
flake to re-run, not a code defect, unless it reproduces.

### Screenshots — V16

Re-captured from the running app on this branch (same method as
V10–V15: vanilla Chrome Headless Shell 161.0.8207.0 in `/tmp/chs/`,
Go API on 127.0.0.1:8080 + Vite dev on 127.0.0.1:5173), saved
outside the repo in `~/workspace/your_files/velix-v16-screenshots/`
(all 1440×900; the panel shots are 1440×900 crops from taller
full-page captures — the app is one long single page, panels below
the fold — same as V10–V15):

- `velix-v16-home.png` — hero "Built for what's next." with the
  new V15 trade art, product shortcuts.
- `velix-v16-markets.png` — "Explore the spot markets.", Hot/New/
  Gainers/Losers/24h volume tabs, ETH/SOL rows all "—", disabled.
- `velix-v16-faq.png` — "Frequently asked questions.", all 7
  seeded questions.
- `velix-v16-network-status.png` — "Network status." banner +
  table (BNB/USDT/ETH/SOL, disabled / unavailable), Refresh +
  View system status.
- `velix-v16-trust-cards.png` — "Trade with clarity." + the three
  trust cards (new V15 art).
- `velix-v16-gas.png` — **new work**: admin Coverage tab bar with
  "Gas station" highlighted; Gas station table with the new
  columns Network / Asset / Status / Gas threshold / Top-up
  amount / Top-up ("Sign in to view your account." —
  unauthenticated, honest); policy form (Network ethereum (ETH),
  Top-up Gas threshold, Amount, Reason, "Request policy change")
  and "Top-up unavailable — no deployed custody".
- `velix-v16-verification.png` — **new work**: Verification table
  with the new Document type + Reference inputs and "Submit
  information" button ("Sign in to view your account." —
  unauthenticated, honest). The backing API was verified live
  (case created, `kyc_decision: undecided` — see API smoke above);
  the screenshot shows the form, not a submitted case, because no
  session exists in the headless shell.

Failed / unrun (honest): live PostgreSQL 17 NOT run locally (16
only, as in V12–V15); GitHub CI not run (still not live — V14 403
stands; `.github/workflows/ci.yml` deliberately not in this
commit); live Custodium/Ourbit/SMTP; 9-locale E2E; native-speaker
review. The gas tab screenshot is unauthenticated by design (no
session in the headless shell); the authenticated gas data is
proven by the Go test, not by the screenshot. No custody,
matching, ledger, RBAC, launch-gate, or production change; no
live Custodium/Ourbit calls, no real funds.

## Brand art — fixed in V15 (was: decision recorded)

**Fixed 2026-12-08 in V15 (branch `v15-frontend-art`, see the V15
section above).** A fresh clone **can now build the frontend** with
no pack files: the 8 `.webp` files
(`identity`, `identity-small`, `security`, `security-small`,
`trade`, `trade-small`, `wallet`, `wallet-small`) are no longer
imported anywhere and are no longer needed. They were replaced by 4
original SVG illustrations created for V15
(`web/shared/assets/trade.svg`, `wallet.svg`, `security.svg`,
`identity.svg`), tracked in the repo; the `-small` imports reuse
the same SVGs. The pack files were never tracked and no licence was
ever claimed for them — the old "Chrome & Glass renders retained
from V7" (only licence in the pack was Tailwind MIT, which does not
cover art) are gone from the build entirely. `.gitignore` excludes
`web/shared/assets/*.webp` to keep it that way. The V14 note in
`docs/ci-workflow.md` saying the CI `web` job would fail on missing
art is now stale and was corrected in the same commit.

## Stale-text fixed in this commit

- `docs/public-site-v10.md` header: "branch `v10-public-site`, not
  pushed" → merged PR #1, main `feb4eb1`.
- `AGENTS.md` V10 section heading/closing line: same fix.
- Known remaining staleness (not fixed here): most `AGENTS.md` phase
  headings still say "(local only, not pushed)" even though each phase
  was pushed on 2026-12-07 — the "Update:" lines under them record the
  pushes. Fixing all of those headings is a separate docs-only pass.

## V17 — 9-locale E2E verification (2026-12-08, branch `v17-locale-e2e`, not pushed)

**The matrix, run for real.** `~/workspace/velix-v17-scratch/locale-matrix.py`
enumerates the registry (131 routes) × the 9 locales (1,179 cells) and
checks EVERY cell against the running app (Go API on 127.0.0.1:8080 +
Vite dev on 127.0.0.1:5173, in-memory sandbox; Chrome Headless Shell
161.0.8207.0, `--dump-dom`, 6 workers, ~20 min per full run;
checkpointed to `matrix-checkpoint.jsonl` so a kill loses nothing).
Per cell, the browser check requires `<html lang>`/`<dir>` correct
for the locale, the shell mounted, no unrendered `{{ }}`, and the
route's own destination label translated in that locale rendered in
the right place (PublicPanel pagehead `<h2>` for public sections;
an active `bg-accent` tab button for URL-selectable trader/coverage
tabs; the tab label present for admin/CS tabs, which have no URL
tab selector; the auth view title for login/register/verify/recover/
reset/MFA). For public routes with a GET endpoint the script also
GETs it with `?locale=` and requires HTTP 200; locale-aware
endpoints (home, faq, announcements, help) must carry
`locale_fallback_en == (locale != en)` wherever the flag appears.
Route → destination mappings are asserted against the Vue sources
(PublicPanel sections, Trader/Admin/Support/Coverage tab arrays,
AuthPanel views) before any browser load, so a mapping with no
destination fails its 9 cells with the reason, not a silent pass.
Key parity is asserted first: 452 keys × 9 locales, no missing,
no empty.

**Baseline (before fixes): 1,161/1,179 — 129/131 in every locale.**

| Locale | Pass / 131 |
| --- | ---: |
| en | 129 |
| fa | 129 |
| zh-CN | 129 |
| ar | 129 |
| tr | 129 |
| ru | 129 |
| de | 129 |
| vi | 129 |
| ja | 129 |

All 18 failures were the same two routes in all 9 locales:

| Route | Failure |
| --- | --- |
| Public `copy-trader` (×9) | No `PublicPanel` section: `#/copy-trader` silently rendered home |
| Public `announcement-detail` (×9) | No `PublicPanel` section: `#/announcement-detail` silently rendered home |

API side of the baseline (261 endpoint checks): 216 cells hit
locale-ignorant endpoints (fees, markets, status, network-status,
assets, legal, pages, events, careers, community, downloads,
leaders — English-only content, `?locale=` ignored, no flag);
27 cells hit locale-aware endpoints with empty lists (announcements,
help — nothing published, so no content to flag); 18 cells carried
the fallback flag correctly (home, faq). The invalid-locale probes
(not part of the 1,179) showed the second defect: `?locale=xx`
returned 200 on home/faq/announcements/help with
`locale_fallback_en:true`; `?locale=en-US` returned 200 with
`locale_fallback_en:true` (an English alias flagged as fallback);
`?locale=zh` returned 200 with the flag true.

**Fixed in this commit (both defects, no translations invented).**

1. `web/shared/PublicPanel.vue`: `copy-trader` and
   `announcement-detail` sections added. `copy-trader` renders the
   real leaders list (same endpoint as `copy-trading`, the
   help/help-article precedent); `announcement-detail` renders the
   real published list (`pathFor` extended). Both share their
   list counterpart's heading key, so the section nav shows the
   label twice (two "Copy trading" chips, two "Announcements"
   chips) — visible in the screenshots, recorded, not hidden. The
   per-item `#/<slug>/<id>` detail views (`GET
   /api/v1/public/copy/leaders/{id}`,
   `/api/v1/public/announcements/{id}`) are still open; nothing
   links to them in the shell today.
2. Locale validation: new `internal/platform/web/locale.go`
   (`resolveQueryLocale` / `requireQueryLocale`) validates `?locale=`
   against the nine-locale registry via `i18n.Lookup` (aliases
   normalize: `zh` → `zh-CN`, `en-US` → `en`). All six locale-aware
   public handlers (home, faq, announcements, announcement-detail,
   help, help-article) now return 400 `invalid_locale` for unknown
   values; defaults unchanged (empty → configured default / `en`).
   New `TestPublicLocaleValidation` locks it in: all 9 locales × 4
   list endpoints 200 with the correct flag, `?locale=xx` 400 on
   all six endpoints, `zh` → fallback true, `en-US` → fallback
   false, valid locale + unknown id still 404.

**Post-fix full matrix (fresh re-run, same script): 1,179/1,179 —
131/131 in every locale, 0 failures.** Invalid-locale probes now
400 `{"code":"invalid_locale","message":"unknown locale"}` on all
four probed endpoints; `?locale=zh` 200 fallback true,
`?locale=en-US` 200 fallback false.

**Fallback scope (measured, not claimed).** Per-locale keys whose
value is identical to English: fa 34, zh-CN 136, ar 136, tr 139,
ru 136, de 150, vi 141, ja 136 of 452. That count includes
legitimate acronyms/loanwords (`sla`, `faq`, `dashboard`/`wallet`
in de) as well as English fallback copy — most visibly the grouped
nav titles (`tradeMenu`/`strategiesMenu`/`eventsMenu`/`moreMenu`)
and `spotTrading`, which are English in all 8 non-English locales
(visible in the fa/zh-CN screenshots), plus newer admin/staff keys
(`orderSurveillance`, `custodyIntegration`, `gasStation`, …).
No new non-English strings were written and no native-speaker
review is claimed; reviewed translations remain open work.

### Verification — V17 (PostgreSQL 16.16)

| Check | Command | Result |
| --- | --- | --- |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages, **146 `func Test…`** (141 PASS + 5 SKIP; new `TestPublicLocaleValidation`) |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=<redacted>` `go test -count=1 ./...` | pass, **146/146**, 0 fail; all 5 `TestPostgres…` PASS (account, auth, ledger conservation, trading, withdrawals) |
| Fresh migrate twice | fresh DB `velix_v17_fresh`, `go run ./cmd/migrate` | 21/21, then "no pending migrations" |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (vue-tsc + Vite) | pass, exit 0; 3 entries |
| API smoke | `go run ./cmd/api` (in-memory sandbox) + curl | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`; coverage admin 34/1/0, trader 38/1/1, CS 16/0/0, public 35/5/0; home fa 200 (`locale_fallback_en:true`, 7 seeded FAQ); faq ja 200 (flag true, `faq:[]`); markets bogus tab 400; leaders 200 (disabled, empty); `?locale=xx` 400 `invalid_locale`; `?locale=en-US` fallback false; `?locale=zh` fallback true; live register 201 + login 200 + me 200 (`v17smoke@example.com`) |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.12.0-sandbox, 257 paths (unchanged — no new routes) |

Environment notes (honest): the cell's service restarted mid-run
once, wiping `/tmp` (including the earlier Chrome Headless Shell
copy) and stopping the PostgreSQL 16 cluster plus the
`velix_test` database/role. The shell was re-downloaded
(161.0.8207.0, same version) and is now also kept at
`~/workspace/tools/chrome-headless-shell-linux64/` with `/tmp/chs`
pointing at it, so a `/tmp` wipe no longer loses it; the cluster
was restarted and `velix_test` recreated per the V12 setup (role
`velix`, same documented password). The first matrix run was
killed by that restart at ~16 min with no output (stdout
buffered); the script was then made resumable (per-cell JSONL
checkpoint) and unbuffered before the successful runs. The first
PG test run in V17 failed only because the recreated `velix_test`
had no schema yet (`api_keys` missing) — migrations were then
applied (21/21) and the full suite passed 146/146.

### Screenshots — V17

Captured from the running app (Go API on 127.0.0.1:8080 + Vite dev
on 127.0.0.1:5173, both in-memory sandbox), saved outside the repo
in `~/workspace/your_files/velix-v17-screenshots/` (all 1440×900;
panel shots are crops from taller full-page captures, same method
as V10–V16):

- `velix-v17-home-en.png` — homepage, English.
- `velix-v17-markets-en.png` — Markets: Hot/New/Gainers/Losers/
  24h volume tabs, ETH/USDT + SOL/USDT disabled, "—" values.
- `velix-v17-faq-en.png` — FAQ: "published FAQ articles only in
  faq; empty means none published. seeded_faq is the pack's static
  English copy, not CMS content", "Nothing published yet."
- `velix-v17-network-en.png` — Network status: BNB/USDT bsc
  disabled / withdrawal unavailable.
- `velix-v17-home-fa.png` — homepage in fa: full RTL mirror
  (logo/nav/hero right-aligned, Persian copy); grouped nav titles
  (Trade/Strategies/Events/More) and "Spot trading" still English
  (fallback, see above).
- `velix-v17-markets-fa.png` — Markets panel in fa (RTL):
  "بازارها" heading, Persian labels, ETH/SOL cards, "همه بازارهای
  اسپات" table; the ranking note stays English (fallback key).
- `velix-v17-home-zh-CN.png` — homepage in zh-CN: Chinese hero
  ("为未来。"), Chinese nav/shortcuts; grouped nav titles still
  English (fallback).
- `velix-v17-copy-trader-en.png` — the fix: `#/copy-trader`
  renders its own "Copy trading" section (second chip
  highlighted), "actual local fills only; performance unavailable,
  never estimated", "Nothing published yet."
- `velix-v17-announcement-detail-en.png` — the fix:
  `#/announcement-detail` renders its own "Announcements" section
  (second chip highlighted), "Nothing published yet."

## Failed / unrun (honest)

- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V16);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review of the 9 locales: not done; translations
  remain unreviewed (see fallback scope above).
- Per-item detail views `#/copy-trader/<id>` and
  `#/announcement-detail/<id>`: not built (list-level routing
  only); the backend detail endpoints exist and are tested at the
  API level (valid locale + unknown id → 404).
- Register/staff-provision body `locale` values are still stored
  unvalidated (only the profile-locale update validates via
  `i18n.Lookup`); the `?locale=` query path fixed here does not
  cover them. Recorded, not fixed in this commit.
- Authenticated trader/admin/CS panels verified by API tests, not
  screenshot (screenshot session unauthenticated, as in V6–V16).
  Admin/CS tab checks are "tab present in that locale" (no URL tab
  selector exists for those panels); trader tabs and public
  sections are checked as actually selected/rendered.

## V18 — Per-item detail views (2026-12-08, branch `v18-detail-views`, not pushed)

Closes the V17 open item: the two per-item detail views are built in
`web/shared/PublicPanel.vue` (hash routing + PublicPanel patterns,
no backend change — both endpoints already existed and were tested):

- `#/copy-trader/<id>` — leader detail from
  `GET /api/v1/public/copy/leaders/{id}` (pack: Lead trader profile):
  handle, status, followers, local fills, volume in atomic quote
  units, performance honestly unavailable (no verified track record),
  earnings (atomic units, no profit share), the backend risk
  disclosure, copy-trading enabled state, and the sandbox-disabled
  notice when strategies are off. Buttons: View risk disclosure
  (`#/strategy-risk`) and Back to copy trading. No follow/copy
  button: the shell has no copy-setup flow, and copy trading stays
  disabled in sandbox — nothing is invented or activated.
- `#/announcement-detail/<id>` — announcement detail from
  `GET /api/v1/public/announcements/{id}` (by id or slug): title,
  body, published date, slug, and the English-fallback notice when
  the locale has no translation. No category is shown: the backend
  serves no category field on announcements (neither list nor
  detail), so none is invented.
- Both lists link to their detail: announcement titles link to
  `#/announcement-detail/<id>`, leader rows link to
  `#/copy-trader/<leader_id>` (the copy list is now a dedicated
  table: handle, followers, local fills, performance, status,
  View detail). Unknown id → honest not-found state ("Leader not
  found" / "Announcement not found" + back link), never home and
  never a fake record.
- 16 new i18n keys × 9 locales (468 keys/locale, parity asserted
  by the matrix run; non-English values are English pending native
  review, listed in `V18_FALLBACK_EN_KEYS` in
  `web/shared/publicNav.ts`). No translations invented, no
  native-speaker review claimed.
- New `TestPublicDetailViewsV18` (`internal/platform/web/`): seeds
  a published announcement + an approved leader over HTTP (ops
  staff creates/publishes; customer applies, ops approves with
  step-up; strategies enabled in the test server) and asserts
  detail-by-id and detail-by-slug fields, fa locale fallback,
  draft/pending items 404, unknown ids 404, unknown locale 400.

Seed data for the live checks: one published announcement
(`ann_v18_demo`, slug `v18-sandbox-maintenance`, "Sandbox
maintenance window") and one approved leader (`lead_v18_demo`,
handle `v18demo`, 0 followers / 0 local fills) were inserted
directly into the local `velix_test` PostgreSQL database (no
seed endpoint exists; the rows are ordinary store rows served by
the real endpoints, labelled here as local test seed). The matrix
and detail runs below used that PG-backed API with
`VELIX_STRATEGIES=1` (sandbox-only); the default deployment still
has strategies disabled.

### Verification — V18 (PostgreSQL 16.16)

| Check | Command | Result |
| --- | --- | --- |
| Go vet | `go vet ./...` (Go 1.27.4) | pass, exit 0 |
| gofmt | `gofmt -l cmd internal sdk` | clean |
| Go tests, no PG | `go test -count=1 ./...` | pass, 23 packages, **147 `func Test…`** (142 PASS + 5 SKIP; new `TestPublicDetailViewsV18`) |
| Go tests, live PG | `VELIX_TEST_DATABASE_URL=<redacted> go test -count=1 ./...` | pass, **147/147**; all 5 `TestPostgres…` PASS |
| Fresh migrate twice | fresh DB `velix_v18_fresh`, `go run ./cmd/migrate` | 21/21, then "no pending migrations" |
| govulncheck | `govulncheck ./...` | **No vulnerabilities found**, exit 0 |
| Frontend build | `cd web && npm run build` (vue-tsc + Vite) | pass, exit 0; 3 entries |
| Locale matrix re-run | `~/workspace/velix-v18-scratch/locale-matrix.py` (same 131×9 script as V17, Chrome path updated) | **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 468/468; invalid-locale probes 400 `invalid_locale` |
| Detail-route checks | `~/workspace/velix-v18-scratch/detail-matrix.py` (5 cases × 9 locales = 45 cells: known id, known slug, unknown id, per route) | **45/45, 5/5 in every locale, 0 failures**; browser renders the real record / honest not-found in each locale; API detail 200 with correct `locale_fallback_en`, unknown id 404 `not_found`, unknown locale 400 `invalid_locale` |
| API smoke | built API (PG-backed, `VELIX_STRATEGIES=1`) + curl | `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked, `no_go`, `strategies:enabled_sandbox`, `database:ok`; coverage admin 34/1/0, trader 38/1/1, CS 16/0/0, public 35/5/0; home fa 200 (1 seeded announcement, flag true); faq ja 200 (seeded_faq 7, flag true); markets bogus tab 400; `?locale=xx` 400 `invalid_locale`; `?locale=en-US` fallback false; `?locale=zh` fallback true; live register 201 + login 200 + me 200 (`v18smoke@example.com`) |
| OpenAPI | `python3 -c "yaml.safe_load(open('api/openapi.yaml'))"` | parses; v1.12.0-sandbox, 257 paths (unchanged — no new routes) |

Environment notes (honest): this cell had no PostgreSQL
installed at the start of V18 (the V17 cluster was gone after a
cell rebuild). PostgreSQL 16.16 was installed from the Ubuntu
package (`apt-get install postgresql`, cluster 16/main started
with `pg_ctlcluster 16 main start`) and `velix_test` recreated
per the V12 setup (role `velix`, same documented password).
Chrome Headless Shell was already kept at
`~/workspace/tools/chrome-headless-shell-linux64/` after V17
(`/tmp/chs` no longer exists; the matrix script's path was
updated to the persistent location).

### Screenshots — V18

Captured from the running app (Go API on 127.0.0.1:8080 PG-backed
with the seeded announcement + leader, Vite dev on
127.0.0.1:5173), saved outside the repo in
`~/workspace/your_files/velix-v18-screenshots/` (all 1440×900;
panel shots are crops from taller full-page captures, same method
as V10–V17; crop offsets in
`~/workspace/velix-v18-scratch/crop-v18.py`):

- `velix-v18-home-en.png` — homepage, English.
- `velix-v18-markets-en.png` — Markets: Hot/New/Gainers/Losers/
  24h volume tabs, ETH/USDT + SOL/USDT disabled, "—" values.
- `velix-v18-faq-en.png` — FAQ panel.
- `velix-v18-network-en.png` — Network status panel.
- `velix-v18-home-fa.png` — homepage in fa: full RTL mirror
  (logo/nav/hero right-aligned, Persian copy); the seeded
  announcement title stays English in the announcements strip
  (English content, not a translation).
- `velix-v18-copy-trader-detail-en.png` — the new view:
  `#/copy-trader/lead_v18_demo` renders "Lead trader profile"
  for `v18demo` (approved, 0 followers, 0 local fills, volume 0
  atomic units, performance unavailable, earnings 0, full risk
  disclosure, View risk disclosure / Back to copy trading).
- `velix-v18-announcement-detail-en.png` — the new view:
  `#/announcement-detail/ann_v18_demo` renders "Sandbox
  maintenance window" (Published: 2026-12-08 ·
  v18-sandbox-maintenance, full body, Back to announcements).

### Failed / unrun (honest) — V18

- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V17);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review of the 9 locales: not done; the 16 new
  V18 keys are English in all locales pending review.
- No follow/copy action in the leader detail view: the shell has
  no copy-setup flow, and building one would be a new activation
  flow, not a detail view. The pack's "Start copying" action
  (open copy-setup with the leader ID, do not activate) has no
  shell destination to open.
- Announcement category is not shown because the backend serves
  none; if a category is ever added to the announcement record,
  the detail view should show it.
- Register/staff-provision body `locale` values are still stored
  unvalidated (V17 open item, unchanged).
- Authenticated trader/admin/CS panels verified by API tests, not
  screenshot (screenshot session unauthenticated, as in V6–V17).

## V19 — Announcement category (2026-12-08, branch `v19-announcement-category`, not pushed)

Closes the V18 open item: announcements had no category field, so
the list showed a dash and the detail view could not show one
without inventing data. V19 adds the field to the backend and
surfaces it in list + detail.

What changed:

- Migration `0022_announcement_category.sql` (new, no applied
  migration edited): `announcements.category text NOT NULL
  DEFAULT 'general'` with CHECK over `listing`, `delisting`,
  `maintenance`, `policy`, `general`. Vocabulary from the pack
  (`screens.json` announcement-detail: "listing, delisting,
  maintenance and policy updates"; announcements list: "listings,
  maintenance and policy notices"; `PAGE-SPEC.md` columns Title,
  Category, Published, Status). `general` is the V19 default for
  rows created without a category and for all pre-V19 rows — an
  uncategorized fallback, not a pack label.
- `internal/support`: `Announcement.Category` field,
  `AnnouncementCategories`, `ValidAnnouncementCategory`;
  `CreateAnnouncement` takes a category (empty → `general`,
  unknown → `ErrValidation`); new `SetAnnouncementCategory`
  (any status may be re-categorised; category is operator metadata,
  not content). Postgres cols/scan/insert/update include it.
- `POST /staff/v1/admin/content/announcements/{id}/category`
  (content.manage + step-up + audit, unknown category → 400 via
  `supportError`); create accepts `category`. Public list, detail
  and home aggregate all serve `category`.
- Frontend: list Category column now renders the translated label
  (`categoryLabel()`; unknown → raw id, empty → '—'); detail view
  shows "Category: <label>" under the published line; admin content
  table gains a Category column; announcement-create gains a
  category select; new `announcement-category` action posts to the
  endpoint. 5 new i18n keys × 9 locales (473/locale, was 468),
  English fallback, unreviewed. OpenAPI v1.13.0-sandbox, 258 paths
  (was v1.12.0-sandbox, 257).

Demo data (local `velix_test` only, no seed endpoint, not in repo):
the V18 demo announcement `ann_v18_demo` ("Sandbox maintenance
window") was re-categorised to `maintenance` through the same
path; two more rows inserted the same way: `ann_v19_listing`
(`v19-listing-note`, `listing`, "New listing notice") and
`ann_v19_policy` (`v19-policy-update`, `policy`, "Updated trading
policy"); all three published.

Verification (branch `v19-announcement-category`, main 51f33d9):

- `gofmt -l cmd internal sdk` clean; `go vet ./...` pass, exit 0.
- `go test -count=1 ./...` without PG: all 23 packages ok, 143 PASS
  + 5 SKIP = 148 executions (147 `func Test` definitions; one
  subtest accounts for the extra execution; was 147 in V18 — new
  `TestPublicAnnouncementCategoryV19` passes).
- `go test` with live PostgreSQL 16 (`VELIX_TEST_DATABASE_URL` →
  `velix_test`): **148/148 PASS, 0 FAIL, 0 SKIP** (all 5
  `TestPostgres…` PASS). No PG flake this run (V14/V16 flake did
  not reproduce).
- Fresh migrate twice on fresh DB `velix_v19_fresh`: **22/22
  applied** (including 0022), then "no pending migrations".
  Migration 0022 also applied to the existing `velix_test` (was 21
  migrations). Note: the `velix` role cannot CREATE DATABASE
  ("permission denied") — the fresh DB was created as `postgres`.
- `govulncheck ./...`: "No vulnerabilities found", exit 0.
- `npm run build` pass (vue-tsc + Vite, 6.08s, 3 entries;
  chunk-size warning only).
- API smoke (PG-backed API on 127.0.0.1:8080): `/healthz` ok;
  `/readyz` `trade_ready:false`, gates blocked, `no_go`, database
  ok; list serves policy/listing/maintenance; detail
  `ann_v18_demo` serves `category: maintenance` in en and in fa
  (fa with `locale_fallback_en:true`); home aggregate serves all
  three categories.
- `api/openapi.yaml` parses, v1.13.0-sandbox, 258 paths.
- Locale matrix re-run (script
  `~/workspace/velix-v19-scratch/locale-matrix.py`, Chrome Headless
  Shell 161.0.8207.0, 6 workers, ~17 min): **1,179/1,179 —
  131/131 in en, fa, zh-CN, ar, tr, ru, de, vi, ja. 0 failures.**
  Invalid-locale probes still 400 on all four probed endpoints;
  aliases still normalise (`zh`→`zh-CN`, `en-US`→`en`, no fallback
  flag). Checkpoint file note: the script's default checkpoint
  path is `~/workspace/velix-v17-scratch/matrix-checkpoint.jsonl`,
  so this run wrote there (scratch only; V17 results live in
  `matrix-results.json` under `velix-v17-scratch/`).
- Detail-route check (`detail-matrix.py`, V19-strengthened: the
  known-id announcement case now also asserts the "Maintenance"
  label renders in the browser): **45/45, 5/5 in every locale,
  0 failures**; invalid-locale probe 400.
- Coverage unchanged (admin 34/1/0, trader 38/1/1, CS 16/0/0,
  public 35/5/0); no custody, matching, ledger, RBAC, launch-gate
  or production change; no live Custodium/Ourbit calls; no real
  funds. `.github/workflows/ci.yml` NOT in this commit. No `.webp`
  files tracked.

Screenshots (1440×900, `~/workspace/your_files/velix-v19-screenshots/`,
Chrome Headless Shell 161.0.8207.0, Go API 127.0.0.1:8080 +
Vite dev 127.0.0.1:5173, tall captures cropped with
`~/workspace/velix-v19-scratch/crop-v19.py`):

- `velix-v19-home-en.png` — homepage, no visual regression vs V18.
- `velix-v19-home-fa.png` — homepage, full RTL mirror.
- `velix-v19-markets-en.png` — markets tabs + ETH/USDT and SOL/USDT
  rows ("—", disabled); no visual regression.
- `velix-v19-faq-en.png` — FAQ, "Nothing published yet" (published
  FAQ empty; seeded FAQ is on the home page, as in V10–V18).
- `velix-v19-network-en.png` — network status, BNB/USDT/ETH/SOL/TON
  disabled/withdrawal unavailable.
- `velix-v19-announcements-en.png` — **the new field in the list**:
  Category column shows Policy / Listing / Maintenance for the
  three published rows. (First 7000px capture cut the table; re-shot
  at 9000px.)
- `velix-v19-announcement-detail-en.png` — **the new field in
  detail**: "Category: Maintenance" under the Published line, full
  body, Back to announcements.
- `velix-v19-announcement-detail-fa.png` — detail in fa, full RTL;
  "دسته: Maintenance" (label translated, value English fallback)
  and the "Shown in English — not yet translated into this language"
  notice; Back to announcements visible.

### Failed / unrun (honest) — V19

- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V18);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review of the 9 locales: not done; the 5 new V19
  keys are English in all locales pending review.
- The category label in non-English locales is English fallback
  ("Maintenance" etc.) — correct per the i18n pattern, flagged
  unreviewed, not presented as translated.
- Authenticated trader/admin/CS panels verified by API tests, not
  screenshot (screenshot session unauthenticated, as in V6–V18).
  The admin category-change endpoint and create-with-category are
  proven by `TestPublicAnnouncementCategoryV19` and the API smoke,
  not by a screenshot.
- Register/staff-provision body `locale` values are still stored
  unvalidated (V17 open item, unchanged).

## V20 — Full reference-fidelity audit (2026-12-08, branch `v20-reference-fidelity`, not pushed)

Audits every one of the 131 routes in `screens.json` against its
`PAGE-SPEC.md` / `PAGE-SPEC-V8.md` spec (sections, fields, actions,
states) and fixes what is fixable with the existing backend — no
external evidence faked, no production/markets/deposits enabled.
The full per-page table (route, spec reference, before verdict, V20
fix or blocker) is in `docs/reference-fidelity.md`.

Before → after (spec fidelity, not route coverage — see the
two-metrics note in `docs/reference-fidelity.md`):

| Surface | Match before | Partial before | Blocked before | Match after | Partial after | Blocked after |
|---|---|---|---|---|---|---|
| Public | 8 | 26 | 6 | 32 | 2 | 6 |
| Trader | 0 | 39 | 1 | 31 | 8 | 1 |
| Admin | 1 | 31 | 3 | 21 | 11 | 3 |
| CS | 1 | 15 | 0 | 9 | 7 | 0 |
| **Total** | **10** | **111** | **10** | **93** | **28** | **10** |

83 pages moved from partial to match by frontend-only fixes against
existing APIs. 10 pages stay blocked on external evidence
(reserves / reserve-inclusion / terms / privacy / risk-disclosure /
download — no custody reserve evidence, legal approval, or signed
native build; trader lead-dashboard per-market P&L — no verified
track record; admin market-maker inventory/exposure — no MM
capital/programme; treasury vault balances and reconciliation
custody totals — no deployed custody). 28 pages stay partial on
backend gaps recorded in `docs/reference-fidelity.md` (no
market-create / role-create / staff-revoke / rewards-claim /
campaign-join / cancel-all / copy-preview endpoints; no timezone on
profile PATCH; no API-key expiry/rotate; no address-book edit-label;
closure POST takes no reason; blacklist propose takes no network; KB
create takes no category; audit events carry no ID; webhooks carry
no attempts; CS lookup is `q=` only; order history has no
server-side date range; no single-record GET for verification cases;
no explorer-URL config; OpenAPI is a repo file, not served; no QR
dependency; copy-trader performance fields do not exist).

What changed (all frontend, `web/shared/`; no Go change):

- PublicPanel: markets favorites (star, `velix-favorites`
  localStorage, favorites sort first); fees network-fee column from
  the public `network` map + filter + schedule detail card;
  status incidents table + subscribe-unavailable note; help-article
  and event-detail hash routes (`#/help-article/<id>`,
  `#/event-detail/<id>`, honest not-found); help article titles
  link to their detail; FAQ as `<details>` accordion + Help center
  / Contact support buttons; copy-trading search + sort
  (followers/fills) + honest `—` 30d-return / max-drawdown /
  closed-trades columns + Start-copying + My-copy-portfolio +
  Become-lead-trader buttons; announcements stray detail block
  removed; events Campaign/Eligibility/Ends/Status columns +
  category filter + View-campaign + My-rewards; careers Role /
  Location / Employment type / Posted columns; community Channel /
  Purpose / Status columns; network-status Asset/Network filters;
  DCA branch with a live-markets table + Create-DCA-plan / DCA-plans
  / Read-DCA-guide buttons; about / referral / trust-center /
  strategy-risk / reserve-inclusion / feedback / support-inquiry
  navigation buttons to their real destinations (terms, security,
  reserve disclosures, risk disclosure, program terms, copy
  trading, DCA guide, help center, sign-in); affiliate + listing
  intake forms with their real fields composed into the existing
  intake subject/message; developer View-API-docs link to the repo
  OpenAPI file; reserves Verify-reserve-inclusion button (page
  itself stays blocked).
- TraderPanel: dashboard Pending column (`—`); balances
  Withdrawal-hold column (`—`); deposits Copy-address per row +
  Asset/Network/Status filters + Deposit-ID + Confirmations columns
  (the "View deposit history" button now scrolls to
  `#deposit-history` instead of the orders tab); deposit detail
  Copy-TxID + Contact-support; orders date-range filter; open
  orders Side/Type/Filled columns + per-row Cancel; order detail
  fills table (own trades matched by maker/taker order id) +
  Cancel-remaining + Open-market; trade history Side/Fee columns
  (side/fee derived from own UID via `/api/v1/auth/me`) + pair/date
  filters; reports date-range + Apply + ranged CSV links;
  statements CSV carries the range; security Enable-MFA +
  Manage-sessions cross-links to `#auth`; API keys IP-allowlist
  input + column; notifications per-row button correctly labelled
  Mark-read; settings language select (9 locales) + Save via
  `PATCH /api/v1/account/profile`.
- SpotPanel: order type (limit/market) + time-in-force (GTC/IOC/FOK/
  POST_ONLY) selects on both buy and sell forms (was hardcoded
  limit/GTC).
- WithdrawalPanel: address-book Label input + Label/Cooldown/Status
  columns + step-up-gated Remove; withdrawal detail Cancel when
  held/under_review/approved (step-up) + Copy-TxID.
- TicketsPanel: Updated column; Category input now sent on create
  (was disabled); attach-file in the conversation (FormData + CSRF,
  quarantined server-side); reopen hint on resolved/closed tickets
  (customer reply reopens — service behaviour).
- AuthPanel: reset-password Confirm-password with mismatch check;
  sessions Last-active column (`last_seen_at`); login MFA field
  recovery-code hint (backend accepts TOTP/recovery).
- CoveragePanel: detail tab fetches copy-subscription and DCA-plan
  records; trader verification Requirement column
  (`data.document_type`); closure renders eligible + blockers (not
  raw JSON); rewards commission summary (accrued/paid) + date-range
  filter + View-events; knowledge search + click-to-read; journals
  search + Export CSV; reports type selector + Download CSV; fees
  Schedule-version column; custody summary block
  (provider/health/configured/events-by-status/reconciliation); gas
  Native-balance column; incidents Severity column; admin
  verification-queue Open-case button; trader help article titles
  link to `#/help-article/<id>`.
- StrategyPanel: lead-apply Biography + Trading-approach inputs +
  Accept-agreement checkbox (approach is composed into the bio as
  `Trading approach: <approach>` — no dedicated backend field, same
  intake-composition pattern as affiliate/listing); copy tables gain
  Allocation; DCA cards built from live markets (was hardcoded
  ETH/SOL); DCA tables gain Amount-per-run / Next-run / Spent
  (the old "Updated" column was `next_slot_utc`, now correctly
  headed Next run); leader cards now show the leader's real
  `status` instead of the hardcoded "strategies disabled" pill —
  a wrong label caught from the V20 screenshot (the pill claimed
  strategies were disabled even when enabled and the leader
  approved).
- AdminPanel: overview Open-incidents + View-reconciliation
  buttons; users Status filter; staff UID column; surveillance UID
  column + UID/Pair filters + per-row detail KV card; adjustments
  rows open a real approval-detail KV card (was a static
  "noResults" placeholder); audit Actor/Action/Date client-side
  filters.
- SupportPanel: overview queue Assignee column + Open-queue /
  New-ticket buttons; queue Priority/Status filters + Assign-to-me;
  case workspace Escalate target select (admin/finance/security) +
  Escalate + Resolve buttons; escalations ID + Team columns + Open;
  macros Copy button per row; profile language select + Save;
  deposit investigation Copy-TxID button (shown when the record
  carries `chain_tx_hash`).
- ReferralPanel: referral-dashboard date-range filter + View-program-
  terms link + commission summary (accrued/paid/policy/rate) in place
  of the raw JSON dump; admin growth type filter
  (policies/affiliate/commission).
- FinancePanel: withdrawals Policy column (`fee_policy_id` v`n`) +
  per-row detail card (destination, gross/fee/net, policy, TxID,
  created); sweeps Created column.
- i18n: 64 new keys × 9 locales (**537/locale, was 473**), English
  in all locales, listed in `V20_FALLBACK_EN_KEYS`
  (`web/shared/publicNav.ts`), flagged unreviewed. No key removed,
  no value changed. OpenAPI unchanged (v1.13.0-sandbox, 258 paths)
  — V20 changes no API.

Demo data (local `velix_test` only, no seed endpoint, not in repo):
the V19 demo rows were lost when `velix_test` was dropped and
recreated for the clean V20 migrate redo (see below), so V20
re-seeded through the real HTTP flows where they exist, plus the
V18 direct-row method where no endpoint exists: one published
announcement `ann_da7670ab1c19701bc7e6cd6c`
(`v20-sandbox-maintenance`, `maintenance`, "Sandbox maintenance
window (V20 demo)"); two published KB articles
`kb_8fd82c55fb91f4b443062a73` ("How do I start trading on Velix?")
and `kb_bfee91344dfc4a82540df1b6` ("What fees does Velix charge?",
tagged `category: faq` in PG — no category field on the KB create
body, a recorded backend gap); one approved leader
`lead_389059c8f0605a16fb1281ba` (handle `v20demo`, customer applied
via the real endpoint, staff approved via the review endpoint with
step-up; strategies enabled in the test server with
`VELIX_STRATEGIES=1`); one ticket
`tkt_4ef58654b88473a659442808` ("V20 demo ticket — where is my
deposit?"); one published event `evt_v20_demo` ("Sandbox trading
campaign"), one job `job_v20_demo`, one verified channel
`chn_v20_demo` (direct `coverage_records` rows — no staff create
endpoint exists for these kinds). Staff `ops2@velix.local`
(`platform_owner`, `admin_operations`, MFA enrolled via the real
enrol flow with `VELIX_MFA_KEY` set) and customer
`demo@velix.local` (registered via the API, marked verified in PG
because email delivery is unavailable). Seed + screenshot scripts:
`~/workspace/velix-v20-scratch/seed.js`, `relogin.js`, `shoot.js`.

Verification (branch `v20-reference-fidelity`, main 56e4ebb):

- `gofmt -l` clean; `go vet ./...` pass, exit 0. (No Go files
  changed in V20; the Go verification below re-proves the tree.)
- `go test -count=1 ./...` without PG: all 23 packages ok, **143
  PASS + 5 SKIP = 148 executions** (the 5 `TestPostgres…` tests
  skip without a database URL).
- `go test` with live PostgreSQL 16.16
  (`VELIX_TEST_DATABASE_URL` → `velix_test`): **148/148 PASS,
  0 FAIL, 0 SKIP** (all 5 `TestPostgres…` PASS).
- Cell note: this cell was rebuilt since V19, so PostgreSQL 16 was
  gone. Reinstalled from apt (`postgresql-16`, after `apt
  --fix-broken install` repaired the package state; note for other
  work on this cell: `apt-get install -f` removes clang-18 — do not
  use it here), cluster 16/main on 5432, role `velix` /
  database `velix_test` recreated.
- Fresh migrate twice on fresh DB `velix_v20_fresh`: **22/22
  applied**, then "no pending migrations". `velix_test` was dropped
  and recreated for a clean record: **22/22 applied**, then "no
  pending migrations" (this is what lost the V19 demo rows).
- `govulncheck ./...`: "No vulnerabilities found", exit 0.
- `npm run build` pass (vue-tsc + Vite, 5.81s final, 3 entries;
  chunk-size warning only). The `messages.json` diff was
  re-serialized to the original 1-space indent so the commit shows
  only the 64 added keys per locale (585 insertions, 9 deletions).
- API smoke (PG-backed API on 127.0.0.1:8080, `VELIX_STRATEGIES=1`,
  `VELIX_MFA_KEY` set): `/healthz` ok; `/readyz`
  `trade_ready:false`, gates blocked, `no_go`, database ok,
  strategies `enabled_sandbox`, mfa ok; markets/fees/help 200;
  coverage unchanged (admin 34/1/0, trader 38/1/1, CS 16/0/0,
  public 35/5/0); no custody, matching, ledger, RBAC, launch-gate
  or production change; no live Custodium/Ourbit calls; no real
  funds.
- `api/openapi.yaml` parses, v1.13.0-sandbox, 258 paths (unchanged).
- Locale matrix re-run (script
  `~/workspace/velix-v17-scratch/locale-matrix.py`, Chrome Headless
  Shell 161.0.8207.0, ~19 min): **1,179/1,179 — 131/131 in en, fa,
  zh-CN, ar, tr, ru, de, vi, ja. 0 failures.** All 11 detail-ish
  routes pass 99/99 cells (copy-trader, announcement-detail,
  help-article, event-detail, order/deposit/withdrawal/ticket/copy/
  dca/user/approval detail). Invalid-locale probes still 400 on all
  four probed endpoints; aliases still normalise (`zh`→`zh-CN`,
  `en-US`→`en`, no fallback flag). Results in
  `/tmp/velix-v20-matrix.json` (the script's default checkpoint
  path is `~/workspace/velix-v17-scratch/matrix-checkpoint.jsonl`).
  The V19 dedicated `detail-matrix.py` was not re-run: it is
  hardcoded to the V18/V19 seed ids, which no longer exist after
  the `velix_test` recreate; its coverage is subsumed by the
  1,179/1,179 matrix above.

Screenshots (1440×900, `~/workspace/your_files/velix-v20-screenshots/`,
67 files, Chrome Headless Shell 161.0.8207.0 via playwright-core,
Go API 127.0.0.1:8080 PG-backed + Vite dev 127.0.0.1:5173,
**authenticated sessions** — staff `ops2@velix.local`
(MFA-enrolled) and verified customer `demo@velix.local` — a first
for Velix screenshots; earlier phases were unauthenticated):

- Standard 4: `velix-v20-home-en.png`, `velix-v20-home-fa.png`
  (full RTL), `velix-v20-admin-en.png`, `velix-v20-support-en.png`.
- Public (fixed pages): markets (Favorites column), fees (Network
  fee + schedule), status (incidents), announcements,
  announcement-detail (maintenance category), help, help-article
  (real article), faq (real FAQ article), copy-trading (search/sort,
  honest `—` performance columns), copy-trader (approved `v20demo`
  leader), strategy-risk, about, trust-center, referral, affiliate,
  events (published campaign row), event-detail, careers (published
  role), network-status (filters), community (verified channel),
  developer, listing, dca (live-markets table), login (MFA
  recovery-code hint), reset (confirm password).
- Trader (customer session): dashboard, spot (type/TIF selects),
  balances (Withdrawal-hold), deposits (Copy-address, filters),
  withdrawals (label/cooldown), orders (date range, Side/Type/
  Filled), strategies (lead-apply form with Biography + Trading
  approach + agreement; leader card now shows **approved**, not
  the false "disabled" pill), reports (date range), security
  (cross-links), api-keys (IP allowlist), tickets (Updated/
  Category), settings (language save), referral-dashboard
  (commission summary, date filter), coverage help (article links),
  verification (Requirement), rewards (commission), closure
  (eligible/blockers), transfers.
- Admin (staff session): users (Status filter, 4 users),
  strategies, audit (filters), orders (surveillance + detail),
  deposits (Policy + detail), content (announcements), finance
  (Policy + detail card, sweeps Created), coverage verification /
  journals / reports / custody (provider/health/reconciliation) /
  gas (Native balance) / fees (Schedule version) / incidents
  (Severity), growth (type filter).
- Support (staff session): queue (Priority/Status filters,
  Assignee, Assign-to-me), case (open demo ticket, Escalate +
  Resolve), escalations, macros (Copy), profile (language save).
- The admin/CS tab shots were re-taken scrolled to the panel nav:
  the first pass showed the "Signed in as" card above the nav and
  the tab content below the fold.

### Failed / unrun (honest) — V20

- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V19);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review of the 9 locales: not done; the 64 new V20
  keys are English in all locales pending review.
- The dedicated V19 `detail-matrix.py` was not re-run (hardcoded to
  dead V18/V19 seed ids; subsumed by the 1,179/1,179 matrix).
- The trader-shell header always shows "Sign in" (static link,
  no authed state) even with a live customer session — pre-existing,
  out of V20 scope, not changed.
- Register/staff-provision body `locale` values are still stored
  unvalidated (V17 open item, unchanged).
- Demo data above is local `velix_test` only (not in the repo, not
  in the commit); the commit itself contains no demo accounts.

## V21 — Backend gaps from the V20 audit (2026-12-08, branch `v21-backend-gaps`, not pushed)

Closes the V20 backend gaps implementable without external evidence
(20 of 21 items) and wires the frontend to them. Full per-page table
and closed/left gap lists: `docs/reference-fidelity.md`.

Fidelity before → after V21 (spec fidelity, not route coverage):

| Surface | Match after V20 | Partial after V20 | Blocked | Match after V21 | Partial after V21 | Blocked |
|---|---|---|---|---|---|---|
| Public | 32 | 2 | 6 | 32 | 2 | 6 |
| Trader | 31 | 8 | 1 | 38 | 1 | 1 |
| Admin | 21 | 11 | 3 | 27 | 5 | 3 |
| CS | 9 | 7 | 0 | 13 | 3 | 0 |
| **Total** | **93** | **28** | **10** | **110** | **11** | **10** |

17 pages moved partial → match. New endpoints (all real stores, real
validation, permissions/step-up/audit where the existing patterns
require them; sandbox-safe only): `POST /staff/v1/admin/markets`
(create, DISABLED; migration 0023), `GET
/staff/v1/admin/verification-cases/{id}`, per-record admin copy/DCA/
strategy-run reads, `POST /api/v1/lead/earnings/claim` (recorded
`pending_review`, never paid), `POST /api/v1/public/events/{id}/join`
(idempotent, participation only), `POST /api/v1/orders/cancel-all`,
`POST /api/v1/copy/preview` + `POST /api/v1/transfers/preview`
(read-only), per-record CS strategy reads, `POST
/api/v1/account/api-keys/{id}/rotate`, `PATCH
/api/v1/wallet/address-book/{id}` (label-only), `POST
/staff/v1/cs/tickets/{id}/link`, `GET /staff/v1/cs/sla/breaches`,
`GET /openapi.yaml` (served spec, v1.14.0-sandbox, 273 paths).
New/changed fields: profile `timezone` (migration 0025), API-key
`expires_at` (migration 0025), closure `reason`, blacklist `network`,
KB `category`, CS lookup `type`/`reference`/`network`, order-history
`from`/`to`, per-referral `reward`, deposit `explorer_url` (only when
`VELIX_EXPLORER_URL` is configured; nothing guessed). Left: create-role
(RBAC is a fully static map; a real endpoint needs a custom-role
definition store + auth-core redesign — not faked). 37 new i18n keys
× 9 locales (574/locale, English fallback, unreviewed,
`V21_FALLBACK_EN_KEYS`).

Verification (branch `v21-backend-gaps`, main `08d94af`):

- `gofmt -l cmd internal api sdk` clean; `go vet ./...` pass, exit 0.
- `go test -count=1 ./...` without PG: 23 packages ok, **161 PASS +
  5 SKIP = 166 executions** (the 5 `TestPostgres…` tests skip without
  a database URL).
- `go test` with live PostgreSQL 16.16
  (`VELIX_TEST_DATABASE_URL` → `velix_test`, recreated fresh):
  **166/166 PASS, 0 FAIL, 0 SKIP** (all 5 `TestPostgres…` PASS,
  including the new nil-slice/expiry/rotate assertions in
  `TestPostgresAccountStore`).
- Cell note: this cell was rebuilt during V21, so PostgreSQL 16 was
  gone (binaries, data directory, and the `velix` role/password all
  wiped; the same rebuild also killed the running API/Vite servers
  and the in-flight locale-matrix run at 154/1,179 cells — see the
  matrix note below). PostgreSQL 16 reinstalled from apt, cluster
  16/main on 5432, role `velix` / database `velix_test` recreated.
- Fresh migrate twice on fresh DB `velix_v21_fresh`: **25/25
  applied** (0023 market create, 0024 event-join/claim kinds, 0025
  account fields), then "no pending migrations". `velix_test`
  recreated at 25/25 for the test suite.
- `govulncheck ./...`: "No vulnerabilities found", exit 0.
- `npm run build` pass (vue-tsc + Vite, 3 entries; chunk-size warning
  only).
- API smoke (PG-backed API on 127.0.0.1:8080, `VELIX_STRATEGIES=1`,
  `VELIX_MFA_KEY` set, `VELIX_EXPLORER_URL` set to a test value):
  `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked,
  `no_go`, database ok, strategies `enabled_sandbox`; coverage
  unchanged (trader 38/1/1, admin 34/1/0, CS 16/0/0, public 35/5/0);
  OpenAPI v1.14.0-sandbox, 273 paths (verified by parsing the served
  `/openapi.yaml`); `GET /openapi.yaml` 200 `application/yaml`.
- Live 42-check endpoint smoke
  (`~/workspace/velix-v21-scratch/smoke.js`): **42/42 PASS** —
  market create 201 disabled + duplicate 409 + base==quote 400,
  audit IDs present + unique, per-record reads 404 on unknown ids,
  cancel-all 200, copy preview 200 (+ 404 unknown leader), transfer
  preview 200 `fee_atomic: "0"`, earnings claim 400 (honest — earnings
  `"0"`), event join 201 + idempotent repeat (same id), timezone
  200/400, API-key create-with-expiry 201 + rotate 201 (new secret
  once) + past-expiry 400, address-book add 201 + label PATCH 200,
  order-history range 200/400, referral dashboard `reward` shape, CS
  lookup 200/400, link-ticket self 400 + missing 404, SLA breaches
  200, closure status 200. The smoke also **found one real bug**
  (fixed in this commit): API-key creation with no `scopes`/
  `ip_allowlist` returned 500 on PostgreSQL — nil slices reached the
  NOT NULL `api_keys` columns (pre-existing since main `08d94af`;
  the memory store never hit it, which is why the unit tests passed).
  `CreateAPIKeyWithExpiry` now normalises both to empty arrays.
  Smoke-run notes (all test-harness artefacts, not product bugs):
  the smoke's market symbol must be base+quote with no slash and the
  lot×tick product must be divisible by 10^base-decimals (BNB:
  tick `10000000000000000`, lot `1000000000000000`); the copy-preview
  caller must not be the leader themself ("cannot copy yourself" is
  the correct rejection); the event-join first call is 201, repeats
  are 200 idempotent (not 409); repeated smoke runs tripped the
  staff step-up rate limit (429, in-memory, reset by the rebuild).
- Locale matrix re-run (same V17 script,
  `~/workspace/velix-v21-scratch/locale-matrix.py`, Chrome path
  updated to the persistent
  `~/workspace/tools/chrome-headless-shell-linux64/`, explicit
  `--out` / `--checkpoint` under `~/workspace/velix-v21-scratch/`):
  **1,179/1,179, 131/131 in every locale, 0 failures** (deduplicated
  by cell; the script's own log line prints "1182/1182" because the
  checkpoint holds 3 duplicate lines from two matrix processes that
  briefly ran concurrently after the cell rebuild). Key parity
  574/574 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
  Run history: the first attempt (6 browsers) died at 50 cells when
  the cell rebuilt; the second attempt (3 browsers) reached 134
  cells, was resumed at 6 browsers and finished the full matrix
  with 5 transient "empty DOM / shell did not load" failures
  (trust-center ru/de, events vi/ja, event-detail en — all during
  the heavy-load Vite-dev period, none a product failure); the
  checkpoint was cleaned of 1 torn line + the 5 fail lines and the
  6 affected cells re-run clean. The last leg ran against the
  production bundle served statically on :5173 (same code, `npm run
  build` output) instead of the Vite dev server, after the rebuild
  had killed Vite; the shell behaviour is identical. Invalid-locale
  probes still 400 `invalid_locale` (`?locale=xx` on home/faq/
  announcements/help); `?locale=zh` normalises, `?locale=en-US`
  returns English without a fallback flag.
- Seed/demo (local `velix_test` only, not in repo): staff created via
  `cmd/admin create-staff` (`ops@velix.local`, `ops2@velix.local`,
  platform_owner; admin_operations + listing_admin granted in the
  demo DB because platform_owner lacks `strategy.manage` for leader
  review and `market.create` for market creation; cs_agent granted
  to `ops2@velix.local` for the link-ticket smoke check); demo
  customer `demo@velix.local` registered + marked verified/active in
  PG (email unavailable), leader `lead_e193d7244541ddcf56b33369`
  approved, announcement `ann_eb76f2745152cb7a02e1ce06` (maintenance,
  published), KB articles `kb_71b625679e7b3c0bc84c2345` +
  `kb_1b2b6ee8b99d1ec4f5b09bb7` (the latter with `category: general`
  via the new KB create field), ticket
  `tkt_51be0b8801a3f20fa649f5c9`, event `evt_v21_demo`, job
  `job_v21_demo`, channel `chn_v21_demo` (kind `verified_channel` —
  the seed's first `channel` insert failed the
  `coverage_records_kind_check`; the same wrong kind was in the V20
  seed). Seed scripts: `~/workspace/velix-v21-scratch/seed.js`,
  `resume.js`, `relogin.js`, `smoke.js`, `shoot.js`. (The demo rows
  above are the post-rebuild re-seed; the pre-rebuild seed used the
  same handles with different ids — announcement
  `ann_61bbca5c746f2b715103bd8b`, leader
  `lead_321b5e3e1dd8456b176e5227`, ticket
  `tkt_f1cf6a5efd455584c1f49e24` — and its smoke run was 41/41.)

### Screenshots — V21

Real app (Go API :8080 PG-backed + Vite :5173), Chrome Headless
Shell 161.0.8207.0, 1440×900, in
`~/workspace/your_files/velix-v21-screenshots/`:

- Public (no session): home en + fa (RTL), markets, faq,
  event-detail (Join button, `evt_v21_demo`), developer (served
  OpenAPI link), announcement-detail, copy-trader.
- Trader (customer session): dashboard, spot, orders (Cancel all),
  strategies (Preview copy + Claim earnings), api-keys (expiry +
  Rotate), settings (timezone), withdrawals (address-book Edit
  label), referral-dashboard (Reward column), coverage transfers
  (Preview transfer), coverage closure (reason).
- Admin (staff session): console, markets (create-market form),
  audit (event IDs), strategies, coverage blacklist (network),
  coverage verification (open-case), coverage knowledge (category).
- Support (staff session): console, queue, lookup
  (type/reference/network), new case, coverage sla (breaches).

### Failed / unrun (honest) — V21

- Live PostgreSQL 17 NOT run locally (16 only, as in V12–V20);
  GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No custody, matching, ledger, RBAC, launch-gate, or production
  change; no live Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.
- Native-speaker review of the 9 locales: not done; the 37 new V21
  keys are English in all locales pending review.
- `handleSecurity` still counts active API keys by `RevokedAt == nil`
  only (expired keys are not counted as inactive there) — minor
  inconsistency, not fixed.
- A `copy_execution` 200-path HTTP test is not covered (needs a
  settled leader-fill fixture).
- Register/staff-provision body `locale` values are still stored
  unvalidated (V17 open item, unchanged).
- The trader-shell header always shows "Sign in" (static link,
  no authed state) even with a live customer session — pre-existing,
  out of V21 scope, not changed.
- Demo data above is local `velix_test` only (not in the repo, not
  in the commit); the commit itself contains no demo accounts.
- The V17 scratch checkpoint file
  (`~/workspace/velix-v17-scratch/matrix-checkpoint.jsonl`) was
  truncated by the first V21 matrix invocation, whose `--checkpoint`
  default pointed at the V17 path (the V17 `matrix-results.json`
  with the verified 1,179/1,179 result is intact). The V21 run now
  writes its checkpoint/results under
  `~/workspace/velix-v21-scratch/` with explicit `--out` /
  `--checkpoint` flags.

## V22 — RBAC redesign + remaining detail gaps (2026-12-09, branch `v22-rbac-detail-gaps`, not pushed)

Closes the RBAC redesign V21 left open plus the six implementable
detail gaps, and wires the frontend to them. Full per-page table and
closed/left gap lists: `docs/reference-fidelity.md`.

Fidelity before → after V22 (spec fidelity, not route coverage):

| Surface | Match after V21 | Partial after V21 | Blocked | Match after V22 | Partial after V22 | Blocked |
|---|---|---|---|---|---|---|
| Public | 32 | 2 | 6 | 32 | 2 | 6 |
| Trader | 38 | 1 | 1 | 38 | 1 | 1 |
| Admin | 27 | 5 | 3 | 31 | 1 | 3 |
| CS | 13 | 3 | 0 | 16 | 0 | 0 |
| **Total** | **110** | **11** | **10** | **117** | **4** | **10** |

7 pages moved partial → match. New endpoints (all real stores, real
validation, permissions/step-up/audit where the existing patterns
require them; sandbox-safe only): `POST /staff/v1/admin/roles`
(create, 201; migration 0026), `PATCH /staff/v1/admin/roles/{name}`,
`DELETE /staff/v1/admin/roles/{name}` (blocked 409 while assigned),
`GET /staff/v1/admin/users/{uid}/ledger`, `GET
/staff/v1/cs/customers/{uid}/ledger` (redacted), `GET
/staff/v1/cs/orders/{id}/fills`, `POST
/staff/v1/admin/monitoring/alerts/{rule_id}/acknowledge`; attempts
fields on custody events + inbox records (migration 0026); alert
rules on the monitoring read. `Authorize()` is re-plumbed through a
store-backed `Authorizer` (built-in behaviour identical). OpenAPI
v1.15.0-sandbox, 278 paths (5 new path keys). 21 new i18n keys × 9
locales (595/locale, English fallback, unreviewed).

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
  webhook secret against `https://example.invalid`): `/healthz` ok;
  `/readyz` `trade_ready:false`, gates blocked, `no_go`, database ok;
  live 57-check endpoint smoke
  (`~/workspace/velix-v22-scratch/smoke.js`) **57/57 PASS** (custom-role
  allow/deny proof: analyst denied monitoring before assignment,
  allowed after assignment + re-login, denied audit until PATCH
  widened the role, denied again after role delete; duplicate 409,
  built-in PATCH/DELETE 409, delete-blocked-while-assigned 409; admin
  + CS user ledgers 200/404/deny; webhook intake accepted, duplicate
  delivery counted, worker pass → failed with attempts ≥ 2, manual
  retry → failed with attempts ≥ 2, inbox attempts 2; monitoring 4
  rules quiet when healthy, `failed_webhooks` firing after the failed
  event, acknowledge 200 + surfaces on the alert; CS fills 404
  unknown + customer denied; OpenAPI v1.15.0-sandbox with the 5 new
  paths). One real bug found and fixed by the smoke: duplicate role
  creation returned 500 on PostgreSQL (raw 23505 from the `roles`
  INSERT); the store now maps it to `ErrRoleExists` (409), regression
  covered in `TestPostgresRoleStore`.
- Locale matrix re-run (same V17 script, Chrome path updated to the
  persistent `~/workspace/tools/chrome-headless-shell-linux64/`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  595/595 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
  Note: the run was interrupted by a VM/runtime restart at 757/1,179
  cells (API + Vite died with it); both servers were restarted
  unchanged and the matrix resumed from its checkpoint
  (`--resume`, 757 done, 422 to run) to the same 1,179/1,179 result.
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v22-screenshots/` (all 1440×900):
  standard 4 views plus every page changed/wired in V22 (admin roles
  create/edit/delete/assign, admin staff assignment, admin
  user-detail ledger, coverage monitoring alerts, coverage webhooks
  attempts, CS user ledger, CS order investigation, CS withdrawal
  Copy-TxID). The first two pure-tab admin shots initially showed
  the top of the long console page (content below the fold); they
  were re-taken scrolled to the tab nav (`reshoot.js`).

### Screenshots — V22

Real app (Go API :8080 PG-backed + Vite :5173), Chrome Headless
Shell 161.0.8207.0, 1440×900, in
`~/workspace/your_files/velix-v22-screenshots/`:

- Public (no session): home en + fa (RTL).
- Trader (customer session): spot.
- Admin (staff session): console, roles (create-role form + permission
  vocabulary + built-in roles), staff accounts (assignment form),
  users (user detail), user-detail ledger (View-ledger /
  View-transfers, Ledger entries table), coverage monitoring (4 alert
  rules, `failed_webhooks` firing + Acknowledge), coverage webhooks
  (Attempts column, real attempt count 28 on the smoke event).
- Support (analyst session): console, customer overview, user ledger
  (View-ledger, redacted), order investigation (honest 404 state —
  no filled orders exist in this sandbox DB), withdrawal
  investigation (Copy TxID button, masked `chain_tx_hash`).

### Failed / unrun (honest) — V22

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
  fills) and the live smoke covers the 404/deny paths. The CS
  withdrawal Copy-TxID screenshot uses one direct-PG fixture row
  (`wd_v22_demo`, demo DB only, not in the commit).
- The admin/CS user-ledger screenshots show empty journals/transfers:
  the demo customer has no ledger activity in this sandbox (no
  funding path for real accounts); the endpoints and wiring are
  proven by `TestAdminV22UserLedger` (Go, real ledger Transfer) and
  the live smoke's 200/404/deny checks.
- The matrix's invalid-locale probes show `/api/v1/public/home?locale=zh`
  and `?locale=en-US` returning 500 `internal` instead of 400
  `invalid_locale` (only `xx` gets the clean 400) — pre-existing
  locale-validation wart in the public home handler, not touched by
  V22, recorded here, not fixed.
- The CS investigation tabs keep the previous tab's KV rows on a
  failed lookup (e.g. the order 404 shot still shows the user tab's
  rows below the error) — pre-existing stale-state wart in
  `SupportPanel.investigate()`, not touched by V22, recorded here.
- The smoke's webhook worker timing: the async custody worker ticks
  every 30s and its first canonical-fetch pass is slow (DNS timeout
  to the dummy Custodium base URL), so the smoke polls up to 120s
  for the failed-event flip and asserts the retry result (attempts
  floor) rather than an exact count — failed events are re-attempted
  on every worker tick, so attempts only grows (the webhooks
  screenshot shows attempts 28 on the single smoke event).
- Staff login is rate-limited to 10 attempts per 15 min per
  (IP+email); the smoke creates a fresh analyst account per run for
  the allow/deny proof, and the ops/finance accounts are created
  once per fresh DB.

## V23 — Polish and hardening (2026-12-09, branch `v23-polish-hardening`, not pushed)

Fixes the known defects and small gaps left by V20–V22, in priority
order. No change to the 4 partial / 10 blocked external-evidence
pages; spec fidelity stays match 117 / partial 4 / blocked 10.
No new migration. OpenAPI v1.16.0-sandbox, 279 paths.

Delivered (all real stores, real validation, permissions/step-up/audit
where the existing patterns require them; sandbox-safe only):

- **Item 1 — invalid-locale 500s: investigated, not reproduced.**
  Live probes against the in-memory API and against the PostgreSQL
  16-backed API (fresh migrated DB, plus a seeded published
  announcement and KB article) all return the correct results:
  `?locale=xx` → 400 `invalid_locale` on all six locale-aware
  endpoints (home, faq, announcements, help, announcement-detail,
  help-article); `?locale=zh` → 200 with `locale_fallback_en:true`;
  `?locale=en-US` → 200 with `locale_fallback_en:false`. The V22
  matrix record (`~/workspace/velix-v22-scratch/matrix-results.json`)
  confirms the 500s happened there (`home?locale=zh` and
  `home?locale=en-US` → 500 `internal`), while the same run's
  `zh-CN` registry-id cells passed the same handler with the same
  normalized locale — so the most likely cause is a transient
  PostgreSQL connectivity failure in the V22 restart window (the
  V22 restarted API's log was not preserved). Hardening applied: the
  existing Go test `TestPublicLocaleValidation` was extended so
  alias probes (`zh`, `en-US`) run on all six locale-aware
  endpoints, not just home. No handler code changed: no root cause
  was reproduced, so no fix was invented.
- **Item 2 — CS stale investigation state: fixed** in
  `web/shared/SupportPanel.vue`: `investigate()`,
  `investigateDeposit()`, and `lookup()` now clear their detail rows
  on failure (`invRows`, `orderFills`, `csLedger`, `depositRows`,
  `lookupRows`/`lookupResult`), and a new `watch(tab, …)` clears all
  investigation state on tab switch. Proven by the V23 screenshot:
  a successful customer lookup followed by a failed order lookup
  shows `order not found (not_found)` + "No results" and no rows
  from the earlier lookup.
- **Item 3 — register / staff-provision body `locale`: fixed.**
  New shared helper `requireBodyLocale` in
  `internal/platform/web/locale.go` validates body locales with the
  same rules as `?locale=` (aliases normalised, unknown → 400
  `invalid_locale`); wired into `handleRegister` and
  `handleProvisionStaff` in `internal/platform/web/auth_handlers.go`.
  Covered by `TestPublicLocaleValidation` (register) and the live
  smoke (provision `xx` → 400, provision `zh` → 201 with locale
  `zh-CN`).
- **Item 4 — API-key active count ignores expiry: fixed.**
  `handleSecurity` in `internal/platform/web/account_handlers.go`
  now counts only keys with `RevokedAt == nil` AND (`ExpiresAt ==
  nil` or in the future). It now uses the account service clock
  (`s.account.Now()`) instead of `time.Now()` so expiry counting
  matches key creation/authentication and is testable. Covered by
  `TestSecurityExpiredKeysNotActive` and the live smoke (one
  never-expiring key + one key expiring in 1s → active count drops
  from 2 to 1 after the expiry passes).
- **Item 5 — OpenAPI as JSON: done.** New `gopkg.in/yaml.v3
  v3.0.1` (checksum pinned in `go.sum`, covered by govulncheck),
  new `api/openapi_json.go` (`SpecJSONBytes`, parsed once from the
  embedded YAML, so JSON and YAML cannot drift), new `GET
  /api/openapi.json` handler in `internal/platform/web/server.go`;
  `/openapi.yaml` still served. **Real spec bug found by this
  work:** `api/openapi.yaml` had four pre-existing duplicate path
  keys (PyYAML had silently overwritten them):
  `/staff/v1/admin/staff` (POST vs GET),
  `/api/v1/wallet/address-book/{id}` (PATCH vs DELETE),
  `/staff/v1/admin/markets` (POST vs GET),
  `/staff/v1/admin/users` (two GETs with different summaries) —
  all merged into single entries. OpenAPI is now
  **v1.16.0-sandbox, 279 paths** (verified by parsing the YAML:
  279 paths). Covered by `TestOpenAPIJSONMatchesYAML` and the live
  smoke (openapi.json 279 paths, v1.16.0-sandbox).
- **Item 6 — CS redaction consistency: fixed.** New
  `redactCSSubscription` / `redactCSDCAPlan` in
  `internal/platform/web/strategy_handlers.go`: the CS per-record
  endpoints (`GET /staff/v1/cs/strategy/subscriptions/{id}`, `GET
  /staff/v1/cs/strategy/dca-plans/{id}`) now return states/config
  only — no follower/account/owner UIDs, no allocation/cap/amount
  figures — matching the already-redacted CS overview
  (`handleCSStrategyRead`). Covered by
  `TestCSStrategyPerRecordRedaction` and the live smoke (unknown
  ids → 404, anonymous → 401).
- **Item 7 — trader-shell authed header: fixed** in
  `web/shared/AppShell.vue`: on mount (plus `hashchange`/`focus`)
  it calls `GET /api/v1/auth/me`; when signed in it shows the
  user's email (or UID) linking to `#dashboard` plus a Sign out
  button (`POST /api/v1/auth/logout`); when anonymous it shows the
  old Sign in / Sign up links. Same conditional treatment in the
  mobile menu. Proven by the V23 screenshots: signed-in home shows
  the customer email + "Sign out", anonymous home still shows
  "Sign in".
- **Item 8 — frontend tests: done, via Node's built-in runner,
  not Vitest.** `npm install vitest` fails repeatedly in this
  environment with `Cannot read properties of null (reading
  'edgesOut')`, even in a fresh scratch project — npm itself is
  broken for installing new packages here. Fallback used: Node 24's
  native test runner with TypeScript type stripping. New
  `web/tests/` with 3 files, 11 tests, all passing via new `npm
  test` script (`node --test tests/*.test.ts`): `locale.test.ts`
  (registry of exactly 9 locales, fa/ar RTL, alias parity with
  backend `i18n.Lookup`, unknown → en), `i18n.test.ts` (identical
  key sets across all 9 locales, all values non-empty strings, en
  key count asserted at 595), `nav.test.ts` (every NAV_MENU /
  NAV_PRIMARY / PRODUCT_SHORTCUTS / FOOTER_GROUPS / HERO_CTAS link
  resolves to a real shell section, never `#`; every link/group key
  exists in all 9 locales; no duplicate route+key within a group).
  Frontend `lookupLocale` in `web/shared/i18n/registry.ts` was also
  extended with the backend alias table (zh/zh-cn/zh-hans → zh-CN;
  fa-ir, ar-eg, ar-sa, en-us, en-gb, tr-tr, ru-ru, de-de, vi-vn,
  ja-jp → base language; case-insensitive) so the shell now matches
  the backend instead of falling back to English for aliases. No
  coverage beyond what the tests run is claimed.
- **Item 9 — PostgreSQL 17 check: SUCCEEDED.** Ubuntu 24.04 ships
  only PostgreSQL 16, so the PGDG apt repository was added
  (`/usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y`,
  exit 0) and PostgreSQL **17.12** installed. Cluster 17/main runs
  on port **5433** (cluster 16/main on 5432). Fresh migrate on PG17:
  **26/26 applied**, then "no pending migrations". Full Go test
  suite against PG17: **184/184 PASS, 0 FAIL**.

Verified (exact):
- `gofmt -l cmd internal api sdk` clean; `go vet ./...` pass.
- `go test -count=1 ./...` pass without PG (**178 PASS + 7 SKIP**,
  V22 was 172+7; +5: 4 in
  `internal/platform/web/v23_polish_test.go` — body-locale
  validation, security expired-keys, OpenAPI JSON handler, CS
  strategy redaction — plus 1 in `api/openapi_json_test.go`
  asserting the JSON spec matches the YAML: same version, same
  path set) and with live PostgreSQL 16 (`VELIX_TEST_DATABASE_URL`,
  DB `velix_test` recreated fresh) **184/184 PASS, 0 FAIL** and
  with live PostgreSQL 17 (cluster 17/main, port 5433, DB
  `velix_test` recreated fresh) **184/184 PASS, 0 FAIL**.
- Fresh migrate twice: PG16 `velix_v23_fresh` 26/26 then "no pending
  migrations"; PG17 `velix_v23_fresh` 26/26 then "no pending
  migrations".
- `govulncheck ./...`: No vulnerabilities found (covers the new
  yaml.v3 dependency).
- `npm run build` pass (9.28s; chunk-size warning is pre-existing).
  `npm test`: **11/11 pass**.
- API smoke (built API, PG16-backed `velix_test`,
  `VELIX_STRATEGIES=1`, `VELIX_MFA_KEY` set from the V22 key file):
  `/healthz` ok; `/readyz` `trade_ready:false`, gates blocked,
  `no_go`; live 42-check endpoint smoke
  (`~/workspace/velix-v23-scratch/smoke.js`) **42/42 PASS**
  (healthz/readyz, all invalid-locale probes incl. aliases on all
  six locale-aware endpoints, register locale validation, customer
  login/step-up, API-key expiry creation and counting, openapi.json
  279 paths v1.16.0-sandbox, openapi.yaml still 200, coverage
  unchanged, owner login+MFA enrol, provision locale `xx` → 400 /
  `zh` → 201 with `zh-CN`, CS login+MFA enrol, CS subscription/DCA
  unknown → 404, CS subscription anonymous → 401). The first smoke
  run was 36/42: the 6 staff failures were because the API had been
  started without `VELIX_MFA_KEY`, so `POST
  /staff/v1/auth/mfa/enrol` returned `mfa_unavailable` and staff
  login could not complete MFA enrolment — an environment mistake,
  not a code defect; restarted with the key, 42/42.
- Locale matrix re-run (same V17 script, V23 copy in
  `~/workspace/velix-v23-scratch/locale-matrix.py`):
  **1,179/1,179, 131/131 every locale, 0 failures**; key parity
  595/595 (the script's log line still prints the stale hardcoded
  "452 keys" label — the assertion itself compares the real sets).
- Screenshots via vanilla Chrome Headless Shell 161.0.8207.0 in
  `~/workspace/your_files/velix-v23-screenshots/` (all 1440×900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus every
  changed behaviour: home signed-in (customer email + "Sign out"
  in the header), trader spot, trader API keys (Expires column, the
  never-expiring key `active`), trader security, admin console,
  support console, CS investigation failure (successful customer
  lookup, then failed order lookup `ord_missing_v23` → `order not
  found (not_found)` + "No results", no stale rows). One shoot
  quirk, fixed in the script: Vite binds `[::1]:5173` by default,
  so the first run served `localhost` and the session cookies
  (domain `127.0.0.1`) did not apply — the signed-in shots showed
  the anonymous header; re-ran Vite with `--host 127.0.0.1` and
  the signed-in shots now show the real session.

### Screenshots — V23

Real app (Go API :8080 PG16-backed + Vite :5173 on 127.0.0.1),
Chrome Headless Shell 161.0.8207.0, 1440×900, in
`~/workspace/your_files/velix-v23-screenshots/`:

- Public (no session): home en + fa (RTL), markets, FAQ.
- Trader (customer session): home signed-in (email + Sign out),
  spot, API keys (Expires column), security.
- Admin (owner session): console.
- Support (CS session): console, investigation failure (order not
  found, "No results", no stale rows from the earlier customer
  lookup).

### Failed / unrun (honest) — V23

- Item 1 was investigated, not reproduced: no handler code changed,
  because no root cause was reproduced — the 500s are most likely a
  transient PostgreSQL connectivity failure in the V22 restart
  window. Locked in by the extended regression test (alias probes
  on all six locale-aware endpoints) + live probes on PG16/PG17
  with seeded data. If the 500s recur, the next step is to capture
  the API log at the moment of the failure.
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

## V24 — Developer experience + repo hygiene (2026-12-17, branch `v24-devx-hygiene`, not pushed)

Base: main `e4e0cde` (merge PR #14, V23), verified fresh via the
GitHub connector before basing; main had not moved since 9 Dec 2026.
Spec fidelity unchanged: match 117 / partial 4 / blocked 10 — the 14
remaining pages are all external-evidence blockers and were not
touched. No new migration, no OpenAPI change (v1.16.0-sandbox, 279
paths).

### What changed

1. **DCA live-market picker.** The DCA create form in
   `StrategyPanel.vue` is now a dedicated form whose market select is
   fed by `GET /api/v1/public/markets`; only `enabled_sandbox`
   markets are selectable, disabled/halted markets are listed with
   their status and disabled (pure logic in `web/shared/markets.ts`).
   The generic ActionPanel DCA create/preview actions use the same
   picker instead of the hardcoded ETH/SOL select. The backend now
   enforces the same rule: `CreateDCAPlan` rejects a
   disabled/halted market with `ErrValidation` ("market disabled"),
   covered by `TestDCAPlanDisabledMarketRejected`. 6 new i18n keys
   (601/locale, English in all locales, flagged
   `V24_FALLBACK_EN_KEYS`, unreviewed).
2. **Repo policy files.** `SECURITY.md` (sandbox/testnet only, not
   production-ready, no real funds, reporting route, no dedicated
   security contact yet — stated honestly), `CONTRIBUTING.md`
   (binding boundaries, one-commit-per-phase, build/test commands),
   `.github/ISSUE_TEMPLATE/bug_report.md`,
   `.github/ISSUE_TEMPLATE/feature_request.md`,
   `.github/pull_request_template.md`. No `LICENSE` — that needs
   the owner's choice and remains open; `CONTRIBUTING.md` says so.
   The templates are not under `.github/workflows/` (that path is
   refused by the GitHub App with 403); whether the App accepts
   `.github/ISSUE_TEMPLATE/` + `pull_request_template.md` on push is
   a push-time check, not yet proven.
3. **Frontend test expansion.** Node built-in runner suite grew
   11 → 22 tests: `web/tests/markets.test.ts` (picker selectability,
   disabled/halted labelling, default symbol, favorites-first sort)
   and `web/tests/labels.test.ts` (announcement category labels in
   every locale, unknown/missing fallbacks; logic extracted to
   `web/shared/labels.ts`). Only the pure logic is claimed; Vue
   rendering is verified by build + screenshots.
4. **Fresh-clone proof.** See below.
5. **Matching-engine load benchmark (sandbox only).** New
   `internal/trading/bench_test.go`:
   `BenchmarkPlaceOrderResting` (non-crossing limit sells, book
   grows) and `BenchmarkPlaceOrderCrossing` (resting ask + crossing
   bid per iteration; per-op figures cover the crossing bid).
   In-memory stores, full PlaceOrder path (validation, matching,
   holds, two-leg ledger settlement), 10 lots/order at 3000.00
   USDT. **These are sandbox numbers, not production performance:**
   no PostgreSQL, no network/HTTP, single process, and every
   placement marshals the full engine state snapshot
   (`SaveState`), so cost grows with total order/trade history —
   that full-state snapshot is the measured bottleneck, not the
   matching algorithm. Machine: AMD EPYC 9D25 (4 vCPU visible to
   the test binary), 8 GiB RAM, Go 1.27.4, `-benchtime 2000x`,
   3 runs, medians reported; nothing else heavy ran concurrently.
   - Resting: median 21.01 ms/op, 47.6 orders/sec, p50 13.97 ms,
     p95 60.57 ms, p99 73.25 ms
     (runs: 22.23/18.30/21.01 ms/op).
   - Crossing: median 127.08 ms/op, 7.87 crossing bids/sec,
     p50 70.11 ms, p95 159.70 ms, p99 192.50 ms
     (runs: 99.97/127.08/137.40 ms/op).
   Reproduce: `go test ./internal/trading/ -run '^$' -bench
   BenchmarkPlaceOrder -benchtime 2000x` (takes ~4–5 min per run
   at this size precisely because of the superlinear snapshot
   cost).

### Verification (exact)

- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./... -count=1` without PG: **178 PASS + 7 SKIP**.
  With live PostgreSQL 16.16 (`velix_test`, migrated):
  **185/185 PASS, 0 FAIL, 0 SKIP** (184 + the new
  `TestDCAPlanDisabledMarketRejected`). Note: the first PG run
  against a freshly created, unmigrated `velix_test` failed
  `TestPostgresAccountStore` (`relation "api_keys" does not
  exist`) — the PG tests require a migrated database; after
  `cmd/migrate`, 185/185. `CONTRIBUTING.md` now orders the
  commands accordingly.
- Fresh migrate twice on `velix_v24_fresh` (PG16): **26/26
  applied**, then "no pending migrations".
- `govulncheck ./...`: No vulnerabilities found.
- `npm run build` pass (chunk-size warning pre-existing; one TS
  error in the new form — `noUncheckedIndexedAccess` on the i18n
  lookup — fixed before the passing build). `npm test`:
  **22/22 pass**.
- API smoke (built API, PG16-backed, `VELIX_STRATEGIES=1`,
  `VELIX_SANDBOX_MARKETS=ETHUSDT`, `VELIX_MFA_KEY` set;
  `~/workspace/velix-v24-scratch/smoke.js`): **17/17 PASS** —
  healthz, readyz `trade_ready:false`, coverage unchanged
  (trader 38/1/1, admin 34/1/0, public 35/5/0), markets picker
  data (ETHUSDT `enabled_sandbox`, SOLUSDT `disabled`), customer
  register/login, maker-checker funding (finance operator
  proposes, finance approver approves — no sandbox credit
  endpoint exists), DCA create on ETHUSDT 201, DCA create on
  SOLUSDT rejected 400 "market disabled", plan listed,
  OpenAPI v1.16.0 / 279 paths.
- Locale matrix re-run (V23 script copy in
  `~/workspace/velix-v24-scratch/locale-matrix.py`, 6 browsers):
  **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (the script's log line still
  prints the stale hardcoded "452 keys" label — the assertion
  compares the real sets).
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v24-screenshots/` (1440×900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus the
  DCA create form with the market picker (ETH/USDT selected; DOM
  assertion in the shoot script: SOL/USDT option present,
  labelled "SOL/USDT (disabled)", disabled) and the strategies
  tab. No pack preview images used.

### Fresh-clone proof

Cloned branch `v24-devx-hygiene` into `/tmp/velix-v24-clone` and
ran the `CONTRIBUTING.md` commands exactly as written:
`gofmt -l .` clean, `go vet ./...` pass, `go test ./...`
**178 PASS + 7 SKIP** without PG; fresh database
`velix_v24_clone` migrated **26/26** then "no pending
migrations"; `go test ./...` with
`VELIX_TEST_DATABASE_URL` on that database **185/185 PASS**;
API built from the clone and run on `127.0.0.1:18080`
(in-memory sandbox): `/healthz` ok, `/readyz` gates blocked /
`no_go`; `cd web && npm ci && npm test && npm run build`:
install clean, **22/22 tests**, build pass. One doc step was
fixed by this proof: the PostgreSQL tests require a migrated
database, so `CONTRIBUTING.md` now runs `cmd/migrate` before the
PG test command (the first V24 PG run against an unmigrated
database failed `TestPostgresAccountStore` for exactly that
reason). No other quickstart step needed changes.

### Failed / unrun (honest) — V24

- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
  Push-time check still owed: whether the GitHub App accepts
  `.github/ISSUE_TEMPLATE/` and `.github/pull_request_template.md`
  (different path from `workflows/`, unproven).
- No `LICENSE` added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V24 (cluster gone after VM rebuild;
  PG16 verified here, PG17 was verified in V23 at 184/184).
- Native-speaker review not done; 601 keys/locale, the 6 new V24
  keys are English in all locales pending review.
- Benchmark numbers are sandbox-only (see caveats above) and slow
  in absolute terms; no production performance claim is made.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front. It
does contain `.github/ISSUE_TEMPLATE/` + `pull_request_template.md`;
verify the PR file list matches the intended delta exactly after
push. Not pushed; push/merge awaits user approval (one commit,
push, merge).

## V25 — Matching-engine persistence (2026-12-17, branch `v25-engine-persistence`, not pushed)

Base main `8571f19` (PR #15 merge), verified fresh via connector
before basing. Goal: replace per-placement full-state snapshot
persistence (the V24-measured bottleneck) with incremental
persistence, prove correctness, re-benchmark honestly. Design and
crash-recovery semantics: `docs/engine-persistence.md`.

### Design (as implemented)

The command journal was already durable: every mutating operation
appends its `Command` (`AppendCommand`, epoch-fenced) before
applying it, and recovery (`ensureLoaded`) loads the latest
snapshot then replays journal commands after the snapshot seq,
settling fills/releases idempotently. The per-placement full
snapshot was redundant compaction at O(total history) per order.

V25: `SaveState` is a checkpoint. Epoch fencing and seq-regression
checks run on every call; a full snapshot is marshalled/written
only at compaction points (no snapshot yet, or >= 256 seqs past the
last one). Memory store: O(1) bookkeeping between compactions, no
marshal. PostgreSQL store: read-model rows (`orders`, `trades`,
`market_data_events` — write-only, nothing reads them back in Go)
upserted only when their payload changed since the last save in
this process (payload-hash diff; events by append index); snapshot
row follows the same compaction rule. Diff caches are empty after
a restart, so the first save re-upserts all rows once. No schema
change, no new migration (26), no OpenAPI change (v1.16.0-sandbox,
279 paths), no new i18n keys (601/locale). Public API, order
semantics, errors and audit records unchanged.

Explorer URL template (V21 flag): `VELIX_EXPLORER_URL` now also
accepts a `{tx}` template form (e.g.
`https://explorer.example/tx/{tx}`), validated at config load
(other placeholders refused); base form keeps working; frontend
link building extracted to `web/shared/explorer.ts`. Empty config
still means no link; no URL is ever guessed.

### Correctness proof (new tests)

- `TestV25RestartRecoveryEquivalence`: resting + partial crossing
  fill + cancel + halt/resume, then two restarts on the same store;
  recovered state marshals byte-identically both times, balances
  unchanged, trial balance/reconciliation clean.
- `TestV25SnapshotCompactionLag`: 300 placements; snapshot seq lags
  state seq (bounded by 256), recovery identical; stale-epoch
  checkpoint refused even when no compaction is due.
- `TestV25CrashAfterAppendRecovery`: a place command appended to
  the journal with no apply/save (crash window) is replayed on
  recovery exactly once, hold placed, books balanced.
- `TestV25CorruptionRejected`: journal seq-gap append refused;
  tampered snapshot fails checksum and recovery refuses it.
- `TestExplorerURLForms` (config) + `web/tests/explorer.test.ts`
  (base/template/empty link building).

### Benchmark before vs after (sandbox numbers only)

Same harness (`internal/trading/bench_test.go`), same parameters
(`-benchtime 2000x`, 3 runs, medians), same machine class (AMD
EPYC 9D25, 4 vCPU visible, Go 1.27.4). Caveats unchanged: in-memory
stores, no PostgreSQL/network/HTTP, single process, sandbox
balances. V25 runs had background load from other work on the cell
(load average ~2.3), so absolute numbers are if anything
pessimistic; variance across the 3 runs was higher than V24.

| Path | V24 median | V25 median | Change |
|---|---|---|---|
| Resting | 21.01 ms/op, 47.6 orders/sec, p50 13.97 ms, p95 60.57 ms, p99 73.25 ms | 1.21 ms/op, 826 orders/sec, p50 0.83 ms, p95 3.00 ms, p99 9.13 ms | ~17x |
| Crossing | 127.08 ms/op, 7.87 bids/sec, p50 70.11 ms, p95 159.70 ms, p99 192.50 ms | 10.96 ms/op, 91 bids/sec, p50 5.21 ms, p95 14.67 ms, p99 47.66 ms | ~12x |

Raw V25 runs — resting ms/op 1.21 / 2.02 / 1.15, orders/sec
826 / 494 / 869; crossing ms/op 9.36 / 10.96 / 19.80, bids/sec
107 / 91 / 51. Remaining measured costs, recorded honestly: the
ledger memory store clones its full state per transaction
(O(history) map copies per hold/settle), the book is derived by
scanning/sorting resting orders per match step, and
expiry/trigger processing scans all orders per placement. Those
are separate from persistence and were not addressed here. No
production performance claim.

### Verification (exact)

- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./... -count=1` without PG: **183 PASS + 7 SKIP**
  (V24: 178+7; +5: 4 persistence, 1 explorer config). First run
  hit `no space left on device` from the 512 MiB `/tmp` tmpfs
  (91% full, other projects); re-run with `GOTMPDIR` on disk.
- Fresh migrate twice on `velix_v25_fresh` (PG16): **26/26
  applied**, then "no pending migrations".
- `go test ./...` with live PostgreSQL 16 on that database:
  **190/190 PASS, 0 FAIL, 0 SKIP** (V24: 185/185).
- `govulncheck ./...`: **6 standard-library vulnerabilities, fixed
  in Go 1.27.5** (toolchain here is 1.27.4; e.g. GO-2026-7052,
  GO-2026-7051, traces in pre-existing `net/http` callers); no
  vulnerabilities in imported packages/modules. Pre-existing, not
  introduced by V25; V24's clean result predates these advisories.
- `npm run build` pass (chunk-size warning pre-existing);
  `npm test` **25/25** (22 + 3 explorer).
- API smoke (PG-backed `velix_v25_smoke`, strategies on,
  `VELIX_SANDBOX_MARKETS=ETHUSDT`, `VELIX_EXPLORER_URL` template
  form — accepted at load): phase 1 **14/14** (healthz, readyz
  `trade_ready:false`, coverage unchanged trader 38/1/1 admin
  34/1/0 public 35/5/0, register/login, maker-checker funding
  ETH+USDT, resting sell, second sell, crossing buy filled 400
  lots, cancel, open-order record); API restarted; phase 2 **5/5**
  (login, open order survives identical id/status/filled lots,
  canceled stays canceled, depth shows the resting sell).
- Locale matrix: re-run (V24 script copy in `~/workspace/velix-v25-scratch/locale-matrix.py`, 6 browsers, ~21 min under background cell load): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (script log still prints the stale hardcoded "452 keys" label — the assertion compares the real sets); invalid-locale probes 400, aliases normalise
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v25-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in). No
  pack preview images used.

### Failed / unrun (honest) — V25

- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- govulncheck stdlib findings above stand until the toolchain
  moves to Go 1.27.5+; not fixed here (benchmark comparability and
  scope).
- No `LICENSE` added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V25 (PG16 verified here; PG17 was
  verified in V23 at 184/184).
- Native-speaker review not done; 601 keys/locale unchanged.
- Benchmark numbers are sandbox-only (caveats above), measured
  under background cell load; no production performance claim.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front.
Snapshot push must carry the delta only; verify the PR file list
matches the intended delta exactly. Not pushed; push/merge awaits
user approval (one commit, push, merge).

## V26 — Engine hot-path round 2 + toolchain bump (2026-12-17, branch `v26-engine-hotpath`, not pushed)

Base main `5afa8e4` (PR #16 merge), verified fresh via connector
before basing. Goal: fix the remaining V25-recorded hot-path costs
in measured order and move the toolchain to Go 1.27.5+. Profile,
fixes and benchmark: `docs/engine-hotpath.md`.

### Profile (before changes)

Crossing benchmark with CPU profile (`-benchtime 2000x`, Go 1.27.4,
AMD EPYC 9D25, 4 vCPU visible, 8 GiB): 9.29 ms/op, 107.6
orders/sec, p50 5.06 ms, p95 13.68 ms, p99 21.52 ms (single run,
profiler attached). Cumulative CPU: `ledger.(*memState).clone`
54.4%, SaveState compaction marshal 3.5%, `engineState.resting`
scan+sort 2.4%, `processTriggers` full scan 2.1%,
`processExpiries` full scan 1.8%; most of the remainder was GC /
allocation fallout of the clone. Same-toolchain (Go 1.27.5)
pre-change baseline, 3 runs medians: resting 1.98 ms/op /
504.8 orders/sec, crossing 9.27 ms/op / 107.9 orders/sec.

### Fixes (as implemented)

- Ledger memory store: undo-log transactions (in-place apply under
  the store mutex, reverse-order rollback on error/panic) replace
  clone-per-transaction; `holdByJournal`/`adjByKey` indexes replace
  scans. PostgreSQL path unchanged.
- Engine derived indexes (never serialised, rebuilt after snapshot
  load): resting book per side in price-time order, pending-trigger
  list, expiry heap. Matching best-maker O(1); expiry pops only due
  entries (processed in placement order, as before); triggers scan
  pending only; sibling/cancel-all/OCO scans touch active orders
  only; settlement journal-id assigned by recorded trade index.
- Toolchain Go 1.27.5 in `go.mod` + CONTRIBUTING (installed from
  go.dev, SHA-256 verified against the release index).
- No migration (26), no OpenAPI change (v1.16.0-sandbox, 279
  paths), no new i18n keys (601/locale), fidelity unchanged
  117/4/10. Public API and order semantics unchanged.

### Correctness proof (new tests)

- `TestMemoryTxRollback`: failed and panicking transactions leave
  balances, journals, idempotency, holds, adjustments, outbox,
  inbox, sequence and both derived indexes exactly as before.
- `TestPriceTimePriorityAcrossLevels`: best price first, same-price
  FIFO, partial fill across levels, depth after.
- `TestIcebergRefreshRequeuesBehindSamePrice`: refreshed iceberg
  slice queues behind the same-price normal order.
- `TestExpiryDueQueueOnlyDueOrders`: only due resting+pending
  orders expire; filled order with expiry stays filled (stale heap
  entry skipped); later expiry expires on a later command.
- `TestTriggerPendingIndexOrder`: stop orders trigger in order as
  the local last trade crosses each trigger; untriggered stays
  pending.
- Existing V25 persistence/recovery tests stay green unweakened.
  One real bug was caught by `TestCrashAfterCommandAppendRecovery`
  during implementation (`unmarshalState` inherited
  `indexed=true`, snapshot orders unindexed) and fixed.

### Benchmark (same harness/parameters, medians, sandbox only)

| Path | V25 median | V26 median | Change |
|---|---|---|---|
| Resting | 1.21 ms/op, 826/sec, p50 0.83, p95 3.00, p99 9.13 ms | **0.076 ms/op, 13,233/sec, p50 0.021, p95 0.043, p99 0.148 ms** | ~16x |
| Crossing | 10.96 ms/op, 91/sec, p50 5.21, p95 14.67, p99 47.66 ms | **0.41 ms/op, 2,438/sec, p50 0.059, p95 0.132, p99 0.298 ms** | ~27x |

Raw V26 runs: resting ms/op 0.080/0.076/0.070; crossing
0.394/0.410/0.463. After-profile at `-benchtime 20000x`:
snapshot compaction marshal dominates mean latency at large
history (SaveState 67% cumulative, marshal 58%; p50 stays
~0.07 ms, mean is compaction spikes) — next lever, not addressed
here. No production performance claim.

### Verification (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **188 PASS + 7 SKIP** (V25: 183+7;
  +5 new tests). With live PostgreSQL 16.16 (migrated
  `velix_test`): **195/195 PASS, 0 FAIL, 0 SKIP**.
- Fresh migrate twice on `velix_v26_fresh` (PG16): **26/26
  applied**, then "no pending migrations".
- `govulncheck ./...` (Go 1.27.5): **No vulnerabilities found**
  (V25's 6 stdlib findings fixed by the toolchain bump; none were
  in imported modules).
- `npm run build` pass (chunk-size warning pre-existing);
  `npm test` **25/25**.
- API smoke (PG-backed `velix_v26_smoke`, strategies on,
  `VELIX_SANDBOX_MARKETS=ETHUSDT`, explorer template form): phase 1
  **14/14** (healthz, readyz `trade_ready:false`, coverage
  unchanged trader 38/1/1 admin 34/1/0 public 35/5/0,
  register/login, maker-checker funding, resting/crossing/cancel);
  API restarted; phase 2 **5/5** (open order survives identical,
  canceled stays canceled, depth correct).
- Locale matrix: re-run (6 browsers; a cell restart killed PostgreSQL mid-run — 94 public cells returned HTTP 500 with the database down, the cluster was recreated/re-migrated and exactly those cells re-run): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (script log still prints the stale hardcoded "452 keys" label — the assertion compares the real sets); invalid-locale probes 400, aliases normalise (`zh` 200 fallback true, `en-US` 200 fallback false).
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v26-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in). No
  pack preview images used.

### Failed / unrun (honest) — V26

- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No `LICENSE` added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V26 (PG16 verified here; PG17 was
  verified in V23 at 184/184).
- Native-speaker review not done; 601 keys/locale unchanged.
- Benchmark numbers are sandbox-only; snapshot compaction marshal
  at large history remains the next measured lever.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front.
Snapshot push must carry the delta only; verify the PR file list
matches the intended delta exactly. Not pushed; push/merge awaits
user approval (one commit, push, merge).

## V27 — Snapshot compaction cost (2026-12-17, branch `v27-snapshot-compaction`, not pushed)

Base main `4c1be4b` (PR #17 merge), verified fresh via connector
before basing. Goal: remove the V26-recorded remaining cost —
full-state snapshot marshal at every compaction — without changing
recovery semantics. Measurements, design, rejected alternatives
and benchmark: `docs/engine-persistence.md` (V27 section).

### Measured first

Crossing, in-memory, AMD EPYC 9D25, Go 1.27.5: at 20,000
iterations (seq 40,000) snapshot JSON is 67.3 MB, marshal
~744 ms, checksum ~78 ms, unmarshal ~748 ms; compaction every
256 seqs put ~0.82 s on one placement (ask-side mean 3.57 ms,
p50 24 µs, p99.9 794 ms, max 1.91 s). PostgreSQL additionally
hash-diffed every order/trade per save: 3,000 crossing iterations
ask p50 18.2 ms at 1,000 → 49.6 ms at 3,000, mean 63.5 ms, max
805 ms. Struct-copy compare scan (rejected changed-detection)
cost 39–96 ms per compaction at 40,000 orders.

### Fixes (as implemented)

- Delta snapshot segments (`internal/trading/snapshot.go`, v=1):
  compaction writes only orders mutated since the previous tip
  (dirty tracking via `engineState.touch` on every mutation path,
  plus appended order-id tail safety net), appended
  trades/events/order-ids, client-index/hash for those orders, and
  the halt flag. Segments are checksum- and `prev_seq`-chain
  verified on load; unknown versions rejected.
- Rebase after 64 segments: full base replace + chain delete in
  one PostgreSQL transaction / one locked memory swap — a crash
  mid-compaction cannot tear base and chain; an unknown-outcome
  delta insert is accepted on retry only if byte-identical.
- Migration `0027_v27_snapshot_deltas.sql`:
  `engine_snapshot_deltas` + demo-schema twin (demo engine via
  `search_path=demo,public` cannot write public rows). Migrations
  now 27.
- PostgreSQL read-model upserts dirty-driven once the snapshot
  cache is primed by `LoadSnapshot`; unprimed saves keep the V25
  hash-diff + full-base fallback once. Cache is epoch-bound: a
  different writer must reload or rebase before delta writes.
- Compatibility: V26-format base (no deltas) loads unchanged; first
  V27 compaction appends a delta on it. Replay bound unchanged
  (tip lags state by at most 255 commands); replay idempotent;
  stale-epoch checkpoints refused even when nothing writes.
- No OpenAPI change (v1.16.0-sandbox, 279 paths), no new i18n keys
  (601/locale), fidelity unchanged 117/4/10. Public API and order
  semantics unchanged.

### Correctness proof (new tests)

- `TestV27DeltaReconstructionEqualsFull`: resting/cross/cancel,
  iceberg refresh, OCO sibling cancel, stop trigger, trailing
  pending, rejected post-only, expiry, halt/resume, cancel-all,
  then >900 fills to a compaction tip — base+chain reconstruction
  byte-identical to the full live state, last delta < 1/3 of full
  state bytes, restart recovery identical, books balanced.
- `TestV27OldFormatBaseStillLoads`: hand-built V26-format base +
  journal loads, recovers, and takes V27 deltas on top.
- `TestV27TornOrCorruptDeltaRejected`: tampered payload, torn
  (truncated) payload, `prev_seq` chain gap with valid checksum,
  and unknown version with valid checksum are all rejected;
  intact chain recovers.
- `TestV27ChainRebasesAtCap`: at the 64-segment cap the next
  compaction rebases (chain empty, base at tip, reconstruction
  identical).
- `TestPostgresSnapshotDelta` (live PG): compaction inserts one
  delta row on base seq 0, 300 read-model order rows upserted,
  fresh-store reconstruction byte-identical, tampered segment
  rejected.
- V25 persistence + V26 hot-path tests green unweakened.

### Benchmark (same harness/parameters, sandbox only)

2000x, 3 runs, medians, same cell/day before vs after (V26
recorded medians: resting 0.076 ms/op / 13,233/sec, crossing
0.410 / 2,438; cell load varies):

| Path | Before V27 | V27 |
|---|---|---|
| Resting | 0.185 ms/op, 5,415/sec, p50 23.8 µs, p95 70.2 µs, p99 251.3 µs | **0.067 ms/op, 14,927/sec, p50 21.4 µs, p95 55.1 µs, p99 162.8 µs** |
| Crossing | 0.988 ms/op, 1,012/sec, p50 62.8 µs, p95 175.8 µs, p99 325.7 µs | **0.257 ms/op, 3,891/sec, p50 64.7 µs, p95 162.9 µs, p99 359.3 µs** |

Large history 20000x, single runs before vs after: resting
**0.847 → 0.071 ms/op** (1,180 → 14,121/sec, p50 25.5 → 23.5
µs, p99 258.5 → 210.3 µs); crossing **5.506 → 0.437 ms/op**
(182 → 2,288/sec, p50 74.1 → 71.9 µs, p99 377.7 → 480.3 µs
bid-side — compactions land on the ask side in this harness;
mean is the compaction signal). PostgreSQL 3,000 crossing
iterations: ask mean 63.5 → **3.79 ms**, bid mean 68.6 → **8.25
ms**, ask p50 49.6 → **2.23 ms**, flat from 1,000 to 3,000
iterations; 23 deltas totalled 2.32 MB jsonb. Remaining spike:
rebase full marshal once per 16,384 seqs. No production claim.

### Verification (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **192 PASS + 8 SKIP, 0 FAIL**
  (V26: 188+7; +4 delta tests, +1 gated PG delta test). With live
  PostgreSQL 16 (fresh migrated `velix_v27_fresh`): **200/200
  PASS, 0 FAIL, 0 SKIP**.
- Fresh migrate twice on `velix_v27_fresh` (PG16): **27/27
  applied** (incl. 0027), then "no pending migrations".
- `govulncheck ./...` (Go 1.27.5): **No vulnerabilities found**.
- `npm run build` pass (chunk-size warning pre-existing);
  `npm test` **25/25**.
- API smoke (PG-backed `velix_v27_smoke`, strategies on,
  `VELIX_SANDBOX_MARKETS=ETHUSDT`, explorer template form): phase 1
  **14/14** (healthz, readyz `trade_ready:false`, coverage
  unchanged trader 38/1/1 admin 34/1/0 public 35/5/0,
  register/login, maker-checker funding, resting/crossing/cancel);
  API restarted; phase 2 **5/5** (open order survives identical,
  canceled stays canceled, depth correct).
- Locale matrix: re-run (6 browsers; a cell restart at 62/1,179 cells killed PostgreSQL/API/Vite, resumed from checkpoint against the in-memory API): **1,179/1,179, 131/131 in every locale, 0 failures**; key parity 601/601 (script log still prints the stale hardcoded "452 keys" label — the assertion compares the real sets); invalid-locale probes 400, aliases normalise (`zh` 200 fallback true, `en-US` 200 fallback false)
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v27-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in,
  visually verified). No pack preview images used.

### Failed / unrun (honest) — V27

- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No `LICENSE` added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V27 (PG16 verified here; PG17 was
  verified in V23 at 184/184). A cell restart during the locale
  matrix killed the PG cluster/API/Vite; matrix resumed against
  the in-memory API (see matrix note above). PG verification above
  was completed before the restart.
- Native-speaker review not done; 601 keys/locale unchanged.
- Benchmark numbers are sandbox-only; rebase full marshal once
  per 16,384 seqs remains, recorded honestly.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front.
Snapshot push must carry the delta only; verify the PR file list
matches the intended delta exactly. Not pushed; push/merge awaits
user approval (one commit, push, merge).

## V28 — Sustained-load soak + operational growth fixes (2026-12-17, branch `v28-soak-growth`, not pushed)

Base main `7ad5f1e` (PR #18 merge), verified fresh via connector
before basing. Goal: measure sustained-load operational growth
(journal/snapshot/read-model storage, memory, latency drift,
recovery time) and fix the top measured issues. Harness, mix,
measurements, design and non-goals: `docs/engine-persistence.md`
(V28 section). Sandbox numbers only; cell under concurrent load
from other projects (load average ~1-4.5 during soaks).

### Soak measurements (baseline -> after fixes)

In-memory, 200,000 commands (500k would extrapolate to ~5.5 GB
heap plus a second state copy at recovery, beyond this 8 GiB cell
alongside other projects; volume stated honestly):

| Measure | Baseline | V28 |
|---|---|---|
| Window rate, no-rebase windows | 9,500-11,700 cmd/s | 4,126-6,782 cmd/s (higher cell load; p50 similar) |
| Window rate, rebase windows | 2,149-3,471 cmd/s, rebase every ~32.8k commands | 1,676 cmd/s in the single rebase window (~131k commands; 4x rarer) |
| p50 / p95 latency | 34-45 µs / 128-224 µs, flat | 37-58 µs / 162-232 µs, flat |
| Max single-command latency | 4.40 s at 180k (rebase) | 4.50 s at the one rebase (spike smoothed in frequency, not size) |
| Journal retained | 200,000 commands (all) | 33,086 commands (16,543/symbol, bounded by retention+tail) |
| Snapshot base+deltas | ~246 MB bases at 200k | ~162 MB bases + ~82 MB delta chains (133/symbol) |
| Heap alloc / RSS at end | 2,216 MB / 3,014 MB | 1,192 MB / 1,899 MB |
| Goroutines | 2, flat | 2, flat |
| Restart recovery (2 symbols) | 7.67 s | 6.69 s (with a 133-segment chain vs baseline's just-rebased base) |
| Invariants | PASS | PASS |

PostgreSQL (trading + ledger stores), 100,000 commands:

| Measure | Baseline | V28 |
|---|---|---|
| Rate / p50 / p95 / max | 72 cmd/s overall, windows 57-108/s, p50 ~6.5 ms, p95 50-69 ms, max 7.41 s (rebase) | 76 cmd/s overall, windows 71-91/s, p50 ~6.4 ms, p95 49-51 ms, max 201 ms (no rebase in volume) |
| engine_commands | 100,000 rows / 105.7 MB | 32,926 rows retained (bounded ~33k) / 45.2 MB table incl. dead tuples |
| snapshots + deltas | 59.1 MB bases + 10.9 MB delta table | ~0 MB bases + 390 delta rows / 32.5 MB chain |
| orders/trades/events rows | 80,000 / 30,000 / 130,000 (136.9 / 41.2 / 41.6 MB) | same counts (135.1 / 41.2 / 41.6 MB) — read models retain full record by design |
| journals/holds rows | 130,048 / 80,000 (41.4 / 25.4 MB) | same counts (41.6 / 25.6 MB) |
| Heap / RSS / goroutines | 505 MB / 672 MB at end (rebase spike), 3 flat | 198 MB / 264 MB, 3 flat |
| Restart recovery | 29.13 s | 11.37 s (195-segment chain vs just-rebased base) |
| Invariants | PASS | PASS |

### Fixes (as implemented)

- Journal pruning with 16,384-seq retention window at compaction,
  same transaction/locked swap as the covering snapshot write;
  durable `journal_floor` (migration 0028, demo twin) keeps append
  seq-continuity exact; stale writer cannot prune.
  `Service.Commands` is now the retained window (documented).
- `maxDeltaChain` 64 -> 256 (rebase at most once per 65,536 seqs);
  delta apply O(delta) via maintained `orderIDSet` instead of
  rebuilding a membership map per segment.
- `Store.LoadState` recovery fast path (identical verification, no
  canonical-JSON marshal/unmarshal round trip); memory
  `CommandsAfter` binary-searches the retained tail.
- Bug found by the PG pruning test: halt commands could never
  persist on PostgreSQL (kind check omitted `halt`); migration
  0028 extends the check on public + demo schemas.
- Soak harness `internal/trading/soak_test.go` (env-gated, not in
  the default suite) with asserted end-of-soak invariants.
- No OpenAPI change (v1.16.0-sandbox, 279 paths), no new i18n keys
  (601/locale), fidelity unchanged 117/4/10. Migrations now 28.

### Correctness proof (new tests)

- `TestV28JournalPruningRecovery`: small retention, several
  compactions, journal bounded, floor/min-seq exact, restart
  recovery byte-identical, trading continues after recovery.
- `TestV28JournalFloorContinuity`: retention 0 prune-all, append
  continuity from floor alone, gap still refused, stale-epoch
  save does not prune.
- `TestPostgresJournalPruning` (live PG): rows pruned and floor
  advanced in the compaction transaction (floor 413 / min 414 /
  count exact at 600 seqs, retention 100), continuity, gap
  refusal, LoadState, stale writer cannot prune. This test found
  the halt-kind bug above.
- V25/V26/V27 persistence/hot-path/delta tests green unweakened;
  soak invariants asserted at 200k in-memory / 100k PostgreSQL.

### Benchmark (same harness/parameters, sandbox only)

`-benchtime 2000x`, 3 runs, medians, AMD EPYC 9D25, Go 1.27.5,
cell load average ~3 during runs (V27 recorded medians in
parentheses; absolutes move with cell load, p50/p95 show no
regression beyond that variance):

| Path | V28 median | V27 median |
|---|---|---|
| Resting | 0.079 ms/op, 12,678/sec, p50 34.7 µs, p95 107.4 µs, p99 491.6 µs | 0.067 ms/op, 14,927/sec, p50 21.4 µs |
| Crossing | 0.271 ms/op, 3,687/sec, p50 102.9 µs, p95 271.5 µs, p99 472.6 µs | 0.257 ms/op, 3,891/sec, p50 64.7 µs |

Raw V28 runs: resting ms/op 0.145/0.079/0.064; crossing
0.492/0.271/0.187. No production claim.

### Verification (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **194 PASS + 10 SKIP, 0 FAIL**
  (V27: 192+8; +2 journal-pruning tests, +1 gated PG pruning
  test, +1 gated soak harness). With live PostgreSQL 16:
  **203 PASS + 1 SKIP (soak), 0 FAIL**.
- Fresh migrate twice on `velix_v28_fresh` (PG16): **28/28
  applied** (incl. 0028), then "no pending migrations".
- `govulncheck ./...` (Go 1.27.5): **No vulnerabilities found**.
- `npm run build` pass (chunk-size warning pre-existing);
  `npm test` **25/25**.
- Soaks: in-memory 200,000 commands baseline + fixed, invariants
  PASS both; PostgreSQL 100,000 commands baseline (23m02s) +
  fixed (21m49s), invariants PASS both. Tables above.
- API smoke (PG-backed `velix_v28_smoke`, strategies on,
  `VELIX_SANDBOX_MARKETS=ETHUSDT`, explorer template form): phase 1
  **14/14** (healthz, readyz `trade_ready:false`, coverage
  unchanged trader 38/1/1 admin 34/1/0 public 35/5/0,
  register/login, maker-checker funding, resting/crossing/cancel);
  API restarted; phase 2 **5/5** (open order survives identical,
  canceled stays canceled, depth correct).
- Locale matrix: **1,179/1,179, 131/131 in every locale, 0
  failures** (6 browsers; a cell restart at 1,053/1,179 cells
  killed PostgreSQL/API/Vite, resumed from checkpoint against the
  in-memory API; PG verification above completed before the
  restart); key parity 601/601 (script log still prints the stale
  hardcoded "452 keys" label — the assertion compares the real
  sets); invalid-locale probes 400, aliases normalise (`zh` 200
  fallback true, `en-US` 200 fallback false).
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v28-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in,
  visually verified). No pack preview images used.

### Failed / unrun (honest) — V28

- In-memory soak volume 200k, not 500k: heap growth is linear in
  total commands (~11 KB/command incl. journal/ledger/snapshot
  bytes) because hot state retains all order/trade/event history;
  500k extrapolates beyond this cell. Archiving terminal history
  out of hot state is the next operational lever, recorded in
  `docs/engine-persistence.md`, not half-done here.
- Rebase full marshal still exists (4x rarer); segmented/
  incremental base rewrite remains the fuller fix.
- PostgreSQL per-command cost is transaction-count bound
  (append + ledger + checkpoint commits); batching recorded, not
  attempted.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V28 (PG16 verified; V23 verified
  PG17). A cell restart during the locale matrix killed the PG
  cluster/API/Vite; matrix resumed on the in-memory API (see
  matrix note above). Native-speaker review not done; 601
  keys/locale.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front.
Snapshot push must carry the delta only; verify the PR file list
matches the intended delta exactly. Not pushed; push/merge awaits
user approval (one commit, push, merge).

## V29 — Hot-state history archival (2026-12-17, branch `v29-hot-archival`, not pushed)

Base main `e9a4f63` (PR #19 merge), verified fresh via connector
before basing. Goal: bound hot engine state (the V28 soak's
recorded next lever: heap linear in total history because hot
state retained every order/trade/event/client-index entry).
Consumer inventory, design and window semantics:
`docs/engine-persistence.md` (V29 section). Sandbox numbers only;
cell under concurrent load from other projects.

### Design (as implemented)

- Hot windows per symbol: terminal orders placed >8,192 seqs ago
  and trades/events beyond the most recent 8,192 evict at snapshot
  compaction, in the same PostgreSQL transaction / locked memory
  swap as the snapshot write and journal prune. Active orders
  never evict. Eviction is a pure function of state + window, so
  recovery reconstructs byte-identical hot state; a failed durable
  write undoes the eviction (tested).
- Archive: PostgreSQL read models (orders/trades payloads) +
  `engine_archived_events` by absolute ordinal with exact payload
  text (migration 0029 incl. demo twins; `orders.client_hash` and
  `trades.ordinal` columns written at eviction/upsert). Memory
  store: append-only JSON-lines archive file per symbol in a temp
  dir + offset index (documented equivalent; in-memory fallback
  if the temp dir cannot be created, asserted not taken in tests).
- Service history reads merge archive + hot (hot wins): Orders,
  OrderByID, OwnTrades, RecentTrades, AllTrades, FillsForOrder
  (existing 10,000-recent bound unchanged), Ticker 24h, Candles,
  EventsAfter. Client-id idempotency preserved exactly via
  archived hash (replay + clash tested); cancel of archived order
  returns the same ErrOrderState/ErrNotFound as hot terminal.
- Delta segments v2 (evicted ids/client keys, absolute
  bases/totals/append offsets, gap-checked reconstruction); v1
  segments and V28 full-history bases load unchanged, first V29
  compaction archives from them (fixture-tested).
- New tests: `TestV29ArchivalEvictionAndQueries`,
  `TestV29RestartAfterArchival`, `TestV29EvictionUndo`,
  `TestV29OldFormatBaseArchival`, `TestPostgresArchival` (live PG:
  client_hash/ordinal/archived-event rows, merged queries,
  idempotent replay, restart byte-identical). V25-V28 tests green
  unweakened.

### Soak re-run (same harness, V28 -> V29)

In-memory, 200,000 commands: hot state bounded 6,681 orders /
8,240 trades / 8,399 events per symbol (73,319 orders / 21,760
trades / 121,601 events archived per symbol; merged orders =
placed 80,000/symbol asserted); base snapshot 81.4 -> 12.9 MB
per symbol; heap 1,192 -> 1,088 MB, RSS 1,899 -> 1,245 MB; max
latency 4.50 s -> 294 ms; final window 4,531 cmd/s, p50 32 us,
p95 123 us; recovery 6.69 -> 6.26 s; invariants PASS. Remaining
heap slope (~4.4 KB/command, 100k->200k samples) is ledger memory
store + delta-chain payloads + journal window + archive index,
recorded in `docs/engine-persistence.md`.

PostgreSQL, 100,000 commands: 126 cmd/s overall (V28 76; cell
contention differs, p50 4.0 vs 6.4 ms, p95 ~37 vs ~49 ms); heap
198 -> 51 MB, RSS 264 -> 89 MB; hot orders 80,000 -> 13,234
total; recovery 11.37 -> 8.46 s; window max 382-509 ms (V28
201 ms; compaction now writes archive rows); storage:
engine_commands 32,926 rows bounded, snapshots ~0 MB, deltas
390 rows / 35.2 MB, orders 80,000 / 152.0 MB, trades 30,000 /
46.8 MB, market_data_events 130,000 / 41.6 MB (duplicate write
retained for compatibility, retirement recorded),
engine_archived_events 113,410 / 30.9 MB; invariants PASS incl.
merged completeness.

### Benchmark vs V28 (2000x, 3 runs, medians, sandbox only)

Cell load ~5.5 during runs (1.5-CPU cell, other projects):
resting 0.108 ms/op, 9,246/sec, p50 22.0 us (V28 0.079,
12,678/sec, p50 34.7 us); crossing 0.402 ms/op, 2,490/sec,
p50 70.5 us (V28 0.271, 3,687/sec, p50 102.9 us). p50 improved
on both paths; means are contention-bound at this load and
archival does not trigger at benchmark scale (window 8,192 >
2,000 iterations; eviction scan skipped while cutoff <= 0, archive
idempotency lookup short-circuits before any eviction). No
production claim.

### Verified (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **198 PASS + 11 SKIP, 0 FAIL**.
  With live PostgreSQL 16: **208 PASS + 1 SKIP** (soak), 0 FAIL.
- Fresh migrate: **29/29 applied**, second run "no pending
  migrations".
- `govulncheck ./...`: **No vulnerabilities found.**
- `npm run build` pass; `npm test` **25/25**.
- API smoke PG-backed (strategies on, ETHUSDT sandbox, explorer
  template): phase 1 **14/14**, API restarted, phase 2 **6/6**
  (open order survives identical, canceled stays canceled, order
  history has partial+canceled, depth correct; coverage unchanged
  38/1/1, 34/1/0, 35/5/0; `trade_ready:false`).
- Locale matrix: **1,179/1,179, 131/131 every locale, 0 failures**; key parity 601/601; invalid-locale 400, aliases normalise.
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v29-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in,
  visually verified). No pack preview images used.

### Failed / unrun (honest) — V29

- Total process heap is not flat: hot engine state is bounded,
  but ledger memory store, delta-chain payloads, journal window
  and archive offset index still grow (slope recorded above).
  Ledger archival and delta-chain payload reduction are separate
  levers.
- History merge queries are O(history) per call (archive scan /
  read-model query), as the in-memory scans were before; indexing
  those reads is a separate lever. `market_data_events` duplicate
  write retained; retiring it is a follow-up.
- PostgreSQL per-command cost remains transaction-count bound;
  batching recorded, not attempted.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V29 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.
- No custody, launch-gate, or production change; no live
  Custodium/Ourbit/SMTP. Gates BLOCKED, pilot NO-GO.

**Push caution:** this commit does NOT contain
`.github/workflows/ci.yml` — nothing to exclude on that front.
Snapshot push must carry the delta only; verify the PR file list
matches the intended delta exactly. Not pushed; push/merge awaits
user approval (one commit, push, merge).

## V30 — One atomic commit per command + ledger archival (2026-12-17, branch `v30-pg-txn-batching`, not pushed)

Base main `ca39a14` (PR #20 merge), verified fresh via connector
before basing. Goal: the two V29-recorded levers — PostgreSQL
per-command transaction count and the remaining in-memory heap
slope. Measurements, design and tradeoffs:
`docs/engine-persistence.md` (V30 section). Sandbox numbers
only; cell under concurrent load from other projects; a cell
restart mid-phase wiped PostgreSQL (reinstalled 16.16, same
config: `fsync=on`, `synchronous_commit=on`,
`shared_buffers=128MB`).

### Design (as implemented)

- Ambient unit of work (`internal/platform/uow`, pool-keyed):
  each trading command (place/cancel/cancel-all/halt) runs
  ledger + journal append + checkpoint/read-models/archive
  eviction in **one atomic commit**. `ReplaceOrder` remains
  cancel+place (two commands, unchanged). Epoch claims and
  archive reads stay outside. Command error evicts cached
  engine state (reload snapshot+journal; replay idempotent).
- Statement batching: ledger writes pipeline in a `pgx.Batch`
  flushed before reads/at tx end (read-your-writes, lock order
  and `RowsAffected` checks preserved); multi-row
  accounts/balances/journal-lines; one-statement append
  fencing; batched checkpoint upserts. Durability settings
  unchanged; atomicity strictly stronger.
- Ledger memory store archives journals/holds/idempotency/
  outbox beyond 32,768 hot windows to a JSON-lines file +
  offset indexes; eviction at transaction start touches only
  committed records; active holds never evict; queries merge
  archive+hot identical (incl. archived idempotent replay,
  archived terminal-hold re-release rejection, outbox sequence
  order; outbox re-mark now not-found, matching PostgreSQL).
- New tests: `TestUnitOfWorkOneTransactionPerCommand`,
  `TestUnitOfWorkAtomicityFaultInjection` (armed SaveState
  failure: seq/trades/journals/balances unchanged, retry fills
  once, recovery hash identical),
  `TestCommandErrorEvictsStateMemory`,
  `TestMemoryArchiveBoundedWindowsIdenticalQueries`,
  `TestMemoryArchiveHoldsAndRollback`. V25-V29 tests green
  unweakened.

### Measurements (before -> after, same harness)

Commits/command (`pg_stat_database.xact_commit`, 1,000/type):
resting 3.00 -> **1.00**, 171 -> 538/s, p50 2.58 -> 1.57 ms;
crossing pair 7 -> **2**, 60 -> 145 pairs/s, p50 10.13 ->
5.41 ms/pair; cancel 5.00 -> **1.00**, 390 -> 420/s, p50
2.16 -> 1.81 ms. Latency split before: ledger dominated
(3.15 ms resting mean), then save 1.42, append 1.20.

Heap slope (GC-forced): live heap 408 -> 634 MB between 100k
and 200k in-memory commands (**2.26 KB/command**, ledger
journals/outbox/holds/idempotency = essentially all of it;
trading delta chain/bases/journal window bounded). After
archival: 274 -> 314 MB (**0.40 KB/command**, archive indexes
only).

### Soak re-run (same harness, before -> after)

PostgreSQL 100,000 commands: **141 -> 195 cmd/s** overall,
window p50 ~3.5 -> ~2.4-3.6 ms, heap ~38 -> ~45 MB, RSS
90 -> ~76-92 MB, recovery 8.26 -> 5.89 s, invariants PASS
incl. merged completeness; storage bounded as V29
(engine_commands 32,926 rows, deltas 390 / 35.2 MB,
archived events 113,410 / 30.9 MB).

In-memory 200,000 commands: heap sample 676->1,035 MB ->
**336->356 MB**, RSS 804->1,328 -> **565->634 MB**, recovery
8.65 -> **3.98 s**, invariants PASS; rate 4,727 -> 3,312
cmd/s this run (archive marshal+fsync batches + cell
contention; p50 ~35 us unchanged).

### Benchmark vs V29 (2000x, 3 runs, medians, sandbox only)

Resting 0.064 ms/op, 15,712/sec, p50 22.1 us (V29 0.108,
9,246/sec, p50 22.0 us); crossing 0.277 ms/op, 3,611/sec,
p50 62.6 us (V29 0.402, 2,490/sec, p50 70.5 us). No
regression; means load-variance bound. No production claim.

### Verified (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **201 PASS + 13 SKIP, 0 FAIL**.
  With live PostgreSQL 16: **213 PASS + 1 SKIP** (soak), 0 FAIL.
- Fresh migrate: **29/29 applied** (no new migration in V30),
  second run "no pending migrations".
- `govulncheck ./...`: **No vulnerabilities found.**
- `npm run build` pass; `npm test` **25/25**.
- API smoke PG-backed (strategies on, ETHUSDT sandbox,
  explorer template): phase 1 **14/14**, API restarted,
  phase 2 **6/6** (open order survives identical, canceled
  stays canceled, history partial+canceled, depth correct;
  coverage unchanged 38/1/1, 34/1/0, 35/5/0;
  `trade_ready:false`).
- Locale matrix: **1,179/1,179, 131/131 every locale, 0 failures**; key parity 601/601; invalid-locale 400, aliases normalise.
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v30-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in,
  visually verified). No pack preview images used.

### Failed / unrun (honest) — V30

- Archive offset indexes still grow (~0.40 KB/command);
  delta-chain payloads (~87 MB, bounded by rebase cap) not
  compressed; history merge queries remain O(history) per
  call; `market_data_events` duplicate write retained.
- Balance-row locks now held for the whole command (documented
  in `docs/engine-persistence.md`); no deadlock retry added.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V30 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.

## V31 — History query scaling + archive index bounding (2026-12-18, branch `v31-history-scaling`, not pushed)

Measured first at soak scale (env-gated harness
`internal/trading/history_measure_test.go`, same deterministic
mix as the soak; in-memory 200,000 commands, PostgreSQL 16
100,000 commands, sandbox cell, shared load). Full tables in
`docs/engine-persistence.md` (V31). Headlines: every
archive-touching memory query unmarshalled the whole interleaved
archive file (~1.7 s, ~200 MB alloc per call regardless of result
size; fills 3.35 s/396 MB, history page 50 2.50 s); PostgreSQL
history page 50 cost 136.8 ms/9.1 MB to slice 50 rows, fills
304.1 ms/50.4 MB, ticker 334.1 ms, candles ~327 ms; archive
index heap 166 bytes/archived order (trading maps) and 415
bytes/record-set (ledger maps); duplicate `market_data_events`
1.3 rows/command, 130,000 rows/41.6 MB at 100k commands, with
zero readers (consumer inventory: insert + soak listing + one
test cleanup only).

### Fixed

- Compact archive indexes (`internal/platform/compactindex`,
  sorted hash+offset pairs, 16 bytes/entry, verified lookups):
  trading 166 -> **48 bytes/archived order**, ledger 415 ->
  **64 bytes/record-set**. Still linear, now bounded/documented.
- Memory archive split per kind with owner/buyer/seller/maker/
  taker indexes, trade/event offset seeks, append-time candle
  buckets; PostgreSQL migration 0030 history indexes + SQL
  aggregates for candles/ticker, maker/taker fills with the
  historical newest-10,000 bound, `OrdersPage` filter+paginate
  in SQL with hot overlay; unprimed fallback to the exact V29
  merge. History handlers fetch only the needed page.
- Duplicate `market_data_events` write retired; migration 0030
  drops both tables (rows were duplicate payloads; events serve
  from hot state + `engine_archived_events`).
- Equivalence test-proven vs brute-force merged history on both
  stores (candles all intervals x limits, ticker, fills,
  own/recent trades, order pages x status/date filters x page
  edges incl. beyond-end, events-after slices); PG test asserts
  `market_data_events` is gone. Order pages order
  `created_at DESC, id DESC` (deterministic tiebreak; old
  handler sort was unstable on ties).

### Re-measured (same harness/volumes)

Memory: history page 2.50 s -> 170 ms, fills 3.35 s -> 0.60 ms,
candles 1.78 s -> 9.2 ms, ticker 1.73 s -> 275 ms, own-trades
full 2.45 s -> 80 ms, heap after seeding 314 -> 256 MB.
PostgreSQL: history page 136.8 ms -> **0.75 ms** (alloc
9.1 MB -> 88 KB), fills 304.1 -> 3.8 ms, ticker 334.1 ->
29.3 ms, candles ~327 -> ~39/35 ms, own-trades-50 3.19 ->
0.55 ms. Full-history exports remain O(result). PG
own-trades-full after-run (133.8 ms vs 35.5 ms) overlapped a
concurrent suite; allocation identical — recorded as contention.

Soak re-run: in-memory 200k invariants PASS, merged
completeness 80,000/80,000 per symbol, recovery 3.98 ->
**3.05 s**, p50 ~37 us, rate 2,609 cmd/s (V30 3,312; shared
cell + index appends). PostgreSQL 100k invariants PASS,
recovery 10.90 s (V30 5.89 s), rate 166 cmd/s (V30 195) —
new history indexes add write cost and the cell was loaded;
recorded honestly, no command-path claim made. Storage:
`market_data_events` absent; orders 181.2 MB / trades 60.4 MB
include new indexes; journal/delta/archived-event rows
identical to V30 (32,926 / 390 / 113,410).

Benchmark (2000x, 3 runs, medians, load avg ~2.5): resting
0.074 ms/op, 13,587/sec, p50 23.0 us (V30 0.064, 15,712,
22.1 us); crossing 0.256 ms/op, 3,907/sec, p50 63.6 us
(V30 0.277, 3,611, 62.6 us). No p50 regression; means
load-variance bound. No production claim.

### Verified (exact)

- `gofmt -l .` clean; `go vet ./...` pass (Go 1.27.5).
- `go test ./...` without PG: **203 PASS + 16 SKIP, 0 FAIL**.
  With live PostgreSQL 16 (fresh DB): **216 PASS + 3 SKIP**
  (soak + 2 measure harnesses), 0 FAIL.
- Fresh migrate: **30/30 applied** (incl. 0030), second run
  "no pending migrations".
- `govulncheck ./...`: **No vulnerabilities found.**
- `npm run build` pass; `npm test` **25/25**.
- API smoke PG-backed (strategies on, ETHUSDT sandbox,
  explorer template): phase 1 **14/14**, API restarted,
  phase 2 **6/6** (open order survives identical, canceled
  stays canceled, history partial+canceled, depth correct;
  coverage unchanged 38/1/1, 34/1/0, 35/5/0;
  `trade_ready:false`).
- Locale matrix: **1,179/1,179, 131/131 every locale, 0
  failures** (resumed from checkpoint at 724 after a runtime
  restart killed API/Vite/PostgreSQL mid-run; public API cells
  ran pre-restart, admin/CS cells are browser-only); key
  parity 601/601; invalid-locale probes 400. Alias probes
  (`zh`, `en-US`) returned 500 live because PostgreSQL was
  down after the restart (connection refused in API log);
  alias normalisation is unit-tested green in the suite.
- Screenshots via Chrome Headless Shell in
  `~/workspace/your_files/velix-v31-screenshots/` (1440x900):
  standard 4 views (home en, home fa RTL, markets, FAQ) plus
  trader spot and Orders & history after the restart smoke
  (partially_filled sell at 40% + canceled sell, signed in,
  visually verified). No pack preview images used.

### Failed / unrun (honest) — V31

- Archive indexes still linear (bounded 16 B/entry/index);
  memory-store history page/ticker still scan owner orders /
  trades file (170/275 ms at soak scale); ledger history
  list/outbox archive scans remain O(archive); deep offset
  pagination O(offset); delta-chain payloads (~87 MB bounded)
  not compressed.
- PostgreSQL soak rate/recovery worse than V30 this run
  (166 vs 195 cmd/s, 10.90 vs 5.89 s recovery) under shared
  load with added index write cost; not isolated further.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — licence choice is the owner's, still open.
- PostgreSQL 17 not re-run in V31 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.

## V32 — concurrency verification + fixes (2026-12-18, branch `v32-concurrency`)

Base main `d51fd27` (PR #22) verified fresh. Sandbox only;
machine 4 vCPU visible, 8 GiB, shared cell (load 0.1–4.9 across
runs), Go 1.27.5, PostgreSQL 16.16.

### Race detector

- Existing suite, `go test -race ./...` no PG: clean, 0 races
  (sequential tests do not reach the paths).
- New adversarial concurrency tests against unfixed code:
  **39 data-race warnings**, two root causes, both API-reachable:
  unlocked `Markets`/`Market` map reads vs `ensureLoaded`/
  `SetHalted` writes; returned `*Order` aliasing live state
  marshalled after unlock vs concurrent fill/cancel mutation.
- After fixes: `go test -race ./...` clean (0 races) without PG
  and with PG16 on a fresh database. A first with-PG race run on
  the reused test DB failed 3 tests on leftover state (FK /
  idempotency pollution, 0 races); fresh-DB rerun clean.

### Adversarial tests (default suite, barrier-synchronized)

- Double-spend: balance for exactly 10 buys, 32 racers -> 10
  placed, 22 `ErrInsufficientFunds`, hold exact, books balanced.
- Raced client order id: 16 racers -> 1 application, rest
  replays of the same order; two-payload clash -> one winner,
  losers `ErrIdempotencyClash`.
- Cancel-vs-fill: 50 rounds, exactly one outcome each.
- Cancel-all vs place, halt vs place, concurrent
  markets/depth/ticker/history reads; journal seqs contiguous.
- Snapshot reads: returned order/list marshalled during fills
  stays `FilledLots=0`/`open`; live order fills exactly.
- 32 parallel HTTP clients (auth/session/CSRF): shared client id
  applied once, all responses 200/201, trial balance balanced.
  Per-account 60/min order rate limit bounds order-placing
  clients in the test (correct behaviour, observed as HTTP 429
  in the first version).

### Parallel load (env-gated `VELIX_PARALLEL=1`)

Mix per client: 60% crossing buys, 20% resting sells, 10%
cancel own, 10% history-page + depth + markets queries. 500
ops/client. Invariants asserted at every client count and store:
trial balance balanced, no negative balances, book uncrossed,
journal seqs contiguous, recovery hash identical to live.

| Store | Clients | Ops/s | p50 | p95 | p99 | Max |
|---|---:|---:|---:|---:|---:|---:|
| PG (before query fixes) | 8 | 138 | 63.1 ms | 103.5 ms | 164.5 ms | 210.8 ms |
| PG (before) | 32 | 115 | 263.9 ms | 508.1 ms | 677.2 ms | 892.1 ms |
| PG (before) | 64 | 128 | 457.3 ms | 992.8 ms | 1.175 s | 1.797 s |
| PG (after, +104k cmds history, load ~3) | 8 | 67 | 98.9 ms | 220.8 ms | 516.1 ms | 1.603 s |
| PG (after) | 32 | 72 | 408.5 ms | 839.7 ms | 1.101 s | 4.088 s |
| PG (after) | 64 | 59 | 1.106 s | 1.880 s | 2.306 s | 3.597 s |
| Memory (before, 2,000 ops/client) | 8 | 1,130 | 2.081 ms | 40.1 ms | 68.7 ms | 141.6 ms |
| Memory (before) | 32 | 335 | 60.9 ms | 311.7 ms | 442.8 ms | 848.8 ms |
| Memory (before) | 64 | did not finish in 13 min (killed) | | | | |
| Memory (after) | 8 | 2,504 | 111 us | 8.255 ms | 64.5 ms | 80.6 ms |
| Memory (after) | 32 | 1,120 | 6.926 ms | 98.2 ms | 187.8 ms | 304.9 ms |
| Memory (after) | 64 | 641 | 78.1 ms | 310.3 ms | 494.1 ms | 667.8 ms |

Contention analysis: PostgreSQL throughput is flat vs client
count and latency queues linearly — the single writer mutex plus
one atomic commit per command is the bound; no PG throughput
improvement is claimed from V32 (the after-run also carried
104k commands of accumulated history under shared load). Memory
collapse was query-path pathology: write-locked queries, archive
I/O under the lock, whole-hot-set clones, whole-book depth
aggregation. Fixes: shared read lock for pure queries, archive
queries outside the lock, owner/page-only clones, depth bounded
at the limit-th level. Per-symbol writer sharding is recorded
as a future design phase, not done here.

### Benchmark + soak spot-check

Sequential benchmark (`-benchtime 2000x`, 3 runs, medians):
resting 0.161 ms/op, 6,217/s, p50 30.0 us; crossing 0.596 ms/op,
1,677/s, p50 70.9 us. V31 recorded 0.074/13,587/23.0 and
0.256/3,907/63.6; a same-day clean V31 worktree measured
0.191/5,227/29.0 and 0.654/1,531/80.9 — no regression against
the same-day baseline; shared-cell variance dominates the mean.
Soak spot-check: 20,000 commands memory store, invariants PASS,
recovery 1.898 s.

### Suite verification

- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./...`: 209 PASS + 17 SKIP without PG; 222 PASS +
  4 SKIP with PG16.16 (skips: parallel harness, 2 measure
  harnesses, soak).
- Fresh migrate 30/30, second run "no pending migrations".
- `govulncheck ./...`: no vulnerabilities.
- `npm run build` pass; `npm test` 25/25.
- API smoke PG-backed: phase 1 14/14 (healthz, readyz
  `trade_ready:false`, coverage unchanged 38/1/1, 34/1/0,
  35/5/0, register/login, maker-checker funding, resting sells,
  partial crossing fill, cancel), restart phase 2 6/6 (open
  order identical, canceled stays canceled, history, depth).
- Locale matrix 1,179/1,179 (131/131 per locale, 0 failures; invalid-locale probes 400, alias probes 200 with correct fallback flags).
- i18n parity 601/601 across 9 locales; no new keys.
- Fidelity unchanged 117/4/10; no migration; no OpenAPI change.

### Failed / unrun (honest) — V32

- PostgreSQL parallel throughput remains serialization-bound
  (one writer mutex, one commit per command); per-symbol
  sharding not attempted in-phase.
- Memory-store history page still merges O(owner history) per
  query (unlocked/parallel now, still CPU); PostgreSQL is the
  scaled path.
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — owner's choice, still open.
- PostgreSQL 17 not re-run in V32 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.

## V33 — per-symbol writer sharding (2026-12-18, branch `v33-writer-sharding`)

Base main `243b184` (PR #23) verified fresh. Sandbox only;
machine 4 vCPU visible, 8 GiB, shared cell (load 0.25–4.8
across runs), Go 1.27.5, PostgreSQL 16.16. Design written in
`docs/engine-persistence.md` (V33) before implementation.

### Design summary

Already per-symbol, unchanged, no migration: engine state/book,
journal seq, writer epoch fencing, halt, snapshot/delta chain,
archival, cancel-all command. Sharded in V33: service writer
lock (one RWMutex shard per symbol), state/epoch maps, halted
status (atomic mirror + startup seed), fee overrides
(copy-on-write), PostgreSQL store cache lock, memory store lock,
memory archive locks (per symbol archive). No path holds two
shard locks; multi-symbol operations process symbols
sequentially in sorted order. Lock order: registry (brief) ->
shard -> store shard -> ledger row locks (sorted balances, then
holds). Cross-symbol same-account exactness rests on the ledger.

Guarantees changed (exact): `FillsForOrder` is a union of
per-symbol snapshots taken sequentially (was one global-lock
snapshot); `Markets()`/`Market()` statuses may be as of slightly
different instants across symbols; all-symbols cancel-all
remains sequential per-symbol commands, never atomic across
symbols (unchanged in fact, now documented + test-pinned).
Single-symbol API/order semantics byte-identical; per-command
atomicity/durability (V30) preserved.

### Adversarial tests (default suite, barrier-synchronized)

- Overlap proof: blocking store parks ETHUSDT's writer inside
  `AppendCommand`; SOLUSDT command completes, same-symbol
  command still serializes; both directions.
- Cross-symbol double-spend: funds for exactly 10 buys, 16
  racers per symbol -> exactly 10 placed, 22 insufficient,
  hold exact.
- Halt isolation: ETH halted rejects, SOL trades, statuses
  exact, resume restores.
- Cancel-all per symbol: ETH cancel-all leaves 3 SOL orders
  resting; SOL cancel-all removes exactly those; idempotent.
- Reversed orderings: opposite buyer/seller + symbol parity,
  16 goroutines x 25 rounds, no deadlock (60 s guard).
- Parallel two-symbol load -> restart recovery byte-identical
  per symbol, journal seqs contiguous per symbol.

### Parallel load (env-gated, before vs after)

Harness extended: `VELIX_PARALLEL_SYMBOLS=2` splits clients
across ETHUSDT/SOLUSDT; PG pool `MaxConns=32` explicit
(`cmd/api` defaults recorded as a bound). 500 ops/client, V32
mix, invariants at every count/store/symbol count. PG database
accumulated history across runs; shared-cell load noted in
`docs/engine-persistence.md`.

| Store | Symbols | Clients | Before ops/s | After ops/s | Before p50 | After p50 |
|---|---:|---:|---:|---:|---:|---:|
| Memory | 1 | 8 | 1,844 | 4,076 | 148 us | 527 us |
| Memory | 1 | 32 | 925 | 2,223 | 8.475 ms | 5.469 ms |
| Memory | 1 | 64 | 748 | 1,542 | 73.064 ms | 19.491 ms |
| Memory | 2 | 8 | 2,894 | 5,869 | 119 us | 102 us |
| Memory | 2 | 32 | 1,936 | 4,013 | 5.256 ms | 2.558 ms |
| Memory | 2 | 64 | 802 | 2,303 | 62.523 ms | 7.587 ms |
| PG | 1 | 8 | 111 | 135 | 80.8 ms | 57.4 ms |
| PG | 1 | 32 | 95 | 224 | 317.7 ms | 140.2 ms |
| PG | 1 | 64 | 75 | 147 | 874.9 ms | 462.7 ms |
| PG | 2 | 8 | 79 | 121 | 93.9 ms | 68.6 ms |
| PG | 2 | 32 | 75 | 126 | 404.0 ms | 208.9 ms |
| PG | 2 | 64 | 66 | 94 | 909.4 ms | 679.1 ms |

Two-symbol PG after is still slower than one-symbol PG after:
settlements lock the shared fee-income balance rows for the
whole command transaction, serializing cross-symbol settlement
in the ledger. Per-symbol fee accounts are an account-taxonomy
change, recorded as the next lever, not done here.

### Benchmark + soak spot-check

Sequential benchmark (`-benchtime 2000x`, 3 runs, medians):
resting 0.158 ms/op, 6,344/s, p50 30.5 us; crossing 0.744 ms/op,
1,344/s, p50 96.3 us. Same-day clean V32 worktree: resting
0.145/6,887/26.4, crossing 0.649/1,542/68.7. Means swing ±30%
run-to-run on the shared cell; no clear sequential regression
beyond variance. Soak spot-check: 20,000 commands PG-backed,
invariants PASS, recovery 2.995 s.

### Suite verification

- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./...`: 215 PASS + 17 SKIP without PG; 228 PASS +
  4 SKIP with PG16.16 on a fresh database (V32: 209+17 /
  222+4; +6 sharding tests; skips: parallel harness, 2 measure
  harnesses, soak).
- `go test -race ./...`: clean, 0 races, without PG and with
  PG16 on a fresh database.
- Fresh migrate 30/30, second run "no pending migrations".
  No new migration (design needs none).
- `govulncheck ./...`: no vulnerabilities.
- `npm run build` pass; `npm test` 25/25 (i18n parity 601/601
  across 9 locales; no new keys).
- API smoke PG-backed, both markets sandbox-enabled: phase 1
  23/23 (healthz, readyz `trade_ready:false`, coverage
  unchanged 38/1/1, 34/1/0, 35/5/0, register/login,
  maker-checker funding ETH+SOL+USDT, ETH resting sells +
  partial crossing fill + cancel, SOL resting sell + crossing
  fill, admin halt SOL -> SOL place rejected while ETH place
  succeeds, resume), restart phase 2 7/7 (ETH open order
  identical, canceled stays canceled, history, depth, SOL open
  order survives).
- Locale matrix 1,179/1,179 (131/131 per locale, 0 failures; invalid-locale probes 400, alias probes 200 with correct fallback flags). Resumed from checkpoint at 651 cells after a VM restart killed API/Vite/PostgreSQL mid-run; 3 empty-DOM cells from the death window re-run to pass; resumed leg ran against the in-memory API.
- Fidelity unchanged 117/4/10; no OpenAPI change.

### Failed / unrun (honest) — V33

- Cross-symbol PG settlement still serializes on shared
  fee-income balance rows (above); per-symbol fee accounts not
  attempted in-phase.
- `cmd/api` pgxpool default sizing becomes a bound under
  parallel clients now that writers shard; sizing is an
  operations decision, recorded, not changed.
- Ledger memory-store mutex stays global per posting; memory
  history page still O(owner history) CPU (V31/V32).
- GitHub CI not run (still not live — V14 403 stands;
  `.github/workflows/ci.yml` deliberately not in this commit).
- No LICENSE added — owner's choice, still open.
- PostgreSQL 17 not re-run in V33 (PG16 verified; V23 verified
  PG17). Native-speaker review not done; 601 keys/locale.

## V34 — per-symbol fee accounts (2026-12-18, branch `v34-fee-accounts`)

Settlement fees post to `fee_income:velix:<SYMBOL>:<asset>`;
legacy shared account keeps transfer/withdrawal fees and its
pre-V34 balance (no movement); totals aggregate by kind and are
identical for the same trade sequence; referral payout
allocates across legacy + per-symbol (legacy first, then
account-ID order), insufficient still fails nonnegative,
replay returns original journal; empty settlement symbol
refused; settlement idempotency hash excludes symbol so
pre-V34 journals replay cleanly. Inventory/taxonomy/measured
table in `docs/engine-persistence.md` (V34). No migration, no
OpenAPI/i18n change; fidelity unchanged 117/4/10.

Verified (exact):
- `gofmt -l .` clean; `go vet ./...` pass.
- `go test ./...`: 218 PASS + 17 SKIP without PG; 231 PASS +
  4 SKIP with PostgreSQL 16.16 fresh DB (V33: 215+17 / 228+4).
- `go test -race ./...`: clean, 0 races, without PG and with
  PG16 fresh DB.
- Fresh migrate 30/30, then "no pending migrations".
- `govulncheck ./...`: no vulnerabilities.
- `npm run build` pass; `npm test` 25/25 (i18n 601/601 x 9).
- Parallel harness before/after 8/32/64 clients, invariants
  PASS everywhere: PG two-symbol 76/91/82 -> 162/253/199
  ops/s (p50 96.9/312.7/713.3 -> 28.3/115.9/277.6 ms), now
  ~1.9-3.3x one-symbol after (87/76/82); PG one-symbol before
  124/94/84; memory two-symbol 2,812/1,888/1,140 ->
  2,847/1,798/1,214, one-symbol 2,070/1,382/757 ->
  3,291/1,045/729 (variance; global ledger mutex). Shared
  cell load ~0.2-4.9, PG DB accumulated across runs —
  indicative, sandbox only.
- Sequential benchmark medians (2000x x3): resting 0.043
  ms/op, 23,194/s, p50 21.8 us; crossing 0.155, 6,443, 62.4
  vs same-day clean V33 worktree 0.044/22,844/22.4 and
  0.160/6,259/62.6. No regression.
- API smoke PG-backed: phase 1 25/25 (coverage unchanged,
  both symbols cross, halt isolation, admin reconciliation
  fee total > 0, per-symbol fee rows credited, legacy
  absent), restart phase 2 7/7.
- Locale matrix 1,179/1,179 (131/131 per locale, 0 failures;
  invalid-locale 400, alias 200). Resumed from checkpoint at
  721 after VM restart killed API/Vite/PostgreSQL; resumed
  leg in-memory API.
- Screenshots 6 fresh 1440x900 in
  `~/workspace/your_files/velix-v34-screenshots/`, orders/spot
  visually verified.

### Failed / unrun (honest) — V34

- One-symbol PG after slower at 8/32 (DB growth + load);
  same-symbol fee-row serialization unchanged by design.
- `cmd/api` pool sizing recorded bound, not changed; ledger
  memory mutex global; memory history page O(owner history).
- GitHub CI not run (not live, V14 403); no LICENSE (owner
  decision); PG17 not re-run (PG16 verified); native-speaker
  review not done. Gates BLOCKED, pilot NO-GO.
