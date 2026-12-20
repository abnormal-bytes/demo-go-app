// Package pages serves the templ/htmx user interface. Delete this package (and
// the routes in router.go) for an API-only service, or set UI_ENABLED=false.
package pages

import (
	"net/http"

	"github.com/a-h/templ"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/layouts"
	"github.com/abnormal-bytes/demo-go-app/internal/ui/pages"
)

type Handlers struct{}

func New() *Handlers {
	return &Handlers{}
}

func (h *Handlers) Home(w http.ResponseWriter, r *http.Request) {
	page := layouts.Base("Demo Go App", pages.HomePage())
	templ.Handler(page).ServeHTTP(w, r)
}

// Greeting is an htmx fragment endpoint: it returns a snippet, not a full page.
func (h *Handlers) Greeting(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if runes := []rune(name); len(runes) > 100 {
		name = string(runes[:100])
	}
	templ.Handler(pages.Greeting(name)).ServeHTTP(w, r)
}
