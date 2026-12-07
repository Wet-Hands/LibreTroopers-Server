// Package web embeds the built SvelteKit app (web/build, produced by
// `make web`) so the web UI ships inside the server binary.
package web

import (
	"bytes"
	"context"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

type headKey struct{}

// WithHead returns a context whose requests for app pages get extra tags
// in index.html's <head>, such as the galaxy's title and theme.
func WithHead(ctx context.Context, head string) context.Context {
	return context.WithValue(ctx, headKey{}, head)
}

// HeadFrom returns the extra head tags WithHead added, or "".
func HeadFrom(ctx context.Context) string {
	head, _ := ctx.Value(headKey{}).(string)
	return head
}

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

	index, err := fs.ReadFile(root, "index.html")
	if err != nil {
		panic(err) // checked above
	}
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "index.html" {
			serveIndex(w, r, index)
			return
		}
		if _, err := fs.Stat(root, name); err != nil {
			if path.Ext(name) != "" {
				http.NotFound(w, r) // a missing asset, not an app route
				return
			}
			serveIndex(w, r, index)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// serveIndex sends the app's page, with the request's extra head tags.
func serveIndex(w http.ResponseWriter, r *http.Request, index []byte) {
	if head := HeadFrom(r.Context()); head != "" {
		index = bytes.Replace(index, []byte("</head>"), []byte(head+"</head>"), 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The head follows the galaxy's settings, so browsers check back.
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method != http.MethodHead {
		_, _ = w.Write(index)
	}
}
