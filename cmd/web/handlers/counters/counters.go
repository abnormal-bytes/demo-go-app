// Package counters is the reference for a handler that uses the database: it
// takes a small interface it defines itself (not the models package's types or
// the pool), validates input, and maps model error kinds to HTTP statuses.
// Replace it with your own feature; keep the shape.
package counters

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
	"github.com/abnormal-bytes/demo-go-app/internal/models"
)

// Store is what the handlers need. *models.CounterModel satisfies it.
type Store interface {
	Get(ctx context.Context, name string) (models.Counter, error)
	IncrementExisting(ctx context.Context, name string) (models.Counter, error)
}

type Options struct {
	Counters Store
	Logger   *slog.Logger
}

type Handlers struct {
	counters Store
	logger   *slog.Logger
}

func New(opts Options) *Handlers {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Handlers{counters: opts.Counters, logger: logger}
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Get answers GET /api/reference/counters/{name}.
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	name, ok := h.name(w, r)
	if !ok {
		return
	}
	counter, err := h.counters.Get(r.Context(), name)
	h.respond(w, r, counter, err)
}

// Increment answers POST /api/reference/counters/{name}/increment. Counters are
// created by migrations or seed data, never by clients: an endpoint that creates
// a row per unseen name lets anyone fill the table.
func (h *Handlers) Increment(w http.ResponseWriter, r *http.Request) {
	name, ok := h.name(w, r)
	if !ok {
		return
	}
	counter, err := h.counters.IncrementExisting(r.Context(), name)
	h.respond(w, r, counter, err)
}

func (h *Handlers) name(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.PathValue("name")
	if !namePattern.MatchString(name) {
		errs := api.FieldErrors{"name": "must be 1-63 lowercase letters, digits or hyphens, starting with a letter or digit"}
		api.WriteDetailedError(w, http.StatusBadRequest, api.ValidationError(errs))
		return "", false
	}
	return name, true
}

func (h *Handlers) respond(w http.ResponseWriter, r *http.Request, counter models.Counter, err error) {
	if err != nil {
		switch models.ErrorKindOf(err) {
		case models.ErrorKindNotFound:
			api.WriteError(w, http.StatusNotFound, "not_found", "Counter not found")
		case models.ErrorKindUnavailable:
			api.WriteError(w, http.StatusServiceUnavailable, "unavailable", "Temporarily unavailable, retry shortly")
		default:
			// The driver error can name tables and columns: log it, never return it.
			h.logger.ErrorContext(r.Context(), "counter request failed", "error", err)
			api.WriteError(w, http.StatusInternalServerError, "internal_error", "Internal server error")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(counter)
}
