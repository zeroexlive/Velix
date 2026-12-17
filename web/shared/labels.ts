// V24: pure display-label shaping shared by panels, kept free of
// Vue/DOM so the Node test runner can cover it directly
// (web/tests/labels.test.ts).

// Announcement category display label (V19). The backend serves the
// raw category id (listing/delisting/maintenance/policy/general);
// the label comes from i18n (announcementCategory*, English fallback
// pending native review). Unknown values fall back to the raw id,
// never blank; missing values render as an em dash.
export function announcementCategoryLabel(
  t: Record<string, string>,
  raw: unknown,
): string {
  const id = String(raw ?? '')
  if (!id) return '—'
  const key = `announcementCategory${id.charAt(0).toUpperCase()}${id.slice(1)}`
  return t[key] ?? id
}
