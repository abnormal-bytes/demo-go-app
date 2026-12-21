package counters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/internal/models"
	"github.com/jackc/pgx/v5"
)

type fakeStore struct {
	counters map[string]int64
	err      error
}

func (f *fakeStore) Get(_ context.Context, name string) (models.Counter, error) {
	if f.err != nil {
		return models.Counter{}, f.err
	}
	v, ok := f.counters[name]
	if !ok {
		return models.Counter{}, models.ClassifyError(pgx.ErrNoRows)
	}
	return models.Counter{Name: name, Value: v}, nil
}

func (f *fakeStore) IncrementExisting(ctx context.Context, name string) (models.Counter, error) {
	if _, err := f.Get(ctx, name); err != nil {
		return models.Counter{}, err
	}
	f.counters[name]++
	return models.Counter{Name: name, Value: f.counters[name]}, nil
}

// routes mounts the handlers the way the router does, so PathValue works.
func routes(store Store, logs *bytes.Buffer) http.Handler {
	logger := slog.New(slog.DiscardHandler)
	if logs != nil {
		logger = slog.New(slog.NewTextHandler(logs, nil))
	}
	h := New(Options{Counters: store, Logger: logger})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/reference/counters/{name}", h.Get)
	mux.HandleFunc("POST /api/reference/counters/{name}/increment", h.Increment)
	return mux
}

func call(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
	return rr
}

func TestGetAndIncrement(t *testing.T) {
	h := routes(&fakeStore{counters: map[string]int64{"homepage": 41}}, nil)

	rr := call(h, http.MethodPost, "/api/reference/counters/homepage/increment")
	var got models.Counter
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || rr.Code != http.StatusOK || got.Value != 42 {
		t.Fatalf("increment = %d %s (%v)", rr.Code, rr.Body.String(), err)
	}
	rr = call(h, http.MethodGet, "/api/reference/counters/homepage")
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil || got.Name != "homepage" || got.Value != 42 {
		t.Fatalf("get = %d %s (%v)", rr.Code, rr.Body.String(), err)
	}
}

func TestUnknownCounterIsNotCreatedByAClient(t *testing.T) {
	store := &fakeStore{counters: map[string]int64{}}
	h := routes(store, nil)

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/reference/counters/missing"},
		{http.MethodPost, "/api/reference/counters/missing/increment"},
	} {
		rr := call(h, tc.method, tc.path)
		if rr.Code != http.StatusNotFound || !strings.Contains(rr.Body.String(), `"not_found"`) {
			t.Errorf("%s %s = %d %s; want 404 not_found", tc.method, tc.path, rr.Code, rr.Body.String())
		}
	}
	if len(store.counters) != 0 {
		t.Fatalf("counters = %v; a request must not create rows", store.counters)
	}
}

func TestNamesAreValidated(t *testing.T) {
	h := routes(&fakeStore{counters: map[string]int64{}}, nil)
	for _, name := range []string{"UPPER", "-leading", "with_underscore", "dot.dot", strings.Repeat("a", 64), "%E2%98%83"} {
		rr := call(h, http.MethodGet, "/api/reference/counters/"+name)
		if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), `"name"`) {
			t.Errorf("name %q = %d %s; want 400 with a field error", name, rr.Code, rr.Body.String())
		}
	}
}

func TestDatabaseErrorsAreMappedAndNotLeaked(t *testing.T) {
	driverDetail := `relation "counters" does not exist (SQLSTATE 42P01)`
	var logs bytes.Buffer
	h := routes(&fakeStore{err: models.ClassifyError(errors.New(driverDetail))}, &logs)

	rr := call(h, http.MethodGet, "/api/reference/counters/homepage")
	if rr.Code != http.StatusInternalServerError || strings.Contains(rr.Body.String(), "counters\" does not exist") {
		t.Fatalf("status = %d, body %s; want 500 without driver details", rr.Code, rr.Body.String())
	}
	if !strings.Contains(logs.String(), "does not exist") {
		t.Fatal("the underlying error should be logged for operators")
	}

	retry := routes(&fakeStore{err: &models.DBError{Kind: models.ErrorKindUnavailable, Err: errors.New("deadlock")}}, nil)
	if rr := call(retry, http.MethodGet, "/api/reference/counters/homepage"); rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("an unavailable error = %d; want 503", rr.Code)
	}
}
