package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

// clock is a settable time source shared by a manager and its test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// countingStore wraps a store, counting calls and optionally failing them.
type countingStore struct {
	Store
	gets, touches, creates int
	getErr, createErr      error
}

func (s *countingStore) Get(ctx context.Context, id string) (Record, error) {
	s.gets++
	if s.getErr != nil {
		return Record{}, s.getErr
	}
	return s.Store.Get(ctx, id)
}

func (s *countingStore) Touch(ctx context.Context, id string, seen, idle time.Time) error {
	s.touches++
	return s.Store.Touch(ctx, id, seen, idle)
}

func (s *countingStore) Create(ctx context.Context, id string, rec Record) error {
	s.creates++
	if s.createErr != nil {
		return s.createErr
	}
	return s.Store.Create(ctx, id, rec)
}

type harness struct {
	t     *testing.T
	m     *SessionManager
	store *countingStore
	mem   *MemoryStore
	clock *clock
	h     http.Handler
}

// newHarness serves three routes behind the session middleware:
//
//	GET  /csrf    hands out a CSRF token (starts an anonymous session)
//	POST /login   authenticates as ?user= with ?role=
//	POST /logout  destroys the session
//	GET  /me      reports who the session belongs to (requires sign-in)
func newHarness(t *testing.T, env config.Environment) *harness {
	t.Helper()
	mem := NewMemoryStore()
	store := &countingStore{Store: mem}
	m, err := NewSessionManager(Config{Store: store, Env: env, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	m.now = clk.now

	mux := http.NewServeMux()
	mux.HandleFunc("GET /csrf", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, SessionFromContext(r.Context()).CSRF())
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		m.Authenticate(SessionFromContext(r.Context()), r.URL.Query().Get("user"), r.URL.Query().Get("role"))
		_, _ = io.WriteString(w, "ok")
	})
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		m.Destroy(SessionFromContext(r.Context()))
		_, _ = io.WriteString(w, "bye")
	})
	mux.Handle("GET /me", m.RequireAuthenticated()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, SessionFromContext(r.Context()).UserID)
	})))
	mux.Handle("GET /admin", m.RequireRole("admin")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})))
	mux.Handle("POST /unsafe", m.RequireCSRF()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	return &harness{t: t, m: m, store: store, mem: mem, clock: clk, h: m.Middleware()(mux)}
}

func (h *harness) do(method, target string, cookie *http.Cookie, headers ...string) *httptest.ResponseRecorder {
	h.t.Helper()
	var body io.Reader
	req := httptest.NewRequest(method, target, body)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rr := httptest.NewRecorder()
	h.h.ServeHTTP(rr, req)
	return rr
}

func (h *harness) cookieFrom(rr *httptest.ResponseRecorder) *http.Cookie {
	h.t.Helper()
	for _, c := range rr.Result().Cookies() {
		if c.Name == h.m.CookieName() {
			return c
		}
	}
	return nil
}

func (h *harness) login(user, role string) *http.Cookie {
	h.t.Helper()
	rr := h.do(http.MethodPost, "/login?user="+user+"&role="+role, nil)
	c := h.cookieFrom(rr)
	if rr.Code != http.StatusOK || c == nil {
		h.t.Fatalf("login = %d, cookie %v", rr.Code, c)
	}
	return c
}

func TestAnonymousRequestsCreateNoSession(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	rr := h.do(http.MethodGet, "/me", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d; want 401", rr.Code)
	}
	if h.cookieFrom(rr) != nil || h.mem.Len() != 0 {
		t.Fatal("an anonymous request that never logged in must not create a cookie or a record")
	}
}

func TestSessionCookieFlags(t *testing.T) {
	prod := newHarness(t, config.EnvironmentProduction)
	c := prod.cookieFrom(prod.do(http.MethodGet, "/csrf", nil))
	if c == nil {
		t.Fatal("no cookie after a CSRF token was issued")
	}
	if c.Name != "__Host-session" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Fatalf("cookie = %+v; want __Host-session, Secure, HttpOnly, SameSite=Lax, Path=/, no Domain", c)
	}
	if c.MaxAge != int(DefaultAbsoluteTimeout.Seconds()) {
		t.Fatalf("MaxAge = %d; want the absolute timeout", c.MaxAge)
	}

	dev := newHarness(t, config.EnvironmentDevelopment)
	c = dev.cookieFrom(dev.do(http.MethodGet, "/csrf", nil))
	if c == nil || c.Name != "session" || c.Secure {
		t.Fatalf("development cookie = %+v; want plain `session` that works over http", c)
	}
}

func TestOnlyTheHashOfTheTokenIsStored(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")
	if len(c.Value) != tokenLen {
		t.Fatalf("token length = %d; want %d", len(c.Value), tokenLen)
	}
	if _, err := h.mem.Get(context.Background(), c.Value); !errors.Is(err, ErrSessionNotFound) {
		t.Fatal("the raw cookie value is a store key: a leaked store could be replayed as cookies")
	}
	if _, err := h.mem.Get(context.Background(), hashToken(c.Value)); err != nil {
		t.Fatalf("record under the token's hash: %v", err)
	}
}

func TestLoginRotatesTheSessionID(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)

	rr := h.do(http.MethodGet, "/csrf", nil)
	before := h.cookieFrom(rr)
	preLoginCSRF := rr.Body.String()

	rr = h.do(http.MethodPost, "/login?user=alice&role=member", before)
	after := h.cookieFrom(rr)
	if after == nil || after.Value == before.Value {
		t.Fatal("login must issue a new session ID: an ID planted before login must not become a signed-in session")
	}
	if h.mem.Len() != 1 {
		t.Fatalf("%d records after login; want 1 (the pre-login record is replaced)", h.mem.Len())
	}
	if rr := h.do(http.MethodGet, "/me", before); rr.Code != http.StatusUnauthorized {
		t.Fatalf("old session ID /me = %d; want 401", rr.Code)
	}
	if rr := h.do(http.MethodGet, "/me", after); rr.Code != http.StatusOK || rr.Body.String() != "alice" {
		t.Fatalf("new session /me = %d %q", rr.Code, rr.Body.String())
	}
	if rec, _ := h.mem.Get(context.Background(), hashToken(after.Value)); rec.CSRFToken == preLoginCSRF {
		t.Fatal("login must issue a new CSRF token")
	}
}

func TestLogoutEndsTheSessionEvenIfTheCookieIsReplayed(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")

	rr := h.do(http.MethodPost, "/logout", c)
	cleared := h.cookieFrom(rr)
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("logout cookie = %+v; want it cleared", cleared)
	}
	if h.mem.Len() != 0 {
		t.Fatal("logout must delete the server-side record")
	}
	if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusUnauthorized {
		t.Fatalf("a copied cookie still works after logout: %d", rr.Code)
	}
}

func TestRevokeUserSignsOutEverywhere(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	laptop, phone, other := h.login("alice", "member"), h.login("alice", "member"), h.login("bob", "member")

	if err := h.m.RevokeUser(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*http.Cookie{"laptop": laptop, "phone": phone} {
		if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusUnauthorized {
			t.Errorf("%s still signed in after RevokeUser: %d", name, rr.Code)
		}
	}
	if rr := h.do(http.MethodGet, "/me", other); rr.Code != http.StatusOK {
		t.Errorf("another user was signed out: %d", rr.Code)
	}
}

func TestIdleTimeout(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")

	h.clock.advance(DefaultIdleTimeout - time.Second)
	if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusOK {
		t.Fatalf("just inside the idle timeout: %d", rr.Code)
	}
	// That request counted as activity, so the deadline moved.
	h.clock.advance(DefaultIdleTimeout - time.Second)
	if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusOK {
		t.Fatalf("activity should extend the session: %d", rr.Code)
	}
	h.clock.advance(DefaultIdleTimeout + time.Second)
	if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusUnauthorized {
		t.Fatalf("after the idle timeout: %d; want 401", rr.Code)
	}
	if h.mem.Len() != 0 {
		t.Fatal("an expired record found at load time should be deleted")
	}
}

func TestAbsoluteTimeoutCannotBeExtended(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")

	// Stay active every 20 minutes for just under the absolute limit.
	for elapsed := time.Duration(0); elapsed+20*time.Minute < DefaultAbsoluteTimeout; elapsed += 20 * time.Minute {
		h.clock.advance(20 * time.Minute)
		if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusOK {
			t.Fatalf("active session rejected after %s: %d", elapsed+20*time.Minute, rr.Code)
		}
	}
	h.clock.advance(20 * time.Minute)
	if rr := h.do(http.MethodGet, "/me", c); rr.Code != http.StatusUnauthorized {
		t.Fatalf("a constantly active session outlived the absolute timeout: %d", rr.Code)
	}
}

func TestActivityIsRecordedAtMostOncePerInterval(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")
	h.store.touches = 0

	for range 5 {
		h.clock.advance(5 * time.Second)
		h.do(http.MethodGet, "/me", c)
	}
	if h.store.touches != 0 {
		t.Fatalf("%d writes within one minute; want 0 (each request must not cost a write)", h.store.touches)
	}
	h.clock.advance(touchInterval)
	h.do(http.MethodGet, "/me", c)
	if h.store.touches != 1 {
		t.Fatalf("%d writes after a minute; want 1", h.store.touches)
	}
}

func TestMalformedCookiesNeverReachTheStore(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	for _, value := range []string{"", "short", strings.Repeat("a", tokenLen+1), "../../etc/passwd"} {
		h.do(http.MethodGet, "/me", &http.Cookie{Name: h.m.CookieName(), Value: value})
	}
	if h.store.gets != 0 {
		t.Fatalf("%d store lookups for malformed cookies; want 0", h.store.gets)
	}
	if rr := h.do(http.MethodGet, "/me", &http.Cookie{Name: h.m.CookieName(), Value: strings.Repeat("a", tokenLen)}); rr.Code != http.StatusUnauthorized {
		t.Fatalf("an unknown well-formed token = %d; want 401", rr.Code)
	}
}

func TestStoreOutageFailsClosed(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	c := h.login("alice", "member")

	h.store.getErr = errors.New("connection refused")
	rr := h.do(http.MethodGet, "/me", c)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d during a store outage; want 503, never a silent anonymous session", rr.Code)
	}
}

func TestLostLoginIsAnErrorNotASuccess(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	h.store.createErr = errors.New("disk full")

	rr := h.do(http.MethodPost, "/login?user=alice&role=member", nil)
	if rr.Code != http.StatusInternalServerError || strings.Contains(rr.Body.String(), "ok") {
		t.Fatalf("login = %d %q; want 500 when the session could not be saved", rr.Code, rr.Body.String())
	}
	if h.cookieFrom(rr) != nil {
		t.Fatal("a cookie was issued for a session that was not saved")
	}
}

func TestRequireRole(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	if rr := h.do(http.MethodGet, "/admin", nil); rr.Code != http.StatusForbidden {
		t.Errorf("anonymous /admin = %d; want 403", rr.Code)
	}
	if rr := h.do(http.MethodGet, "/admin", h.login("alice", "member")); rr.Code != http.StatusForbidden {
		t.Errorf("member /admin = %d; want 403", rr.Code)
	}
	if rr := h.do(http.MethodGet, "/admin", h.login("root", "admin")); rr.Code != http.StatusOK {
		t.Errorf("admin /admin = %d; want 200", rr.Code)
	}
}

func TestRequireCSRF(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	rr := h.do(http.MethodGet, "/csrf", nil)
	c, token := h.cookieFrom(rr), rr.Body.String()

	if rr := h.do(http.MethodPost, "/unsafe", nil); rr.Code != http.StatusForbidden {
		t.Errorf("no session = %d; want 403", rr.Code)
	}
	if rr := h.do(http.MethodPost, "/unsafe", c); rr.Code != http.StatusForbidden {
		t.Errorf("no token = %d; want 403", rr.Code)
	}
	if rr := h.do(http.MethodPost, "/unsafe", c, "X-CSRF-Token", "wrong"); rr.Code != http.StatusForbidden {
		t.Errorf("wrong token = %d; want 403", rr.Code)
	}
	if rr := h.do(http.MethodPost, "/unsafe", c, "X-CSRF-Token", token); rr.Code != http.StatusNoContent {
		t.Errorf("header token = %d; want 204", rr.Code)
	}

	form := url.Values{"csrf_token": {token}}
	req := httptest.NewRequest(http.MethodPost, "/unsafe", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(c)
	formRR := httptest.NewRecorder()
	h.h.ServeHTTP(formRR, req)
	if formRR.Code != http.StatusNoContent {
		t.Errorf("form token = %d; want 204", formRR.Code)
	}
}

func TestCSRFTokenIsStableAcrossRequests(t *testing.T) {
	h := newHarness(t, config.EnvironmentProduction)
	rr := h.do(http.MethodGet, "/csrf", nil)
	c, first := h.cookieFrom(rr), rr.Body.String()

	again := h.do(http.MethodGet, "/csrf", c)
	if again.Body.String() != first || h.cookieFrom(again) != nil {
		t.Fatal("an existing session must keep its CSRF token and not be re-issued")
	}
}

func TestNewSessionManagerValidates(t *testing.T) {
	if _, err := NewSessionManager(Config{}); err == nil {
		t.Error("a manager without a store must be refused")
	}
	if _, err := NewSessionManager(Config{Store: NewMemoryStore(), IdleTimeout: 2 * time.Hour, AbsoluteTimeout: time.Hour}); err == nil {
		t.Error("an idle timeout longer than the absolute timeout must be refused")
	}
}

func TestCleanupWorkerRemovesExpiredSessions(t *testing.T) {
	store := NewMemoryStore()
	now := time.Now()
	_ = store.Create(context.Background(), "old", Record{IdleExpiresAt: now.Add(-time.Hour), AbsoluteExpiresAt: now.Add(time.Hour)})
	_ = store.Create(context.Background(), "live", Record{IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour)})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- CleanupWorker(store, 10*time.Millisecond, slog.New(slog.DiscardHandler)).Run(ctx) }()

	deadline := time.After(2 * time.Second)
	for store.Len() != 1 {
		select {
		case <-deadline:
			t.Fatalf("expired session not removed; %d records", store.Len())
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("worker returned %v; want context.Canceled on shutdown", err)
	}
}

// The session middleware wraps the response writer; it must stay transparent to
// http.ResponseController, or streaming and per-request deadlines stop working.
func TestSessionMiddlewareKeepsTheResponseWriterTransparent(t *testing.T) {
	h := newHarness(t, config.EnvironmentDevelopment)
	var flushErr error
	wrapped := h.m.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushErr = http.NewResponseController(w).Flush()
	}))
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if flushErr != nil || !rec.Flushed {
		t.Fatalf("Flush() = %v, flushed = %v; want the flush to reach the real writer", flushErr, rec.Flushed)
	}
}
