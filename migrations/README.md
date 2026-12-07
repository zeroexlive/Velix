# Migrations

PostgreSQL migrations, applied in filename order by `cmd/migrate`
(checksum-tracked in `schema_migrations`, one transaction per file,
idempotent re-runs, hard failure if an applied file changes):

```sh
VELIX_DATABASE_URL=postgres://... go run ./cmd/migrate -dir migrations apply
VELIX_DATABASE_URL=postgres://... go run ./cmd/migrate -dir migrations status
```

- `0001_identity_rbac_audit.sql` — identity realms, RBAC catalogue,
  sessions, append-only audit.
- `0002_auth.sql` — auth tokens, TOTP/recovery codes, email outbox,
  session CSRF/step-up metadata.
- `0003_ledger.sql` — assets/networks registry (all variants disabled),
  exact ledger accounts/balances/journals/lines (append-only, deferred
  balanced check), holds, adjustments, idempotency, outbox/inbox.

- `0004_deposits.sql` — deposit addresses + provisioning jobs, deposits
  (unique custody deposit id, journal FKs), custody event linkage.

- `0005_trading.sql` — markets registry (ETH/USDT, SOL/USDT disabled),
  engine writers/commands/snapshots, orders, trades, market-data events.
- `0006_withdrawals.sql` — withdrawals (bound intent, hold/journal FKs,
  gross=fee+net check), address book with cooling, freezes, audit,
  sweep jobs (no destination column), reconciliation snapshots.
- `0007_account.sql` — customer API keys (hashed secrets, read/trade
  scopes), in-app notifications (dedup-keyed), notification
  preferences, own-account login history.
- `0008_support.sql` — support tickets/messages (internal notes),
  macros, announcements, Phase 7 RBAC catalogue additions. No seeded
  tickets/macros/content.

- `0009_strategy.sql` — advanced-order statuses/columns, cancel-all
  commands, strategy_records (MM/copy/DCA/halts) with copy/DCA
  uniqueness indexes, Phase 8 RBAC additions. No seeded programmes,
  leaders, subscriptions or plans.

- `0010_launch_gates.sql` — launch-gate evidence records (no seeded
  evidence; all external gates BLOCKED), Phase 9 RBAC additions.
- `0011_coverage.sql` — coverage_records (KB, incidents, manual
  blacklist, verification cases, closure requests, SLA policies,
  quarantined ticket attachments, risk policies, internal transfers;
  no seeded content), tranche 1 RBAC additions.

- `0012_referral.sql` — referral/affiliate records (codes, attribution,
  commission policy default disabled).
- `0013_public_site.sql` — public intake/CMS record kinds in
  coverage_records (inquiries, feedback, listings, events, jobs,
  verified channels, download releases; nothing seeded).

Never edit an applied migration; add a new numbered file. Live
PostgreSQL verification runs in CI (postgres service + apply twice +
integration tests). It was NOT run on the build cell (no PostgreSQL /
Docker available there) — see AGENTS.md.
