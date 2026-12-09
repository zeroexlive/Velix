// Binding nine-locale registry (pack INTERNATIONALIZATION.md). Locale is
// presentation only; it never changes permissions or financial facts.
export interface LocaleDef {
  id: string
  nativeName: string
  direction: 'ltr' | 'rtl'
}

export const LOCALES: LocaleDef[] = [
  { id: 'en', nativeName: 'English', direction: 'ltr' },
  { id: 'fa', nativeName: 'فارسی', direction: 'rtl' },
  { id: 'zh-CN', nativeName: '简体中文', direction: 'ltr' },
  { id: 'ar', nativeName: 'العربية', direction: 'rtl' },
  { id: 'tr', nativeName: 'Türkçe', direction: 'ltr' },
  { id: 'ru', nativeName: 'Русский', direction: 'ltr' },
  { id: 'de', nativeName: 'Deutsch', direction: 'ltr' },
  { id: 'vi', nativeName: 'Tiếng Việt', direction: 'ltr' },
  { id: 'ja', nativeName: '日本語', direction: 'ltr' },
]

export const DEFAULT_LOCALE = 'en'

// Browser aliases, mirroring the backend i18n.Lookup exactly (V23):
// zh / zh-cn / zh-hans -> zh-CN; fa-ir, ar-eg, ar-sa, en-us, en-gb,
// tr-tr, ru-ru, de-de, vi-vn, ja-jp -> the base language. Matching is
// case-insensitive. Anything else falls back to the default (en) — the
// shell never renders a locale it has no copy for, while the API
// answers 400 invalid_locale for unknown ?locale= values.
const ALIASES: Record<string, string> = {
  zh: 'zh-CN',
  'zh-cn': 'zh-CN',
  'zh-hans': 'zh-CN',
  'fa-ir': 'fa',
  'ar-eg': 'ar',
  'ar-sa': 'ar',
  'en-us': 'en',
  'en-gb': 'en',
  'tr-tr': 'tr',
  'ru-ru': 'ru',
  'de-de': 'de',
  'vi-vn': 'vi',
  'ja-jp': 'ja',
}

export function lookupLocale(id: string | null | undefined): LocaleDef {
  if (id) {
    const trimmed = id.trim()
    const exact = LOCALES.find((l) => l.id.toLowerCase() === trimmed.toLowerCase())
    if (exact) return exact
    const aliased = ALIASES[trimmed.toLowerCase()]
    if (aliased) return LOCALES.find((l) => l.id === aliased) ?? LOCALES[0]!
  }
  return LOCALES[0]!
}
