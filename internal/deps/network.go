package deps

import (
	"net/netip"
	"strings"
)

// IsLocalHost reports whether host is a unix socket path, "localhost" or a
// loopback address. Dependencies use it for the production transport rule: a
// connection must be encrypted unless it stays on the machine (for example
// through a sidecar proxy that encrypts the next hop).
func IsLocalHost(host string) bool {
	if strings.HasPrefix(host, "/") || host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}
