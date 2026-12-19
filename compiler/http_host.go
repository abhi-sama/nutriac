package compiler

import (
	"net/netip"
	"strings"
)

// ValidExactHTTPSHost checks grant syntax without DNS or a connection.
// An exact grant does not override the existing public-destination checks.
func ValidExactHTTPSHost(host string) bool {
	return normalizeNetHost(host) != ""
}

func normalizeNetHost(host string) string {
	if addr, err := netip.ParseAddr(host); err == nil && addr.Zone() == "" {
		return addr.String()
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if len(host) > 253 || !strings.Contains(host, ".") {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return ""
			}
		}
	}
	return host
}
