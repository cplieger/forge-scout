package connections

import (
	"net/netip"
	"slices"
	"strings"
)

// homeNames are the ends of names that no public server resolves.
var homeNames = []string{".local", ".internal", ".home.arpa", ".lan"}

func homeHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return host != "" && (!strings.Contains(host, ".") || slices.ContainsFunc(homeNames, func(end string) bool { return strings.HasSuffix(host, end) }))
}
