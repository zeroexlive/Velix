// V23 frontend tests: locale registry parity with the backend
// (internal/i18n.Lookup). Node's built-in test runner; no new
// dependency (npm cannot install new packages in this environment —
// see docs/verification.md V23).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { DEFAULT_LOCALE, LOCALES, lookupLocale } from '../shared/i18n/registry.ts'

test('registry holds exactly the nine pack locales, fa/ar RTL', () => {
  assert.deepEqual(
    LOCALES.map((l) => l.id),
    ['en', 'fa', 'zh-CN', 'ar', 'tr', 'ru', 'de', 'vi', 'ja'],
  )
  assert.equal(DEFAULT_LOCALE, 'en')
  for (const l of LOCALES) {
    assert.equal(l.direction, l.id === 'fa' || l.id === 'ar' ? 'rtl' : 'ltr', l.id)
    assert.ok(l.nativeName.length > 0, l.id)
  }
})

test('lookupLocale resolves registry ids (case-insensitive)', () => {
  for (const l of LOCALES) {
    assert.equal(lookupLocale(l.id).id, l.id)
    assert.equal(lookupLocale(l.id.toUpperCase()).id, l.id)
  }
  assert.equal(lookupLocale(' zh-CN ').id, 'zh-CN')
})

test('lookupLocale normalises the backend aliases', () => {
  // Same alias table as backend i18n.Lookup (internal/i18n/locale.go).
  const cases: [string, string][] = [
    ['zh', 'zh-CN'],
    ['zh-cn', 'zh-CN'],
    ['zh-hans', 'zh-CN'],
    ['ZH', 'zh-CN'],
    ['fa-ir', 'fa'],
    ['ar-eg', 'ar'],
    ['ar-sa', 'ar'],
    ['en-us', 'en'],
    ['en-US', 'en'],
    ['en-gb', 'en'],
    ['tr-tr', 'tr'],
    ['ru-ru', 'ru'],
    ['de-de', 'de'],
    ['vi-vn', 'vi'],
    ['ja-jp', 'ja'],
  ]
  for (const [input, want] of cases) {
    assert.equal(lookupLocale(input).id, want, input)
  }
})

test('lookupLocale falls back to en for unknown / empty values', () => {
  for (const bad of ['xx', 'en-UK', 'zh-TW', '', ' ', null, undefined]) {
    assert.equal(lookupLocale(bad).id, 'en', String(bad))
  }
})
