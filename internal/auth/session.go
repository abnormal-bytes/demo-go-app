// Package auth provides server-side browser sessions.
//
// The cookie holds a random 256-bit token and nothing else; the session itself
// lives in a Store (Postgres, Redis, ...), keyed by the token's SHA-256 hash.
// That is what makes logout, "sign out everywhere" and account deactivation
// real: deleting the record ends the session, whatever copies of the cookie
// exist. There is no signing secret to rotate or leak.
//
// Authentication itself (who the user is) is not done here. Use an identity
// provider (OIDC), and call SessionManager.Authenticate once it has vouched for
// the user. This package decides what happens next: rotate the session ID,
// record the user, expire it, revoke it.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

const (
	DefaultIdleTimeout     = 30 * time.Minute
	DefaultAbsoluteTimeout = 12 * time.Hour

	// touchInterval bounds write load: activity is recorded at most this often
	// per session, so a busy session costs one write a minute, not one per request.
	touchInterval = time.Minute

	tokenBytes     = 32
	tokenLen       = 43 // base64url (no padding) of tokenBytes
	csrfHeaderName = "X-CSRF-Token"
	csrfFormField  = "csrf_token"
)

// Session is the request's view of its session. It is anonymous until
// Authenticate is called, and it is only written to the Store once there is
// something worth keeping (a login, or a CSRF token handed out), so crawlers
// and API clients that never log in create no rows.
type Session struct {
	UserID          string
	Role            string
	AuthenticatedAt time.Time

	csrf string

	// id is the store key of the persisted record, empty if there is none yet.
	id        string
	rec       Record
	rotate    bool
	destroyed bool
	dirty     bool
}

// Authenticated reports whether a user has signed in on this session.
func (s *Session) Authenticated() bool { return s.UserID != "" }

// CSRF returns the session's CSRF token, creating one if needed. Render it into
// forms (field csrf_token) or send it to scripts (header X-CSRF-Token).
func (s *Session) CSRF() string {
	if s.csrf == "" {
		s.csrf = randomToken()
		s.dirty = true
	}
	return s.csrf
}

// Config configures a SessionManager.
type Config struct {
	Store Store
	Env   config.Environment
	// IdleTimeout ends a session that has not been used for this long.
	IdleTimeout time.Duration
	// AbsoluteTimeout ends a session this long after sign-in however busy it is.
	AbsoluteTimeout time.Duration
	Logger          *slog.Logger
}

type SessionManager struct {
	store      Store
	secure     bool
	cookieName string
	idle       time.Duration
	absolute   time.Duration
	logger     *slog.Logger
	now        func() time.Time
}

type sessionContextKey struct{}

// NewSessionManager validates cfg and returns a manager. Zero timeouts take the defaults.
func NewSessionManager(cfg Config) (*SessionManager, error) {
	if cfg.Store == nil {
		return nil, errors.New("auth: a session store is required")
	}
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = DefaultIdleTimeout
	}
	if cfg.AbsoluteTimeout == 0 {
		cfg.AbsoluteTimeout = DefaultAbsoluteTimeout
	}
	if cfg.IdleTimeout < 0 || cfg.AbsoluteTimeout < cfg.IdleTimeout {
		return nil, fmt.Errorf("auth: idle timeout %s must be positive and not longer than the absolute timeout %s", cfg.IdleTimeout, cfg.AbsoluteTimeout)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	m := &SessionManager{
		store:    cfg.Store,
		secure:   cfg.Env != config.EnvironmentDevelopment,
		idle:     cfg.IdleTimeout,
		absolute: cfg.AbsoluteTimeout,
		logger:   cfg.Logger,
		now:      time.Now,
	}
	m.cookieName = "session"
	if m.secure {
		// The __Host- prefix makes browsers refuse the cookie unless it is Secure,
		// has Path=/ and no Domain, so a sibling subdomain cannot plant one.
		m.cookieName = "__Host-session"
	}
	return m, nil
}

// CookieName is the session cookie's name (it depends on the environment).
func (m *SessionManager) CookieName() string { return m.cookieName }

// Middleware loads the session for each request and saves changes. Apply it to
// the routes that use sessions, not globally: while the store is unavailable
// those requests answer 503 (failing closed), and pages that need no session
// should keep working.
//
// Session changes (Authenticate, Destroy, CSRF) must happen before the handler
// writes its response: the cookie and the store are updated as the headers go out.
func (m *SessionManager) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, err := m.load(r)
			if err != nil {
				m.logger.ErrorContext(r.Context(), "session store unavailable", "error", err)
				http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
				return
			}

			sw := &sessionWriter{ResponseWriter: w, commit: func(ctx context.Context) error {
				return m.commit(ctx, w, session)
			}, logger: m.logger, ctx: r.Context()}

			ctx := context.WithValue(r.Context(), sessionContextKey{}, session)
			next.ServeHTTP(sw, r.WithContext(ctx))
			sw.flush()
		})
	}
}

// SessionFromContext returns the request's session, or nil outside Middleware.
func SessionFromContext(ctx context.Context) *Session {
	session, _ := ctx.Value(sessionContextKey{}).(*Session)
	return session
}

// Authenticate records that userID signed in with role. It starts a new session
// ID (so an ID planted before login is useless afterwards) and a new CSRF token.
// Call it only after the identity provider has verified the user.
func (m *SessionManager) Authenticate(s *Session, userID, role string) {
	s.UserID, s.Role = userID, role
	s.AuthenticatedAt = m.now().UTC()
	s.csrf = randomToken()
	s.rotate, s.dirty, s.destroyed = true, true, false
}

// Destroy ends the session: the record is deleted and the cookie cleared.
func (m *SessionManager) Destroy(s *Session) {
	s.UserID, s.Role, s.csrf = "", "", ""
	s.AuthenticatedAt = time.Time{}
	s.destroyed = true
}

// RevokeUser ends every session of a user, on every replica. Use it for
// "sign out everywhere", after a password reset, and when deactivating an account.
func (m *SessionManager) RevokeUser(ctx context.Context, userID string) error {
	return m.store.DeleteByUser(ctx, userID)
}

func (m *SessionManager) load(r *http.Request) (*Session, error) {
	cookie, err := r.Cookie(m.cookieName)
	if err != nil || len(cookie.Value) != tokenLen {
		// No cookie (http.ErrNoCookie) or a malformed one: an anonymous request, not a failure.
		return &Session{}, nil //nolint:nilerr // see above
	}

	id := hashToken(cookie.Value)
	rec, err := m.store.Get(r.Context(), id)
	switch {
	case errors.Is(err, ErrSessionNotFound):
		return &Session{}, nil
	case err != nil:
		return nil, err
	}

	now := m.now()
	if rec.Expired(now) {
		// Best effort: the cleanup worker removes it if this fails.
		if err := m.store.Delete(r.Context(), id); err != nil {
			m.logger.WarnContext(r.Context(), "could not delete an expired session", "error", err)
		}
		return &Session{}, nil
	}
	return &Session{
		UserID: rec.UserID, Role: rec.Role, AuthenticatedAt: rec.AuthenticatedAt,
		csrf: rec.CSRFToken, id: id, rec: rec,
	}, nil
}

// commit applies the request's session changes to the store and the cookie.
func (m *SessionManager) commit(ctx context.Context, w http.ResponseWriter, s *Session) error {
	now := m.now().UTC()

	switch {
	case s.destroyed:
		m.clearCookie(w)
		if s.id == "" {
			return nil
		}
		return m.store.Delete(ctx, s.id)

	case s.rotate || (s.id == "" && s.dirty):
		token := randomToken()
		id := hashToken(token)
		rec := Record{
			UserID: s.UserID, Role: s.Role, CSRFToken: s.CSRF(),
			CreatedAt: now, AuthenticatedAt: s.AuthenticatedAt.UTC(), LastSeenAt: now,
			IdleExpiresAt: now.Add(m.idle), AbsoluteExpiresAt: now.Add(m.absolute),
		}
		if err := m.store.Create(ctx, id, rec); err != nil {
			return err
		}
		m.setCookie(w, token, m.absolute)
		if s.id != "" {
			// The previous ID must stop working now; failing to delete it is
			// logged, not fatal, because the new session is already in place.
			if err := m.store.Delete(ctx, s.id); err != nil {
				m.logger.WarnContext(ctx, "could not delete the replaced session", "error", err)
			}
		}
		s.id, s.rec, s.rotate, s.dirty = id, rec, false, false

	case s.id != "" && now.Sub(s.rec.LastSeenAt) >= touchInterval:
		idle := minTime(now.Add(m.idle), s.rec.AbsoluteExpiresAt)
		if err := m.store.Touch(ctx, s.id, now, idle); err != nil && !errors.Is(err, ErrSessionNotFound) {
			m.logger.WarnContext(ctx, "could not record session activity", "error", err)
		}
	}
	return nil
}

func (m *SessionManager) setCookie(w http.ResponseWriter, token string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is only off for local HTTP development
		Name:     m.cookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(maxAge.Seconds()),
	})
}

func (m *SessionManager) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is only off for local HTTP development
		Name:     m.cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

// RequireAuthenticated answers 401 unless a user has signed in.
func (m *SessionManager) RequireAuthenticated() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if session := SessionFromContext(r.Context()); session == nil || !session.Authenticated() {
				deny(w, r, http.StatusUnauthorized, "unauthorized", "Authentication required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireRole answers 403 unless the signed-in user has role.
func (m *SessionManager) RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session := SessionFromContext(r.Context())
			if session == nil || !session.Authenticated() || session.Role != role {
				deny(w, r, http.StatusForbidden, "forbidden", "Insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireCSRF answers 403 on unsafe methods unless the request carries the
// session's CSRF token in X-CSRF-Token or the csrf_token form field.
func (m *SessionManager) RequireCSRF() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			session := SessionFromContext(r.Context())
			if session == nil || session.csrf == "" {
				deny(w, r, http.StatusForbidden, "csrf_token_invalid", "Missing or invalid CSRF token")
				return
			}

			provided := r.Header.Get(csrfHeaderName)
			if provided == "" {
				_ = r.ParseForm()
				provided = r.FormValue(csrfFormField)
			}
			if subtle.ConstantTimeCompare([]byte(session.csrf), []byte(provided)) != 1 {
				deny(w, r, http.StatusForbidden, "csrf_token_invalid", "Missing or invalid CSRF token")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// sessionWriter saves the session just before response headers are sent. If the
// save fails the client gets a 500 instead of a response that silently lost a
// login or a logout.
type sessionWriter struct {
	http.ResponseWriter
	commit    func(context.Context) error
	logger    *slog.Logger
	ctx       context.Context
	committed bool
	failed    bool
}

func (w *sessionWriter) flush() {
	if w.committed {
		return
	}
	w.committed = true
	if err := w.commit(w.ctx); err != nil {
		w.logger.ErrorContext(w.ctx, "could not save the session", "error", err)
		w.failed = true
		http.Error(w.ResponseWriter, "Internal Server Error", http.StatusInternalServerError)
	}
}

func (w *sessionWriter) WriteHeader(status int) {
	w.flush()
	if w.failed {
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *sessionWriter) Write(data []byte) (int, error) {
	w.flush()
	if w.failed {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

func (w *sessionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// deny answers with the API's JSON error envelope on /api/ routes and plain
// text elsewhere, so API clients and browsers both get a response they expect.
func deny(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		api.WriteError(w, status, code, message)
		return
	}
	http.Error(w, http.StatusText(status), status)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// randomToken returns 256 bits from the system CSPRNG. crypto/rand.Read does
// not return an error: if the system cannot supply randomness the runtime
// terminates the process, which is the right outcome for a security token.
func randomToken() string {
	buf := make([]byte, tokenBytes)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
