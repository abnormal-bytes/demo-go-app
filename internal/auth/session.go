package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
)

const (
	defaultCookieName = "timetrail_session"
	defaultSessionTTL = 12 * time.Hour
	csrfHeaderName    = "X-CSRF-Token"
	csrfFormField     = "csrf_token"
)

type Session struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id,omitempty"`
	Role            string    `json:"role,omitempty"`
	CSRFToken       string    `json:"csrf_token"`
	AuthenticatedAt time.Time `json:"authenticated_at,omitempty"`
	ExpiresAt       time.Time `json:"expires_at"`

	dirty       bool
	invalidated bool
}

type SessionManager struct {
	CookieName string
	Encrypt    bool
	Env        config.Environment
	MaxAge     time.Duration
	signKey    []byte
	encryptKey []byte
}

type sessionContextKey struct{}

func NewSessionManager(secret string, env config.Environment, encrypt bool) *SessionManager {
	signKey := sha256.Sum256([]byte("sign:" + secret))
	encryptKey := sha256.Sum256([]byte("encrypt:" + secret))
	return &SessionManager{
		CookieName: defaultCookieName,
		Encrypt:    encrypt,
		Env:        env,
		MaxAge:     defaultSessionTTL,
		signKey:    signKey[:],
		encryptKey: encryptKey[:],
	}
}

func (m *SessionManager) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, hadCookie, err := m.Load(r)
			if err != nil {
				http.Error(w, "Invalid session", http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), sessionContextKey{}, session)
			next.ServeHTTP(w, r.WithContext(ctx))

			switch {
			case session.invalidated:
				m.clearCookie(w)
			case session.dirty || !hadCookie:
				_ = m.Save(w, session)
			}
		})
	}
}

func SessionFromContext(ctx context.Context) *Session {
	session, _ := ctx.Value(sessionContextKey{}).(*Session)
	return session
}

func (m *SessionManager) Load(r *http.Request) (*Session, bool, error) {
	cookie, err := r.Cookie(m.CookieName)
	if err != nil {
		if err == http.ErrNoCookie {
			return m.NewSession(), false, nil
		}
		return nil, false, err
	}

	session, err := m.decode(cookie.Value)
	if err != nil {
		return nil, true, err
	}
	if time.Now().After(session.ExpiresAt) {
		return m.NewSession(), true, nil
	}
	return session, true, nil
}

func (m *SessionManager) NewSession() *Session {
	now := time.Now().UTC()
	return &Session{
		ID:        randomToken(16),
		CSRFToken: randomToken(16),
		ExpiresAt: now.Add(m.MaxAge),
		dirty:     true,
	}
}

func (m *SessionManager) Save(w http.ResponseWriter, session *Session) error {
	if session.ID == "" {
		session.ID = randomToken(16)
	}
	if session.CSRFToken == "" {
		session.CSRFToken = randomToken(16)
	}
	if session.ExpiresAt.IsZero() {
		session.ExpiresAt = time.Now().UTC().Add(m.MaxAge)
	}
	encoded, err := m.encode(session)
	if err != nil {
		return err
	}

	// #nosec G124 -- Secure is required outside development and intentionally relaxed only for local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     m.CookieName,
		Value:    encoded,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.Env != config.EnvironmentDevelopment,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(m.MaxAge.Seconds()),
	})
	session.dirty = false
	return nil
}

func (m *SessionManager) Rotate(session *Session) {
	session.ID = randomToken(16)
	session.CSRFToken = randomToken(16)
	session.ExpiresAt = time.Now().UTC().Add(m.MaxAge)
	session.dirty = true
}

func (m *SessionManager) Authenticate(session *Session, userID, role string) {
	m.Rotate(session)
	session.UserID = userID
	session.Role = role
	session.AuthenticatedAt = time.Now().UTC()
	session.dirty = true
}

func (m *SessionManager) Destroy(session *Session) {
	*session = Session{invalidated: true}
}

func (m *SessionManager) RequireAuthenticated() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session := SessionFromContext(r.Context())
			if session == nil || session.UserID == "" {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (m *SessionManager) RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session := SessionFromContext(r.Context())
			if session == nil || session.Role != role {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (m *SessionManager) RequireCSRF() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			session := SessionFromContext(r.Context())
			if session == nil || session.CSRFToken == "" {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}

			provided := r.Header.Get(csrfHeaderName)
			if provided == "" {
				_ = r.ParseForm()
				provided = r.FormValue(csrfFormField)
			}
			if subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(provided)) != 1 {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (m *SessionManager) clearCookie(w http.ResponseWriter) {
	// #nosec G124 -- Secure is required outside development and intentionally relaxed only for local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     m.CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.Env != config.EnvironmentDevelopment,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func (m *SessionManager) encode(session *Session) (string, error) {
	payload, err := json.Marshal(session)
	if err != nil {
		return "", fmt.Errorf("marshal session: %w", err)
	}

	if m.Encrypt {
		block, err := aes.NewCipher(m.encryptKey)
		if err != nil {
			return "", fmt.Errorf("create cipher: %w", err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return "", fmt.Errorf("create gcm: %w", err)
		}
		nonce := make([]byte, gcm.NonceSize())
		if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
			return "", fmt.Errorf("read nonce: %w", err)
		}
		ciphertext := gcm.Seal(nonce, nonce, payload, nil)
		return base64.RawURLEncoding.EncodeToString(ciphertext), nil
	}

	mac := hmac.New(sha256.New, m.signKey)
	mac.Write(payload)
	signature := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (m *SessionManager) decode(encoded string) (*Session, error) {
	var payload []byte
	if m.Encrypt {
		ciphertext, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("decode session: %w", err)
		}
		block, err := aes.NewCipher(m.encryptKey)
		if err != nil {
			return nil, fmt.Errorf("create cipher: %w", err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("create gcm: %w", err)
		}
		if len(ciphertext) < gcm.NonceSize() {
			return nil, fmt.Errorf("ciphertext too short")
		}
		nonce, data := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
		plaintext, err := gcm.Open(nil, nonce, data, nil)
		if err != nil {
			return nil, fmt.Errorf("decrypt session: %w", err)
		}
		payload = plaintext
	} else {
		parts := strings.Split(encoded, ".")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid signed session format")
		}
		rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
		if err != nil {
			return nil, fmt.Errorf("decode session payload: %w", err)
		}
		rawSig, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err != nil {
			return nil, fmt.Errorf("decode session signature: %w", err)
		}
		mac := hmac.New(sha256.New, m.signKey)
		mac.Write(rawPayload)
		expected := mac.Sum(nil)
		if subtle.ConstantTimeCompare(rawSig, expected) != 1 {
			return nil, fmt.Errorf("invalid session signature")
		}
		payload = rawPayload
	}

	session := &Session{}
	if err := json.Unmarshal(payload, session); err != nil {
		return nil, fmt.Errorf("unmarshal session: %w", err)
	}
	return session, nil
}

func randomToken(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}
