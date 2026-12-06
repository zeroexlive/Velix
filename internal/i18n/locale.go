// Package i18n holds the binding nine-locale registry from the pack
// (INTERNATIONALIZATION.md / i18n/locales.json). Locale is presentation
// only: it never changes ledger, RBAC, signing or protocol facts.
package i18n

import "strings"

type Locale struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	NativeName   string `json:"native_name"`
	Direction    string `json:"direction"` // "ltr" or "rtl"
	FormatLocale string `json:"format_locale"`
}

func (l Locale) RTL() bool { return l.Direction == "rtl" }

const Default = "en"

var registry = []Locale{
	{"en", "English", "English", "ltr", "en-US"},
	{"fa", "Persian", "فارسی", "rtl", "fa-IR"},
	{"zh-CN", "Simplified Chinese", "简体中文", "ltr", "zh-CN"},
	{"ar", "Arabic", "العربية", "rtl", "ar"},
	{"tr", "Turkish", "Türkçe", "ltr", "tr-TR"},
	{"ru", "Russian", "Русский", "ltr", "ru-RU"},
	{"de", "German", "Deutsch", "ltr", "de-DE"},
	{"vi", "Vietnamese", "Tiếng Việt", "ltr", "vi-VN"},
	{"ja", "Japanese", "日本語", "ltr", "ja-JP"},
}

// All returns a copy of the registry in pack order.
func All() []Locale {
	out := make([]Locale, len(registry))
	copy(out, registry)
	return out
}

// Lookup resolves an allowlisted locale ID or a small set of browser
// aliases. Anything else is rejected (no silent fallback for identity or
// financial copy; callers decide fallback for noncritical UI only).
func Lookup(id string) (Locale, bool) {
	id = strings.TrimSpace(id)
	for _, l := range registry {
		if strings.EqualFold(l.ID, id) {
			return l, true
		}
	}
	switch strings.ToLower(id) {
	case "zh", "zh-cn", "zh-hans":
		return registry[2], true
	case "fa-ir", "ar-eg", "ar-sa", "en-us", "en-gb", "tr-tr", "ru-ru", "de-de", "vi-vn", "ja-jp":
		return Lookup(strings.Split(id, "-")[0])
	}
	return Locale{}, false
}
