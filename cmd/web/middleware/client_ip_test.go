package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseTrustedProxyCIDRs(t *testing.T) {
	prefixes, err := ParseTrustedProxyCIDRs("10.0.0.0/8, 192.168.0.0/16")
	if err != nil {
		t.Fatalf("ParseTrustedProxyCIDRs() error = %v", err)
	}
	if len(prefixes) != 2 {
		t.Fatalf("len(prefixes) = %d; want 2", len(prefixes))
	}
}

func TestClientIPPolicyUsesRemoteAddrWhenUntrusted(t *testing.T) {
	policy := ClientIPPolicy{}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "203.0.113.10:1234"
	req.Header.Set("X-Forwarded-For", "198.51.100.20")

	if got := policy.ClientIP(req); got != "203.0.113.10" {
		t.Fatalf("ClientIP() = %q; want %q", got, "203.0.113.10")
	}
}

func TestClientIPPolicyUsesForwardedForWhenTrusted(t *testing.T) {
	prefixes, _ := ParseTrustedProxyCIDRs("10.0.0.0/8")
	policy := ClientIPPolicy{TrustedProxies: prefixes}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.1.2.3:1234"
	req.Header.Set("X-Forwarded-For", "198.51.100.20, 10.1.2.3")

	if got := policy.ClientIP(req); got != "198.51.100.20" {
		t.Fatalf("ClientIP() = %q; want %q", got, "198.51.100.20")
	}
}
