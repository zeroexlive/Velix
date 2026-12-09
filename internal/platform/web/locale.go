package web

import (
	"net/http"

	"github.com/zeroexlive/Velix/internal/i18n"
)

// resolveQueryLocale validates a ?locale= value against the nine-locale
// registry (aliases accepted per i18n.Lookup: zh -> zh-CN, en-US -> en).
// Empty means the caller's default. Unknown values are rejected instead
// of silently serving English while claiming locale_fallback_en, which
// is what the public handlers did before V17: ?locale=xx returned 200
// with locale_fallback_en:true, and ?locale=en-US even claimed fallback
// for English. The shell only ever sends registry ids (its lookupLocale
// falls back to en for unknown values), so a 400 here means a bad caller,
// not a bad shell.
func resolveQueryLocale(r *http.Request, def string) (string, bool) {
	raw := r.URL.Query().Get("locale")
	if raw == "" {
		return def, true
	}
	loc, ok := i18n.Lookup(raw)
	if !ok {
		return "", false
	}
	return loc.ID, true
}

// requireQueryLocale is resolveQueryLocale plus the 400 for unknown
// locales. Handlers that read ?locale= call it first and return on false.
func requireQueryLocale(w http.ResponseWriter, r *http.Request, def string) (string, bool) {
	locale, ok := resolveQueryLocale(r, def)
	if !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "invalid_locale", "unknown locale")
		return "", false
	}
	return locale, true
}

// requireBodyLocale validates a locale carried in a JSON request body
// with the same rules as ?locale= (aliases normalised, unknown values
// rejected with invalid_locale). Empty means the caller's default.
// V23: register and staff-provision stored body locales unvalidated
// since V17; the profile-locale update already validated them.
func requireBodyLocale(w http.ResponseWriter, r *http.Request, raw, def string) (string, bool) {
	if raw == "" {
		return def, true
	}
	loc, ok := i18n.Lookup(raw)
	if !ok {
		writeError(w, idFrom(r), http.StatusBadRequest, "invalid_locale", "unknown locale")
		return "", false
	}
	return loc.ID, true
}
