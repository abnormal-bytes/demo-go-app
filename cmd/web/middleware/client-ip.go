package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type ClientIPPolicy struct {
	TrustedProxies []netip.Prefix
}

// ClientIP returns the originating client address. X-Forwarded-For is only
// consulted when the direct peer is a trusted proxy, and it is read right to
// left: each hop appends the address it saw, so the left-most entries are
// attacker-controlled and only the entries added by our own proxies can be trusted.
func (p ClientIPPolicy) ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	peer, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return strings.TrimSpace(host)
	}
	if !p.isTrustedProxy(peer) {
		return peer.String()
	}

	var hops []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(header, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			// A malformed hop means we cannot vouch for anything left of it.
			return peer.String()
		}
		if !p.isTrustedProxy(hop) {
			return hop.String()
		}
	}
	return peer.String()
}

func (p ClientIPPolicy) isTrustedProxy(addr netip.Addr) bool {
	for _, prefix := range p.TrustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
