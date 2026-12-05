package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscale.com/tsnet"
)

// Share links show one version of an artifact to people outside the tailnet. They are served by a third
// node (<hostname>-share) through Tailscale Funnel, which answers only /s/<token>/...: never the app, API
// or MCP. Records live in <data>/.shares.json (not in backups); the token is kept so a link can be copied again.

type Share struct {
	Token     string    `json:"token"`
	ID        string    `json:"id"`
	Version   int       `json:"version"` // pinned: a later publish doesn't change what the link shows
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires,omitzero"` // zero: never
	CreatedBy string    `json:"created_by"`
	Note      string    `json:"note,omitempty"` // who it's for; only listed in the app, never shown on the link
}

func (s Share) Expired() bool { return !s.Expires.IsZero() && time.Now().After(s.Expires) }

// Shares is the list, held in memory (public requests never read the disk to look a token up).
type Shares struct {
	mu   sync.Mutex
	file string
	list []Share
}

func loadShares(file string) (*Shares, error) {
	s := &Shares{file: file}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.list); err != nil {
		// Sharing is optional: never let it stop the app. Kept aside, and its links stop working (fail closed).
		log.Printf("shares: %s is unreadable (%v); moved to .bad, starting with none", file, err)
		s.list = nil
		os.Rename(file, file+".bad")
		return s, nil
	}
	return s, nil
}

func (s *Shares) Add(sh Share) (Share, error) {
	b := make([]byte, 16)
	rand.Read(b)
	sh.Token = base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	list := append(slices.Clip(s.list), sh)
	if err := writeJSONAtomic(s.file, list); err != nil {
		return Share{}, err
	}
	s.list = list
	return sh, nil
}

func (s *Shares) Find(token string) (Share, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(sh Share) bool { return sh.Token == token })
	if i < 0 {
		return Share{}, false
	}
	return s.list[i], true
}

// List returns the shares of artifact id, or all for "", newest first.
func (s *Shares) List(id string) []Share {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Share{}
	for _, sh := range slices.Backward(s.list) {
		if id == "" || sh.ID == id {
			out = append(out, sh)
		}
	}
	return out
}

// Forget drops the links to version v of artifact id (v 0: all of its versions). Store calls it on delete.
func (s *Shares) Forget(id string, v int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(sh Share) bool { return sh.ID == id && (v == 0 || sh.Version == v) })
	if len(list) == len(s.list) {
		return nil
	}
	if err := writeJSONAtomic(s.file, list); err != nil {
		return err // the links stay, and so does what they show
	}
	s.list = list
	return nil
}

// SetNote changes a link's note.
func (s *Shares) SetNote(token, note string) (Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(sh Share) bool { return sh.Token == token })
	if i < 0 {
		return Share{}, errNotFound
	}
	list := slices.Clone(s.list)
	list[i].Note = note
	if err := writeJSONAtomic(s.file, list); err != nil {
		return Share{}, err
	}
	s.list = list
	return list[i], nil
}

// cleanNote trims a note and keeps it short (it's listed with every link).
func cleanNote(s string) string {
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), 200)])
}

func (s *Shares) Remove(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(sh Share) bool { return sh.Token == token })
	if len(list) == len(s.list) {
		return errNotFound
	}
	if err := writeJSONAtomic(s.file, list); err != nil {
		return err
	}
	s.list = list
	return nil
}

// shareStatus is the share node's status as r may see it: its login link only for the owner (whoever opens it
// first could otherwise sign the node in to their own account).
func (a *App) shareStatus(r *http.Request) ShareStatus {
	st := a.share.Status()
	if !a.isOwner(r) {
		st.AuthURL = ""
	}
	return st
}

// shareRoutes adds the app's share API (tailnet only, behind csrfGuard). No MCP tool makes links: publishing
// to the internet is a person's choice, made in the UI.
func (a *App) shareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/share", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.shareStatus(r)) })
	mux.HandleFunc("POST /api/share", uiOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if err := a.share.Set(in.On); err != nil {
			serverErr(w, "share", err)
			return
		}
		writeJSON(w, a.shareStatus(r))
	}))
	mux.HandleFunc("GET /api/shares", func(w http.ResponseWriter, r *http.Request) {
		out := []shareOut{}
		for _, sh := range a.shares.List(r.URL.Query().Get("id")) {
			out = append(out, a.describeShare(sh))
		}
		writeJSON(w, map[string]any{"shares": out, "status": a.shareStatus(r)})
	})
	// JSON {version (0: latest, pinned now), days (0: never, 1, 7, 30), note?}
	mux.HandleFunc("POST /api/artifacts/{id}/shares", uiOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Version int    `json:"version"`
			Days    int    `json:"days"`
			Note    string `json:"note"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if !a.share.Status().On { // a link made now would have no URL to give
			http.Error(w, "sharing is off: turn it on in settings first", http.StatusConflict)
			return
		}
		if !slices.Contains([]int{0, 1, 7, 30}, in.Days) {
			http.Error(w, "days must be 0, 1, 7 or 30", http.StatusBadRequest)
			return
		}
		m, err := a.store.Get(r.PathValue("id"))
		if err != nil {
			httpErr(w, err)
			return
		}
		v, ok := m.At(in.Version)
		if !ok || in.Version < 0 {
			httpErr(w, errNotFound)
			return
		}
		now := time.Now()
		sh := Share{ID: m.ID, Version: v.Version, Created: now, CreatedBy: a.whoami(r), Note: cleanNote(in.Note)}
		if in.Days > 0 {
			sh.Expires = now.AddDate(0, 0, in.Days)
		}
		if sh, err = a.shares.Add(sh); err != nil {
			serverErr(w, "share", err)
			return
		}
		// Deleted meanwhile (between Get and Add): Forget ran before the link existed, so drop it here
		if m, err := a.store.Get(sh.ID); err != nil {
			a.shares.Forget(sh.ID, 0)
			httpErr(w, errNotFound)
			return
		} else if _, ok := m.At(sh.Version); !ok {
			a.shares.Forget(sh.ID, sh.Version)
			httpErr(w, errNotFound)
			return
		}
		writeJSON(w, a.describeShare(sh))
	}))
	// JSON {note}: the only thing about a link that can change
	mux.HandleFunc("PATCH /api/shares/{token}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Note string `json:"note"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		sh, err := a.shares.SetNote(r.PathValue("token"), cleanNote(in.Note))
		if errors.Is(err, errNotFound) {
			httpErr(w, err)
			return
		} else if err != nil {
			serverErr(w, "share", err)
			return
		}
		writeJSON(w, a.describeShare(sh))
	})
	mux.HandleFunc("DELETE /api/shares/{token}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.shares.Remove(r.PathValue("token")); err != nil {
			httpErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

type shareOut struct {
	Share
	URL     string `json:"url,omitempty"` // empty while sharing is off
	Title   string `json:"title,omitempty"`
	Expired bool   `json:"expired,omitempty"`
	Gone    bool   `json:"gone,omitempty"` // the artifact or version was deleted
}

func (a *App) describeShare(sh Share) shareOut {
	o := shareOut{Share: sh, Expired: sh.Expired(), Gone: true}
	if m, err := a.store.Get(sh.ID); err == nil {
		_, ok := m.At(sh.Version)
		o.Title, o.Gone = m.Title, !ok
	}
	if u := a.share.URL(); u != "" {
		o.URL = u + "/s/" + sh.Token + "/"
	}
	return o
}

// Limits for the public share origin: the internet can reach it.
const (
	shareSlots    = 64 // requests at once, all links
	shareSlotsPer = 16 // per link, so one link can't take every slot (a browser opens up to 6 at once)
	assetSlots    = 16 // mermaid for shared Markdown; anyone can ask for it, no token needed
)

// A reader that takes nothing for this long is dropped (net/http clears the deadline after each request)
const shareStall = 30 * time.Second

// ShareHandler serves share links on the public share origin base.
func (a *App) ShareHandler(base string) http.Handler {
	sem, assets := make(chan struct{}, shareSlots), make(chan struct{}, assetSlots)
	var mu sync.Mutex
	per := map[string]int{}
	guarded := hostGuard(base, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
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
		sh, found := a.shares.Find(token)
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		mu.Lock()
		if per[token] >= shareSlotsPer {
			mu.Unlock()
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		per[token]++
		mu.Unlock()
		defer func() {
			mu.Lock()
			if per[token]--; per[token] == 0 {
				delete(per, token)
			}
			mu.Unlock()
		}()
		if sh.Expired() {
			http.Error(w, "this link has expired", http.StatusGone)
			return
		}
		// What is served comes from the record only; the path names a file within that version
		m, err := a.store.Get(sh.ID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		v, ok := m.At(sh.Version)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if name == "" {
			to := "/s/" + token + "/" + escapePath(v.Entry)
			if isMarkdown(v.Entry) {
				to += "?render"
			}
			log.Printf("share %s…: %s v%d opened", token[:min(4, len(token))], sh.ID, sh.Version)
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		f, err := a.store.Open(sh.ID, sh.Version, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		live := func() bool { sh, ok := a.shares.Find(token); return ok && !sh.Expired() }
		lw := liveWriter{w, http.NewResponseController(w), live}
		lw.rc.SetWriteDeadline(time.Now().Add(shareStall))
		serveStored(lw, r, f, name, base, "no-store")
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

// Settings are the switches in the settings dialog, kept in <data>/.settings.json. Every change is a
// read-modify-write under one lock, so turning one switch never resets another.
type Settings struct {
	Share bool `json:"share"`
	Ask   bool `json:"ask"`
}

type settingsFile struct {
	path string
	mu   sync.Mutex
}

func (f *settingsFile) Load() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load()
}

func (f *settingsFile) load() Settings {
	var s Settings
	b, _ := os.ReadFile(f.path)
	json.Unmarshal(b, &s) // missing or damaged: everything off
	return s
}

func (f *settingsFile) Update(change func(*Settings)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.load()
	change(&s)
	return writeJSONAtomic(f.path, s)
}

// shareNode runs the share server while sharing is on (persisted in <data>/.settings.json). Starting it
// never blocks the app: the first start of a new node waits for a Tailscale login, shown in the UI.
type shareNode struct {
	settings *settingsFile
	// listen starts the listener; wait reports why it's waiting ("login" with a URL, or "approve").
	// close stops what listen started.
	listen  func(ctx context.Context, wait func(state, authURL string)) (ln net.Listener, url string, close func(), err error)
	handler func(base string) http.Handler

	toggle sync.Mutex // one Set at a time, so two nodes never share a state dir
	mu     sync.Mutex
	st     ShareStatus
	stop   context.CancelFunc
	done   chan struct{}
}

type ShareStatus struct {
	On      bool   `json:"on"`
	State   string `json:"state"` // off, starting, login, approve, on, error
	URL     string `json:"url,omitempty"`
	AuthURL string `json:"auth_url,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (n *shareNode) Status() ShareStatus {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.st.State == "" { // never turned on since start
		return ShareStatus{State: "off"}
	}
	return n.st
}

// URL is the share origin, or "" while it isn't serving.
func (n *shareNode) URL() string {
	if st := n.Status(); st.State == "on" {
		return st.URL
	}
	return ""
}

func (n *shareNode) wasOn() bool {
	return n.settings.Load().Share
}

func (n *shareNode) Set(on bool) error {
	n.toggle.Lock()
	defer n.toggle.Unlock()
	if err := n.settings.Update(func(s *Settings) { s.Share = on }); err != nil {
		return err
	}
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
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.mu.Lock()
	n.st = ShareStatus{On: true, State: "starting"}
	n.stop, n.done = cancel, make(chan struct{})
	go n.run(ctx, n.done)
	n.mu.Unlock()
	return nil
}

func (n *shareNode) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	set := func(f func(*ShareStatus)) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if ctx.Err() == nil { // turned off meanwhile: Set already said so
			f(&n.st)
		}
	}
	ln, url, closeLn, err := n.listen(ctx, func(state, u string) { set(func(s *ShareStatus) { s.State, s.AuthURL = state, u }) })
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("share: %v", err)
		}
		set(func(s *ShareStatus) { s.State, s.Error = "error", err.Error() })
		return
	}
	defer closeLn()
	srv := &http.Server{Handler: n.handler(url), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10} // no WriteTimeout: videos stream as long as they play
	set(func(s *ShareStatus) { s.State, s.URL, s.AuthURL = "on", url, "" })
	log.Printf("share: %s", url)
	go srv.Serve(ln)
	<-ctx.Done()
	srv.Close()
}

// funnelListener starts the share node and listens through Funnel. It needs the "funnel" node attribute in
// the tailnet policy; ListenFunnel says so otherwise, and the UI shows it.
func funnelListener(name, dir string) func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
	return func(ctx context.Context, wait func(string, string)) (net.Listener, string, func(), error) {
		s := &tsnet.Server{Hostname: name, Dir: dir}
		fail := func(err error) (net.Listener, string, func(), error) { s.Close(); return nil, "", nil, err }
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
		// Not FunnelOnly: your own devices reach this name over the tailnet, and must get the same pages
		ln, err := s.ListenFunnel("tcp", ":443")
		if err != nil {
			return fail(err)
		}
		doms := s.CertDomains()
		if len(doms) == 0 {
			return fail(errors.New("no cert domain; enable HTTPS certificates in the tailnet admin console"))
		}
		return ln, "https://" + doms[0], func() { s.Close() }, nil // Close also drops the Funnel config
	}
}

func devShareListener(context.Context, func(string, string)) (net.Listener, string, func(), error) {
	ln, err := net.Listen("tcp", "localhost:8082")
	if err != nil {
		return nil, "", nil, err
	}
	return ln, "http://localhost:8082", func() { ln.Close() }, nil
}
