package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

func TestSessionCookieFlags(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentProduction, true)
	session := manager.NewSession()
	rr := httptest.NewRecorder()

	if err := manager.Save(rr, session); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	resp := rr.Result()
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies; want 1", len(cookies))
	}
	cookie := cookies[0]
	if !cookie.HttpOnly {
		t.Fatal("HttpOnly = false; want true")
	}
	if !cookie.Secure {
		t.Fatal("Secure = false; want true")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v; want %v", cookie.SameSite, http.SameSiteLaxMode)
	}
}

func TestSessionMiddlewarePersistsAndLoadsEncryptedSession(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentDevelopment, true)
	session := manager.NewSession()
	manager.Authenticate(session, "user-1", "admin")
	rr := httptest.NewRecorder()
	if err := manager.Save(rr, session); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, cookie := range rr.Result().Cookies() {
		req.AddCookie(cookie)
	}
	loaded, hadCookie, err := manager.Load(req)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !hadCookie {
		t.Fatal("hadCookie = false; want true")
	}
	if loaded.UserID != "user-1" || loaded.Role != "admin" {
		t.Fatalf("unexpected session %#v", loaded)
	}
	if loaded.ID != session.ID {
		t.Fatalf("session ID = %q; want %q", loaded.ID, session.ID)
	}
}

func TestSessionManagerCanUseSignedOnlyCookies(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentDevelopment, false)
	session := manager.NewSession()
	session.UserID = "user-2"
	session.Role = "editor"
	encoded, err := manager.encode(session)
	if err != nil {
		t.Fatalf("encode() error = %v", err)
	}
	decoded, err := manager.decode(encoded)
	if err != nil {
		t.Fatalf("decode() error = %v", err)
	}
	if decoded.UserID != "user-2" || decoded.Role != "editor" {
		t.Fatalf("decoded session %#v", decoded)
	}
}

func TestSessionRotationAndDestroy(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentDevelopment, true)
	session := manager.NewSession()
	originalID := session.ID
	originalCSRF := session.CSRFToken

	manager.Authenticate(session, "user-1", "admin")
	if session.ID == originalID || session.CSRFToken == originalCSRF {
		t.Fatal("session did not rotate on authentication")
	}

	manager.Destroy(session)
	if !session.invalidated {
		t.Fatal("session was not invalidated")
	}
}

func TestRequireCSRF(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentDevelopment, true)
	session := manager.NewSession()

	handler := manager.Middleware()(manager.RequireCSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req = req.WithContext(withSession(req.Context(), session))
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusForbidden)
	}

	rr = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(csrfHeaderName, session.CSRFToken)
	req = req.WithContext(withSession(req.Context(), session))
	handler = manager.RequireCSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusNoContent)
	}
}

func TestRequireRole(t *testing.T) {
	manager := NewSessionManager("very-secret-session-key-material", config.EnvironmentDevelopment, true)
	handler := manager.RequireRole("admin")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(withSession(req.Context(), &Session{Role: "editor"}))
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusForbidden)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(withSession(req.Context(), &Session{Role: "admin"}))
	rr = httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusNoContent)
	}
}

func withSession(ctx context.Context, session *Session) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, session)
}
