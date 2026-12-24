package server

import (
	"bytes"
	"context"
	"errors"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/tsnet"

	"artitail/internal/store"
)

// Limits for the public share origin: the internet can reach it.
const (
	shareSlots    = 64  // requests at once, all links
	shareSlotsPer = 16  // per link, so one link can't take every slot (a browser opens up to 6 at once)
	shareQueue    = 256 // those and the ones waiting for a slot, all links
	shareQueuePer = 64  // and per link
	assetSlots    = 16  // mermaid for shared Markdown; anyone can ask for it, no token needed
)

// How long a request waits for a slot: a few people opening a page of many pictures at once take more than its link
// has, on a slow line each for many seconds, and a browser doesn't ask again for a picture it was refused. Under the server's ReadTimeout (30 s), at which the request's context ends
var shareWait = 20 * time.Second

// publicKey: in the context of a request on the share origin (isPublic)
type publicKey struct{}

func isPublic(ctx context.Context) bool { return ctx.Value(publicKey{}) != nil }

// A link's requests: the slots taken, and how many are in or waiting
type linkLoad struct {
	slots chan struct{}
	n     int
}

// A reader that takes nothing for this long is dropped (net/http clears the deadline after each request)
const shareStall = 30 * time.Second

// ShareHandler serves share links on the public share origin base.
func (a *App) ShareHandler(base string) http.Handler {
	sem, assets := make(chan struct{}, shareSlots), make(chan struct{}, assetSlots)
	var mu sync.Mutex
	per, all, longest := map[string]*linkLoad{}, 0, shareWait
	guarded := hostGuard(base, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A shared page's own fetch comes from "null" (its sandbox). Public anyway; a file it doesn't have is read as a 404
		w.Header().Set("Vary", "Origin")
		if r.Header.Get("Origin") == "null" {
			w.Header().Set("Access-Control-Allow-Origin", "null")
		}
		if !reads(w, r) {
			return
		}
		if strings.HasPrefix(r.URL.Path, "/_/") { // mermaid, for shared Markdown: bounded like the links
			select {
			case assets <- struct{}{}:
				defer func() { <-assets }()
			default:
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			lw := liveWriter{w, http.NewResponseController(w), func() bool { return true }}
			lw.rc.SetWriteDeadline(time.Now().Add(shareStall))
			serveAsset(lw, r)
			return
		}
		// No robots.txt: one that disallows crawling keeps crawlers from seeing noindex, and a linked URL
		// can then be listed anyway. Every answer says noindex instead.
		rest, ok := strings.CutPrefix(r.URL.Path, "/s/")
		token, name, _ := strings.Cut(rest, "/")
		if _, found := a.Shares.Find(token); !ok || !found {
			linkGone(w, http.StatusNotFound)
			return
		}
		mu.Lock()
		l := per[token]
		if l == nil {
			l = &linkLoad{slots: make(chan struct{}, shareSlotsPer)}
			per[token] = l
		}
		l.n++
		all++
		full := l.n > shareQueuePer || all > shareQueue
		mu.Unlock()
		defer func() {
			mu.Lock()
			all--
			if l.n--; l.n == 0 {
				delete(per, token)
			}
			mu.Unlock()
		}()
		wait := time.NewTimer(longest)
		defer wait.Stop()
		for _, slots := range []chan struct{}{l.slots, sem} { // its link's first: those waiting for one hold none of the others'
			if !full {
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
					continue
				case <-wait.C:
				case <-r.Context().Done():
					return
				}
			}
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		sh, found := a.Shares.Find(token) // as it is now: revoked while it waited, too
		if !found {
			linkGone(w, http.StatusNotFound)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), publicKey{}, true))
		if sh.Expired() {
			linkGone(w, http.StatusGone)
			return
		}
		// What is served comes from the record only; the path names a file within that version
		m, err := a.Store.Get(sh.ID)
		if err != nil {
			linkGone(w, http.StatusNotFound)
			return
		}
		v, ok := m.At(sh.Version)
		if !ok {
			linkGone(w, http.StatusNotFound)
			return
		}
		title := sh.PageTitle
		if title == "" {
			title = path.Base(v.Entry)
		}
		live := func() bool { sh, ok := a.Shares.Find(token); return ok && !sh.Expired() }
		lw := liveWriter{w, http.NewResponseController(w), live}
		lw.rc.SetWriteDeadline(time.Now().Add(shareStall))
		if name == "" {
			if pics := photos(v); len(pics) > 1 { // the entry alone would hide the others the link serves
				serveGallery(lw, title, "/s/"+token+"/", pics, base)
				return
			}
			to := "/s/" + token + "/" + escapePath(v.Entry)
			if isMarkdown(v.Entry) || store.IsBoard(v.Entry) || store.IsInk(v.Entry) {
				to += "?render"
			}
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		if name, ok = shareFile(v, name); !ok {
			linkGone(w, http.StatusNotFound)
			return
		}
		f, err := a.Store.Open(sh.ID, sh.Version, name)
		if err != nil {
			linkGone(w, http.StatusNotFound)
			return
		}
		defer f.Close()
		if name != v.Entry { // a page made of the version's entry has the link's title
			title = ""
		}
		serveStored(lw, r, f, name, title, base, "no-store", true)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()                                       // on every answer, the host guard's too
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive") // no search engine, as asked
		h.Set("Referrer-Policy", "no-referrer")               // the token must not leak to linked sites
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store") // a revoked link must stop working, also in caches
		guarded.ServeHTTP(w, r)
	})
}

// linkGone answers a link that shows nothing: unknown or revoked, expired, what it showed deleted, or a file it
// doesn't serve. One page for all, so it never tells whether a token was made.
func linkGone(w http.ResponseWriter, code int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(code)
	io.WriteString(w, goneHTML)
}

const goneHTML = `<!doctype html><html lang="ja"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
	`<meta name="color-scheme" content="light dark"><title>このリンクは使えません</title>
<style>body{margin:0;padding:64px 20px;text-align:center;background:#fff;color:#1d1d1f;font:17px/1.6 -apple-system,BlinkMacSystemFont,"Hiragino Sans",sans-serif}
p{margin:0 0 4px}p+p{color:#6e6e73;font-size:15px}@media(prefers-color-scheme:dark){body{background:#161618;color:#e8e8ea}p+p{color:#9a9aa1}}</style>
<p>このリンクは使えません</p><p lang="en">This link is no longer available</p>
`

// shareFile returns the stored name of file name of version v, and whether a link serves it: what its page
// shows (the share dialog counts them by the same rule, ui/js). HTML, Markdown and boards may load any file of
// their version, photos are shown together, anything else is its entry alone. A page's spelling of a name
// (case, Unicode form) finds the file as the disk would, and the rule applies to the file found.
func shareFile(v store.VersionInfo, name string) (string, bool) {
	i := slices.IndexFunc(v.Files, func(f string) bool { return store.FoldName(f) == store.FoldName(name) })
	if i < 0 {
		return "", false
	}
	f := v.Files[i]
	switch ext := strings.ToLower(path.Ext(v.Entry)); {
	case f == v.Entry, isMarkdown(v.Entry), store.IsBoard(v.Entry), ext == ".html", ext == ".htm":
		return f, true
	}
	return f, isImage(v.Entry) && isImage(f)
}

func isImage(f string) bool {
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".heic", ".heif", ".avif"}, strings.ToLower(path.Ext(f)))
}

// photos are the images a link to a photo serves, in the viewer's order (image, image-2, image-10).
func photos(v store.VersionInfo) []string {
	if !isImage(v.Entry) {
		return nil
	}
	var out []string
	for _, f := range v.Files {
		if isImage(f) {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, store.NatCompare)
	return out
}

// serveGallery is a link's page for several photos: the title and the photos, nothing else. No script, and the
// page loads only the photos (dir: the link's own path).
func serveGallery(w http.ResponseWriter, title, dir string, pics []string, base string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src "+base)
	t := html.EscapeString(title)
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="` + pageLang(title) + `"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
		`<meta name="color-scheme" content="light dark"><title>` + t + `</title>
<style>body{margin:0;padding:16px;background:#fff;color:#1d1d1f;font:16px/1.5 -apple-system,BlinkMacSystemFont,sans-serif}
@media(prefers-color-scheme:dark){body{background:#161618;color:#e8e8ea}}
h1{font-size:1.2em;margin:0 0 12px;overflow-wrap:anywhere}img{display:block;max-width:100%;height:auto;margin:0 auto 12px;border-radius:8px}</style>
<h1>` + t + "</h1>\n")
	for _, p := range pics {
		b.WriteString(`<img src="` + html.EscapeString(dir+escapePath(p)) + `" alt="` + html.EscapeString(path.Base(p)) + `">` + "\n")
	}
	w.Write([]byte(b.String()))
}

// liveWriter ends a transfer once its link is revoked or expires, or once the reader stops taking data
// (a socket nobody reads would otherwise hold a slot for ever). Each write checks the link and gives the
// reader shareStall more: a video that keeps playing keeps streaming.
type liveWriter struct {
	http.ResponseWriter
	rc   *http.ResponseController
	live func() bool
}

var errLinkGone = errors.New("share link revoked or expired")

func (l liveWriter) Write(p []byte) (int, error) {
	if !l.live() {
		return 0, errLinkGone
	}
	l.rc.SetWriteDeadline(time.Now().Add(shareStall))
	return l.ResponseWriter.Write(p)
}

// ShareNode runs the share server while sharing is on (persisted in <data>/.settings.json). Starting it
// never blocks the app: the first start of a new node waits for a Tailscale login, shown in the UI.
type ShareNode struct {
	Settings *store.SettingsFile
	// Listen starts the listener; wait reports why it's waiting ("login" with a URL, or "approve").
	// close stops what Listen started.
	Listen  func(ctx context.Context, wait func(state, authURL string)) (ln net.Listener, url string, close func(), err error)
	Handler func(base string) http.Handler

	toggle sync.Mutex // one Set at a time, so two nodes never share a state dir
	mu     sync.Mutex
	st     ShareStatus
	stop   context.CancelFunc
	done   chan struct{}
}

type ShareStatus struct {
	On      bool   `json:"on"`
	State   string `json:"state"` // off, starting, login, approve, on, error, unreadable (the saved setting, at start)
	URL     string `json:"url,omitempty"`
	AuthURL string `json:"auth_url,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (n *ShareNode) Status() ShareStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.st.State == "" { // never turned on since start
		return ShareStatus{State: "off"}
	}
	return n.st
}

// URL is the share origin, or "" while it isn't serving.
func (n *ShareNode) URL() string {
	if st := n.Status(); st.State == "on" {
		return st.URL
	}
	return ""
}

// Set turns sharing on or off. Off happens even if it can't be saved (fails closed): the error says it would
// come back on at the next start.
func (n *ShareNode) Set(on bool) error {
	n.toggle.Lock()
	defer n.toggle.Unlock()
	err := n.Settings.Update(func(s *store.Settings) { s.Share = on })
	if err != nil && on {
		return err
	}
	n.turn(on)
	return err
}

// Resume starts sharing at start if it was on. The setting is read, not written again: one that can't be
// written must not keep sharing off. Settings that can't be read are logged and shown in the status.
func (n *ShareNode) Resume() {
	n.toggle.Lock()
	defer n.toggle.Unlock()
	s, err := n.Settings.Read() // written with a rename, so read whole without its lock
	if err != nil {
		log.Printf("share: %v", err)
		n.mu.Lock()
		n.st = ShareStatus{State: "unreadable"} // the page says so in its language
		n.mu.Unlock()
		return
	}
	if s.Share {
		n.turn(true)
	}
}

// turn stops the share server, then starts it again if on. Under toggle.
func (n *ShareNode) turn(on bool) {
	n.mu.Lock()
	done := n.done
	if n.stop != nil {
		n.stop() // under mu: run's next status write sees ctx done and doesn't undo "off"
	}
	n.st = ShareStatus{State: "off"}
	n.mu.Unlock()
	if done != nil {
		<-done
	}
	if !on {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.mu.Lock()
	n.st = ShareStatus{On: true, State: "starting"}
	n.stop, n.done = cancel, make(chan struct{})
	go n.run(ctx, n.done)
	n.mu.Unlock()
}

func (n *ShareNode) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	set := func(f func(*ShareStatus)) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if ctx.Err() == nil { // turned off meanwhile: Set already said so
			f(&n.st)
		}
	}
	ln, url, closeLn, err := n.Listen(ctx, func(state, u string) { set(func(s *ShareStatus) { s.State, s.AuthURL = state, u }) })
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("share: %v", err)
		}
		set(func(s *ShareStatus) { s.State, s.Error = "error", homeless(err.Error()) })
		return
	}
	defer closeLn()
	srv := &http.Server{Handler: n.Handler(url), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(&fewLines{}, "", 0)} // no WriteTimeout: videos stream as long as they play
	set(func(s *ShareStatus) { s.State, s.URL, s.AuthURL = "on", url, "" })
	log.Printf("share: %s", url)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
	case err := <-served: // the node or its listener went away: say so, don't show a link that answers nothing
		log.Printf("share: %v", err)
		set(func(s *ShareStatus) { s.State, s.URL, s.Error = "error", "", homeless(err.Error()) })
	}
	srv.Close()
}

// fewLines is a log for what anyone on the internet can make net/http say (a failed TLS handshake is a line each, and
// scanners send them all day): fewAnHour lines of each hour, then that more were left out. A panic is always logged.
type fewLines struct {
	mu   sync.Mutex
	hour int64
	n    int
}

const fewAnHour = 10

func (l *fewLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if h := time.Now().Unix() / 3600; h != l.hour {
		l.hour, l.n = h, 0
	}
	if bytes.HasPrefix(p, []byte("http: panic")) {
		log.Printf("share node: %s", p)
		return len(p), nil
	}
	if l.n++; l.n <= fewAnHour {
		log.Printf("share node: %s", p)
	} else if l.n == fewAnHour+1 {
		log.Print("share node: more this hour left out of the log")
	}
	return len(p), nil
}

// homeless takes this Mac's home folder (named after the user) out of an error the app shows to anyone on
// the tailnet. tsnet's errors can name its state folder in plain text, so it's replaced, not parsed out.
func homeless(s string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		s = strings.ReplaceAll(s, h, "~")
	}
	return s
}

// FunnelListener starts the share node and listens through Funnel. It needs the "funnel" node attribute in
// the tailnet policy; ListenFunnel says so otherwise, and the UI shows it. up is given the running node's client,
// and nil once it stops (the settings show whether it is tagged).
func FunnelListener(name, dir, appDir string, up func(*local.Client)) func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
	return func(ctx context.Context, wait func(string, string)) (net.Listener, string, func(), error) {
		s := &tsnet.Server{Hostname: name, Dir: dir, AdvertiseTags: ShareTags(dir, appDir)}
		stop := func() { up(nil); s.Close() }
		fail := func(err error) (net.Listener, string, func(), error) { stop(); return nil, "", nil, err }
		if err := s.Start(); err != nil {
			return fail(err)
		}
		// Turning off must never hang: closing the node unblocks anything waiting on it (ListenFunnel's Up too)
		context.AfterFunc(ctx, func() { s.Close() })
		lc, err := s.LocalClient()
		if err != nil {
			return fail(err)
		}
		// ListenFunnel waits for Running with no way out, so wait here: cancellable, and the login URL shows
		asked := false
		for {
			st, err := lc.StatusWithoutPeers(ctx)
			switch {
			case err != nil:
			case st.BackendState == "Running":
			case st.AuthURL != "":
				wait("login", st.AuthURL)
			case st.BackendState == "NeedsMachineAuth": // the admin console must approve the device
				wait("approve", "")
			case st.BackendState == "NeedsLogin" && !asked: // e.g. its key expired: tsnet asks only on first start
				asked = true
				lc.StartLoginInteractive(ctx)
			}
			if err == nil && st.BackendState == "Running" {
				break
			}
			select {
			case <-ctx.Done():
				return fail(ctx.Err())
			case <-time.After(time.Second):
			}
		}
		up(lc)
		// Not FunnelOnly: your own devices reach this name over the tailnet, and must get the same pages
		ln, err := s.ListenFunnel("tcp", ":443")
		if err != nil {
			return fail(err)
		}
		doms := s.CertDomains()
		if len(doms) == 0 {
			return fail(errors.New("no cert domain; enable HTTPS certificates in the tailnet admin console"))
		}
		return ln, "https://" + doms[0], stop, nil // Close also drops the Funnel config
	}
}

func DevShareListener(context.Context, func(string, string)) (net.Listener, string, func(), error) {
	ln, err := net.Listen("tcp", "localhost:8082")
	if err != nil {
		return nil, "", nil, err
	}
	return ln, "http://localhost:8082", func() { ln.Close() }, nil
}
