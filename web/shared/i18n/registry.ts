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

export function lookupLocale(id: string | null | undefined): LocaleDef {
  return LOCALES.find((l) => l.id === id) ?? LOCALES[0]!
}
