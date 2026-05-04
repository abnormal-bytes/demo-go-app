package middleware

import (
	"errors"
	"net/http"

	"github.com/abnormal-bytes/demo-go-app/internal/api"
)

func RequireJSONContentType() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := api.RequireJSONContentType(r); err != nil {
				api.WriteDetailedError(w, http.StatusUnsupportedMediaType, api.DecodeError(err))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func WriteAPIError(w http.ResponseWriter, status int, code, message string) {
	api.WriteError(w, status, code, message)
}

func WriteValidationError(w http.ResponseWriter, err error) {
	api.WriteDetailedError(w, http.StatusBadRequest, api.ValidationError(err))
}

func WriteDecodeError(w http.ResponseWriter, err error) {
	detail := api.DecodeError(err)
	status := http.StatusBadRequest
	if errors.Is(err, api.ErrUnsupportedMediaType) {
		status = http.StatusUnsupportedMediaType
	}
	if errors.Is(err, api.ErrBodyTooLarge) {
		status = http.StatusRequestEntityTooLarge
	}
	api.WriteDetailedError(w, status, detail)
}
