# Public-site coverage tranche — 2026-12-07

Sandbox only. Launch gates BLOCKED, pilot NO-GO, markets/deposits/
withdrawals/copy/DCA disabled by default, commission default-off.
No fake prices/volume/users/testimonials/events/jobs/channels/downloads.
Ourbit is reference price/klines only and labelled reference-only.
Legal documents are drafts; reserves have no external evidence; demo
trading was unavailable at this tranche and never routed to live spot
(implemented isolated in the demo tranche, see docs/demo-trading.md;
public coverage then 35/5/0).

## Score

Before (unscored; audited here): **8 implemented / 14 partial / 18 pending**
of 40 public concepts. After: **34 implemented / 6 partial / 0 pending**.
"Implemented" means a real API + public UI surface with honest
empty/disabled states; absence of published content is not pending.
Partial = surface exists but the underlying thing is draft/unavailable/
external-evidence-dependent.

| Slug | Before | After | Evidence / remaining |
|---|---|---|---|
| home | partial | implemented | PublicPanel + `/public/pages/home`, gates notice |
| markets | partial | implemented | `/public/markets` disabled state in panel |
| fees | pending | implemented | `/public/fees` from market policy + network + commission-off |
| status | partial | implemented | `/public/status` in panel |
| announcements | partial | implemented | published list, locale fallback |
| login | implemented | implemented | AuthPanel + auth API |
| register | implemented | implemented | AuthPanel, `?ref=` prefill |
| verify-email | implemented | implemented | AuthPanel; email delivery unavailable honestly |
| mfa | implemented | implemented | TOTP flow |
| recover | implemented | implemented | recovery flow |
| reset | implemented | implemented | reset flow |
| copy-trading | partial | implemented | `/public/copy/leaders`, disabled, fills-only |
| copy-trader | implemented (list) | implemented | shell section renders the real leaders list (same endpoint as copy-trading); per-leader `#/copy-trader/<id>` detail built in V18 (GET `/api/v1/public/copy/leaders/{id}`: handle, status, followers, local fills, volume in atomic units, performance unavailable, earnings, risk disclosure; unknown id → honest not-found) |
| dca | partial | implemented | `/public/pages/dca`, disabled-by-default |
| strategy-risk | partial | implemented | `/public/pages/strategy-risk` |
| help-public | implemented | implemented | published KB only |
| help-article | implemented | implemented | KB detail, fallback marked |
| announcement-detail | implemented (list) | implemented | shell section renders the real published list; per-announcement `#/announcement-detail/<id>` detail built in V18 (GET `/api/v1/public/announcements/{id}`: title, body, published date, slug, locale fallback; unknown id → honest not-found). Category served since V19 (migration 0022: `listing`/`delisting`/`maintenance`/`policy`/`general`; shown translated in list and detail; create accepts it, admin endpoint changes it, unknown → 400). |
| about | partial | implemented | `/public/pages/about` |
| trust-center | pending | implemented | gates-blocked honesty, no audit claim |
| reserves | partial | partial | no custody reserve evidence (external gate) |
| referral | partial | implemented | landing + auth dashboard, commission off |
| affiliate | partial | implemented | landing + apply/review, commission off |
| events | pending | implemented | CMS published-only, empty honest |
| event-detail | pending | implemented | `/public/events/{id}` published-only |
| download | pending | partial | no native release published; CMS downloads empty |
| developer | pending | implemented | `/public/pages/developer`, OpenAPI/SDK in repo |
| listing | pending | implemented | intake with consent + opaque receipt, no promise |
| terms | pending | partial | draft only, legal gate blocked |
| privacy | pending | partial | draft only, legal gate blocked |
| risk-disclosure | pending | partial | draft only, legal gate blocked |
| buy-crypto | partial | implemented | assets/networks disabled honesty, no fiat |
| demo-trading | pending | partial | isolated demo unavailable then; implemented later (docs/demo-trading.md) |
| careers | pending | implemented | CMS published jobs only, empty honest |
| network-status | partial | implemented | `/public/network-status` in panel, unknown never green |
| official-verify | pending | implemented | exact-match directory, identifier never fetched |
| feedback | pending | implemented | consent intake, rate-limited, CS triage list |
| support-inquiry | partial | implemented | anonymous intake, opaque receipt, no account data |
| faq | pending | implemented | published KB category=faq only |
| community | pending | implemented | published verified channels only |

## CMS / intake rules

- Events/jobs/verified channels/download releases are coverage records
  proposed by `content.manage` + step-up and published only by a second
  staff member (maker-checker). Unpublished records never leak publicly.
- Inquiry/feedback/listing intake requires consent, is rate-limited
  (30/min/IP/kind), stores minimal data, returns an opaque receipt.
  CS can list inquiries/feedback; CS cannot propose/publish content.
- Verify-channel is exact normalized match against published channels;
  substrings/lookalikes are `not_listed`; submitted identifiers are
  never fetched. Empty registry is reported as `registry_empty`.
- SEO: description/OG/noindex meta in entry HTML, `/sitemap.xml`
  (public concepts only), `/robots.txt` (API/staff disallowed).
- 24 new i18n keys × 9 locales (unreviewed); page summaries are English
  status text from the API, not marketing copy.

## Unrun

Live PostgreSQL not run (no server/Docker on cell; bounded apt check
timed out with no package lists). Migration `0013` only widens the
`coverage_records.kind` CHECK; PG store is generic payload and
compile-reviewed. GitHub CI not run.
