package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Wrappers must stay transparent to http.ResponseController, or streaming and
// per-request deadlines silently stop working behind them.
func TestResponseTrackerExposesTheUnderlyingWriter(t *testing.T) {
	rec := httptest.NewRecorder()
	tracker := newResponseTracker(rec)
	if err := http.NewResponseController(tracker).Flush(); err != nil {
		t.Fatalf("Flush() through the tracker = %v", err)
	}
	if !rec.Flushed {
		t.Fatal("the flush did not reach the underlying writer")
	}
}
