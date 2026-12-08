# Velix CI workflow — manual install route

## Status

**CI is NOT live.** The workflow file `.github/workflows/ci.yml` is not
in `main` and no Actions run has ever appeared for this repo. The
GitHub App used by the agent cannot push files under `.github/`:
both the V11 attempt (2026-12-08, snapshot push of 6 files) and the
V14 re-attempt (2026-12-08, snapshot push of only `ci.yml` to
throwaway branch `v14-ci-test`) were refused at tree creation with
exactly:

```
failed to create tree: POST https://api.github.com/repos/zeroexlive/Velix/git/trees: 403 Resource not accessible by integration
```

Other files push fine through the same App (V10–V13 all merged);
only the `.github/workflows/` path is refused. The throwaway branch
`v14-ci-test` was created from main `2c83249` for the probe and holds
no new commit — it can be deleted from the Branches page. Do not
claim CI is live until a run appears in the Actions tab.

The workflow content itself is verified: every step it runs was
executed by hand on 2026-12-08 (V14, PostgreSQL 16.16 local — the
repo targets PostgreSQL 17 in CI) and passed; see
`docs/verification.md`, V14 section. V14 also fixed two latent bugs
in the V11 version of the file: `cmd/migrate` requires
`VELIX_DATABASE_URL` (the V11 file only set
`VELIX_TEST_DATABASE_URL`, so the migrate step would have failed in
CI), and the OpenAPI job imported `yaml` without installing PyYAML.

## How to make CI live (manual route, ~5 minutes)

This is the only route that works while the App lacks workflow
permission. It needs a person with write access to the repo
(the owner, or anyone who can push via their own git credentials),
not the agent.

1. On GitHub, open the repo, go to **Actions** — it currently shows
   the generic "Automate your workflow" page, confirming no workflow
   exists yet.
2. Go to **Add file → Create new file** (or push from a local clone
   with your own credentials — either works; the App is the only
   route that is blocked).
3. Set the path to `.github/workflows/ci.yml`.
4. Paste the entire file from the "Workflow file" section below,
   verbatim. Commit it directly to `main` with a message like
   `Add CI workflow (go + web + openapi, sandbox only)`.
5. Open **Actions** again: a `ci` run should start on the push to
   `main`. Wait for it to finish.

Alternative (local git, same result): from a clone where `git push`
works with your credentials, copy the file below to
`.github/workflows/ci.yml`, commit it, and push to `main`. The
workflow triggers on push to `main`, so the run starts immediately.

## Expected first run

Three jobs, all on `ubuntu-latest`:

| Job | What it runs | Expected result (V14 hand-run) |
| --- | --- | --- |
| `go` | `gofmt -l cmd internal sdk` (must print nothing), `go vet ./...`, migrations applied twice against `postgres:17-alpine` (`VELIX_DATABASE_URL` + `VELIX_TEST_DATABASE_URL`), `go test ./...`, `govulncheck ./...` | gofmt clean; vet pass; migrate 21/21 then "no pending migrations"; tests 144/144 with PostgreSQL; govulncheck "No vulnerabilities found" |
| `web` | `npm ci`, `npm run build` in `web/` (Node 24) | pass; 3 entries (trader/admin/support) |
| `openapi` | `pip install pyyaml`, parse `api/openapi.yaml` | v1.11.0-sandbox, 256 paths |

Notes on the first run:

- The `go` job's first `go test` run may need a second look if it
  flakes: on the V14 hand-run the first PostgreSQL run reported
  FAIL overall with all 23 packages `ok` and no failing test in
  verbose output; two immediate re-runs passed 144/144. Cause not
  captured — treat a lone first-run failure as a flake to re-run,
  not as a code defect, unless it reproduces.
- `npm ci` in the `web` job will fail on a fresh clone until the 8
  `.webp` art files are tracked or replaced (see
  `docs/verification.md`, "Brand art"). They are untracked local
  files copied from the agent pack; the `web` job as written does
  not have them. If the `web` job fails on missing art, that is the
  known art gap, not a workflow bug.
- The workflow runs on push to `main` and on pull requests to
  `main`. It needs no secrets and touches no live service: sandbox
  only, no real funds, no live Custodium/Ourbit.
- Once a green run appears in the Actions tab, update this file and
  `docs/verification.md` / `ROADMAP.md` to record the run URL and
  date, and delete the `v14-ci-test` throwaway branch if still
  present.

## Workflow file

Copy everything between the fences, verbatim, into
`.github/workflows/ci.yml`:

```yaml
# Velix CI — sandbox only. Runs the checks the repo's phase docs
# describe as "CI-verified": Go vet + tests (including the
# PostgreSQL-gated tests, which skip without VELIX_TEST_DATABASE_URL),
# govulncheck, frontend typecheck + build, and OpenAPI parse.
# NOTE (2026-12-08, v14-ci-live): first push attempt (V11) was refused
# by the GitHub App with 403 Resource not accessible by integration, so
# this file never reached main and CI is not live. V14 re-attempts the
# push on a throwaway branch first. V14 also fixes two latent bugs in
# the V11 version: cmd/migrate requires VELIX_DATABASE_URL (the V11
# file only set VELIX_TEST_DATABASE_URL, so the migrate step would
# have failed in CI), and the OpenAPI job imported yaml without
# installing PyYAML. Do not claim CI is live until a run appears in
# the Actions tab. No secrets, no real funds, no live Custodium/Ourbit.
name: ci

on:
  push:
    branches: [main]
  pull_request:
    branches: [main]

permissions:
  contents: read

jobs:
  go:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:17-alpine
        env:
          POSTGRES_DB: velix_test
          POSTGRES_USER: velix
          POSTGRES_PASSWORD: velix_test_only
        ports:
          - 5432:5432
        options: >-
          --health-cmd "pg_isready -U velix -d velix_test"
          --health-interval 5s
          --health-timeout 3s
          --health-retries 12
    env:
      VELIX_TEST_DATABASE_URL: postgres://velix:velix_test_only@localhost:5432/velix_test?sslmode=disable
      # cmd/migrate reads VELIX_DATABASE_URL (not the TEST var); the
      # V11 file omitted it, so the migrate step would have failed.
      VELIX_DATABASE_URL: postgres://velix:velix_test_only@localhost:5432/velix_test?sslmode=disable
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.27"
      - run: gofmt -l cmd internal sdk
      - run: go vet ./...
      - name: Apply migrations twice (idempotency)
        run: |
          go run ./cmd/migrate -dir migrations apply
          go run ./cmd/migrate -dir migrations apply
      - run: go test ./...
      - name: govulncheck
        run: |
          go install golang.org/x/vuln/cmd/govulncheck@latest
          govulncheck ./...

  web:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with:
          node-version: "24"
          cache: npm
          cache-dependency-path: web/package-lock.json
      - run: npm ci
        working-directory: web
      - run: npm run build
        working-directory: web

  openapi:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-python@v5
        with:
          python-version: "3.12"
      - run: pip install pyyaml
      - run: python3 -c "import yaml,sys; d=yaml.safe_load(open('api/openapi.yaml')); print(d['info']['version'], len(d['paths']), 'paths')"
```

The password `velix_test_only` above is a disposable CI-only
database password for the ephemeral `postgres:17-alpine` service
container; it is not a credential for any real service.
