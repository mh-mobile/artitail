package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"artitail/internal/store"
)

var etagKey = func() (k [32]byte) { rand.Read(k[:]); return }()

// pageKey is what lets an artifact's page read its own files: a page shown is at /<id>~<key>/v<n>/… (serveStored sends
// it there), and the addresses beside it that it asks for have the key in them. Only the page knows it: another
// artifact's, or another site's, that learned the id doesn't.
// ponytail: of this run: a page left open over a restart can't read more of its files till it is loaded again
func pageKey(id string) string {
	h := hmac.New(sha256.New, etagKey[:])
	io.WriteString(h, "page "+id)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func init() {
	// Not in Go's builtin table; without them, hosts lacking a system MIME DB serve octet-stream (nosniff => won't play/render).
	for ext, typ := range map[string]string{".mov": "video/quicktime", ".m4v": "video/mp4", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".aac": "audio/aac", ".md": "text/markdown; charset=utf-8", ".markdown": "text/markdown; charset=utf-8", ".canvas": "application/json; charset=utf-8", ".ink": "application/json; charset=utf-8"} {
		mime.AddExtensionType(ext, typ)
	}
}

// FilesHandler serves /<id>/v<n>/<path> on the isolated files origin.
func (a *App) FilesHandler() http.Handler {
	return hostGuard(a.FilesURL, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A reader that stops taking data is dropped: it would hold the file open (a deleted one's space too)
		w = idleWriter{w, http.NewResponseController(w)}
		// Its pages name themselves only to this host (serveStored lets "null" read a file on that, as Safari's do);
		// other sites get nothing, as with no-referrer
		w.Header().Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/_/") { // our own assets; artifact ids are hex, never "_"
			serveAsset(w, r)
			return
		}
		// The app's page reads why, too: gone (a version deleted since a save was sent), or a device not told; not as offline
		if o := r.Header.Get("Origin"); o == a.AppURL && o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
		}
		w.Header().Set("Vary", "Origin")
		id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		id, key, _ := strings.Cut(id, "~")
		own := key != "" && hmac.Equal([]byte(key), []byte(pageKey(id))) // asked for by its own page, or the page itself
		if own {
			w.Header().Set("Referrer-Policy", "no-referrer") // not to another artifact's page, for its key
		}
		// Artifacts run in an opaque origin (sandbox without allow-same-origin): their module scripts, fonts and
		// fetch() of sibling files come from "null". Not *, and "null" only from a page of the same artifact: own, or by
		// its Referer, which same-origin sends to this host and nowhere else (Safari only: Chrome and Firefox send none from
		// a sandboxed page). Another site's page that sandboxes itself is "null" too, as is another artifact's (a bot's,
		// opened by the owner), and either could read any artifact whose id it learned. On every answer: a page that asks
		// for a file it may not have reads the 404, not a network error.
		w.Header().Add("Vary", "Referer")
		if r.Header.Get("Origin") == "null" && (own || a.FilesURL != "" && id != "" && strings.HasPrefix(r.Referer(), a.FilesURL+"/"+id+"/")) {
			w.Header().Set("Access-Control-Allow-Origin", "null")
		}
		if !reads(w, r) {
			return
		}
		ver, name, _ := strings.Cut(rest, "/")
		// A bot reads only what it made, here as on the app host: not found, as of an id not in use
		if a.FilesNode != nil {
			if node, bot := a.FilesNode(r); unknownDevice(w, r, node, bot) {
				return
			} else if bot {
				if m, err := a.Store.Get(id); err != nil || !store.BotMay(m, node, bot) {
					if err == nil {
						refused(a.whoami(r), "files %s (a bot's: not its own)", id)
					}
					http.NotFound(w, r)
					return
				}
			}
		}
		n := 0 // latest
		if ver != "latest" {
			var err error
			if n, err = strconv.Atoi(strings.TrimPrefix(ver, "v")); err != nil || n < 1 || ver[0] != 'v' {
				http.NotFound(w, r)
				return
			}
		}
		if name == "" {
			if m, err := a.Store.Get(id); err == nil {
				if v, ok := m.At(n); ok {
					at := "/" + id
					if own { // what is asked for by its key is read by it there too
						at += "~" + key
					}
					http.Redirect(w, r, at+"/"+ver+"/"+escapePath(v.Entry), http.StatusFound)
					return
				}
			}
		}
		f, err := a.Store.Open(id, n, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		cache := "no-cache" // latest: changes on publish and when the latest is deleted
		if n > 0 {
			cache = "public, max-age=31536000, immutable"
		}
		title := "" // a page made of the version's entry has the artifact's title
		if q := r.URL.Query(); q.Has("render") || q.Has("source") {
			if m, err := a.Store.Get(id); err == nil {
				if v, ok := m.At(n); ok && v.Entry == name {
					title = m.Title
				}
			}
		}
		// A page shown goes to the address with its key (not a link's file to save). Not in Safari, nor the app: there its
		// Referer names it, whatever the address it reads a file by (serveStored)
		if q := r.URL.Query(); !own && runs(name) && r.Header.Get("Sec-Fetch-Mode") == "navigate" && !webKit(r) && !q.Has("source") && !q.Has("download") {
			to := "/" + id + "~" + pageKey(id) + "/" + ver + "/" + escapePath(name)
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		serveStored(w, r, f, name, title, a.FilesURL, cache, false)
	}))
}

// reads: whether r asks for a file. A page's fetch with a header of its own (Content-Type, say, as made code has it) asks
// first if it may (a preflight): answered here, by the origin already allowed. Its POST is refused, not answered with the
// file as if what it sent were kept.
func reads(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return true
	case http.MethodOptions:
		if h := w.Header(); h.Get("Access-Control-Allow-Origin") != "" {
			h.Add("Vary", "Access-Control-Request-Headers")
			h.Set("Access-Control-Allow-Methods", "GET, HEAD")
			h.Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
		}
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Allow", "GET, HEAD, OPTIONS")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
	return false
}

// serveStored sends one stored file, from the files origin or a share link (origin: where /_/ assets are).
// title is a page's made of it (Markdown rendered, a source view); "": the file's name.
// cache is the file's Cache-Control; pages made from it are no-cache (they change between releases), unless no-store.
// public: a share link's (the internet reads it). Which origin may read it, the handler has said.
func serveStored(w http.ResponseWriter, r *http.Request, f *os.File, name, title, origin, cache string, public bool) {
	st, err := f.Stat()
	if err != nil {
		serverErr(w, r, "files", err)
		return
	}
	if title == "" {
		title = path.Base(name)
	}
	if _, ok := r.URL.Query()["download"]; ok {
		// Saved, not shown (the viewer's "send or save" on a Mac). No filename here: the browser takes the
		// URL's last segment, so a file's name never goes into a header.
		w.Header().Set("Content-Disposition", "attachment")
		r.URL.RawQuery = "" // not ?render or ?source: the file as it is
	}
	_, render := r.URL.Query()["render"]
	render = render && (isMarkdown(name) || store.IsBoard(name) || store.IsInk(name))
	_, source := r.URL.Query()["source"]
	if (render || source) && cache != "no-store" {
		cache = "no-cache"
	}
	if cache != "" {
		w.Header().Set("Cache-Control", cache)
	}
	if render && store.IsInk(name) { // drawn from its strokes, whatever its size (store.InkMax: an SVG of them)
		serveInk(w, r, f, title)
		return
	}
	if (render || source) && st.Size() > mdMax { // not the file as it is: HTML would run instead of showing its text
		n := mdMax >> 20
		serveSource(w, strings.NewReader(words{fmt.Sprintf("このファイルは大きすぎるので（%d MB まで）、ここには表示できません。", n),
			fmt.Sprintf("This file is too large to show here (%d MB at most).", n)}.in(r)), title)
		return
	}
	if render && store.IsBoard(name) {
		serveBoard(w, r, f, title, origin)
		return
	}
	if render {
		serveMarkdown(w, r, f, title, origin, public)
		return
	}
	if source {
		serveSource(w, f, title)
		return
	}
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
		// A link opens a working tab; any file it opens here is sandboxed again by this header. A shared page
		// loads and sends to its own origin only (default-src, form-action: not just connect-src, else an image or
		// a stylesheet carries its link, token and all, to another site). Inline code, data: and blob: still work.
		// The origin is named: 'self' means nothing in a sandbox's opaque origin.
		csp := "sandbox allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads"
		if public {
			csp += "; default-src " + origin + " 'unsafe-inline' 'unsafe-eval' data: blob:; form-action " + origin
		} else { // anywhere over TLS, not http: (http://localhost, the Mac's or the phone's own servers, isn't mixed
			// content to every browser). The origin named for a dev server's http
			csp += "; default-src " + origin + " https: wss: 'unsafe-inline' 'unsafe-eval' data: blob:; form-action " + origin + " https:"
		}
		w.Header().Set("Content-Security-Policy", csp)
		// Not kept for a year with its header: a later fix of this policy has to reach pages already seen (ETag).
		// Only a document's: a script, a stylesheet, a font or JSON is never run under its own CSP.
		if strings.Contains(cache, "immutable") && runs(name) {
			w.Header().Set("Cache-Control", "no-cache")
		}
	}
	// The validator is the stored file itself, not a time: when the latest is deleted, latest/ goes back to an
	// older version's file, whose mtime is earlier, and If-Modified-Since would keep the deleted one. The inode
	// too: a -data disk may keep mtimes to the second. Hashed with a key of this run: a share link's viewer
	// doesn't learn the inode (a restart only makes browsers fetch each file once more).
	sum := sha256.Sum256(fmt.Appendf(etagKey[:], "%x-%x-%x", st.Sys().(*syscall.Stat_t).Ino, st.ModTime().UnixNano(), st.Size()))
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sum[:12]))
	if b := withKeys(r, f, st.Size(), ct, origin, public); b != nil {
		w.Header().Set("ETag", fmt.Sprintf(`"%xk"`, sum[:12]))
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
		return
	}
	http.ServeContent(w, r, name, time.Time{}, f) // handles Range (needed for AVPlayer seeking)
}

// webKit: asked for by Safari, or the app's view of a page (every browser on an iPhone is one). Chrome made to say it is
// an iPhone's (its device mode) still asks for APNG by name
func webKit(r *http.Request) bool {
	ua := r.UserAgent()
	return strings.Contains(ua, "AppleWebKit/") && !strings.Contains(ua, "Chrome/") && !strings.Contains(r.Header.Get("Accept"), "image/apng")
}

// runs: a document that can run script, by its name (HTML, XHTML, XML, SVG)
func runs(name string) bool {
	ct, _, _ := strings.Cut(mime.TypeByExtension(path.Ext(name)), ";")
	return ct == "text/html" || ct == "text/xml" || ct == "application/xml" || strings.HasSuffix(ct, "+xml")
}

// withKeys is an HTML page with keysTag in it (after its doctype: before it, the page would lose its standards
// mode), or nil: not asked for, not HTML, too large to hold, UTF-16 (the tag is ASCII), or unread.
func withKeys(r *http.Request, f io.Reader, size int64, ct, origin string, public bool) []byte {
	tag := keysTag(r, origin, public)
	if tag == "" || !strings.HasPrefix(ct, "text/html") || size > 16<<20 {
		return nil
	}
	b, err := io.ReadAll(f)
	if err != nil || bytes.HasPrefix(b, []byte{0xFE, 0xFF}) || bytes.HasPrefix(b, []byte{0xFF, 0xFE}) {
		return nil
	}
	at := 0
	if rest := bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")), " \t\r\n"); len(rest) >= 9 && strings.EqualFold(string(rest[:9]), "<!doctype") {
		if end := bytes.IndexByte(rest, '>'); end >= 0 {
			at = len(b) - len(rest) + end + 1
		}
	}
	return append(b[:at:at], append([]byte(tag), b[at:]...)...)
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
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title>
<style>:root{color-scheme:light dark}body{margin:0;background:#fff;color:#1d1d1f}@media(prefers-color-scheme:dark){body{background:#161618;color:#e8e8ea}}
pre{margin:0;padding:14px 16px;font:12.5px/1.55 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere;tab-size:2}</style>
<pre>%s</pre>`, pageLang(title+string(src)), html.EscapeString(title), html.EscapeString(string(src)))
}
