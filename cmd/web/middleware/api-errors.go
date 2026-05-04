package middleware

import "net/http"

func APINotFound(w http.ResponseWriter, r *http.Request) {
	WriteAPIError(w, http.StatusNotFound, "not_found", "API route not found")
}
