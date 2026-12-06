# Phase 0 audit — 2026-12-07

## Inputs
- Remote `zeroexlive/Velix`: public, default branch `main`, verified empty
  (409 "Git Repository is empty") before this work. Write access unproven;
  nothing was pushed in Phase 0/1.
- Pack `Velix-Exchange-Agent-Pack-v10-Public-Site`: 210 files (18 Markdown
  specs, `screens.json` with 131 routes, 13 i18n files, 10 brand assets,
  151 preview images, 3 HTML prototypes, 3 CSS files, Go samples in
  `reference-feed/` and `strategy-core/`). Extracted pack kept outside the
  repo at `~/workspace/Velix-pack-v10/`; see `docs/asset-inventory.md`.

## Verified from the pack
- Routes: 131 = Public 40 / Trader 40 / Admin 35 / CS 16; slugs and routes
  unique (checked programmatically). Registry embedded in
  `internal/routes/registry.json`.
- Locales: 9 (en, fa, zh-CN, ar, tr, ru, de, vi, ja); RTL exactly fa+ar.
  Shell seeds: 22 keys × 9 locales.
- Boundaries: Custodium sole custody provider; Ourbit only
  `GET /api/v3/ticker/price` + `GET /api/v3/klines`; no upstream
  execution/liquidity/depth/trades; no leverage/futures/fiat/P2P/yield;
  copy trading + DCA are later gated phases; sandbox/testnet only until
  independent security/legal review + written sign-off.

## Gaps / conflicts recorded, not silently resolved
- Pack Custodium baseline `12a5a87`; local Custodium checkout HEAD is
  `31ad5ea` (Phase 13) with a dirty tree (Phase 14 in progress by another
  run). Contract pinning against a deployed revision is therefore
  **unverified** — see `docs/custodium-contract.md`.
- `INTERNATIONALIZATION.md` says Public 31 screens in one section; the
  binding V10 total is Public 40 / 131 routes. Implemented registry uses
  131.
- No licensed font files in the pack: shell uses system sans; Vazirmatn /
  Noto distribution is an open item, not bundled.
- Prototype fixtures are synthetic; none were imported as data.
- Jurisdiction/legal/KYC-AML decisions are owner/legal inputs, absent from
  the pack; production launch remains gated on them.
