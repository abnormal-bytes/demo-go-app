package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
)

var (
	ErrUnsupportedMediaType = errors.New("unsupported media type")
	ErrBodyRequired         = errors.New("request body required")
	ErrBodyTooLarge         = errors.New("request body too large")
	ErrMalformedJSON        = errors.New("malformed json")
	ErrUnknownField         = errors.New("unknown json field")
)

func RequireJSONContentType(r *http.Request) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodDelete {
		return nil
	}
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		return ErrUnsupportedMediaType
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ErrUnsupportedMediaType
	}
	if mediaType != "application/json" {
		return ErrUnsupportedMediaType
	}
	return nil
}

func DecodeJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxBytesErr *http.MaxBytesError
		switch {
		case errors.Is(err, io.EOF):
			return ErrBodyRequired
		case errors.As(err, &maxBytesErr):
			return ErrBodyTooLarge
		// encoding/json has no typed error for unknown fields.
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			field := strings.TrimPrefix(err.Error(), "json: unknown field ")
			return fmt.Errorf("%w %s", ErrUnknownField, field)
		default:
			return ErrMalformedJSON
		}
	}

	// Anything after the first document, even another valid one, is rejected.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return ErrBodyTooLarge
		}
		return ErrMalformedJSON
	}
	return nil
}
