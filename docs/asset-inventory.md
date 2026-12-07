# Supplied asset inventory (reference-asset fidelity)

Source: pack `Velix-Exchange/` (210 files). Counts below sum to 210.

## Integrated exactly (19)
- `assets/velix-logo.svg` → `web/shared/assets/velix-logo.svg`
  (SHA-256 identical, verified at copy time).
- `assets/trade.webp` → `web/shared/assets/trade.webp` (SHA-256 identical).
- Brand art (fidelity pass, SHA-256 identical): identity + identity-small
  (auth), wallet + wallet-small (portfolio/shortcuts), security +
  security-small (security/shortcuts), trade-small (shortcuts).
  Binary WebP are local-only for snapshot push.
- `i18n/locales.json` → registry values in `internal/i18n` +
  `web/shared/i18n/registry.ts` (derived, same 9 locales/directions).
- 9 × `i18n/<locale>-shell-seed.json` (22 keys each) →
  `web/shared/i18n/messages.json` verbatim, plus one added
  `foundationNotice` key per locale (new copy, native review pending).

## Derived (1)
- `screens.json` → `internal/routes/registry.json`
  (role/group/slug/title/route for all 131 routes; columns/actions/fields
  remain in the pack for later phases).

## Reference-only (190)
- 151 preview images (`previews/*.webp|png`): visual reference per screen;
  not shipped in the app bundle.
- `art-atlas.png`: original generated source atlas, not a shipped
  screen asset (DESIGN-SYSTEM-v7).
- 18 Markdown specs, 3 HTML prototypes, 3 CSS files, 1 license text:
  requirements/reference; design tokens extracted into
  `web/shared/style.css`, prototype markup not copied.
- 3 remaining i18n files (`en-screen-seed.json`, `screen-keys.json`,
  `en-home-footer-seed.json`): key inventory for later phases.
- 10 Go sample files (`reference-feed/`, `strategy-core/` incl. go.mod and
  testdata): not imported. Reference-feed boundary is adopted as policy
  (ADR-0003); strategy helpers belong to the copy/DCA phase and must be
  re-verified then. No pack code was executed in Phase 0/1.

## Excluded / unresolved
- No sample balances, prices, users or seed business data imported.
- Fonts: none supplied with a license; system sans used (gap recorded).
- Fidelity: see `docs/design-fidelity.md` (main surfaces matched to
  previews; not pixel-exact, deviations recorded).
