package pages

import (
	"github.com/a-h/templ"
	"net/http"

	"github.com/abnormal-bytes/demo-go-app/internal/config"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/layouts"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/pages"
)

type Handlers struct {
	cfg *config.Config
}

func New(cfg *config.Config) *Handlers {
	h := &Handlers{cfg: cfg}
	return h
}

func (h *Handlers) Home(w http.ResponseWriter, r *http.Request) {
	page := layouts.Base("Demo Go App", pages.HomePage())
	templ.Handler(page).ServeHTTP(w, r)
}
