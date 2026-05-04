package router

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func TestManagementRoutesOnlyOnMetaMux(t *testing.T) {
	cfg := testConfig()
	metaMux := MetaMux(cfg)
	appMux := AppMux(cfg)

	tests := []struct {
		name string
		path string
		want int
	}{
		{name: "healthz", path: "/healthz", want: http.StatusOK},
		{name: "readyz", path: "/readyz", want: http.StatusServiceUnavailable},
		{name: "version", path: "/version", want: http.StatusOK},
		{name: "metrics", path: "/metrics", want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			metaResp := httptest.NewRecorder()
			metaMux.ServeHTTP(metaResp, req)
			if metaResp.Code != tt.want {
				t.Fatalf("meta mux status = %d; want %d", metaResp.Code, tt.want)
			}

			appResp := httptest.NewRecorder()
			appMux.ServeHTTP(appResp, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if appResp.Code != http.StatusNotFound {
				t.Fatalf("app mux status = %d; want %d", appResp.Code, http.StatusNotFound)
			}
		})
	}
}

func TestManagementAuthProtectsConfiguredRoutes(t *testing.T) {
	cfg := testConfig()
	cfg.Meta.AuthToken = "secret-token"
	metaMux := MetaMux(cfg)

	tests := []struct {
		name   string
		path   string
		want   int
		header string
	}{
		{name: "healthz stays open", path: "/healthz", want: http.StatusOK},
		{name: "readyz requires auth", path: "/readyz", want: http.StatusUnauthorized},
		{name: "version requires auth", path: "/version", want: http.StatusUnauthorized},
		{name: "metrics requires auth", path: "/metrics", want: http.StatusUnauthorized},
		{name: "authorized readyz", path: "/readyz", want: http.StatusServiceUnavailable, header: "Bearer secret-token"},
		{name: "authorized version", path: "/version", want: http.StatusOK, header: "Bearer secret-token"},
		{name: "authorized metrics", path: "/metrics", want: http.StatusOK, header: "Bearer secret-token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}

			resp := httptest.NewRecorder()
			metaMux.ServeHTTP(resp, req)
			if resp.Code != tt.want {
				t.Fatalf("meta mux status = %d; want %d", resp.Code, tt.want)
			}
		})
	}
}

func TestAppRoutesAreNotMountedOnMetaMux(t *testing.T) {
	cfg := testConfig()
	metaMux := MetaMux(cfg)
	appMux := AppMux(cfg)

	appResp := httptest.NewRecorder()
	appMux.ServeHTTP(appResp, httptest.NewRequest(http.MethodGet, "/", nil))
	if appResp.Code != http.StatusOK {
		t.Fatalf("app mux status = %d; want %d", appResp.Code, http.StatusOK)
	}

	metaResp := httptest.NewRecorder()
	metaMux.ServeHTTP(metaResp, httptest.NewRequest(http.MethodGet, "/", nil))
	if metaResp.Code != http.StatusNotFound {
		t.Fatalf("meta mux status = %d; want %d", metaResp.Code, http.StatusNotFound)
	}
}

func TestReferenceAPIEndpoint(t *testing.T) {
	cfg := testConfig()
	appMux := AppMux(cfg)

	req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hello"}`))
	req.Header.Set("Content-Type", "application/json")

	resp := httptest.NewRecorder()
	appMux.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d; want %d", resp.Code, http.StatusOK)
	}
}

func testConfig() *config.Config {
	return &config.Config{
		Env:    config.EnvironmentDevelopment,
		Web:    config.ServerConfig{TraceName: "test-app"},
		Meta:   config.MetaServerConfig{ServerConfig: config.ServerConfig{TraceName: "test-meta"}},
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	}
}
