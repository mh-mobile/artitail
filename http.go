package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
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
	// who names the tailnet user/device behind a request (tsnet WhoIs); nil = "local".
	who      func(*http.Request) string
	shares   *Shares    // share links; nil: sharing not set up (tests)
	share    *shareNode // the public server they're served from
	settings *settingsFile
	ask      *asker // AI questions about an artifact; nil: off (tests)
	// owner says whether a request comes from the person who owns this ArtiTail (its tailnet node). nil: no one.
	owner func(*http.Request) bool
}

const whoHeader = "Artitail-Who"

func (a *App) whoami(r *http.Request) string {
	if a.who == nil {
		return "local"
	}
	return a.who(r)
}

// uiCSP locks the privileged app page down: only its own inline script (by hash),
// media/frames from the files origin, no framing of the app by anything.
func (a *App) uiCSP() string {
	_, rest, _ := strings.Cut(string(indexHTML), "<script>")
	script, _, _ := strings.Cut(rest, "</script>")
	// Browsers normalize newlines before hashing, so a CRLF checkout must hash the same.
	sum := sha256.Sum256([]byte(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(script)))
	f := a.filesURL
	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; " +
		"style-src 'unsafe-inline'; img-src 'self' data: " + f + "; media-src " + f + "; frame-src " + f + "; " +
		"connect-src 'self' " + f + "; manifest-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

// hostGuard answers only to the expected host name (port and case ignored). Defence in
// depth against DNS rebinding; production is TLS-only, so it matters mostly for -dev.
func hostGuard(base string, h http.Handler) http.Handler {
	u, _ := url.Parse(base)
	want := u.Hostname()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if hn, _, err := net.SplitHostPort(host); err == nil {
			host = hn
		}
		if !strings.EqualFold(host, want) {
			http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, r)
	})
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
	csp := a.uiCSP()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Referrer-Policy", "no-referrer")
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
		list, err := a.store.List(r.URL.Query().Get("q"), r.URL.Query().Get("tag"), r.URL.Query().Get("project"))
		if err != nil {
			httpErr(w, err)
			return
		}
		writeJSON(w, map[string]any{"files_url": a.filesURL, "artifacts": list, "version": version})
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
		p, err := a.store.Thumb(r.Context(), r.PathValue("id"), v)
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
	// JSON {title?, description?, tags?}: an absent field is kept. A cross-site page can't send this
	// (PATCH with JSON needs CORS), and csrfGuard refuses other origins anyway.
	mux.HandleFunc("PATCH /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in EditIn
		if !decodeBody(w, r, &in) {
			return
		}
		m, err := a.store.Edit(r.PathValue("id"), in.Title, in.Description, in.Tags, in.Project)
		if err != nil {
			httpErr(w, err)
			return
		}
		writeJSON(w, a.describe(m))
	})
	// Backup: every artifact as one zip. Made in a temp file first, so a failure is an error, not a
	// download that looks complete; and a slow phone holds up nothing but its own download.
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		// A page can't read this cross-site (no CORS), but could make the server build it again and again.
		// Browsers say where a request came from; the button here is same-origin, a typed URL is "none".
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		// One build at a time; a client that gives up while waiting doesn't start one. Only the build holds it:
		// a client that stops reading the download mustn't keep the next backup from being made.
		f, err := func() (*os.File, error) {
			select {
			case exportSem <- struct{}{}:
				defer func() { <-exportSem }()
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			f, err := os.CreateTemp(filepath.Join(a.store.dir, ".tmp"), "export-*.zip")
			if err != nil {
				return nil, err
			}
			if _, err := a.store.Export(ctxWriter{r.Context(), f}); err != nil {
				f.Close()
				os.Remove(f.Name())
				return nil, err
			}
			return f, nil
		}()
		if err != nil {
			if r.Context().Err() == nil {
				serverErr(w, "export", err)
			}
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="artitail-backup-`+time.Now().Format("20060102")+`.zip"`)
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(idleWriter{w, http.NewResponseController(w)}, r, "", time.Time{}, f) // sets the length
	})
	// One version as a zip of plain files in a folder named after the title: for sending to someone, so
	// it opens as it is (not the backup layout, and no device names). Streamed: a failure midway breaks the
	// connection instead of ending a zip that looks complete.
	mux.HandleFunc("GET /api/artifacts/{id}/versions/{v}/zip", func(w http.ResponseWriter, r *http.Request) {
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		v, _ := strconv.Atoi(r.PathValue("v"))
		m, err := a.store.Get(r.PathValue("id"))
		if err != nil {
			httpErr(w, err)
			return
		}
		ver, ok := m.At(v)
		if !ok || v < 1 {
			httpErr(w, errNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment") // the page names the file
		w.Header().Set("Cache-Control", "no-store")
		if err := a.store.ZipVersion(ctxWriter{r.Context(), w}, m, ver); err != nil {
			log.Printf("zip %s v%d: %v", m.ID, v, err)
			panic(http.ErrAbortHandler) // cut the connection: the client must not get a "complete" broken zip
		}
	})
	// The zip as the body (Content-Type application/zip: a form can't send that cross-site, on top of csrfGuard).
	// Adds what isn't here, never overwrites; one bad artifact is reported and the rest go in.
	mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/zip" {
			http.Error(w, "send the zip with Content-Type: application/zip", http.StatusUnsupportedMediaType)
			return
		}
		select { // one at a time: each can take gigabytes of disk while it's checked
		case importSem <- struct{}{}:
			defer func() { <-importSem }()
		case <-r.Context().Done():
			return
		}
		if free, ok := freeSpace(a.store.dir); ok && free-max(r.ContentLength, 0) < diskSpare {
			http.Error(w, "この Mac のディスクの空きが足りません", http.StatusInsufficientStorage)
			return
		}
		f, err := os.CreateTemp(filepath.Join(a.store.dir, ".tmp"), "import-*.zip")
		if err != nil {
			serverErr(w, "import", err)
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		n, err := io.Copy(f, &idleBody{r: http.MaxBytesReader(w, r.Body, importMaxBytes), rc: http.NewResponseController(w)})
		if mb := (*http.MaxBytesError)(nil); errors.As(err, &mb) {
			http.Error(w, fmt.Sprintf("larger than %d GB: on the Mac, stop the service and run artitail -import", importMaxBytes>>30), http.StatusRequestEntityTooLarge)
			return
		} else if err != nil {
			http.Error(w, "upload cut short", http.StatusBadRequest)
			return
		}
		res, err := a.store.Import(f, n)
		if errors.Is(err, errBadBackup) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		} else if err != nil {
			serverErr(w, "import", err)
			return
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("DELETE /api/artifacts/{id}/versions/{v}", func(w http.ResponseWriter, r *http.Request) {
		v, err := strconv.Atoi(r.PathValue("v"))
		if err != nil || v < 1 {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		m, err := a.store.DeleteVersion(r.PathValue("id"), v)
		if err != nil {
			httpErr(w, err)
			return
		}
		writeJSON(w, a.describe(m))
	})
	mux.HandleFunc("DELETE /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.store.Delete(r.PathValue("id")); err != nil {
			httpErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if a.share != nil {
		a.shareRoutes(mux)
	}
	if a.ask != nil {
		a.askRoutes(mux)
	}
	if mcpHandler != nil {
		// Tool handlers only see request headers, so pass the caller's identity in one.
		// Drop any client-sent copy first: it must not be forgeable.
		mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del(whoHeader)
			r.Header.Set(whoHeader, a.whoami(r))
			mcpHandler.ServeHTTP(w, r)
		}))
	}
	return hostGuard(a.appURL, csrfGuard(a.appURL, mux))
}

func (a *App) describe(m *Meta) map[string]any {
	return map[string]any{"artifact": m, "view_url": a.ViewURL(m), "entry_url": a.FileURL(m, m.Entry)}
}

// upload accepts multipart: fields id, title, description, tags (comma separated), project (new artifacts only), entry;
// any file part is stored under its filename, which may include directories
// (curl -F "file=@logo.png;filename=assets/logo.png").
// Uploads come from anyone on the tailnet: bounded in size, in time without sending, and by the disk's free space.
var (
	uploadMax  int64 = 8 << 30 // one upload (a long video fits)
	uploadIdle       = 2 * time.Minute
	diskSpare  int64 = 2 << 30 // left free after an upload
)

func (a *App) upload(w http.ResponseWriter, r *http.Request) {
	if free, ok := freeSpace(a.store.dir); ok && free-max(r.ContentLength, 0) < diskSpare {
		http.Error(w, "この Mac のディスクの空きが足りません", http.StatusInsufficientStorage)
		return
	}
	body := &idleBody{r: http.MaxBytesReader(w, r.Body, uploadMax), rc: http.NewResponseController(w)}
	r.Body = body
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	in := Meta{CreatedBy: a.whoami(r)} // multipart fields can't override this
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
			case "project":
				in.Project = s
			}
		}
	})
	if err != nil && body.stalled {
		http.Error(w, "送信が止まりました", http.StatusRequestTimeout)
		return
	}
	if err != nil {
		httpErr(w, err)
		return
	}
	writeJSON(w, a.describe(m))
}

// idleBody drops an upload that stops sending (it would hold its half-written files).
type idleBody struct {
	r       io.ReadCloser
	rc      *http.ResponseController
	stalled bool
}

func (b *idleBody) Read(p []byte) (int, error) {
	b.rc.SetReadDeadline(time.Now().Add(uploadIdle))
	n, err := b.r.Read(p)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		b.stalled = true
	}
	return n, err
}

func (b *idleBody) Close() error { return b.r.Close() }

func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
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
	return hostGuard(a.filesURL, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/_/") { // our own assets; artifact ids are hex, never "_"
			serveAsset(w, r)
			return
		}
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
		cache := "" // latest: changes on publish
		if n > 0 {
			cache = "public, max-age=31536000, immutable"
		}
		serveStored(w, r, f, name, a.filesURL, cache)
	}))
}

// serveStored sends one stored file, from the files origin or a share link (origin: where /_/ assets are).
// Artifacts run in an opaque origin (sandbox without allow-same-origin), so module scripts and fetch() of
// sibling files need CORS. Paths hold unguessable ids or tokens, so * is acceptable.
// cache is the file's Cache-Control; pages made from it are no-cache (they change between releases), unless no-store.
func serveStored(w http.ResponseWriter, r *http.Request, f *os.File, name, origin, cache string) {
	st, _ := f.Stat()
	if _, ok := r.URL.Query()["download"]; ok {
		// Saved, not shown (the viewer's "send or save" on a Mac). No filename here: the browser takes the
		// URL's last segment, so a file's name never goes into a header.
		w.Header().Set("Content-Disposition", "attachment")
		r.URL.RawQuery = "" // not ?render or ?source: the file as it is
	}
	_, render := r.URL.Query()["render"]
	render = render && isMarkdown(name)
	_, source := r.URL.Query()["source"]
	if (render || source) && st.Size() <= mdMax && cache != "no-store" {
		cache = "no-cache"
	}
	if cache != "" {
		w.Header().Set("Cache-Control", cache)
	}
	if render && st.Size() <= mdMax {
		serveMarkdown(w, f, path.Base(name), origin)
		return
	}
	if source && st.Size() <= mdMax {
		serveSource(w, f, path.Base(name))
		return
	}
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
	http.ServeContent(w, r, name, st.ModTime(), f) // handles Range (needed for AVPlayer seeking)
}

// serveMarkdown sends a .md file as a script-free HTML page.
func serveMarkdown(w http.ResponseWriter, f *os.File, title, origin string) {
	src, err := io.ReadAll(f)
	var out []byte
	var diagram, ok bool
	if err == nil {
		if out, diagram, ok, err = renderBounded(f.Name(), src, title, origin+"/_/"); !ok && err == nil {
			serveSource(w, bytes.NewReader(src), title)
			return
		}
	}
	if err != nil {
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// No scripts, except our own mermaid files when the page has a diagram.
	// Origins named explicitly ('self' may not match from a sandboxed, opaque origin).
	sandbox, scripts := "sandbox allow-popups allow-popups-to-escape-sandbox", ""
	if diagram {
		sandbox, scripts = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox", "; script-src "+origin+"/_/"
	}
	w.Header().Set("Content-Security-Policy", sandbox+"; default-src 'none'"+scripts+"; style-src 'unsafe-inline'; img-src "+origin+" data: https:")
	w.Write(out)
}

// serveSource shows a text file's source as a script-free page (the text escaped, never run).
func serveSource(w http.ResponseWriter, f io.Reader, title string) {
	src, err := io.ReadAll(f)
	if err != nil || !utf8.Valid(src) || bytes.IndexByte(src, 0) >= 0 {
		http.Error(w, "not a text file", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title>
<style>:root{color-scheme:light dark}body{margin:0;background:#fff;color:#1d1d1f}@media(prefers-color-scheme:dark){body{background:#161618;color:#e8e8ea}}
pre{margin:0;padding:14px 16px;font:12.5px/1.55 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere;tab-size:2}</style>
<pre>%s</pre>`, html.EscapeString(title), html.EscapeString(string(src)))
}

// serveAsset serves the mermaid scripts used by rendered Markdown.
func serveAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch strings.TrimPrefix(r.URL.Path, "/_/") {
	case mermaidJS:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Encoding", "gzip") // every browser accepts gzip; ~1.5MB instead of 5.5MB
		w.Write(mermaidGz)
	case "mermaid-init.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(mermaidInit)
	default:
		http.NotFound(w, r)
	}
}

// escapePath escapes each segment of a slash-separated file path for use in a URL.
func escapePath(p string) string {
	seg := strings.Split(p, "/")
	for i, s := range seg {
		seg[i] = url.PathEscape(s)
	}
	return strings.Join(seg, "/")
}

// decodeBody reads a small JSON body; false means it answered 400.
// uiOnly lets a request through only from the ArtiTail page: a browser says same-origin and JSON. Used for
// what a person decides (making something public, spending their AI plan). An agent's curl can fake it, but
// won't do it by mistake. (The tailnet is the trust boundary, as everywhere here.)
func uiOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" || ct != "application/json" {
			http.Error(w, "this is done from the ArtiTail page only", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields() // a typo like "tag" would otherwise change nothing, silently
	if err := dec.Decode(v); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	if dec.More() {
		http.Error(w, "one JSON object only", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

var exportSem, importSem = make(chan struct{}, 1), make(chan struct{}, 1)

// idleWriter drops a download the client stopped reading (it would hold its file and connection).
type idleWriter struct {
	http.ResponseWriter
	rc *http.ResponseController
}

func (w idleWriter) Write(p []byte) (int, error) {
	w.rc.SetWriteDeadline(time.Now().Add(uploadIdle))
	return w.ResponseWriter.Write(p)
}

// ctxWriter fails once ctx is done, so a backup nobody waits for any more stops being built.
type ctxWriter struct {
	ctx context.Context
	w   io.Writer
}

func (c ctxWriter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.w.Write(p)
}

// serverErr logs the cause and answers 500 without it (it names paths on this Mac).
func serverErr(w http.ResponseWriter, what string, err error) {
	log.Printf("%s: %v", what, err)
	http.Error(w, what+" failed (see the server log)", http.StatusInternalServerError)
}

func httpErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if mb := (*http.MaxBytesError)(nil); errors.As(err, &mb) {
		http.Error(w, fmt.Sprintf("大きすぎます（%d MB まで）", mb.Limit>>20), http.StatusRequestEntityTooLarge)
		return
	}
	log.Printf("error: %v", err)
	http.Error(w, err.Error(), http.StatusBadRequest)
}
