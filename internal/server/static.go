package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const pageRules = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; media-src 'self' blob:; worker-src 'self' blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

var webTypes = map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".json": "application/json", ".txt": "text/plain; charset=utf-8", ".webmanifest": "application/manifest+json", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2", ".wasm": "application/wasm"}

// static serves the web app. The build makes a Brotli copy of each text file.
func static(web fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		has := func(n string) bool { st, err := fs.Stat(web, n); return err == nil && !st.IsDir() }
		if !has(p) {
			if strings.HasPrefix(p, "assets/") {
				http.NotFound(w, r)
				return
			}
			p = "index.html" // The web app uses its own addresses, such as /Files/Movies.
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", pageRules)
		if strings.HasPrefix(r.URL.Path, "/s/") { // A share link is not for a search engine.
			h.Set("X-Robots-Tag", "noindex, nofollow")
		}
		if t := webTypes[path.Ext(p)]; t != "" {
			h.Set("Content-Type", t)
		}
		h.Set("Cache-Control", "no-cache")
		if strings.HasPrefix(p, "assets/") { // These names change with their content.
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		file := p
		if has(p + ".br") {
			h.Set("Vary", "Accept-Encoding")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "br") {
				h.Set("Content-Encoding", "br")
				file = p + ".br"
			}
		}
		b, err := fs.ReadFile(web, file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	})
}
