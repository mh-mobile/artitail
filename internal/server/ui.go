package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"html"
	"net/http"
	"strings"
)

// The app page is edited as several files (index.html, app.css, en.js, js/*.js) and served as one, so its script stays inline and pinned by hash (uiCSP).
//
//go:embed ui/index.html
var indexSrc string

//go:embed ui/app.css
var appCSS string

//go:embed ui/js/*.js
var jsFiles embed.FS

// appJS is ui/js's files, one after another in their names' order (a section of the page's script each).
var appJS = func() string {
	var b strings.Builder
	ents, _ := jsFiles.ReadDir("ui/js") // sorted by name
	for _, e := range ents {
		s, _ := jsFiles.ReadFile("ui/js/" + e.Name())
		b.Write(s)
	}
	return b.String()
}()

//go:embed ui/en.js
var enJS string // the English texts: in the same script, before app.js

var indexHTML = []byte(strings.NewReplacer(
	`<link rel="stylesheet" href="app.css">`, "<style>\n"+appCSS+"</style>",
	`<script src="app.js"></script>`, "<script>\n"+enJS+appJS+"</script>",
).Replace(indexSrc))

// served is the page as it goes out, gzipped too: with the server's build, which the page compares the list's
// answers with (another is an upgrade since it was read: it offers a reload). Put in as the routes are made, as
// main sets Version after the page was put together; outside the script, whose hash the CSP pins.
func served() (page, gz []byte) {
	page = bytes.Replace(indexHTML, []byte(`<html lang="ja">`), []byte(`<html lang="ja" data-build="`+html.EscapeString(Version)+`">`), 1)
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	zw.Write(page)
	zw.Close()
	return page, b.Bytes()
}

//go:embed ui/manifest.webmanifest
var manifest []byte

//go:embed ui/icon-180.png ui/icon-192.png ui/icon-512.png
var icons embed.FS

// uiCSP locks the privileged app page down: only its own inline script (by hash),
// media/frames from the files origin, no framing of the app by anything.
func (a *App) uiCSP() string {
	_, rest, _ := strings.Cut(string(indexHTML), "<script>")
	script, _, _ := strings.Cut(rest, "</script>")
	// Browsers normalize newlines before hashing, so a CRLF checkout must hash the same.
	sum := sha256.Sum256([]byte(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(script)))
	f := a.FilesURL
	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; " +
		"style-src 'unsafe-inline'; img-src 'self' data: " + f + "; media-src " + f + "; frame-src " + f + "; " +
		"connect-src 'self' " + f + "; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

// pageRoutes are the page, its manifest and icons (uiRoutes): all botGuard lets anyone have, a bot or a device it
// can't tell.
var pageRoutes = []string{"GET /{$}", "GET /manifest.webmanifest", "GET /icon-180.png", "GET /icon-192.png", "GET /icon-512.png"}

// uiRoutes serve the app page, its manifest and icons.
func (a *App) uiRoutes(mux *http.ServeMux) {
	csp := a.uiCSP()
	page, gz := served()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Referrer-Policy", "no-referrer")
		// An artifact may open the app in a new tab (its links escape the viewer's sandbox): that tab is cut off
		// from it, so it can't steer the app afterwards
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		// no-store: with no-cache, Safari on the iPhone still reopened the old page after an upgrade
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") { // read on every open: 136 KB, 42 KB gzipped
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(gz)
			return
		}
		w.Write(page)
	})
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(manifest)
	})
	for _, p := range pageRoutes[2:] {
		b, _ := icons.ReadFile("ui/" + strings.TrimPrefix(p, "GET /"))
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.Write(b)
		})
	}
}
