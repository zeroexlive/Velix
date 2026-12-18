# Velix

Independent crypto-to-crypto spot exchange (in development, coverage tranche 1 after Phase 9
DR/security/legal/pilot decision — NO-GO, all external gates BLOCKED). Go backend, Vue 3/TypeScript frontend, PostgreSQL,
Custodium as sole MPC custody provider, Ourbit for reference price/candles
only. Sandbox/testnet only: no real funds, mainnet signing or public
launch before independent security/legal review and written sign-off.

Current state: coverage tranche 1 complete locally (not pushed) — fail-closed config, nine-locale
and 131-route registries, customer+staff auth (Argon2id, email-verification
and reset tokens, TOTP MFA + recovery codes, hashed sessions, CSRF, rate
limits, step-up, mandatory staff MFA), default-deny RBAC, PostgreSQL
store + migration runner, Docker Compose sandbox, metrics/redacted logs,
a three-entry web shell with wired auth UI, and the Phase 2 exact ledger
(assets/networks registry with all variants disabled, balanced append-only
journals, holds, maker/checker adjustments, transactional outbox/inbox,
finance read models), and the Phase 3 Custodium adapter + deposit
workflow (HMAC-signed sandbox client, contract double, webhook inbox,
provisioning jobs, exactly-once deposit credit, reversal/deficit path,
polling reconciliation, network status; deposits disabled by default,
USDT unverified/disabled), and the Phase 4 spot matching engine
(ETH/USDT + SOL/USDT disabled by default, deterministic price-time book,
holds + atomic two-leg settlement with received-asset fees, local-only
market data, Ourbit reference price/klines adapter off by default, SSE
stream, minimal trader spot panel), and the Phase 5 withdrawal workflow
(disabled by default; allowlist cooling, holds, maker-checker review,
bound-intent dispatch to Custodium sandbox/double with unknown-state
reconciliation, exactly-once settlement/release), treasury sweep jobs
(no caller-supplied destination) and three-way reconciliation
(fail-closed unknown, daily snapshots, no auto-adjustment), and the
Phase 6 trader surface (navigation UI over implemented surfaces,
private history/statement/PnL reports, scoped API keys, in-app
notifications from real events, security/login history, public +
private WebSocket with seq/resync; 18 of 40 trader route concepts
implemented, 5 partial, 17 pending), and the Phase 7 admin/CS
surfaces (operations overview from real aggregates, user
freeze/unfreeze, market halt/resume, staff/role SoD, audit search,
announcements, support tickets with internal notes never
customer-visible, redacted CS lookup, macros/escalations; admin
20/35, CS 12/16 concepts implemented), and the Phase 8 advanced
orders (stop/OCO/trailing/iceberg/expiry triggered by local last trade
only, replay-deterministic), market-maker controls (versioned fee
tier, quote-obligation monitoring, kill-switch cancel-all), gated
copy trading + DCA (disabled by default, isolated subaccounts, capped
IOC child orders, actual-fill stats only, no profit share), Go +
TypeScript SDKs in `sdk/`, and ops runbooks/status endpoint (admin
24/35, CS 13/16, trader 26/40 concepts implemented), and the Phase 9
launch-gate registry (8 external gates, all BLOCKED with zero external
evidence; synthetic/tabletop/internal evidence can never satisfy them;
maker-checker evidence API; pilot decision NO-GO; SBOM, synthetic
restore drill, legal drafts and reviewer RFP prepared but unsent/
unapproved), and coverage tranche 1 (help/KB, incidents, manual
blacklist, verification records-only with KYC undecided, sandbox-only
internal transfers, account closure, quarantined attachments with
malware scanning unavailable, journals/reports/monitoring/webhooks/
custody-health/policies, SLA/profile; trader 38/40, admin 34/35,
CS 16/16 concepts implemented — see `docs/coverage-tranche1.md`;
V16 closed the gas station (dedicated endpoint + maker-checker
policy thresholds/top-ups; native balances unknown, top-ups
unavailable without deployed custody) and added the trader
verification case-submission form (records only, KYC undecided).
V17 ran the full 9-locale route matrix (131 routes × 9 locales =
1,179 cells) for real: 1,179/1,179 pass after fixing two public
routes that silently fell back to home (copy-trader,
announcement-detail) and rejecting unknown `?locale=` values with
400 `invalid_locale` (was 200 with a false fallback flag); 452
i18n keys per locale, zero missing. V18 built the two per-item
detail views the V17 matrix left open — `#/copy-trader/<id>`
(leader profile from the existing detail endpoint: real fills,
performance honestly unavailable, risk disclosure; unknown id →
honest not-found) and `#/announcement-detail/<id>` (title, body,
published date; unknown id → honest not-found) — with the full
131×9 matrix re-run at 1,179/1,179 and the new detail routes
checked in all 9 locales (45/45, known + unknown ids); 468 i18n
keys per locale, zero missing. V19 adds the announcement category
the backend never served (migration 0022): `listing`, `delisting`,
`maintenance`, `policy`, `general` (pack vocabulary, `general` the
default for pre-V19 rows), served in the list, detail and home
aggregate, accepted on create and changeable via a new admin
endpoint (unknown category → 400); shown translated in the list
and detail views; 473 i18n keys per locale, zero missing; OpenAPI
v1.13.0-sandbox, 258 paths. V20 audited all 131 routes against
their PAGE-SPEC / PAGE-SPEC-V8 specs and fixed what the existing
backend supports, frontend-only: spec fidelity went from match 10 /
partial 111 / blocked 10 to match 93 / partial 28 / blocked 10 (83
pages moved partial → match; see `docs/reference-fidelity.md` for
the per-page table); the 10 blocked pages stay honest on external
evidence (reserves, legal approval, signed builds, verified track
record, MM capital, deployed custody) and the 28 partial pages stay
on recorded backend gaps. 64 new i18n keys per locale (537/locale,
English fallback, unreviewed); the 131×9 locale matrix re-ran at
1,179/1,179; 67 screenshots in
`~/workspace/your_files/velix-v20-screenshots/`, including the first
authenticated trader/admin/support shots. V21 closed the backend gaps
behind 17 of V20's 28 partial pages with real endpoints (market
creation, rewards-claim, campaign-join, cancel-all, copy/transfer
previews, profile timezone, API-key expiry + rotate, address-book
edit-label, closure reason, blacklist network, KB category, audit
event IDs, CS lookup params, order-history date range, per-record
admin/CS reads, per-referral reward, link-ticket, SLA breach
drilldown, served OpenAPI + explorer-URL config): spec fidelity went
from match 93 / partial 28 / blocked 10 to match 110 / partial 11 /
blocked 10; create-role was left out (needs an RBAC redesign, not
faked). 37 new i18n keys per locale (574/locale, English fallback,
unreviewed); OpenAPI v1.14.0-sandbox, 273 paths. V22 closed the RBAC
redesign plus the remaining implementable detail gaps with real
endpoints (custom-role definitions + enforcement, staff ledger views,
webhook attempts, monitoring alerts + acknowledge, CS order fills, CS
withdrawal Copy-TxID): spec fidelity went from match 110 / partial 11 /
blocked 10 to match 117 / partial 4 / blocked 10; the 4 remaining
partial pages (copy-trading/copy-trader performance, verification KYC)
and the 10 blocked-external pages stay honest on external evidence.
21 new i18n keys per locale (595/locale, English fallback, unreviewed);
OpenAPI v1.15.0-sandbox, 278 paths. V23 polished and hardened what
V20–V22 left behind without touching the external-evidence pages:
CS investigation stale state cleared on failed lookup/tab switch,
register/staff-provision body `locale` validated like `?locale=`,
API-key active count now excludes expired keys, OpenAPI served as
JSON too (`GET /api/openapi.json`, which also exposed four duplicate
path keys in the YAML that are now merged), CS per-record strategy
endpoints redacted like the overview, trader-shell header shows the
signed-in user's email + Sign out from the real session, the first
frontend tests (11, Node's built-in runner — npm cannot install new
packages in this environment, so Vitest was not used), and a full
PostgreSQL 17.12 verification (migrate 26/26, go test 184/184) next
to PostgreSQL 16. The V22 invalid-locale 500s were investigated and
could not be reproduced on PG16/PG17 with seeded data (likely a
transient restart-window pool failure), and are locked in by an
extended regression test. OpenAPI v1.16.0-sandbox, 279 paths.
V24 (merged, PR #15) closes the
remaining implementable non-external items: DCA create form with a
live-market picker (only `enabled_sandbox` markets selectable,
disabled/halted shown disabled; backend rejects disabled-market
plans too), repo policy files (`SECURITY.md`, `CONTRIBUTING.md`,
issue/PR templates; still no `LICENSE` — owner's choice, open),
frontend tests 11 → 22, a fresh-clone proof of the documented
quickstart, and a repeatable sandbox matching benchmark
(`internal/trading/bench_test.go`; medians resting 21.01 ms/op,
crossing 127.08 ms/op on AMD EPYC 9D25 — sandbox numbers only,
no production claim). 601 i18n keys/locale; fidelity unchanged
117/4/10.
V25 (merged, PR #16) kills the
full-state snapshot bottleneck V24 measured: the command journal was
already durable before apply, so `SaveState` is now a checkpoint —
full snapshot only every 256 seqs (compaction), PostgreSQL read
models upserted incrementally (changed rows only). Design and
crash-recovery semantics in `docs/engine-persistence.md`; restart
recovery, replay idempotence and corruption rejection are tested.
Same benchmark harness: resting median 1.21 ms/op / 826 orders/sec,
crossing median 10.96 ms/op / 91 bids/sec (was 21.01 / 47.6 and
127.08 / 7.87 — sandbox numbers only, no production claim).
`VELIX_EXPLORER_URL` also accepts a `{tx}` template form. No new
migration, no OpenAPI change; fidelity unchanged 117/4/10.
V26 (merged, PR #17) profiles the
crossing path first (ledger clone-per-transaction was 54% of CPU),
then replaces it with undo-log transactions, adds maintained
book/pending/expiry indexes so matching and expiry/trigger work
touch active orders only, and bumps the toolchain to Go 1.27.5
(`govulncheck` clean). Same benchmark harness: resting median
0.076 ms/op / 13,233 orders/sec, crossing median 0.41 ms/op /
2,438 bids/sec (was 1.21 / 826 and 10.96 / 91 in V25 — sandbox
numbers only, no production claim). Profile, fixes and remaining
compaction-marshal cost in `docs/engine-hotpath.md`. No new
migration, no OpenAPI change; fidelity unchanged 117/4/10.
V27 (merged, PR #18) removes
that remaining compaction cost: compaction writes a delta snapshot
segment (changed records only, dirty-tracked) instead of
marshalling total history every 256 seqs, with the same 255-command
replay bound, checksum/chain-verified recovery, V26-format bases
still loading, and a rebase every 64 segments; PostgreSQL
read-model upserts become dirty-driven too (migration 0027).
Large-history benchmark (`-benchtime 20000x`, sandbox only):
resting 0.847 → 0.071 ms/op, crossing 5.506 → 0.437 ms/op, mean
no longer growing with history. Design and measurements in
`docs/engine-persistence.md`. No OpenAPI change; fidelity
unchanged 117/4/10.
V28 (merged, PR #19) adds a sustained-load
soak harness (`internal/trading/soak_test.go`, env-gated) and fixes
the top measured operational growth issues: the command journal is
pruned behind a 16,384-seq retention window at snapshot compaction
(same transaction as the covering snapshot; durable journal floor,
migration 0028), the delta chain cap rises 64 -> 256 so the rebase
full-marshal spike lands 4x less often (delta apply is O(delta)
now), and restart recovery loads state directly without a
canonical-JSON round trip. Soak (sandbox only): in-memory 200k
commands journal retained 200,000 -> 33,086, heap 2,216 -> 1,192 MB,
recovery 7.67 -> 6.69 s; PostgreSQL 100k commands with invariants
asserted. The soak also found halt commands could never persist on
PostgreSQL (kind check omitted `halt`; fixed in migration 0028).
Hot-state history retention remains the next operational lever,
recorded with numbers. No OpenAPI change; fidelity unchanged
117/4/10.
V29 (branch `v29-hot-archival`, not pushed yet) archives hot-state
history: terminal orders placed more than 8,192 seqs ago and
trades/events beyond the most recent 8,192 evict from hot engine
state at snapshot compaction, in the same transaction as the
snapshot write; active orders never evict. The full record stays
queryable — PostgreSQL read models plus `engine_archived_events`
(migration 0029, incl. client-hash and trade-ordinal columns), an
append-only archive file for the memory store — and history reads
merge archive + hot so API responses, client-id idempotency and
cancel semantics are identical to pre-archival. Delta segments
bump to v2 (evictions + absolute bases); V28 bases load unchanged.
Soak re-run (sandbox only): in-memory 200k commands hot state
bounded at 6,681 orders/symbol, base snapshot 81.4 -> 12.9 MB,
RSS 1,899 -> 1,245 MB, max latency 4.50 s -> 294 ms (rebase
marshal now O(window)), recovery 6.69 -> 6.26 s, invariants pass
incl. merged-history completeness. Design and consumer inventory
in `docs/engine-persistence.md`. No OpenAPI change; fidelity
unchanged 117/4/10.
V30 (branch `v30-pg-txn-batching`, not pushed yet) collapses the
PostgreSQL command path to one atomic commit per command
(measured before: 3.00 commits per resting place, 5.00 per
cancel; after: 1.00, resting 171 -> 538/s, p50 2.58 -> 1.57 ms,
durability settings unchanged) via an ambient unit of work that
ledger, journal append and checkpoint join, plus pipelined
statement batching; fault injection proves all-or-nothing with
idempotent retry. The ledger memory store — measured as the
remaining heap slope, 2.26 KB/command live — now archives
journals/holds/idempotency/outbox beyond 32,768 hot windows to
an append-only file with offset indexes and identical queries
(slope 0.40 KB/command, indexes only). Design and measurements
in `docs/engine-persistence.md`. No migration, no OpenAPI
change; fidelity unchanged 117/4/10.
V31 (branch `v31-history-scaling`, not pushed yet) scales history
queries and bounds archive index memory, measured first at soak
scale (memory archive queries ~1.7 s/200 MB alloc per call;
PostgreSQL history page 136.8 ms to slice 50 rows; archive
indexes 166/415 bytes per record; duplicate `market_data_events`
1.3 rows/command with zero readers). Compact hash+offset indexes
(16 bytes/entry, verified lookups) cut index heap to 48/64 bytes
per record; the memory archive splits per kind with
owner/buyer/seller/maker/taker indexes and append-time candle
buckets; migration 0030 adds PostgreSQL history indexes, SQL
candle/ticker aggregates, indexed fills and SQL order-history
pagination (page 50: 136.8 -> 0.75 ms), and drops the duplicate
`market_data_events` tables. Responses are equivalence-tested
against brute-force merged history on both stores. Design and
measurements in `docs/engine-persistence.md`. No OpenAPI change;
fidelity unchanged 117/4/10.
V32 (branch `v32-concurrency`, not pushed yet) verifies parallel
clients for the first time: the sequential suite was race-clean,
but new adversarial concurrency tests found 39 data-race warnings
from two API-reachable causes (unlocked market reads; returned
orders aliasing live state). Fixes: engine RWMutex with shared
read lock for queries, snapshot-clone order returns, archive I/O
outside the lock, bounded depth aggregation. Double-spend,
raced client order id, cancel-vs-fill, cancel-all/halt vs place
and 32 parallel HTTP clients are asserted in the default suite;
an env-gated parallel harness (8/32/64 clients, both stores)
asserts invariants at every count and records the contention
bound honestly (PostgreSQL throughput flat — one writer mutex +
one commit per command; memory 2,504/1,120/641 ops/s). Design
and measurements in `docs/engine-persistence.md`. No migration,
no OpenAPI change; fidelity unchanged 117/4/10.
V33 (branch `v33-writer-sharding`, not pushed yet) shards the
engine writer per symbol: each symbol has its own shard lock,
state and epoch (journal seq, epoch fencing and halt were
already per-symbol), store checkpoint/archive locks shard the
same way, and no code path holds two shard locks at once.
Cross-symbol commands now run concurrently — proven by a
blocking-store overlap test, not just rates — while same-symbol
ordering and per-command atomicity are unchanged. Two-symbol
parallel throughput rises ~1.4-1.7x on PostgreSQL and ~2-2.9x
on the memory store (8/32/64 clients, invariants at every
count); the remaining cross-symbol serialization is the shared
fee-income balance rows in the ledger, recorded as the next
design lever. Guarantee changes are exact and documented:
`FillsForOrder` is a union of per-symbol snapshots, market
statuses may be as of slightly different instants across
symbols, and all-symbols cancel-all remains sequential
per-symbol commands (never atomic across symbols, now
test-pinned). Design and measurements in
`docs/engine-persistence.md`. No migration, no OpenAPI change;
fidelity unchanged 117/4/10.
V34 (branch `v34-fee-accounts`, not pushed yet) splits settlement
fee income per symbol (`fee_income:velix:<SYMBOL>:<asset>`),
removing the last cross-symbol settlement serialization point
V33 recorded: settlements on different symbols no longer queue
on the shared quote-asset fee row. The legacy shared account
keeps non-symbol fees (transfer/withdrawal) and its pre-V34
balance — nothing is moved; every fee-income total aggregates
by account kind, so totals are identical for the same trade
sequence, and referral payouts allocate across legacy +
per-symbol accounts deterministically. PostgreSQL two-symbol
parallel throughput now beats one-symbol by ~1.9-3.3x
(162/253/199 vs 87/76/82 ops/s at 8/32/64 clients, invariants
at every count; before 76/91/82). Design, inventory, and
measurements in `docs/engine-persistence.md`. No migration, no
OpenAPI change; fidelity unchanged 117/4/10.
Everything left open needs external evidence — KYC/AML decision,
Custodium reserve evidence, legal approval, signed native builds
— and is recorded with its blocker in `docs/coverage-tranche1.md`). Email
delivery is honestly unavailable (outbox intent only). Readiness
reports `trade_ready: false`; live Custodium/testnet funds were not
used. See `AGENTS.md` for phase evidence/limitations,
`docs/admin-cs.md`, `docs/trader.md`, `docs/phase8-strategies.md`,
`docs/runbooks.md`, `docs/phase9-launch-gates.md`, `sdk/README.md`, `docs/withdrawals-treasury.md`, `docs/trading.md`,
`docs/custody-deposits.md`, `docs/auth.md`, and `docs/ledger.md`.

Build note (2026-12-08, v11-verification; art gap fixed in V15):
V10 public site is merged to `main` (`feb4eb1`, PR #1). The frontend
build used to need 8 brand-art `.webp` files in `web/shared/assets/`
(`identity`, `identity-small`, `security`, `security-small`, `trade`,
`trade-small`, `wallet`, `wallet-small`) that were **not tracked in
this repo**: they came from the Velix agent pack ("original static
Chrome & Glass renders retained from V7") and no licence covering
them was found in the pack, so they were deliberately not committed
here, and a fresh clone could not build the frontend until they were
copied in. **V15 fixed this:** the `.webp` files are no longer
imported or needed — 4 original SVG illustrations created for V15
(`web/shared/assets/trade.svg`, `wallet.svg`, `security.svg`,
`identity.svg`) replace them, and a fresh clone now builds with
`npm ci && npm run build` and no pack files (proven by a clean-clone
build in V15). See `docs/verification.md` for the full verification
record and what is still unrun.

V12 (2026-12-08): `ROADMAP.md` added at the repo root. PostgreSQL
integration tests were run locally for the first time (PostgreSQL
16): 143 of 144 tests pass; the one failure is a withdrawals
PostgreSQL read bug, and fresh-database migrations fail at 0016
(`email_outbox` created twice with incompatible schemas) — both
recorded in `docs/verification.md`, not fixed yet. CI is not live:
`.github/workflows/ci.yml` was refused on push (GitHub App 403)
and is not in `main`.

V13 (2026-12-08): both V12 PostgreSQL defects fixed (branch
`v13-postgres-fixes`, not pushed yet). Fresh-database migrations
now apply cleanly (21/21, then "no pending migrations"): migration
0016 renames the Phase 1 `email_outbox` to `auth_email_intent`
(new migration 0021 guards it), and the auth store writes there.
Withdrawals PostgreSQL reads now scan all 29 columns including
the 6 fee columns from migration 0015. Go tests pass 144/144
with live PostgreSQL 16 (was 143/144 in V12). See
`docs/verification.md`. CI is still not live.

V14 (2026-12-08): get CI live (branch `v14-ci-live`, not pushed
yet). The workflow file was recovered from the diverged V11 commit
and two latent bugs fixed: `cmd/migrate` needs `VELIX_DATABASE_URL`
(the V11 file only set `VELIX_TEST_DATABASE_URL`), and the OpenAPI
job imported `yaml` without installing PyYAML. The push was
re-attempted on throwaway branch `v14-ci-test` and refused again
with the same GitHub App 403 — CI is still not live. The manual
install route (full workflow YAML verbatim + web-UI steps +
expected first run) is in `docs/ci-workflow.md`. Every workflow
step was executed by hand and passed: fresh migrate 21/21 twice,
go test 144/144 with live PostgreSQL 16, govulncheck clean, npm
build pass, OpenAPI parses (256 paths). See
`docs/verification.md`.

## Run (local sandbox)
```sh
go run ./cmd/api            # 127.0.0.1:8080, in-memory store (sandbox dev)
curl localhost:8080/healthz
curl localhost:8080/readyz
docker compose up --build   # api + postgres + redis + nats sandbox
cd web && npm ci && npm run build   # vite dev proxies /api,/staff to :8080
```
