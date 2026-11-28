package router

import (
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// setupSPAFallback configures static asset serving and SPA fallback.
// distFS is the embedded frontend filesystem, rooted at web/dist/.
func setupSPAFallback(r chi.Router, distFS fs.FS) {
	if rootedFS, err := fs.Sub(distFS, "dist"); err == nil {
		distFS = rootedFS
	}

	// /static/* → Rsbuild output: /static/js/*.js (incl. async chunks),
	// /static/css/*.css and /static/font/*.woff2. index.html references these
	// paths; without this mount the SPA fallback answered 200 text/html and
	// nosniff browsers refused the assets (blank embedded UI).
	//
	// This is the only asset subtree mounted, and the only one the embedded
	// build emits. A second mount for /assets/* used to sit here, documented as
	// "legacy Vite asset layout, kept for compatibility with older builds that
	// still emit dist/assets" — but the frontend is baked in with //go:embed at
	// compile time, so a binary carries exactly one dist, built from this
	// commit. There is no older build to stay compatible with, the embedded
	// tree has had no assets/ directory since the Rsbuild migration, and the
	// guard on that mount therefore fired on every startup of every
	// deployment: a WARN reading "serving disabled" when nothing had been
	// disabled, sitting on the same line a genuine /static failure would use.
	// spa_layout_test.go pins the real contract instead — every asset path the
	// built index.html references must be served as that asset and never as the
	// fallback HTML — which catches the next layout rename in either direction.
	mountStaticSubdir(r, distFS, "static", "/static/*", "/static/")

	// Root public files (logo, favicons) copied from web/public into the dist
	// root. They are NOT under /static/, so serve them explicitly
	// here — otherwise the SPA fallback answers 200 text/html and <img>
	// renders blank.
	//
	// Cache rule for everything this function serves: a content-hashed name is
	// immutable, every other name revalidates (no-cache) so a deploy reaches
	// already-visited clients without a hard refresh. Only /static/* is hashed,
	// so nothing in the dist root is immutable. These five were served
	// immutable once, which pinned a replaced logo or favicon in every browser
	// that had already loaded it for a year — the failure mode the rootScripts
	// block below had already written down, one block too late to apply here.
	rootFiles := map[string]string{
		"logo.png":       "image/png",
		"favicon.png":    "image/png",
		"favicon-64.png": "image/png",
		"logo.svg":       "image/svg+xml",
		"favicon.svg":    "image/svg+xml",
	}
	for name, contentType := range rootFiles {
		fileName := name
		fileType := contentType
		r.Get("/"+fileName, withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(distFS, fileName)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", fileType)
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(data)
		})))
	}

	// Bootstrap scripts (web/public/bootstrap.js, theme-init.js) copied into
	// the dist root. They must resolve to a real JS content type — otherwise
	// the SPA fallback answers 200 text/html and nosniff browsers refuse to
	// execute them (the same failure mode as rootFiles above). Unlike the
	// /static/* assets their names are NOT content-hashed, so per the cache
	// rule above they revalidate.
	rootScripts := []string{"bootstrap.js", "theme-init.js"}
	for _, name := range rootScripts {
		fileName := name
		r.Get("/"+fileName, withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(distFS, fileName)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(data)
		})))
	}

	// SPA fallback: non-API paths → index.html; API → 404 JSON
	r.NotFound(withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r.URL.Path) {
			writeAPINotFound(w)
			return
		}
		data, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":"Not found"}`))
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(injectCSPNonceMeta(string(data), CSPNonceFromContext(r.Context()))))
	})))
}

// injectCSPNonceMeta inserts <meta name="csp-nonce" content="..."> right
// after <head> so SPA runtime <style> injectors (chart color variables,
// dialog scroll lock via get-nonce) can read the per-request nonce minted by
// SecurityHeaders and stamp the elements they create. The meta tag itself is
// not CSP-controlled and carries no secret beyond what the CSP header of the
// same response already exposes.
//
// When nonce is empty (handler mounted without SecurityHeaders) or the
// template has no <head> (template drift), the HTML is served unchanged —
// the SPA degrades to its no-nonce behavior instead of breaking.
func injectCSPNonceMeta(html, nonce string) string {
	if nonce == "" {
		return html
	}
	const head = "<head>"
	i := strings.Index(html, head)
	if i < 0 {
		return html
	}
	meta := `<meta name="csp-nonce" content="` + nonce + `">`
	return html[:i+len(head)] + meta + html[i+len(head):]
}

// mountStaticSubdir serves a subtree of the embedded dist under route with an
// immutable cache header (filenames are content-hashed).
//
// fs.Sub alone is not enough to detect a missing directory: embed.FS does not
// implement fs.SubFS, and the generic fallback hands back a broken empty
// subtree without an error. ReadDir here verifies the subtree is real so a
// wrong layout is logged at startup instead of silently answering every
// request with the SPA fallback HTML.
func mountStaticSubdir(r chi.Router, distFS fs.FS, dir, route, stripPrefix string) {
	subFS, err := fs.Sub(distFS, dir)
	if err != nil {
		slog.Warn("embedded web/dist subtree not available, serving disabled", "dir", dir, "error", err)
		return
	}
	if _, err := fs.ReadDir(subFS, "."); err != nil {
		slog.Warn("embedded web/dist subtree not readable, serving disabled", "dir", dir, "error", err)
		return
	}
	r.Handle(route, http.StripPrefix(stripPrefix, withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Directory-style requests must not reach http.FileServer: it answers
		// them with a directory listing that enumerates every content-hashed
		// chunk name, and the asset mount is the only route serving them
		// (audit L19). The embedded tree contains files only, so no
		// legitimate request for an asset ends in "/". StripPrefix turns the
		// mount root ("/static/") into "", which http.FileServer would also
		// treat as the directory rather than a file.
		if r.URL.Path == "" || strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.FileServer(http.FS(subFS)).ServeHTTP(w, r)
	}))))
}
