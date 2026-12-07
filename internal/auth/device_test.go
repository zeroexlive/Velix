package auth

import "testing"

func TestParseDevice(t *testing.T) {
	cases := []struct {
		ua, ip                  string
		browser, os, class, pfx string
	}{
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36",
			"203.0.113.87", "Chrome", "Windows", "desktop", "203.0.113.0/24"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1",
			"198.51.100.9", "Safari", "iOS", "mobile", "198.51.100.0/24"},
		{"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/120.0 Mobile Safari/537.36",
			"2001:db8:abcd:1234::1", "Chrome", "Android", "mobile", "2001:db8:abcd::/48"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/17.0 Safari/605.1.15",
			"", "Safari", "macOS", "desktop", ""},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:121.0) Gecko/20100101 Firefox/121.0",
			"not-an-ip", "Firefox", "Linux", "desktop", ""},
		{"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/120.0 Safari/537.36 Edg/120.0",
			"127.0.0.1", "Edge", "Windows", "desktop", "127.0.0.0/24"},
		{"", "", "unknown", "unknown", "unknown", ""},
	}
	for _, c := range cases {
		d := ParseDevice(c.ua, c.ip)
		if d.Browser != c.browser || d.OS != c.os || d.DeviceClass != c.class || d.IPPrefix != c.pfx {
			t.Errorf("ParseDevice(%q,%q) = %+v, want %s/%s/%s/%s",
				c.ua, c.ip, d, c.browser, c.os, c.class, c.pfx)
		}
	}
}
