package middleware

import "net/http"

type responseTracker struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func newResponseTracker(w http.ResponseWriter) *responseTracker {
	return &responseTracker{
		ResponseWriter: w,
		status:         http.StatusOK,
	}
}

func (r *responseTracker) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseTracker) Write(data []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(data)
	r.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *responseTracker) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
