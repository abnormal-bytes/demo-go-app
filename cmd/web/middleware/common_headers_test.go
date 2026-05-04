package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func TestCommonHeaders(t *testing.T) {
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusNoContent)
	})

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	CommonHeaders(config.EnvironmentDevelopment)(next).ServeHTTP(rr, req)

	if !nextCalled {
		t.Fatal("next handler was not called")
	}

	tests := []struct {
		name   string
		header string
		want   string
	}{
		{
			name:   "csp",
			header: "Content-Security-Policy",
			want:   defaultCSP,
		},
		{
			name:   "xss protection",
			header: "X-XSS-Protection",
			want:   "0",
		},
		{
			name:   "referrer policy",
			header: "Referrer-Policy",
			want:   "strict-origin-when-cross-origin",
		},
		{
			name:   "permissions policy",
			header: "Permissions-Policy",
			want:   "camera=(), geolocation=(), microphone=(), payment=(), usb=()",
		},
		{
			name:   "opener policy",
			header: "Cross-Origin-Opener-Policy",
			want:   "same-origin",
		},
		{
			name:   "resource policy",
			header: "Cross-Origin-Resource-Policy",
			want:   "same-origin",
		},
		{
			name:   "content type options",
			header: "X-Content-Type-Options",
			want:   "nosniff",
		},
		{
			name:   "frame options",
			header: "X-Frame-Options",
			want:   "DENY",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rr.Header().Get(tt.header)
			if got != tt.want {
				t.Errorf("%s: got %q; want %q", tt.header, got, tt.want)
			}
		})
	}

	if strings.Contains(rr.Header().Get("Content-Security-Policy"), "style-arc") {
		t.Error("Content-Security-Policy contains style-arc typo")
	}
	if rr.Header().Get("Cross-Origin-Embedder-Policy") != "" {
		t.Error("Cross-Origin-Embedder-Policy is set even though the app does not require cross-origin isolation")
	}
	if rr.Header().Get("Strict-Transport-Security") != "" {
		t.Error("Strict-Transport-Security is set outside production")
	}
	if rr.Header().Get("Server") != "" {
		t.Error("Server header should not be set")
	}
}

func TestCommonHeadersSetsHSTSInProduction(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	CommonHeaders(config.EnvironmentProduction)(next).ServeHTTP(rr, req)

	got := rr.Header().Get("Strict-Transport-Security")
	want := "max-age=31536000; includeSubDomains"
	if got != want {
		t.Errorf("Strict-Transport-Security = %q; want %q", got, want)
	}
}
