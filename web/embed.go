// Package web embeds the built SvelteKit app (web/build, produced by
// `make web`) so the web UI ships inside the server binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// build/ always holds at least .gitkeep, so this compiles before the
// web UI has been built.
//
//go:embed all:build
var build embed.FS

const notBuilt = `<!doctype html>
<title>LibreTroopers</title>
<p>The web UI has not been built into this binary. Run <code>make web</code> and rebuild.</p>
`

// Handler serves the web UI. Paths without a file behind them get
// index.html, so the app's client-side router can handle them.
func Handler() http.Handler {
	root, err := fs.Sub(build, "build")
	if err != nil {
		panic(err) // the embed pattern guarantees build/ exists
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(notBuilt))
		})
	}

	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(root, name); err != nil {
			if path.Ext(name) != "" {
				http.NotFound(w, r) // a missing asset, not an app route
				return
			}
			http.ServeFileFS(w, r, root, "index.html")
			return
		}
		files.ServeHTTP(w, r)
	})
}
