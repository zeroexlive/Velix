<!-- One work item, one commit per phase. Push/merge only after
     explicit approval. See CONTRIBUTING.md. -->

## What changed

## Verification (exact counts)

- [ ] `gofmt -l .` clean, `go vet ./...` pass
- [ ] `go test ./...` (state pass/skip counts, with/without PostgreSQL)
- [ ] Fresh migrate twice (state count, then "no pending migrations")
- [ ] `govulncheck ./...` clean
- [ ] `cd web && npm test && npm run build`
- [ ] API smoke (`/healthz`, `/readyz`, coverage)
- [ ] Locale matrix 1,179/1,179 — or the exact blocker recorded
- [ ] Screenshot from the running app attached (UI changes)

## Honesty check

- [ ] No fake data, fake success, or invented external evidence
- [ ] Sandbox/testnet boundaries unchanged (no production, markets,
      deposits or withdrawals enabled by default)
- [ ] i18n keys identical across all 9 locales; English fallback flagged
- [ ] Docs updated in this commit (`docs/verification.md`, `AGENTS.md`,
      `README.md`, `ROADMAP.md` as applicable)
- [ ] No `.github/workflows/` file, no `.webp` files, no secrets
