package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

//go:embed ui/index.html
var indexHTML []byte

//go:embed ui/manifest.webmanifest
var manifest []byte

//go:embed ui/icon-180.png ui/icon-192.png ui/icon-512.png
var icons embed.FS

type App struct {
	store    *Store
	appURL   string // e.g. https://artitail.example.ts.net
	filesURL string // e.g. https://artitail-files.example.ts.net (separate origin)
}

// FileURL is where a version's file is served on the files origin.
func (a *App) FileURL(m *Meta, name string) string { return a.VersionFileURL(m.ID, m.Version, name) }

func (a *App) VersionFileURL(id string, version int, name string) string {
	return fmt.Sprintf("%s/%s/v%d/%s", a.filesURL, id, version, escapePath(name))
}

func (a *App) ViewURL(m *Meta) string { return a.appURL + "/#" + m.ID }

// Handler serves the UI, JSON API and MCP on the app origin.
func (a *App) Handler(mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache") // PWAs otherwise keep serving an old UI after upgrades
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(manifest)
	})
	for _, n := range []string{"icon-180.png", "icon-192.png", "icon-512.png"} {
		b, _ := icons.ReadFile("ui/" + n)
		mux.HandleFunc("GET /"+n, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			w.Write(b)
		})
	}
	mux.HandleFunc("GET /api/artifacts", func(w http.ResponseWriter, r *http.Request) {
		list, err := a.store.List(r.URL.Query().Get("q"), r.URL.Query().Get("tag"))
		if err != nil {
			httpErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"files_url": a.filesURL, "artifacts": list})
	})
	mux.HandleFunc("GET /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		m, err := a.store.Get(r.PathValue("id"))
		if err != nil {
			httpErr(w, err)
			return
		}
		writeJSON(w, a.describe(m))
	})
	mux.HandleFunc("GET /api/artifacts/{id}/thumb", func(w http.ResponseWriter, r *http.Request) {
		// v is required: an unversioned URL would be cached as immutable and go stale on the next publish.
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		p, err := a.store.Thumb(r.PathValue("id"), v)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store") // e.g. ffmpeg installed later
			httpErr(w, err)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("POST /api/artifacts", a.upload)
	mux.HandleFunc("DELETE /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.store.Delete(r.PathValue("id")); err != nil {
			httpErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if mcpHandler != nil {
		mux.Handle("/mcp", mcpHandler)
	}
	return csrfGuard(a.appURL, mux)
}

func (a *App) describe(m *Meta) map[string]any {
	return map[string]any{"artifact": m, "view_url": a.ViewURL(m), "entry_url": a.FileURL(m, m.Entry)}
}

// upload accepts multipart: fields id, title, description, tags (comma separated), entry;
// any file part is stored under its filename, which may include directories
// (curl -F "file=@logo.png;filename=assets/logo.png").
func (a *App) upload(w http.ResponseWriter, r *http.Request) {
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var in Meta
	m, err := a.store.Publish(&in, func(put func(string, io.Reader) error) error {
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				return nil
			} else if err != nil {
				return err
			}
			// Part.FileName() strips directories, so read the raw parameter.
			_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
			if fn := params["filename"]; fn != "" {
				if err := put(fn, p); err != nil {
					return err
				}
				continue
			}
			v, _ := io.ReadAll(io.LimitReader(p, 64<<10))
			switch s := strings.TrimSpace(string(v)); p.FormName() {
			case "id":
				in.ID = s
			case "title":
				in.Title = s
			case "description":
				in.Description = s
			case "entry":
				in.Entry = s
			case "tags":
				in.Tags = splitTags(s)
			}
		}
	})
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, a.describe(m))
}

func splitTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// csrfGuard rejects browser-originated cross-site writes. Auth is network
// identity (tailnet), so an artifact page must not be able to POST here.
// Non-browser clients (curl, MCP clients) send neither header.
func csrfGuard(appURL string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); (o != "" && o != appURL) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// FilesHandler serves /<id>/v<n>/<path> on the isolated files origin.
func (a *App) FilesHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		ver, name, _ := strings.Cut(rest, "/")
		n := 0 // latest
		if ver != "latest" {
			var err error
			if n, err = strconv.Atoi(strings.TrimPrefix(ver, "v")); err != nil || n < 1 || ver[0] != 'v' {
				http.NotFound(w, r)
				return
			}
		}
		if name == "" {
			if m, err := a.store.Get(id); err == nil {
				if v, ok := m.At(n); ok {
					http.Redirect(w, r, "/"+id+"/"+ver+"/"+escapePath(v.Entry), http.StatusFound)
					return
				}
			}
		}
		f, err := a.store.Open(id, n, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		// Artifacts run in an opaque origin (sandbox without allow-same-origin),
		// so module scripts and fetch() of sibling files need CORS. IDs are
		// unguessable and listing lives on the app origin, so * is acceptable.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		// Type by extension only (no sniffing), so HTML can't slip past the sandbox header.
		ct := mime.TypeByExtension(path.Ext(name))
		if ct == "" {
			ct = "application/octet-stream"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Sandbox every document by default (html, xhtml, xml, svg... can all run script when opened
		// top-level). Exempt only types whose native viewers break under it and that can't script.
		if !(ct == "application/pdf" || strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") ||
			strings.HasPrefix(ct, "image/") && !strings.HasPrefix(ct, "image/svg")) {
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads")
		}
		if n > 0 {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeContent(w, r, name, st.ModTime(), f) // handles Range (needed for AVPlayer seeking)
	})
}

// escapePath escapes each segment of a slash-separated file path for use in a URL.
func escapePath(p string) string {
	seg := strings.Split(p, "/")
	for i, s := range seg {
		seg[i] = url.PathEscape(s)
	}
	return strings.Join(seg, "/")
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	log.Printf("error: %v", err)
	http.Error(w, err.Error(), http.StatusBadRequest)
}
