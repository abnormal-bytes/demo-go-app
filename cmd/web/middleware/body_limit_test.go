package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLimitRequestBody(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			t.Errorf("ReadAll() error = %v", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	tests := []struct {
		name string
		body string
		want int
	}{
		{
			name: "within limit",
			body: "12345",
			want: http.StatusNoContent,
		},
		{
			name: "over limit",
			body: "123456",
			want: http.StatusRequestEntityTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body))

			LimitRequestBody(5)(next).ServeHTTP(rr, req)

			if rr.Code != tt.want {
				t.Fatalf("status = %d; want %d", rr.Code, tt.want)
			}
		})
	}
}

func TestLimitRequestBodyZeroIsNotApplied(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			t.Errorf("ReadAll() error = %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	rr := httptest.NewRecorder()
	LimitRequestBody(0)(next).ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("any size")))

	if rr.Code != http.StatusNoContent {
		t.Fatalf("status = %d; want %d", rr.Code, http.StatusNoContent)
	}
}
