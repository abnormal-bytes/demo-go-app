package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func clientIPRequest(remote string, forwarded ...string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = remote
	for _, value := range forwarded {
		req.Header.Add("X-Forwarded-For", value)
	}
	return req
}

func TestClientIPPolicy(t *testing.T) {
	trusted := ClientIPPolicy{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}

	tests := []struct {
		name   string
		policy ClientIPPolicy
		req    *http.Request
		want   string
	}{
		{"untrusted peer ignores header", ClientIPPolicy{}, clientIPRequest("203.0.113.10:1234", "198.51.100.20"), "203.0.113.10"},
		{"trusted peer uses forwarded client", trusted, clientIPRequest("10.1.2.3:1234", "198.51.100.20"), "198.51.100.20"},
		{"skips trusted hops", trusted, clientIPRequest("10.1.2.3:1234", "198.51.100.20, 10.9.9.9"), "198.51.100.20"},
		{"spoofed left-most entry is not trusted", trusted, clientIPRequest("10.1.2.3:1234", "1.2.3.4, 198.51.100.20"), "198.51.100.20"},
		{"multiple header lines", trusted, clientIPRequest("10.1.2.3:1234", "1.2.3.4", "198.51.100.20"), "198.51.100.20"},
		{"malformed hop falls back to peer", trusted, clientIPRequest("10.1.2.3:1234", "198.51.100.20, garbage"), "10.1.2.3"},
		{"no header falls back to peer", trusted, clientIPRequest("10.1.2.3:1234"), "10.1.2.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.policy.ClientIP(tt.req); got != tt.want {
				t.Fatalf("ClientIP() = %q; want %q", got, tt.want)
			}
		})
	}
}
