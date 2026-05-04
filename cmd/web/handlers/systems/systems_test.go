package systems

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

func TestHealthz(t *testing.T) {
	h := New(&config.Config{})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	h.Healthz(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
	}
	if rr.Body.String() != "ok" {
		t.Errorf("got body %q; want %q", rr.Body.String(), "ok")
	}
}

func TestReadyzWhenNotReady(t *testing.T) {
	NotReady()
	t.Cleanup(NotReady)

	h := New(&config.Config{
		Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)

	h.Readyz(rr, req)

	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusServiceUnavailable)
	}
	if rr.Body.String() != "not ready" {
		t.Errorf("got body %q; want %q", rr.Body.String(), "not ready")
	}
}

func TestVersionRedactedByDefault(t *testing.T) {
	h := New(&config.Config{
		Meta: config.MetaServerConfig{
			VersionMode: "redacted",
		},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/version", nil)

	h.Version(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
	}
	if rr.Body.String() != "v"+version.SemVer() {
		t.Fatalf("got body %q; want %q", rr.Body.String(), "v"+version.SemVer())
	}
}

func TestVersionFullWhenConfigured(t *testing.T) {
	h := New(&config.Config{
		Meta: config.MetaServerConfig{
			VersionMode: "full",
		},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/version", nil)

	h.Version(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusOK)
	}
	if rr.Body.String() != version.FullVersion() {
		t.Fatalf("got body %q; want %q", rr.Body.String(), version.FullVersion())
	}
}

func TestVersionOffReturnsNotFound(t *testing.T) {
	h := New(&config.Config{
		Meta: config.MetaServerConfig{
			VersionMode: "off",
		},
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/version", nil)

	h.Version(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("got status %d; want %d", rr.Code, http.StatusNotFound)
	}
}
