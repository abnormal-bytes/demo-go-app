package sessions

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

type spyManager struct{ destroyed bool }

func (s *spyManager) Destroy(*auth.Session) { s.destroyed = true }

// serve runs handler inside a real session middleware, so SessionFromContext works.
func serve(t *testing.T, handler http.HandlerFunc, configure func(*auth.SessionManager, *auth.Session)) *httptest.ResponseRecorder {
	t.Helper()
	m, err := auth.NewSessionManager(auth.Config{Store: auth.NewMemoryStore(), Env: config.EnvironmentDevelopment, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	wrapped := m.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if configure != nil {
			configure(m, auth.SessionFromContext(r.Context()))
		}
		handler(w, r)
	}))
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/reference/session", nil))
	return rr
}

func TestShowIssuesACSRFTokenToAnAnonymousClient(t *testing.T) {
	h := New(Options{Manager: &spyManager{}})
	rr := serve(t, h.Show, nil)

	var body sessionResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Authenticated || body.UserID != "" || body.CSRFToken == "" {
		t.Fatalf("body = %+v; want anonymous with a CSRF token", body)
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q; a response tied to a cookie must not be cached", rr.Header().Get("Cache-Control"))
	}
	if len(rr.Result().Cookies()) != 1 {
		t.Fatal("the first call should start a session and set its cookie")
	}
}

func TestShowReportsTheSignedInUser(t *testing.T) {
	h := New(Options{Manager: &spyManager{}})
	rr := serve(t, h.Show, func(m *auth.SessionManager, s *auth.Session) { m.Authenticate(s, "alice", "member") })

	var body sessionResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if !body.Authenticated || body.UserID != "alice" || body.Role != "member" {
		t.Fatalf("body = %+v", body)
	}
}

func TestLogoutDestroysTheSessionAndLogsIt(t *testing.T) {
	var logs bytes.Buffer
	spy := &spyManager{}
	h := New(Options{Manager: spy, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})

	rr := serve(t, h.Logout, func(m *auth.SessionManager, s *auth.Session) { m.Authenticate(s, "alice", "member") })
	if rr.Code != http.StatusNoContent || !spy.destroyed {
		t.Fatalf("status = %d, destroyed = %v", rr.Code, spy.destroyed)
	}
	if !strings.Contains(logs.String(), `"action":"logout"`) || !strings.Contains(logs.String(), `"user_id":"alice"`) {
		t.Fatalf("no security event logged: %s", logs.String())
	}
}
