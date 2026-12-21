package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

// sessionApp is the real app mux plus one test-only route that signs a user in,
// standing in for the identity provider's callback that a real service has.
func sessionApp(t *testing.T) (http.Handler, *auth.MemoryStore) {
	t.Helper()
	store := auth.NewMemoryStore()
	manager, err := auth.NewSessionManager(auth.Config{Store: store, Env: config.EnvironmentProduction, Logger: testDeps().Logger})
	if err != nil {
		t.Fatal(err)
	}
	d := testDeps(func(d *Deps) { d.Sessions = manager })

	outer := http.NewServeMux()
	outer.Handle("POST /test/login", manager.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manager.Authenticate(auth.SessionFromContext(r.Context()), "alice", "member")
		w.WriteHeader(http.StatusNoContent)
	})))
	outer.Handle("/", AppMux(d))
	return outer, store
}

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (c *client) do(method, path string, headers ...string) *httptest.ResponseRecorder {
	c.t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	c.h.ServeHTTP(rr, req)
	for _, ck := range rr.Result().Cookies() {
		if ck.MaxAge < 0 {
			c.cookie = nil
		} else {
			c.cookie = ck
		}
	}
	return rr
}

func errorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body api.ErrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not the JSON error envelope: %v", rr.Body.String(), err)
	}
	return body.Error.Code
}

func TestSessionRoutesAreAbsentUnlessEnabled(t *testing.T) {
	rr := get(AppMux(testDeps()), "/api/reference/session")
	if rr.Code != http.StatusNotFound || errorCode(t, rr) != "not_found" {
		t.Fatalf("status = %d %s; want the API 404 when sessions are off", rr.Code, rr.Body.String())
	}
}

func TestSessionLifecycleThroughTheRouter(t *testing.T) {
	h, store := sessionApp(t)
	c := &client{t: t, h: h}

	// Anonymous: no access to /me, and the API says so in its own error format.
	if rr := c.do(http.MethodGet, "/api/reference/me"); rr.Code != http.StatusUnauthorized || errorCode(t, rr) != "unauthorized" {
		t.Fatalf("anonymous /me = %d %s; want 401 envelope", rr.Code, rr.Body.String())
	}

	// A client asks for its CSRF token; that starts a session.
	rr := c.do(http.MethodGet, "/api/reference/session")
	var shown struct {
		Authenticated bool   `json:"authenticated"`
		CSRFToken     string `json:"csrf_token"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &shown); err != nil || shown.Authenticated || shown.CSRFToken == "" {
		t.Fatalf("session = %s (%v)", rr.Body.String(), err)
	}
	anonymousCookie := c.cookie
	if anonymousCookie == nil || !anonymousCookie.Secure || !anonymousCookie.HttpOnly || !strings.HasPrefix(anonymousCookie.Name, "__Host-") {
		t.Fatalf("cookie = %+v; want a __Host- Secure HttpOnly cookie", anonymousCookie)
	}

	// Sign in. The session ID changes, so the pre-login cookie is dead.
	if rr := c.do(http.MethodPost, "/test/login"); rr.Code != http.StatusNoContent {
		t.Fatalf("login = %d", rr.Code)
	}
	signedIn := c.cookie
	if signedIn.Value == anonymousCookie.Value {
		t.Fatal("the session ID must change at login")
	}
	if rr := (&client{t: t, h: h, cookie: anonymousCookie}).do(http.MethodGet, "/api/reference/me"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("the pre-login cookie = %d on /me; want 401", rr.Code)
	}
	if rr := c.do(http.MethodGet, "/api/reference/me"); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"user_id":"alice"`) {
		t.Fatalf("signed-in /me = %d %s", rr.Code, rr.Body.String())
	}

	// Logout needs the CSRF token: a page on another site cannot forge it.
	if rr := c.do(http.MethodPost, "/api/reference/logout"); rr.Code != http.StatusForbidden || errorCode(t, rr) != "csrf_token_invalid" {
		t.Fatalf("logout without CSRF = %d %s; want 403", rr.Code, rr.Body.String())
	}
	var me struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(c.do(http.MethodGet, "/api/reference/session").Body.Bytes(), &me)
	if rr := c.do(http.MethodPost, "/api/reference/logout", "X-CSRF-Token", me.CSRFToken); rr.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rr.Code)
	}

	// The session is gone on the server, so a copied cookie is useless too.
	if rr := (&client{t: t, h: h, cookie: signedIn}).do(http.MethodGet, "/api/reference/me"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("a copied cookie after logout = %d; want 401", rr.Code)
	}
	if store.Len() != 0 {
		t.Fatalf("%d session records left after logout", store.Len())
	}
}

func TestSessionRoutesFailClosedWhenTheStoreIsDown(t *testing.T) {
	manager, err := auth.NewSessionManager(auth.Config{Store: brokenStore{}, Env: config.EnvironmentProduction, Logger: testDeps().Logger})
	if err != nil {
		t.Fatal(err)
	}
	d := testDeps(func(d *Deps) { d.Sessions = manager })
	h := AppMux(d)

	req := httptest.NewRequest(http.MethodGet, "/api/reference/session", nil)
	req.AddCookie(&http.Cookie{Name: manager.CookieName(), Value: strings.Repeat("a", 43)})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("session route with the store down = %d; want 503", rr.Code)
	}
	// Pages and APIs that use no session are unaffected.
	if rr := get(h, "/"); rr.Code != http.StatusOK {
		t.Fatalf("home page with the session store down = %d; want 200", rr.Code)
	}
}

type brokenStore struct{ auth.Store }

func (brokenStore) Get(context.Context, string) (auth.Record, error) {
	return auth.Record{}, io.ErrUnexpectedEOF
}

func TestAPIRateLimitCoversAPIRoutesOnly(t *testing.T) {
	d := testDeps(func(d *Deps) {
		d.RateLimiter = api.NewRateLimiter(2, time.Minute)
		d.Config.RateLimit = config.RateLimitConfig{Requests: 2, Window: time.Minute}
	})
	h := AppMux(d)

	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/reference/echo", strings.NewReader(`{"message":"hi"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "203.0.113.7:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	for range 2 {
		if rr := post(); rr.Code != http.StatusOK {
			t.Fatalf("within the limit = %d", rr.Code)
		}
	}
	rr := post()
	if rr.Code != http.StatusTooManyRequests || errorCode(t, rr) != "rate_limited" || rr.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %s", rr.Code, rr.Body.String())
	}

	// The page and its assets share the client's IP but not the API budget.
	page := httptest.NewRequest(http.MethodGet, "/", nil)
	page.RemoteAddr = "203.0.113.7:1234"
	prr := httptest.NewRecorder()
	h.ServeHTTP(prr, page)
	if prr.Code != http.StatusOK {
		t.Fatalf("home page while API-limited = %d; want 200", prr.Code)
	}
}
