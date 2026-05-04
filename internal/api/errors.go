package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

type FieldErrors map[string]string

func (f FieldErrors) Error() string {
	if len(f) == 0 {
		return "validation failed"
	}
	return "validation failed: " + strings.Join(f.Pairs(), ", ")
}

func (f FieldErrors) Pairs() []string {
	pairs := make([]string, 0, len(f))
	for field, message := range f {
		pairs = append(pairs, field+"="+message)
	}
	return pairs
}

func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteDetailedError(w, status, ErrorDetail{
		Code:    code,
		Message: message,
	})
}

func WriteDetailedError(w http.ResponseWriter, status int, detail ErrorDetail) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{Error: detail})
}

func ValidationError(err error) ErrorDetail {
	var fieldErrs FieldErrors
	if errors.As(err, &fieldErrs) {
		return ErrorDetail{
			Code:    "validation_error",
			Message: "Request validation failed",
			Fields:  map[string]string(fieldErrs),
		}
	}
	return ErrorDetail{
		Code:    "validation_error",
		Message: err.Error(),
	}
}

func DecodeError(err error) ErrorDetail {
	switch {
	case errors.Is(err, ErrUnsupportedMediaType):
		return ErrorDetail{
			Code:    "unsupported_media_type",
			Message: "Content-Type must be application/json",
		}
	case errors.Is(err, ErrBodyRequired):
		return ErrorDetail{
			Code:    "request_body_required",
			Message: "Request body is required",
		}
	case errors.Is(err, ErrBodyTooLarge):
		return ErrorDetail{
			Code:    "request_too_large",
			Message: "Request body exceeds the allowed limit",
		}
	case errors.Is(err, ErrMalformedJSON):
		return ErrorDetail{
			Code:    "invalid_json",
			Message: "Request body contains malformed JSON",
		}
	case errors.Is(err, ErrUnknownField):
		return ErrorDetail{
			Code:    "unknown_field",
			Message: err.Error(),
		}
	default:
		return ErrorDetail{
			Code:    "invalid_request",
			Message: fmt.Sprintf("Invalid request: %v", err),
		}
	}
}
