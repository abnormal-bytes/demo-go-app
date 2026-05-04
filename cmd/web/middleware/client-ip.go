package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type ClientIPPolicy struct {
	TrustedProxies []netip.Prefix
}

func ParseTrustedProxyCIDRs(values string) ([]netip.Prefix, error) {
	if strings.TrimSpace(values) == "" {
		return nil, nil
	}

	parts := strings.Split(values, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("parse trusted proxy cidr %q: %w", part, err)
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

func (p ClientIPPolicy) ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return strings.TrimSpace(host)
	}
	if !p.isTrustedProxy(addr) {
		return addr.String()
	}

	forwarded := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for _, candidate := range forwarded {
		ip := strings.TrimSpace(candidate)
		if ip == "" {
			continue
		}
		if parsed, err := netip.ParseAddr(ip); err == nil {
			return parsed.String()
		}
	}
	return addr.String()
}

func (p ClientIPPolicy) isTrustedProxy(addr netip.Addr) bool {
	for _, prefix := range p.TrustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
