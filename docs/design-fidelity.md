# Design fidelity pass — 2026-12-07

Reference: pack `Velix-Exchange/` previews (151), `editorial-theme.css`,
`bento-theme.css`, `ui-prototype.html`, DESIGN-SYSTEM-v7/v8.
Previews contain synthetic balances/prices: layout/style matched, their
data never imported. Screenshots (outside repo):
`~/workspace/your_files/velix-fidelity/` incl. side-by-side home/admin.

## Tokens
Exact editorial light tokens in `web/shared/style.css`: canvas `#f4f4ef`,
surface `#fff`, surface2 `#eeefe9`, border `#dfe3d9`, text `#131a15`,
muted `#626d62`, green `#246344`, accent `#b7f99b`, red `#a92d45`;
panel radius 22px, hero/auth 32px, input 11px, pill buttons, content
1390px, nav 80px, hero type clamp(56px,6.1vw,96px)/-.079em, eyebrow
10px/.15em, table cell 16px 18px. Staff rail 248px + 65px top bar from
`ui-prototype.html`. Font: pack stack Inter/system (no licensed font
supplied — deviation remains).

## Assets
Integrated exactly (SHA-256 verified): logo, trade + trade-small,
identity + identity-small (auth), wallet + wallet-small
(portfolio/shortcuts), security + security-small (security/shortcuts).
Binary WebP are local-only for snapshot push (like trade.webp).
`art-atlas.png` stays reference-only: original generated source atlas,
not a shipped screen asset (DESIGN-SYSTEM-v7).

## Per surface
- Public home: matched — top nav, editorial hero (exact art, headline,
  CTAs, VELIX/01 tag), 4 shortcut cards with small art. Deviations:
  locale selector added; shortcut labels use existing i18n keys;
  announcements/markets sections are the functional PublicPanel below,
  not the preview's separate page.
- Auth: matched structure — split card, identity art + caption,
  form column. Deviation: form fields/tabs are the functional
  AuthPanel (more states than preview sign-in).
- Trader spot/dashboard: tokens/panels/tables/inputs normalized;
  NOT pixel-matched — functional tabbed panels on one page vs preview
  terminal grid (book/chart/markets columns) and portfolio donut.
  No fake prices/balances to fill preview layout.
- Admin/CS: matched console chrome — rail, top bar, DEMO badge,
  eyebrow + heading. Deviation: rail lists implemented panels only
  (preview lists all 122 screens); metric cards/charts from preview
  not reproduced (would need fake data; real aggregates are inside
  panels after sign-in).
- Mobile/RTL: hero stacks, nav collapses, fa RTL mirrors (verified
  screenshot). Deviation: no hamburger menu; links hidden on mobile.

## Remaining deviations
Dark theme not implemented (pack has dark tokens; light editorial is
default). 131 individual screens not pixel-compared; main surfaces
above only. Authenticated panels verified by API tests, not
screenshots. New hero strings x9 locales unreviewed.
