# Velix roadmap

Velix is an independent crypto-to-crypto spot exchange, currently in
sandbox and testnet only. This roadmap consolidates the phase plan
previously spread across `README.md`, `AGENTS.md`, and `docs/` into a
single place. It records what has been built, what remains, and what
must happen before any pilot or production launch.

There is no Phase 10 defined yet. Forward work is gated on external
evidence, not on a dated feature schedule, so this document gives
order and exit criteria rather than calendar dates.

## Status at a glance

| Item | Status |
| --- | --- |
| Current phase | Phase 9 complete, plus post-Phase 9 tranches, V10 public site, V11 verification |
| Latest commit reviewed | `7ee7af1` — 7 Dec 2026 (merge PR #2, V11 verification) |
| Environment | Sandbox / testnet only |
| Production | Not production-ready |
| Pilot decision | NO-GO |
| `trade_ready` | `false` |
| Launch gates | 8 of 8 BLOCKED |
| Markets | ETH/USDT and SOL/USDT, disabled by default |
| Deposits, withdrawals, copy / DCA | Disabled by default |
| CI | **Not live** — `.github/workflows/ci.yml` was refused on push twice (GitHub App 403, V11 and V14); manual install route in `docs/ci-workflow.md` |
| PostgreSQL | Integration tests run locally on PostgreSQL 16: 5 of 5 pass, 147/147 Go tests with live PG (V18; V12 found 2 defects, both fixed in V13) — see below |

Markets, deposits, withdrawals, and copy / DCA stay disabled until
the launch gates below clear. `VELIX_ENV=production` is refused in
the current codebase.

## Principles

- **Fail closed.** Default-deny role-based access control (RBAC),
  maker-checker controls for sensitive operations, and
  disabled-by-default money movement. If evidence is missing, the
  feature stays off.
- **Ledger is authoritative.** An exact, append-only ledger is the
  source of truth for funds. Redis and NATS are never authoritative
  for funds or orders.
- **Exactly once for money paths.** Deposit credit, withdrawals,
  and webhook handling are designed for exactly-once processing,
  with a reversal and deficit path for custody events.
- **No real funds before review.** No mainnet signing, no real
  custody, and no public launch before independent security and
  legal review with written sign-off.
- **Evidence over claims.** A phase is not done because code exists.
  Tests, reconciliation evidence, and external reports are the exit
  criteria for the remaining work.

## Completed

### Phase 0 and 1 — Foundation and identity

Foundation, identity and RBAC, customer and staff authentication as
separate realms, fail-closed configuration, PostgreSQL with
migrations, and the Docker sandbox. The API binds to
`127.0.0.1:8080` in Compose.

### Phase 2 — Ledger

Exact ledger: append-only journals, holds, maker-checker
adjustments, and outbox / inbox patterns for reliable delivery.

### Phase 3 — Custody adapter and deposits

Custodium adapter and deposit flow, exactly-once credit, webhook
inbox, and the reversal / deficit path. Deposits are disabled by
default. Custody in the current codebase is a contract double /
sandbox adapter, not a live Custodium integration.

### Phase 4 — Spot matching engine

Spot matching engine for ETH/USDT and SOL/USDT, with a
deterministic price-time order book and atomic settlement. Trading
is disabled by default.

### Phase 5 — Withdrawals, treasury, and reconciliation

Withdrawals with maker-checker controls, treasury sweeps, and
three-way reconciliation. Withdrawals are disabled by default.

### Phase 6 — Trader surface

Trader surface, private API, WebSocket, reports, and notifications.

### Phase 7 — Admin and support surfaces

Admin and customer-support surfaces, tickets, announcements, and
audit search, with separate staff access from the customer realm.

### Phase 8 — Advanced orders and SDKs

Advanced orders, market-maker controls, gated copy trading and
dollar-cost averaging (DCA), and Go and TypeScript SDKs. Copy and
DCA are disabled by default.

### Phase 9 — Launch readiness package

Launch-gate registry, disaster recovery material, security and
legal package, and the pilot decision. The decision recorded at the
end of Phase 9 is NO-GO.

### After Phase 9

Coverage tranche 1, GUI parity work, backend gap closure, and
observability, including session device tracking, monitoring
series, and deposit detail. GUI parity is claimed at 122 of 131
route concepts covered. See Remaining product gaps below for the
balance.

### V10 — Public site (merged PR #1, main `feb4eb1`)

Homepage sections, grouped nav/footer registry, seeded FAQ (7
Q&As), markets Hot / New / Gainers / Losers / Volume tabs,
per-page public actions, and the public read/submit APIs, in all 9
locales (English complete; other locales fall back to English,
flagged unreviewed). See `docs/public-site-v10.md`.

### V11 — Verification (merged PR #2, main `7ee7af1`)

Stale "not pushed" headers fixed, `docs/verification.md` added,
`govulncheck` run for the first time ("No vulnerabilities found"),
brand-art decision documented (8 `.webp` files not tracked — no
licence covers them — so a fresh clone cannot build the frontend
until they are copied from the agent pack). The CI workflow file
was **not** merged: pushing `.github/workflows/ci.yml` was refused
by the GitHub App with 403 "Resource not accessible by
integration", so only the other 5 files merged. CI is not live.

### V12 — Close-out + PostgreSQL verification (this branch)

This `ROADMAP.md` added to the repo root; the CI refusal recorded
in `docs/verification.md` itself (previously only in the commit
message); PostgreSQL integration tests run locally for the first
time. See `docs/verification.md` for the exact results — including
two PostgreSQL defects found by actually running the tests, which
are recorded there as the next fix, not fixed here.

### V13 — PostgreSQL defects fixed (this branch)

Both V12 defects fixed on main `abeeeae` (see
`docs/verification.md` for the exact results): fresh-database
migrations now apply cleanly (21/21, then "no pending
migrations") — migration 0016 renames the Phase 1 `email_outbox`
to `auth_email_intent` (new migration 0021 guards it) and the auth
store writes there — and withdrawals PostgreSQL reads now scan
all 29 columns including the 6 fee columns from migration 0015.
Go tests pass **144/144 with live PostgreSQL 16** (V12: 143/144).
No custody, matching, ledger, RBAC, launch-gate, or UI change.
Screenshots re-captured, no visual regression.

### V14 — Get CI live (this branch)

Workflow file recovered from the diverged V11 commit (branch not
used as a base) and two latent bugs fixed: `cmd/migrate` needs
`VELIX_DATABASE_URL`, and the OpenAPI job needs `pip install
pyyaml`. Push re-attempted on throwaway branch `v14-ci-test` and
refused again with the same GitHub App 403, so **CI is still not
live** — the manual install route (full workflow YAML verbatim +
web-UI steps + expected first run) is now in
`docs/ci-workflow.md`. Every workflow step was executed by hand
and passed (fresh migrate 21/21 twice, go test 144/144 with live
PostgreSQL 16, govulncheck clean, npm build pass, OpenAPI 256
paths). No custody, matching, ledger, RBAC, launch-gate, or UI
change. Screenshots re-captured, no visual regression.

### V15 — Frontend art gap fixed (this branch)

The 8 untracked pack `.webp` brand-art files (no licence covered
them, so a fresh clone could not build the frontend) are replaced
by 4 original SVG illustrations created for this commit
(`web/shared/assets/trade.svg`, `wallet.svg`, `security.svg`,
`identity.svg`; the `-small` imports reuse the same files). All 10
importing Vue files updated; no layout or logic change — the page
now reads flatter/more graphic (flat vector art instead of the
photorealistic 3D "Chrome & Glass" renders) with the layout
identical. Fresh-clone proof: `git clone` of this branch into a
temp dir, `npm ci`, `npm run build` — pass, with no `.webp` files
present. `.gitignore` now excludes `web/shared/assets/*.webp`.
Full verification re-run (gofmt clean, go vet pass, go test 144/144
with live PostgreSQL 16, fresh migrate 21/21 twice, govulncheck
clean, API smoke, OpenAPI 256 paths). Screenshots re-captured,
including a trust-cards shot showing the new art. CI is still not
live (V14 403 stands; `.github/workflows/ci.yml` not in this
commit's scope). No custody, matching, ledger, RBAC, launch-gate,
or production change.

### V16 — Route-coverage gaps closed (this branch)

Audited first: the brief quoted the tranche-1 snapshot (trader
36/1/3, admin 32/2/1), but referral work had already closed
`referral-dashboard`, `rewards` and `admin-growth` — the true
before-state on main `8283c45` was trader 38/1/1, admin 33/2/0,
CS 16/0/0, public 35/5/0 (as served by
`GET /api/v1/public/coverage`). V16 closes the one implementable
gap: admin `gas` is now implemented — dedicated
`GET /staff/v1/admin/gas` (per native network with maker-checker
policy thresholds/top-ups; native balances `unknown`, top-ups
`unavailable` without deployed Custodium custody) — and adds the
trader verification case-submission form (records only; the route
stays partial because KYC is undecided). Admin is now 34/35
implemented, 1 partial, 0 pending. Everything left open needs an
external decision or evidence (KYC/AML provider + legal, Custodium
reserve evidence, legal approval of the drafts, signed native
builds) and is recorded with its blocker in
`docs/coverage-tranche1.md`. Full verification re-run (gofmt clean,
go vet pass, go test 144/144 with live PostgreSQL 16 — now 145
tests with the new gas policy test — fresh migrate 21/21 twice,
govulncheck clean, npm build pass, API smoke, OpenAPI
v1.12.0-sandbox, 257 paths). Screenshots re-captured, including
the new gas tab and verification form. CI is still not live (V14
403 stands; `.github/workflows/ci.yml` not in this commit's scope).
No custody, matching, ledger, RBAC, launch-gate, or production
change.

### V17 — 9-locale E2E verification (this branch, not pushed)

Ran the full route × locale matrix for real: 131 routes × 9
locales = 1,179 cells, each checked in a running browser (Chrome
Headless Shell against the live Vite dev server + Go API) and, for
public routes with a GET endpoint, against the API with
`?locale=`. Baseline was 1,161/1,179 (129/131 per locale); the 18
failures were two public routes with no shell section —
`copy-trader` and `announcement-detail` — whose hash silently
rendered home. Both now have PublicPanel sections rendering real
data (leaders list / published announcements list); the
per-item `#/<slug>/<id>` detail views were still open at the time
(closed in V18, next section). The matrix
also caught unknown `?locale=` values being accepted with a false
fallback flag (`?locale=xx` returned 200 with
`locale_fallback_en:true`; `?locale=en-US` even claimed fallback
for English). All six locale-aware public endpoints now validate
via `i18n.Lookup` and return 400 `invalid_locale` for unknown
values; aliases normalize (`zh` → `zh-CN`, `en-US` → `en`, no
fallback flag). Post-fix full matrix: **1,179/1,179, 131/131 in
every locale**. Key parity 452/452 in all locales, zero missing or
empty; per-locale values identical to English (fa 34, zh-CN 136,
ar 136, tr 139, ru 136, de 150, vi 141, ja 136) include legitimate
acronyms/loanwords (SLA, FAQ, Dashboard in de) plus English
fallback copy — notably the grouped nav titles
(`tradeMenu`/`strategiesMenu`/`eventsMenu`/`moreMenu`) and
`spotTrading`, which are visibly English in the fa/zh-CN
screenshots. No translations were invented and no native-speaker
review is claimed. Full verification re-run (gofmt clean, go vet
pass, go test 146/146 with live PostgreSQL 16 — now 146 tests
with the new locale-validation test — fresh migrate 21/21 twice,
govulncheck clean, npm build pass, API smoke, OpenAPI
v1.12.0-sandbox, 257 paths). Screenshots re-captured, including
fa (RTL) and zh-CN home plus the two fixed routes. CI is still
not live (V14 403 stands; `.github/workflows/ci.yml` not in this
commit's scope). No custody, matching, ledger, RBAC, launch-gate,
or production change.

### V18 — Per-item detail views (this branch, not pushed)

Closed the V17 open item: `#/copy-trader/<id>` and
`#/announcement-detail/<id>` are built in PublicPanel (hash id
parsing, existing backend detail endpoints, honest not-found for
unknown ids). Leader detail: handle, status, followers, local
fills, volume in atomic units, performance unavailable, earnings,
risk disclosure, enabled state — no follow/copy button (no
copy-setup flow exists in the shell). Announcement detail: title,
body, published date, slug, locale-fallback notice — no category
(backend serves none). Lists link to details. 16 new i18n keys ×
9 locales (468/locale, English fallback, unreviewed). New
`TestPublicDetailViewsV18`. Full verification re-run (gofmt clean,
go vet pass, go test 147/147 with live PostgreSQL 16 — now 147
tests — fresh migrate 21/21 twice, govulncheck clean, npm build
pass, API smoke, OpenAPI v1.12.0-sandbox, 257 paths). Locale
matrix re-run: **1,179/1,179, 131/131 in every locale**; detail
routes checked in all 9 locales (known id/slug + unknown id):
**45/45**. Screenshots re-captured, including the two new detail
views with real seeded data. CI is still not live (V14 403 stands;
`.github/workflows/ci.yml` not in this commit's scope). No custody,
matching, ledger, RBAC, launch-gate, or production change.

### V19 — Announcement category (this branch, not pushed)

Closes the V18 open item: announcements had no category field, so
the public list showed a dash and the detail view could not show
one without inventing data. V19 adds the field to the backend
(migration 0022: `category` column, CHECK over `listing`,
`delisting`, `maintenance`, `policy`, `general` — pack vocabulary
from PAGE-SPEC.md, `general` the default for pre-V19 rows) and
serves it in the list, detail and home aggregate; create accepts
a category and a new admin endpoint changes it (unknown category
→ 400). Frontend shows the translated category label in the list
and detail views (5 new i18n keys × 9 locales, 473/locale,
English fallback, unreviewed); the admin content table gains a
Category column and the create form a category select. The V18
demo announcement is now `maintenance`; two more local demo rows
(`listing`, `policy`) were added the same way. Full verification
re-run (gofmt clean, go vet pass, go test 148/148 with live
PostgreSQL 16 — now 148 executions — fresh migrate 22/22 twice,
govulncheck clean, npm build pass, API smoke, OpenAPI
v1.13.0-sandbox, 258 paths). Locale matrix re-run:
**1,179/1,179, 131/131 in every locale**; announcement detail
checked in all 9 locales: **45/45**. Screenshots re-captured,
including the announcements list and detail showing the category.
CI is still not live (V14 403 stands; `.github/workflows/ci.yml`
not in this commit's scope). No custody, matching, ledger, RBAC,
launch-gate, or production change.

### V20 — Full reference-fidelity audit (this branch, not pushed)

Audits all 131 routes against their PAGE-SPEC / PAGE-SPEC-V8 specs
and fixes what the existing backend supports, frontend-only (no Go
change). Spec fidelity: match 10 / partial 111 / blocked 10 →
match 93 / partial 28 / blocked 10 — 83 pages moved partial to
match; the per-page table (route, spec reference, before verdict,
V20 fix or blocker) is in `docs/reference-fidelity.md`. Highlights:
markets favorites; fees network-fee column; status incidents;
`#/help-article/<id>` and `#/event-detail/<id>` routes; copy-trading
search/sort with honest `—` performance columns; order/trade/deposit
detail columns and fills; spot order type + time-in-force; address-
book labels with cooldown; API-key IP allowlist; settings language
save; lead-apply bio/approach/agreement; DCA cards from live
markets; admin surveillance/audit filters; CS assign/escalate/
resolve; referral commission summary; finance policy column. One
wrong label was caught from the V20 screenshot itself: leader cards
showed a hardcoded "strategies disabled" pill even when strategies
were enabled — they now show the leader's real status. 64 new i18n
keys × 9 locales (537/locale, English fallback, unreviewed). Full
verification re-run (gofmt clean, go vet pass, go test 148/148 with
live PostgreSQL 16 — reinstalled on the rebuilt cell — fresh migrate
22/22 twice, govulncheck clean, npm build pass, API smoke, OpenAPI
v1.13.0-sandbox, 258 paths, unchanged). Locale matrix re-run:
**1,179/1,179, 131/131 in every locale**. 67 screenshots re-captured
(1440×900), including the first authenticated trader/admin/support
shots. CI is still not live (V14 403 stands;
`.github/workflows/ci.yml` not in this commit's scope). No custody,
matching, ledger, RBAC, launch-gate, or production change.

### V21 — Backend gaps from the V20 audit (this branch, not pushed)

Closes the V20 backend gaps implementable without external evidence
and wires the frontend to them: market creation (disabled),
rewards-claim (recorded, never paid), campaign-join (participation
only), cancel-all orders, copy/transfer previews (read-only), profile
timezone, API-key expiry + rotate, address-book edit-label, closure
reason, blacklist network, KB category, audit event IDs, CS lookup
type/reference/network, order-history server-side date range,
per-record admin + CS reads (verification cases, copy subscriptions,
DCA plans, strategy runs), per-referral reward, link-ticket, SLA
breach drilldown, OpenAPI served at `GET /openapi.yaml` + deposit
explorer-URL config (`VELIX_EXPLORER_URL`, empty by default; no URL
ever guessed). Spec fidelity: match 93 / partial 28 / blocked 10 →
match 110 / partial 11 / blocked 10 — 17 pages moved partial to
match; the per-page table is in `docs/reference-fidelity.md`. Left
open: create-role (needs a custom-role store + RBAC redesign, not
faked) and the 11 remaining partial pages (copy-trading/copy-trader
performance values, verification KYC, user-detail ledger links,
verification-queue KYC, roles, webhooks attempts, monitoring alerts,
CS user/order/withdrawal detail gaps) plus the 10 blocked-external
pages. 37 new i18n keys × 9 locales (574/locale, English fallback,
unreviewed). Full verification re-run (gofmt clean, go vet pass, go
test 166/166 with live PostgreSQL 16 — fresh migrate 25/25 twice,
govulncheck clean, npm build pass, API smoke incl. a 41-check live
endpoint smoke, OpenAPI v1.14.0-sandbox, 273 paths). Locale matrix
re-run: **1,179/1,179, 131/131 in every locale**. Screenshots
re-captured (1440×900), including every page changed/wired in V21.
CI is still not live (V14 403 stands; `.github/workflows/ci.yml`
not in this commit's scope). No custody, matching, ledger, RBAC,
launch-gate, or production change. One real bug found and fixed by
the V21 smoke: API-key creation with no scopes/allowlist returned
500 on PostgreSQL (nil slices hit NOT NULL columns — pre-existing);
the service now normalises both to empty arrays, covered by
`TestPostgresAccountStore`.

### V23 — Polish and hardening (this branch, not pushed)

Fixes the known defects and small gaps left by V20–V22, in priority
order, without touching the 4 partial / 10 blocked external-evidence
pages (spec fidelity stays match 117 / partial 4 / blocked 10): CS
investigation stale state cleared on failed lookup and tab switch;
register/staff-provision body `locale` validated like `?locale=`
(400 `invalid_locale` on unknown values, aliases normalised);
API-key active count now excludes expired keys; OpenAPI served as
JSON too (`GET /api/openapi.json`) — which exposed four pre-existing
duplicate path keys in the YAML (PyYAML had silently overwritten
them), now merged; CS per-record strategy endpoints redacted like
the overview; trader-shell header shows the signed-in user's email +
Sign out from the real session endpoint; the first frontend tests
(11, Node's built-in runner — npm cannot install new packages in
this environment, so Vitest was not used); PostgreSQL 17.12 verified
locally (PGDG repo; cluster 17/main on port 5433): fresh migrate
26/26, full suite 184/184, same as PostgreSQL 16. The V22
invalid-locale 500s were investigated and could not be reproduced on
PG16/PG17 with seeded data (most likely a transient restart-window
pool failure); locked in by an extended regression test (alias probes
on all six locale-aware endpoints). No new migration, no new i18n
keys (595/locale). Full verification re-run (gofmt clean, go vet
pass, go test 178+7 without PG and 184/184 with live PostgreSQL 16
and 17, fresh migrate 26/26 twice per version, govulncheck clean,
npm build + npm test 11/11 pass, API smoke 42/42, OpenAPI
v1.16.0-sandbox, 279 paths). Locale matrix re-run: **1,179/1,179,
131/131 in every locale**. Screenshots re-captured (1440×900),
including every changed behaviour. CI is still not live (V14 403
stands; `.github/workflows/ci.yml` not in this commit's scope). No
custody, matching, launch-gate, or production change.

### V24 — Developer experience + repo hygiene (merged, PR #15)

Closes the remaining implementable non-external items without
touching the 4 partial / 10 blocked external-evidence pages (spec
fidelity stays match 117 / partial 4 / blocked 10): DCA create
form with a live-market picker (only `enabled_sandbox` markets
selectable, disabled/halted shown with status and disabled;
backend rejects disabled-market DCA plans too); repo policy files
(`SECURITY.md`, `CONTRIBUTING.md`, issue + PR templates under
`.github/` — not `workflows/`; no `LICENSE`, that choice is still
the owner's and remains open); frontend tests grown 11 → 22
(picker/favorites logic, announcement category labels);
fresh-clone proof of the documented quickstart; and a repeatable
sandbox matching-engine benchmark (`internal/trading/bench_test.go`,
medians: resting 21.01 ms/op / 47.6 orders/sec, crossing
127.08 ms/op / 7.87 bids/sec on AMD EPYC 9D25 — sandbox numbers
only, full-state snapshot per placement is the measured
bottleneck, no production claim). 6 new i18n keys (601/locale,
English fallback, unreviewed); no new migration; OpenAPI unchanged
v1.16.0-sandbox, 279 paths. Full verification re-run (gofmt clean,
go vet pass, go test 178+7 without PG and 185/185 with live
PostgreSQL 16, fresh migrate 26/26 twice, govulncheck clean, npm
build + npm test 22/22 pass, API smoke 17/17). Locale matrix
re-run: **1,179/1,179, 131/131 in every locale**. Screenshots re-captured (1440×900),
including the DCA picker. CI is still not live (V14 403 stands;
`.github/workflows/ci.yml` not in this commit's scope; templates
push acceptance is a push-time check). No custody, launch-gate, or
production change.

### V25 — Matching-engine persistence (merged, PR #16)

Kills the full-state snapshot bottleneck V24 measured, without
touching the 4 partial / 10 blocked external-evidence pages (spec
fidelity stays match 117 / partial 4 / blocked 10). The command
journal was already appended durably before apply, so `SaveState`
is now a checkpoint: full snapshot only every 256 seqs
(compaction), PostgreSQL read models upserted incrementally
(changed rows only, payload-hash diff). Design and crash-recovery
semantics in `docs/engine-persistence.md`; restart recovery
equivalence, replay idempotence, crash-after-append recovery and
corruption rejection are tested. Same benchmark harness/parameters:
resting median 1.21 ms/op / 826 orders/sec (was 21.01 / 47.6),
crossing median 10.96 ms/op / 91 bids/sec (was 127.08 / 7.87) —
sandbox numbers only, no production claim; remaining costs are the
ledger memory-store clone-per-transaction and book scans, recorded
honestly. `VELIX_EXPLORER_URL` also accepts a `{tx}` template form
(base form unchanged). No new migration, no OpenAPI change, no new
i18n keys (601/locale). CI is still not live (V14 403 stands;
`.github/workflows/ci.yml` not in this commit's scope). No custody,
launch-gate, or production change.

### V26 — Engine hot-path round 2 + toolchain bump (merged, PR #17)

Profile first (`docs/engine-hotpath.md`): ledger
clone-per-transaction was 54% of crossing-path CPU; book and
expiry/trigger history scans were ~2% each. Fixes, in measured
order: undo-log ledger memory transactions (+ hold/adjustment
indexes), maintained book/pending/expiry indexes so matching and
expiry/trigger processing touch active orders only, settlement
journal-id by recorded trade index, and Go 1.27.5 toolchain
(`govulncheck` clean — the V25 stdlib findings are gone). Price-time
priority, iceberg requeue, expiry due-queue and trigger order are
locked in by new tests; restart recovery stays byte-identical.
Same benchmark harness: resting median 0.076 ms/op / 13,233
orders/sec (was 1.21 / 826), crossing median 0.41 ms/op / 2,438
bids/sec (was 10.96 / 91) — sandbox numbers only, no production
claim; remaining measured cost is snapshot compaction marshal at
large history, recorded honestly. No new migration, no OpenAPI
change, no new i18n keys (601/locale); fidelity unchanged
117/4/10. CI is still not live (V14 403 stands). No custody,
launch-gate, or production change.

### V27 — Snapshot compaction cost (merged, PR #18)

Measure first (`docs/engine-persistence.md`): at 20,000 crossing
iterations the full snapshot is 67.3 MB, marshal ~744 ms +
checksum ~78 ms every 256 seqs, so mean latency grew with history
while p50 stayed flat; PostgreSQL additionally hash-diffed every
order/trade per save (ask p50 18.2 → 49.6 ms from 1,000 to 3,000
iterations). Fix: delta snapshot segments (dirty-tracked changed
records only, checksum + prev_seq chain, rebase every 64 segments,
migration 0027 incl. demo-schema twin), dirty-driven PostgreSQL
read-model upserts, V26-format bases still load, replay bound
unchanged at 255 commands, torn/corrupt segments rejected.
Benchmark (sandbox only): 2000x medians resting 0.185 → 0.067
ms/op, crossing 0.988 → 0.257 ms/op same-day; 20000x resting
0.847 → 0.071 ms/op, crossing 5.506 → 0.437 ms/op; PostgreSQL
3,000 crossing iterations ask mean 63.5 → 3.79 ms, flat vs
history. No OpenAPI change, no new i18n keys (601/locale);
fidelity unchanged 117/4/10. CI is still not live (V14 403
stands). No custody, launch-gate, or production change.

### V28 — Sustained-load soak + operational growth fixes (merged, PR #19)

Env-gated soak harness (`internal/trading/soak_test.go`):
deterministic resting/crossing/cancel mix, 16 accounts, both
markets, sampling throughput/latency drift, heap/RSS/goroutines,
journal/snapshot/read-model growth and restart recovery, with
asserted invariants (trial balance, non-negative balances,
uncrossed book, identical recovered state). Baseline: in-memory
200k commands p50 flat but rebase windows collapsed throughput
(11k -> 2.3k cmd/s, max 4.40 s), journal retained all 200k,
heap 2,216 MB, recovery 7.67 s; PostgreSQL 100k commands at
72 cmd/s (transaction-count bound), journal 105.7 MB, recovery
29.13 s. Fixes: journal pruning behind a 16,384-seq retention
window in the compaction transaction (durable floor, migration
0028 incl. demo twin), delta chain cap 64 -> 256 with O(delta)
apply, `LoadState` recovery fast path; halt-kind PostgreSQL bug
found by the pruning test and fixed in 0028. After: in-memory
journal 33,086 retained, heap 1,192 MB, recovery 6.69 s,
invariants pass on both stores. Hot-state history archival and
segmented base rewrite recorded as next levers. No OpenAPI
change, no new i18n keys (601/locale); fidelity unchanged
117/4/10. CI is still not live (V14 403 stands). No custody,
launch-gate, or production change.

### V29 — Hot-state history archival (this branch, not pushed)

Bounded hot window: terminal orders placed >8,192 seqs ago and
trades/events beyond the most recent 8,192 evict from hot engine
state at snapshot compaction, atomically with the snapshot write
(same PostgreSQL transaction / locked memory swap); active orders
never evict. Full record remains in PostgreSQL read models +
`engine_archived_events` (migration 0029 incl. demo twins,
client-hash + trade-ordinal columns) or the memory store's
append-only archive file; service history reads merge archive +
hot (hot wins) so orders/detail/fills/own+recent trades/ticker/
candles/events, client-id idempotency and cancel semantics are
identical to pre-archival. Delta segments v2 carry evictions and
absolute bases; V28 full-history bases load unchanged and archive
on first compaction. Consumer inventory in
`docs/engine-persistence.md`. Soak re-run (sandbox only):
in-memory 200k hot orders bounded 6,681/symbol (73,319 archived),
base snapshot 81.4 -> 12.9 MB, RSS 1,899 -> 1,245 MB, max latency
4.50 s -> 294 ms, recovery 6.69 -> 6.26 s, invariants pass incl.
merged orders = placed. Remaining heap slope is ledger memory
store + delta chain + journal window, recorded. No OpenAPI
change, no new i18n keys (601/locale); fidelity unchanged
117/4/10. CI is still not live (V14 403 stands). No custody,
launch-gate, or production change.

### V30 — One atomic commit per command + ledger archival (this branch, not pushed)

PostgreSQL per-command cost was transaction-count bound
(measured: resting 3.00 commits 171/s p50 2.58 ms, crossing
3.50/cmd, cancel 5.00 commits). Commands now run in one ambient
unit of work: ledger hold + journal append + checkpoint/read
models commit atomically once per command, with pipelined
statement batching; durability settings unchanged, atomicity
stronger (fault-injection tested). After: resting 1.00 commits
538/s p50 1.57 ms, crossing pair 2 commits 145 pairs/s, cancel
1.00 commits 420/s. Heap slope decomposition showed the ledger
memory store was the remaining growth (2.26 KB/command live);
it now archives journals/holds/idempotency/outbox beyond 32,768
hot windows to a JSON-lines file with offset indexes, queries
identical (slope 0.40 KB/command, indexes only). No migration,
no OpenAPI change, no new i18n keys (601/locale); fidelity
unchanged 117/4/10. CI is still not live (V14 403 stands). No
custody, launch-gate, or production change.

### V31 — History query scaling + archive index bounding (this branch, not pushed)

Measured at soak scale first: memory archive queries
unmarshalled the whole interleaved archive file per call
(~1.7 s, ~200 MB alloc; fills 3.35 s), PostgreSQL history page
50 cost 136.8 ms/9.1 MB, archive indexes 166 (trading) / 415
(ledger) bytes per record, duplicate `market_data_events`
1.3 rows/command with zero readers. Fixes: compact
hash+offset archive indexes (16 B/entry, verified lookups;
48/64 bytes per record), per-kind memory archive with
owner/buyer/seller/maker/taker indexes + candle buckets,
migration 0030 PostgreSQL history indexes + SQL aggregates +
indexed fills + SQL order-history pagination (page 50
136.8 -> 0.75 ms), duplicate write retired and tables dropped.
Equivalence vs brute-force merged history test-proven on both
stores. Soak invariants PASS both stores; benchmark p50
unchanged. Migration 0030, no OpenAPI change, no new i18n keys
(601/locale); fidelity unchanged 117/4/10. CI is still not
live (V14 403 stands). No custody, launch-gate, or production
change.

### V32 — Concurrency verification + fixes (this branch, not pushed)

First parallel-client verification (V24-V31 load work was
sequential). The existing suite was race-clean but sequential;
new barrier-synchronized adversarial tests found 39 data-race
warnings from two API-reachable root causes: `Markets`/`Market`
read engine maps without the mutex, and returned orders aliased
live state that handlers marshal after unlocking. Fixes: engine
`RWMutex` with shared read lock for pure queries, snapshot-clone
order returns, archive I/O moved outside the lock, `Depth`
aggregation bounded at the limit-th level. Adversarial tests
(default suite): same-account double-spend exactness, raced
client order id applied once, cancel-vs-fill single outcome,
cancel-all/halt vs place, 32 parallel HTTP clients. Parallel
harness (env-gated, 8/32/64 clients, invariants at every count):
PostgreSQL throughput flat vs client count (single writer mutex
+ one commit per command is the bound; latency queues linearly);
memory store 2,504/1,120/641 ops/s at 8/32/64 after the
query-lock fixes (64 clients previously did not finish). No
migration, no OpenAPI change, no new i18n keys (601/locale);
fidelity unchanged 117/4/10. CI is still not live (V14 403
stands). No custody, launch-gate, or production change.

### V33 — Per-symbol writer sharding (this branch, not pushed)

Design first (`docs/engine-persistence.md` V33): journal seq,
epoch fencing, halt, snapshot/delta/archive and cancel-all were
already per-symbol; the global pieces were the service writer
mutex, the state/epoch/halt/fee maps, and store mutexes held
across checkpoint I/O. V33 shards all of them per symbol (fee
overrides copy-on-write, halted status via atomic mirror, store
cache/archive locks per symbol); multi-symbol operations process
symbols sequentially, never holding two shard locks, so lock
order is acyclic. Adversarial tests (default suite):
blocking-store overlap proof both directions with same-symbol
serialization preserved, cross-symbol double-spend exactness
(ledger alone arbitrates), halt isolation, per-symbol cancel-all
semantics pinned, reversed account/symbol orderings without
deadlock, parallel two-symbol recovery byte-identical per
symbol. Parallel harness extended to two symbols: PG two-symbol
79/75/66 -> 121/126/94 ops/s at 8/32/64 clients, memory
2,894/1,936/802 -> 5,869/4,013/2,303; remaining cross-symbol
bound is the shared fee-income balance rows (account-taxonomy
change, recorded, not done). Guarantee changes documented
exactly: `FillsForOrder` per-symbol snapshots, cross-symbol
status instants, all-symbols cancel-all sequential (unchanged
in fact). No migration, no OpenAPI change, no new i18n keys
(601/locale); fidelity unchanged 117/4/10. CI is still not
live (V14 403 stands). No custody, launch-gate, or production
change.

### V34 — Per-symbol fee accounts (this branch, not pushed)

Inventory first (`docs/engine-persistence.md` V34): settlement
was the only symbol-scoped fee writer; transfer/withdrawal fees
and referral payout are not. Settlement fees now post to
`fee_income:velix:<SYMBOL>:<asset>`; the legacy
`fee_income:velix:<asset>` account keeps non-symbol fees and
its pre-V34 balance (no balance movement), and every total
reader already aggregates by kind, so `fee_income_atomic`
totals are identical for the same trade sequence. Referral
payout allocates its debit across legacy + per-symbol accounts
(legacy first, then account-ID order) in one balanced journal;
insufficient total still fails nonnegative. Settlement without
a symbol is a validation error, never a silent legacy fallback;
the settlement idempotency hash deliberately excludes the
symbol so pre-V34 journals replay cleanly during recovery.
Tests: per-symbol separation + legacy untouched + totals,
payout allocation/replay/insufficient, real two-symbol fills.
Parallel harness before/after (8/32/64 clients, invariants
everywhere): PG two-symbol 76/91/82 -> 162/253/199 ops/s, now
~1.9-3.3x one-symbol (87/76/82 after); memory unchanged within
variance (global ledger mutex). Sequential benchmark no
regression vs same-day V33 worktree. No migration (accounts
created lazily), no OpenAPI change, no new i18n keys
(601/locale); fidelity unchanged 117/4/10. CI is still not
live (V14 403 stands). No custody, launch-gate, or production
change.

## Remaining product gaps

Route coverage as recorded in the repository's own coverage docs.
This is a small remainder, and most pending items depend on an
external provider rather than on missing application code.

| Surface | Implemented | Partial | Pending | Total |
| --- | ---: | ---: | ---: --- | ---: |
| Trader | 38 | 1 | 1 | 40 |
| Admin | 34 | 1 | 0 | 35 |
| Customer support | 16 | 0 | 0 | 16 |
| Public | 35 | 5 | 0 | 40 |
| All routes in registry | — | — | — | 131 |

The route registry lists 131 routes in total: 40 public, 40
trader, 35 admin, and 16 customer support.

Pending and partial items called out in the repo include:

- Reserve evidence from Custodium (trader `reserve-inclusion`
  pending, public `reserves` partial)
- Verification / Know Your Customer (KYC) flow — provider and
  approach undecided (trader `verification` and admin
  `verification-queue` partial, records only)
- Legal approval of the terms / privacy / risk-disclosure drafts
  (public, partial)
- Signed native builds (public `download`, partial)

Gas balance visibility is no longer on this list: V16 gave the gas
station its own endpoint with maker-checker policy thresholds/
top-ups per native network; native balances stay `unknown` and
top-ups `unavailable` without deployed Custodium custody (see
`docs/coverage-tranche1.md`).

Verification gaps found in V12 (see `docs/verification.md` for
exact commands and outcomes) — **both fixed in V13**:

- **Fresh-database migrations fail at 0016 — FIXED in V13.**
  Migration `0002_auth.sql` creates `email_outbox` with the Phase 1
  schema, and `0016_email_outbox.sql` created the same table again
  with the incompatible email-tranche schema, with no `IF NOT
  EXISTS`, rename, or drop. A fresh `go run ./cmd/migrate` stopped
  at 0016. The two Go stores also disagreed: `internal/auth`
  inserted the Phase 1 columns, `internal/email` the tranche
  columns. V13: 0016 renames the Phase 1 table to
  `auth_email_intent` (guarded on the `realm` column), the auth
  store writes there, and new migration 0021 guards the table.
  Fresh migrate now applies 21/21.
- **Withdrawals PostgreSQL read fails — FIXED in V13.**
  `TestPostgresWithdrawalRoundTrip` failed: `wdCols` in
  `internal/withdrawals/postgres.go` selects 29 columns but
  `scanWithdrawal` scanned only 23 — the 6 fee columns added by
  migration 0015 were never read. Any PostgreSQL read of a
  withdrawal failed the same way. V13: the scan reads all 29
  columns, and the round-trip test asserts the fee fields.
- **CI is not live.** The workflow file exists only locally (V11
  branch, then V14 branch); it was refused on push twice (403).
  V14 fixed two latent bugs in it and documented the manual install
  route in `docs/ci-workflow.md`.
- **PostgreSQL version note.** Local verification ran on
  PostgreSQL 16 (Ubuntu package); the repo targets PostgreSQL 17
  in Compose/CI. The two defects above are version-independent
  (schema/code mismatches), but a PostgreSQL 17 run is still
  unproven locally.

Frontend coverage is thinner than backend coverage: the web app
has no frontend test files, only typecheck and build scripts.
Backend tests total 147 Go test functions; with live PostgreSQL
(V18) **147 pass** (V12: 143 pass, 1 failed on withdrawals).

Internationalisation ships 9 locales — en, fa, zh-CN, ar, tr, ru,
de, vi, ja — with 468 keys each. The strings are noted in the
repo as unreviewed and should be reviewed before any public pilot.

## Launch gates — the critical path

All eight gates in `docs/phase9-launch-gates.md` are BLOCKED, with
no external evidence attached. No pilot, and no change to
`trade_ready`, until every gate has evidence and a named approver.

| # | Gate | Status | Evidence needed to clear |
| --- | --- | --- | --- |
| 1 | Security review | BLOCKED | Independent review report and remediation sign-off |
| 2 | Penetration test | BLOCKED | External pentest report, findings remediated or accepted in writing |
| 3 | Custody reconciliation evidence | BLOCKED | Live Custodium reconciliation evidence, not the sandbox adapter |
| 4 | Legal and compliance approval | BLOCKED | Approved legal package, operating entity and jurisdiction chosen |
| 5 | Funded testnet qualification | BLOCKED | Funded testnet run with deposits, trading, and withdrawals exercised end to end |
| 6 | Disaster recovery drill | BLOCKED | DR drill executed on real infrastructure, with results recorded |
| 7 | Key ceremony and operations readiness | BLOCKED | Documented key ceremony and on-call / operations runbooks proven in a drill |
| 8 | Written launch sign-off | BLOCKED | Written sign-off covering gates 1–7 |

Legal drafts in the repo are currently unapproved. KYC /
anti-money laundering (AML) is undecided, and no operating entity
or jurisdiction has been chosen. Those decisions are
prerequisites for gate 4 and for selecting a KYC provider for the
remaining product gaps.

## Path to pilot

Work in this order. Each step unblocks the next, and none of them
is a new feature phase.

1. **Decide the operating basis.** Choose the operating entity and
   jurisdiction, decide the KYC / AML approach and provider, and
   get the legal drafts reviewed and approved. This unblocks gate
   4 and the verification gap above.
2. **Stand up real verification.** The two PostgreSQL defects
   found in V12 are fixed in V13 (migration 0002/0016
   `email_outbox` conflict and the withdrawals scan mismatch).
   Remaining: get the CI workflow file installed by the manual
   route in `docs/ci-workflow.md` (the GitHub App refuses
   `.github/workflows/` pushes — V11 and V14 both 403) and confirm
   a run in the Actions tab, and re-run the PostgreSQL integration
   tests (preferably on PostgreSQL 17). `govulncheck` is clean
   (V11, re-run clean in V13 and V14). The current record is local
   verification on PostgreSQL 16 with 144/144 tests passing
   (V13, re-verified V14).
3. **Qualify custody on testnet.** Replace the contract double
   with a live Custodium sandbox / testnet integration, fund it,
   and produce reconciliation evidence for gate 3 and a funded
   qualification run for gate 5.
4. **Commission independent assurance.** Book and complete the
   security review (gate 1) and penetration test (gate 2),
   remediate findings, and record accepted risk in writing where
   remediation is deferred.
5. **Prove operations.** Run the disaster recovery drill on real
   infrastructure (gate 6), complete the key ceremony, and
   exercise operations runbooks (gate 7).
6. **Decide the pilot in writing.** Re-score all eight gates
   against attached evidence. Only then consider changing the
   pilot decision from NO-GO and setting `trade_ready` for a
   limited, invite-only pilot with markets and money movement
   enabled for that pilot scope only.

A pilot is not a production launch. Pilot scope, limits, eligible
users, and rollback criteria should be written down as part of
gate 8.

## Beyond pilot

No Phase 10 is defined in the repository, and none is committed
to here. The following are considerations for after a successful
pilot, not commitments, and each needs its own design, review,
and gate assessment before work starts:

- Additional trading pairs beyond ETH/USDT and SOL/USDT
- Live Custodium production integration and mainnet signing, with
  its own key ceremony and reconciliation requirements
- Production infrastructure, monitoring, and support operations
  at scale
- Reviewed translations for the 9 shipped locales
- A LICENSE file and public contribution and security policies —
  the repo currently has no license, `CONTRIBUTING`,
  `CODE_OF_CONDUCT`, or `SECURITY` file, so rights to use or fork
  the code are unstated until that is resolved

## Non-goals for now

- No mainnet trading or real-funds custody
- No public launch, listing, or marketing of a live exchange
- No new product surfaces beyond the trader, admin, and support
  realms already built
- No enabling of markets, deposits, withdrawals, or copy / DCA by
  default

## How this roadmap is updated

Update this file in the same change that changes the facts: a
phase completing, a coverage count moving, or a launch gate
changing status. A gate moves out of BLOCKED only when its
evidence is linked from `docs/phase9-launch-gates.md`, not on the
basis of code merged alone. If a future phase is defined, add it
here as Phase 10 with its exit criteria before work on it starts.

---

*Repository: https://github.com/zeroexlive/Velix — status in this
document reflects main `abeeeae` (merge PR #3, V12 close-out),
plus the V13 PostgreSQL fixes on branch `v13-postgres-fixes`, 8 Dec 2026.*

