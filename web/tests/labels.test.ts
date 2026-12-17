// V24 frontend tests: announcement category labels
// (web/shared/labels.ts) against the real i18n copy. Node's
// built-in test runner; no new dependency.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import messages from '../shared/i18n/messages.json' with { type: 'json' }
import { announcementCategoryLabel } from '../shared/labels.ts'

const byLocale = messages as Record<string, Record<string, string>>
const CATEGORIES = ['listing', 'delisting', 'maintenance', 'policy', 'general']

test('every backend category has a label in every locale', () => {
  for (const [locale, t] of Object.entries(byLocale)) {
    for (const cat of CATEGORIES) {
      const label = announcementCategoryLabel(t, cat)
      assert.ok(label.length > 0, `${locale}.${cat} label empty`)
      assert.notEqual(label, '—', `${locale}.${cat} must not render as dash`)
    }
  }
})

test('known categories resolve through the i18n key, not the raw id', () => {
  const en = byLocale.en!
  assert.equal(announcementCategoryLabel(en, 'maintenance'), en.announcementCategoryMaintenance)
  assert.equal(announcementCategoryLabel(en, 'listing'), en.announcementCategoryListing)
})

test('unknown categories fall back to the raw id, never blank', () => {
  assert.equal(announcementCategoryLabel(byLocale.en!, 'airdrop'), 'airdrop')
  assert.equal(announcementCategoryLabel({}, 'policy'), 'policy')
})

test('missing categories render as an em dash', () => {
  for (const raw of ['', null, undefined]) {
    assert.equal(announcementCategoryLabel(byLocale.en!, raw), '—')
  }
})
