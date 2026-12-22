// Package ui embeds the static assets served by the app and meta servers.
// The templ components live in the layouts and pages subpackages.
package ui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed static
var staticFiles embed.FS

// htmx is vendored at static/js/htmx.min.js (v2.0.11, sha256
// d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717). The CSP is
// script-src 'self'; style-src 'self', so there is no inline script or style: put
// CSS in static/css/app.css. htmx is configured with allowEval: false and no
// injected indicator styles.
//
// StaticHandler serves the embedded static directory under the /static/ URL
// prefix. Directory listings are disabled. Caching is one hour rather than
// "immutable" because file names are not content-hashed, so every file also
// carries an ETag derived from its content: embedded files have no modification
// time, and without an ETag a browser could never revalidate, only refetch.
func StaticHandler() http.Handler {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the embed directive guarantees the directory exists
	}
	etags := contentETags(sub)
	files := http.StripPrefix("/static", http.FileServer(noListingFS{http.FS(sub)}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		if etag, ok := etags[strings.TrimPrefix(r.URL.Path, "/static/")]; ok {
			// net/http answers If-None-Match with 304 when the ETag header is set.
			w.Header().Set("ETag", etag)
		}
		files.ServeHTTP(w, r)
	})
}

// contentETags maps each file's path to a strong ETag of its content. The files
// are compiled into the binary, so this runs once and never goes stale.
func contentETags(fsys fs.FS) map[string]string {
	etags := map[string]string{}
	_ = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		etags[name] = `"` + hex.EncodeToString(sum[:16]) + `"`
		return nil
	})
	return etags
}

type noListingFS struct{ fs http.FileSystem }

func (n noListingFS) Open(name string) (http.File, error) {
	if strings.HasSuffix(name, "/") {
		return nil, fs.ErrNotExist
	}
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if stat, err := f.Stat(); err != nil || stat.IsDir() {
		_ = f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}
