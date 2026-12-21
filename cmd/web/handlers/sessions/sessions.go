// Package sessions is the reference for routes that use browser sessions
// (SESSIONS_ENABLED=true). It shows the three things every such service needs:
// reading the session, a CSRF-protected state change, and logout that really
// ends the session. Signing a user in is the part that depends on your identity
// provider: after it has verified the user, call Manager.Authenticate.
package sessions

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/abnormal-bytes/demo-go-app/internal/auth"
	"github.com/abnormal-bytes/demo-go-app/internal/observability"
)

// Manager is what the handlers need from auth.SessionManager.
type Manager interface {
	Destroy(*auth.Session)
}

type Options struct {
	Manager Manager
	Logger  *slog.Logger
}

type Handlers struct {
	manager Manager
	logger  *slog.Logger
}

func New(opts Options) *Handlers {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Handlers{manager: opts.Manager, logger: logger}
}

type sessionResponse struct {
	Authenticated bool   `json:"authenticated"`
	UserID        string `json:"user_id,omitempty"`
	Role          string `json:"role,omitempty"`
	// CSRFToken is sent back in the X-CSRF-Token header on unsafe requests.
	CSRFToken string `json:"csrf_token"`
}

// Show reports the session and hands out its CSRF token. The first call from a
// client starts an (anonymous) session and sets its cookie.
func (h *Handlers) Show(w http.ResponseWriter, r *http.Request) {
	session := auth.SessionFromContext(r.Context())
	writeJSON(w, http.StatusOK, sessionResponse{
		Authenticated: session.Authenticated(),
		UserID:        session.UserID,
		Role:          session.Role,
		CSRFToken:     session.CSRF(),
	})
}

// Me is behind RequireAuthenticated: it answers only for signed-in users.
func (h *Handlers) Me(w http.ResponseWriter, r *http.Request) {
	session := auth.SessionFromContext(r.Context())
	writeJSON(w, http.StatusOK, sessionResponse{
		Authenticated: true,
		UserID:        session.UserID,
		Role:          session.Role,
	})
}

// Logout is behind RequireCSRF. It deletes the server-side session, so the
// cookie is useless afterwards even if a copy exists.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	session := auth.SessionFromContext(r.Context())
	if session.Authenticated() {
		observability.SecurityEvent(r.Context(), h.logger, "logout", "success", "user_id", session.UserID)
	}
	h.manager.Destroy(session)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	// Responses that depend on a cookie must never be stored by a shared cache.
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
