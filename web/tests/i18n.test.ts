// V23 frontend tests: i18n key parity across all nine locales.
// The shell falls back to English per key; parity means no locale
// silently loses a string. Non-English values that are still English
// are flagged in the V*_FALLBACK_EN_KEYS lists, not hidden here.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import messages from '../shared/i18n/messages.json' with { type: 'json' }
import { LOCALES } from '../shared/i18n/registry.ts'

const byLocale = messages as Record<string, Record<string, string>>

test('every locale has the identical key set as en', () => {
  const enKeys = Object.keys(byLocale.en).sort()
  assert.ok(enKeys.length > 0, 'en must have keys')
  for (const l of LOCALES) {
    const keys = Object.keys(byLocale[l.id] ?? {}).sort()
    assert.deepEqual(keys, enKeys, `${l.id} key set differs from en`)
  }
})

test('every value is a non-empty string', () => {
  for (const l of LOCALES) {
    for (const [k, v] of Object.entries(byLocale[l.id])) {
      assert.equal(typeof v, 'string', `${l.id}.${k}`)
      assert.ok(v.length > 0, `${l.id}.${k} is empty`)
    }
  }
})

test('key count is reported, not assumed', () => {
  // Guard against silent shrinkage: the count is asserted to the
  // value in force when this test was written; bump it deliberately
  // when keys are added or removed.
  const count = Object.keys(byLocale.en).length
  assert.equal(count, 595, `en key count changed: ${count}`)
})
