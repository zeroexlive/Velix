# V10 public site — 2026-12-08 (merged: PR #1, main `feb4eb1`)

Sandbox only. Launch gates BLOCKED, pilot NO-GO, markets/deposits/
withdrawals/copy/DCA disabled by default. This implements the
pack v10 public-site contract (`PUBLIC-SITE-V10.md`) on top of HEAD
`1448e2f`, merged to `main` as `feb4eb1` via PR #1 (branch
`v10-public-site`, remote commit `754e0dd`). It does not change
custody, matching, ledger, RBAC, or any launch gate, and it does
not enable production.

## Gap analysis (what the repo already had vs what V10 required)

The 9 V10 routes were already in `internal/routes/registry.json` and
`screens.json` (131/131 match), and their backend surfaces already
existed from the public-site tranche (`docs/public-site.md`, public
35/5/0) and the demo tranche (`docs/demo-trading.md`):

| V10 item | Already present | Gap this branch closed |
|---|---|---|
| 9 routes in registry | Yes, all 9 slugs/routes | None — verified, not re-added |
| Public APIs `GET /api/v1/public/{announcements,faq,careers,community,downloads,network-status}`, `POST verify-channel/inquiries/feedback` | Yes, all of them | None — verified present; see below for the two extensions |
| Homepage sections | Partial: hero, shortcuts, announcement strip, markets table, trust, community, app, FAQ, CTA, footer existed in `AppShell.vue`/`HomeMarketing.vue` | Section order kept; markets tabs, FAQ source, footer registry fixed (below) |
| Navbar | Flat links to `#public`/`#trade` anchors; no menus | Grouped menus (Trade, Strategies, Events, More) from one registry, keyboard-accessible `<details>`; primary Buy crypto / Markets |
| Hero CTAs | Create account → `#auth`, Explore markets → `#public` | Explore markets → `#/markets`; Create account stays `#auth` (shell auth section = `/register` surface, canonical route recorded in `publicNav.ts`) |
| Product shortcuts | 4 cards, referral always shown, links to `#trade`/`#referral` | Wired to registry routes; referral shortcut gated by program config (`referral_commission.enabled`, default off → hidden) |
| Markets tabs | Spot / Favorites / USDT | V10 tabs Hot / New / Gainers / Losers / 24h volume, via `?tab=` on `GET /api/v1/public/markets` |
| Markets ranking/sparklines | No ranking, no sparklines | Ranking rule documented per tab; every metric null until local trades exist; sparklines marked unavailable (no local candles yet) |
| FAQ | Published CMS FAQ only; empty when none published | Pack's 7 seeded Q&As added as `seeded_faq` (English only, `locale_fallback_en` flagged); published FAQ stays separate in `faq` |
| Footer | Hardcoded, missing Spot trading, referral in Products | Rebuilt from `FOOTER_GROUPS` in `web/shared/publicNav.ts`: Company / Products (incl. Spot trading) / Services (incl. Referral) / Events & community / Trust & support |
| Demo trading page | Generic table; demo terminal lived below in `DemoPanel` | Open demo terminal (scrolls to `#demo`) + Reset demo balance (confirm, `POST /api/v1/demo/reset`, demo namespace only) |
| Buy crypto page | Generic table | View deposit guide (`#trade`) + Explore spot markets (`#/markets`) actions |
| Careers page | Generic table | Contact recruiting action (honest unavailable when unconfigured) |
| Network status page | Table without Confirmations/Updated | Confirmations + Updated columns, Refresh button, View system status button |
| Community page | Generic table | Verify a channel + View announcements actions |
| Feedback / inquiry forms | Subject/message/contact/consent, no category | Category field added and sent; feedback no longer requires a subject (V10 fields are category/message/contact email) |
| i18n | 419 keys × 9 locales | +25 keys × 9 locales = 444/locale; English complete, other locales use the English value for the new keys, listed in `V10_FALLBACK_EN_KEYS` and marked unreviewed here (never presented as translated) |

## Backend changes

- `internal/platform/web/public_site_v10.go` (new): `GET /api/v1/public/home`
  aggregate (published announcements with locale fallback, local markets,
  published events/channels, seeded FAQ, `trade_ready:false`,
  `launch_gates:blocked`), `seededFAQ` (7 Q&As verbatim from the pack),
  `marketTabs` ranking definitions, `marketTabRows` (null metrics).
- `internal/platform/web/public_handlers.go`: `GET /api/v1/public/faq`
  now also returns `seeded_faq` (+ source, locale, fallback flag);
  `faq` is unchanged (published only). Intake: feedback subject optional
  (defaults to "Product feedback"), category ≤100, contact email ≤254.
- `internal/platform/web/trading_handlers.go`: `GET /api/v1/public/markets`
  accepts `?tab=hot|new|gainers|losers|volume` (default `hot`, unknown
  tab → 400 `validation_failed`), returns `tab`, `tab_rows`,
  `ranking`, `ranking_data_available:false`. `markets` field unchanged.
- `api/openapi.yaml`: version 1.11.0-sandbox; documents `/api/v1/public/home`,
  the markets `tab` parameter, `seeded_faq`, and feedback's subject rule.

## Frontend changes

- `web/shared/publicNav.ts` (new): `NAV_MENU`, `NAV_PRIMARY`,
  `HERO_CTAS`, `PRODUCT_SHORTCUTS`, `FOOTER_GROUPS` per
  `PUBLIC-SITE-V10.md`, plus the shell-resolution rule (public →
  `#/<slug>`, trader → `#trade`, register/login → `#auth`) and
  `V10_FALLBACK_EN_KEYS`.
- `web/shared/AppShell.vue`: grouped nav menus, hero CTAs, registry
  product shortcuts, referral gating via `/api/v1/public/fees`.
- `web/shared/HomeMarketing.vue`: homepage now loads from
  `/api/v1/public/home` + markets tabs; FAQ shows published FAQ first,
  seeded FAQ when none published; footer from `FOOTER_GROUPS`.
- `web/shared/PublicPanel.vue`: V10 markets tabs, seeded FAQ fallback,
  category on intake forms, per-page actions listed above.
- `web/shared/i18n/messages.json`: 419 → 444 keys/locale (25 new).

## What is still stub / unavailable (explicitly)

- Markets tabs rank by local data, but there is no local 24h data:
  `last_trade`, `change_24h`, `volume_24h`, `listed_at`, sparklines are
  all null/unavailable. No Ourbit ticker/24hr/depth/trades are used for
  any tab; reference price/candles remain on the existing reference
  endpoint only, off by default.
- Seeded FAQ is English only; the other 8 locales fall back to English
  and are flagged `locale_fallback_en`. Full 9-locale FAQ translation
  and native review are not done.
- Careers has no published roles and no recruiting contact configured;
  Contact recruiting reports unavailable. Community has no verified
  channels until CMS publishes them. Downloads has no native release;
  no QR or app-store links are shown. Legal pages remain drafts;
  reserves have no evidence. All per the existing gates.
- Trader nav entries (`/app/spot`, `/copy-portfolio`, `/dca-plans`,
  `/lead-dashboard`) resolve to the `#trade` shell section because
  `TraderPanel` is one section, not hash-routed per page. The canonical
  route is preserved in the registry for a future per-page router.
- The `.webp` brand art imported by the shell (`trade.webp`, etc.) is
  not tracked in the repo (local-only in prior tranches); a clean clone
  cannot run `npm run build` until those files are present. See
  Verification below. No art was copied into this branch.

## Verification

Run on this branch, 2026-12-08, in `~/workspace/velix-v10`:

- `go vet ./...` — pass (exit 0). Go 1.27.4 was downloaded to
  `~/workspace/tools/go1.27.4` (no Go was installed on the cell);
  module deps downloaded from the proxy on first run.
- `go test ./...` — pass, all 23 testable packages ok, exit 0.
  144 `func Test…` in total (was 143; +1 `TestPublicSiteV10`).
  `TestPublicSiteV10` alone: PASS (home aggregate, seeded FAQ ×7,
  all five markets tabs with null metrics, bad tab 400, feedback
  without subject 201, inquiry without subject 400).
- `gofmt -l internal/platform/web/` — only
  `email_handlers.go` flagged (trailing blank line, pre-existing at
  HEAD, untouched by this branch). The two files this branch edited
  were gofmt-formatted (this re-aligned the pre-existing `pages` map
  in `public_handlers.go`; see diff).
- `npm ci` in `web/` — pass (exit 0). `npm run build`
  (`vue-tsc --noEmit && vite build`) — pass, exit 0, three entries
  built. First build failed typecheck with 4 strict-index errors in
  the new code (`Record<string,string>` indexing under
  `noUncheckedIndexedAccess`); fixed with `?? ''` / a method, then
  rebuilt clean.
- Built API smoke (`go run ./cmd/api`, in-memory sandbox):
  `/healthz` ok; `/readyz` `trade_ready:false`,
  `launch_gates:blocked`, `pilot_decision:no_go`;
  `GET /api/v1/public/home?locale=en` 200 with both markets
  `disabled` and 7 seeded FAQ items; `GET /api/v1/public/faq?locale=fa`
  200 with `faq:[]`, `seeded_faq` 7, `locale_fallback_en:true`;
  `GET /api/v1/public/markets?tab=losers` 200, `?tab=bogus` 400;
  `POST /api/v1/public/feedback` without subject 201 with opaque
  receipt; `POST /api/v1/public/inquiries` without subject 400.
- `api/openapi.yaml` parses (PyYAML): version 1.11.0-sandbox,
  256 paths, `/api/v1/public/home` present. (First edit broke parsing
  with an unquoted `?tab=` in a flow-mapping summary; fixed by
  quoting the summary.)
- `web/shared/i18n/messages.json`: 444 keys in all 9 locales, key
  sets identical across locales; new keys are English in non-en
  locales (fallback, unreviewed).

Unrun / not verified: live PostgreSQL (no server/Docker on cell;
no new migrations in this branch, so nothing to apply), GitHub CI
(no `.github/` in repo), live Custodium / Ourbit calls, browser
rendering or screenshots of the new nav/menus/homepage (no headless
browser run here; typecheck + build only), 9-locale E2E tests, and
native-speaker review of any translations. The frontend build above
used the pack's `.webp` brand art copied in locally for the check
only; the art is not tracked in the repo and was removed from the
working tree before commit, so a clean clone still cannot build the
frontend until the art is present (pre-existing, see above).
