// V23 frontend tests: the public-nav route registry. Every link must
// resolve to a real shell section (never a '#' placeholder) and every
// link key must exist in the i18n copy for all nine locales.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import messages from '../shared/i18n/messages.json' with { type: 'json' }
import { LOCALES } from '../shared/i18n/registry.ts'
import {
  FOOTER_GROUPS,
  HERO_CTAS,
  NAV_MENU,
  NAV_PRIMARY,
  PRODUCT_SHORTCUTS,
  type NavLink,
} from '../shared/publicNav.ts'

const byLocale = messages as Record<string, Record<string, string>>

function allLinks(): NavLink[] {
  return [
    ...NAV_PRIMARY,
    ...NAV_MENU.flatMap((g) => g.links),
    ...PRODUCT_SHORTCUTS,
    ...FOOTER_GROUPS.flatMap((g) => g.links),
    ...Object.values(HERO_CTAS),
  ]
}

test('every nav href resolves to a real shell section', () => {
  for (const link of allLinks()) {
    assert.ok(link.route.startsWith('/'), `${link.key} route ${link.route}`)
    assert.ok(
      link.href === '#trade' ||
        link.href === '#auth' ||
        link.href === '#dashboard' ||
        (link.href.startsWith('#/') && link.href.length > 2),
      `${link.key} href ${link.href} resolves nowhere`,
    )
    assert.notEqual(link.href, '#', `${link.key} is a placeholder link`)
  }
})

test('every nav link key exists in all nine locales', () => {
  for (const link of allLinks()) {
    for (const l of LOCALES) {
      assert.ok(
        typeof byLocale[l.id][link.key] === 'string' && byLocale[l.id][link.key].length > 0,
        `${l.id} missing nav key ${link.key} (${link.route})`,
      )
    }
  }
})

test('every nav group title key exists in all nine locales', () => {
  const titleKeys = [...NAV_MENU, ...FOOTER_GROUPS].map((g) => g.titleKey)
  for (const key of titleKeys) {
    for (const l of LOCALES) {
      assert.ok(byLocale[l.id][key], `${l.id} missing nav group key ${key}`)
    }
  }
})

test('no duplicate route+key pair within a single group', () => {
  for (const group of [...NAV_MENU, ...FOOTER_GROUPS]) {
    const seen = new Set<string>()
    for (const link of group.links) {
      const k = `${link.route}|${link.key}`
      assert.ok(!seen.has(k), `duplicate ${k} in ${group.titleKey}`)
      seen.add(k)
    }
  }
})
