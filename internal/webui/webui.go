// Package webui serves the web UI built into the binary
// (docs/adrs/005-web-ui-in-the-binary.md). `make build` copies the built
// application into dist/ before compiling; a checkout that has not built it
// holds only a placeholder, and then the UI's paths answer with a page
// saying so while the API, the CLI, and MCP work as ever.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// dist is the built application.
var dist, _ = fs.Sub(embedded, "dist")

// Available reports whether this binary carries a built UI.
func Available() bool {
	_, err := fs.Stat(dist, "index.html")
	return err == nil
}

// notBuilt is what the UI's paths answer in a binary built without it.
const notBuilt = `<!doctype html>
<html lang="en"><meta charset="utf-8"><title>horizon</title>
<body><h1>The web UI was not built into this binary</h1>
<p>The API, the CLI, and MCP work as usual. Build the UI with <code>make build</code>, and <code>horizon doctor</code> reports whether it is present.</p></body></html>
`

// Handler serves the UI: a file that exists under dist, and index.html for
// any other path, which the application routes itself.
func Handler() http.Handler {
	if !Available() {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(notBuilt))
		})
	}
	return serve(dist)
}

// serve answers from the built application in fsys: a file that exists, a
// 404 for a missing one, and index.html for any other path, which is a route
// the application handles itself. A path naming a file, one with an
// extension, never falls back to index.html, so a missing script or
// stylesheet fails plainly rather than as HTML.
func serve(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		r = r.Clone(r.Context())
		r.URL.Path = "/"
		files.ServeHTTP(w, r)
	})
}
