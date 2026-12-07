package auth

import (
	"net"
	"strings"
)

// DeviceInfo is the coarse, non-fingerprinting device description stored
// with a session at login: browser family, OS family and device class
// parsed from the User-Agent header, plus a masked IP prefix. The raw
// User-Agent and full IP are never stored on the session, and no
// geo-IP/location lookup is performed anywhere.
type DeviceInfo struct {
	Browser     string // e.g. Chrome, Firefox, Safari, Edge, unknown
	OS          string // e.g. Windows, macOS, Android, iOS, Linux, unknown
	DeviceClass string // desktop | mobile | tablet | unknown
	IPPrefix    string // masked prefix, e.g. 203.0.113.0/24; empty if unknown
}

// ParseDevice derives DeviceInfo from a User-Agent string and client IP.
// Only coarse families are kept; version numbers and model strings are
// discarded so the result cannot be used as a fingerprint.
func ParseDevice(userAgent, clientIP string) DeviceInfo {
	ua := userAgent
	lower := strings.ToLower(ua)
	d := DeviceInfo{Browser: "unknown", OS: "unknown", DeviceClass: "unknown"}

	switch {
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "Edge/"):
		d.Browser = "Edge"
	case strings.Contains(ua, "OPR/") || strings.Contains(ua, "Opera"):
		d.Browser = "Opera"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		d.Browser = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/") ||
		strings.Contains(ua, "Chromium/"):
		d.Browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		d.Browser = "Safari"
	}

	switch {
	case strings.Contains(ua, "Windows"):
		d.OS = "Windows"
	case strings.Contains(ua, "Android"):
		d.OS = "Android"
	case strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPad") ||
		strings.Contains(ua, "iPod"):
		d.OS = "iOS"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		d.OS = "macOS"
	case strings.Contains(ua, "CrOS"):
		d.OS = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		d.OS = "Linux"
	}

	switch {
	case strings.Contains(ua, "iPad") || strings.Contains(lower, "tablet"):
		d.DeviceClass = "tablet"
	case strings.Contains(lower, "mobile") || strings.Contains(ua, "iPhone") ||
		strings.Contains(ua, "iPod"):
		d.DeviceClass = "mobile"
	case d.Browser != "unknown" || d.OS != "unknown":
		d.DeviceClass = "desktop"
	}

	d.IPPrefix = MaskIPPrefix(clientIP)
	return d
}

// MaskIPPrefix returns the network prefix of an IP with host bits zeroed:
// /24 for IPv4, /48 for IPv6. It is not a location and must be labelled
// as a masked prefix wherever shown. Invalid input yields "".
func MaskIPPrefix(clientIP string) string {
	ip := net.ParseIP(strings.TrimSpace(clientIP))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		n := net.IPNet{IP: v4.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}
		return n.String()
	}
	n := net.IPNet{IP: ip.Mask(net.CIDRMask(48, 128)), Mask: net.CIDRMask(48, 128)}
	return n.String()
}
