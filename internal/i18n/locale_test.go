package i18n

import "testing"

func TestRegistry(t *testing.T) {
	all := All()
	if len(all) != 9 {
		t.Fatalf("want 9 locales, got %d", len(all))
	}
	rtl := map[string]bool{}
	for _, l := range all {
		if l.RTL() {
			rtl[l.ID] = true
		}
	}
	if len(rtl) != 2 || !rtl["fa"] || !rtl["ar"] {
		t.Fatalf("RTL must be exactly fa+ar, got %v", rtl)
	}
}

func TestLookup(t *testing.T) {
	for in, want := range map[string]string{"en": "en", "zh": "zh-CN", "ZH-cn": "zh-CN", "fa-IR": "fa", "ja": "ja"} {
		l, ok := Lookup(in)
		if !ok || l.ID != want {
			t.Errorf("Lookup(%q)=%v,%v want %s", in, l.ID, ok, want)
		}
	}
	for _, in := range []string{"", "xx", "zh-TW", "fr"} {
		if _, ok := Lookup(in); ok {
			t.Errorf("Lookup(%q) must reject", in)
		}
	}
}
