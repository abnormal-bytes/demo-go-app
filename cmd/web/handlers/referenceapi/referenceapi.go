package referenceapi

import (
	"encoding/json"
	"net/http"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/middleware"
	"github.com/abnormal-bytes/demo-go-app/internal/api"
)

type Handlers struct{}

type echoRequest struct {
	Message string `json:"message"`
}

type echoResponse struct {
	Message string `json:"message"`
}

func New() Handlers {
	return Handlers{}
}

func (Handlers) Echo(w http.ResponseWriter, r *http.Request) {
	var req echoRequest
	if err := api.DecodeJSON(r, &req); err != nil {
		middleware.WriteDecodeError(w, err)
		return
	}

	errs := api.FieldErrors{}
	api.RequirePresent("message", req.Message, errs)
	if err := api.Validate(errs); err != nil {
		middleware.WriteValidationError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(echoResponse(req))
}
