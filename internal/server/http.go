package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"artitail/internal/store"
)

type App struct {
	Store    *store.Store
	AppURL   string // e.g. https://artitail.example.ts.net
	FilesURL string // e.g. https://artitail-files.example.ts.net (separate origin)
	// Who names the tailnet user/device behind a request (tsnet WhoIs); nil = "local".
	Who      func(*http.Request) string
	Shares   *Shares    // share links; nil: sharing not set up (tests)
	Share    *ShareNode // the public server they're served from
	Settings *store.SettingsFile
	Ask      *asker // AI questions about an artifact; nil: off (tests)
	Push     *Push  // the owner's iPhones told of what's published; nil: no APNs key (push.go)
	sent     sent   // artifacts whose comments the owner sent to a waiting agent (wait_for_comments)
	waits    waits  // the calls waiting for them, to end when their agent says it is gone
	events   events // the owner's open pages and app, told of what is published (events.go)
	// Owner says whether a request comes from the person who owns this ArtiTail (its tailnet node); an error:
	// the lookup failed (not "no": an import would drop the comments). nil: no one.
	Owner func(*http.Request) (bool, error)
	// Node gives the device behind a request: its stable id, and whether it is a bot (botOf). nil: this Mac.
	Node func(*http.Request) (id string, bot bool)
	// FilesNode is Node for the files host (its own tailnet node). nil: this Mac.
	FilesNode func(*http.Request) (id string, bot bool)
	// Tailnet reads ArtiTail's nodes for keeping them from the owner's other devices (isolation.go). nil: -dev.
	Tailnet func(*http.Request) (Tailnet, error)
}

// Version is ArtiTail's version, as main says (set there by -ldflags "-X main.version=...").
var Version = "dev"

const whoHeader, ownerHeader, nodeHeader, botHeader = "Artitail-Who", "Artitail-Owner", "Artitail-Node", "Artitail-Bot"

// appHeader: sent by the iOS app (ios/), which is the page for uiOnly
const appHeader = "Artitail-App"

func (a *App) device(r *http.Request) (id string, bot bool) {
	if d, ok := r.Context().Value(deviceKey{}).(store.Device); ok {
		return d.Node, d.Bot
	}
	if a.Node == nil {
		return "", false
	}
	return a.Node(r)
}

// deviceKey holds the device botGuard looked up, so a request is one device throughout: a second lookup that
// failed would make a person a bot halfway (an empty list, an upload refused as a bot's).
type deviceKey struct{}

// mayTouch gets artifact id for a caller: for a bot, only one it made (else store.ErrNotYours: not found).
func (a *App) mayTouch(id, node string, bot bool) (*store.Meta, error) {
	m, err := a.Store.Get(id)
	if err == nil && !store.BotMay(m, node, bot) {
		return nil, store.ErrNotYours
	}
	return m, err
}

// refusals counts log lines per caller and minute (refused, logLimited): a bot, or anyone sending bad requests,
// can't fill the disk with them.
var refusals = struct {
	sync.Mutex
	minute int64
	n      map[string]int
}{n: map[string]int{}}

const refusalsPerMinute = 20

// logLimited logs a line for who: the first refusalsPerMinute of a minute, then one line saying more are left out.
func logLimited(who, format string, args ...any) { limitedLog("", who, format, args...) }

// refused audits what a caller was refused (a bot reaching past what it made, or a route it can't use). Its
// lines are counted apart from logLimited's: a caller's own bad requests can't use up the room of its refusals.
func refused(who, format string, args ...any) {
	limitedLog("refusals ", who, "audit: %q refused "+format, append([]any{who}, args...)...)
}

func limitedLog(kind, who, format string, args ...any) {
	refusals.Lock()
	if m := time.Now().Unix() / 60; m != refusals.minute {
		refusals.minute, refusals.n = m, map[string]int{}
	}
	refusals.n[kind+who]++
	n := refusals.n[kind+who]
	refusals.Unlock()
	switch {
	case n <= refusalsPerMinute:
		log.Printf(format, args...)
	case n == refusalsPerMinute+1:
		log.Printf("%q: more %sthis minute left out of the log", who, kind)
	}
}

// visibleTo leaves a bot only what it made, of a list (GET /api/artifacts calls it).
func (a *App) visibleTo(r *http.Request, list []*store.Meta) []*store.Meta {
	node, bot := a.device(r)
	return store.BotsView(list, node, bot)
}

// botRoutes are all a bot may reach of the app host's API and MCP; the handlers keep it to what it made.
var botRoutes = []string{"GET /api/artifacts", "GET /api/artifacts/{id}", "POST /api/artifacts", "PATCH /api/artifacts/{id}", commentImageRoute, "/mcp"}

// unknownDevice answers 503 when the lookup failed: a real device, bot or person, always has a node id.
func unknownDevice(w http.ResponseWriter, r *http.Request, node string, bot bool) bool {
	if !bot || node != "" {
		return false
	}
	whoIsDown(w, r)
	return true
}

// botGuard refuses a bot every other route, including any added later; the page itself (pageRoutes) still
// loads, also while the device can't be told (its own retry then takes over, on the API's 503).
func (a *App) botGuard(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, p := mux.Handler(r)
		page := slices.Contains(pageRoutes, p) // named: a GET route added later isn't one by its shape
		node, bot := a.device(r)
		if !page && unknownDevice(w, r, node, bot) {
			return
		} else if !page && bot && !slices.Contains(botRoutes, p) {
			if p == "" { // no route: what it asked for, quoted (a path can hold a newline) and cut short
				p = fmt.Sprintf("%s %q", r.Method, clip(r.URL.Path, 200))
			}
			refused(a.whoami(r), "%s (bot)", p)
			http.Error(w, errBot.Error(), http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, store.Device{Node: node, Bot: bot})))
	})
}

func (a *App) whoami(r *http.Request) string {
	if a.Who == nil {
		return "local"
	}
	return a.Who(r)
}

// hostGuard answers only to the expected host name (port and case ignored). Defence in
// depth against DNS rebinding; production is TLS-only, so it matters mostly for -dev.
// Every host goes through it, so it also tells browsers to use only HTTPS there (not in -dev: plain HTTP).
func hostGuard(base string, h http.Handler) http.Handler {
	u, _ := url.Parse(base)
	want := u.Hostname()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u.Scheme == "https" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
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
func (a *App) FileURL(m *store.Meta, name string) string {
	return a.VersionFileURL(m.ID, m.Version, name)
}

func (a *App) VersionFileURL(id string, version int, name string) string {
	return fmt.Sprintf("%s/%s/v%d/%s", a.FilesURL, id, version, escapePath(name))
}

func (a *App) ViewURL(m *store.Meta) string { return a.AppURL + "/#" + m.ID }

// Handler serves the UI, JSON API and MCP on the app origin.
func (a *App) Handler(mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	a.uiRoutes(mux)
	a.artifactRoutes(mux)
	a.backupRoutes(mux)
	a.trashRoutes(mux)
	a.commentRoutes(mux)
	a.eventRoutes(mux)
	if a.Share != nil {
		a.shareRoutes(mux)
	}
	if a.Ask != nil {
		a.askRoutes(mux)
	}
	a.pushRoutes(mux)
	if a.Tailnet != nil {
		a.isolationRoutes(mux)
	}
	if mcpHandler != nil {
		// Tool handlers only see request headers, so pass the caller's identity in one.
		// Drop any client-sent copy first: it must not be forgeable.
		mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del(whoHeader)
			r.Header.Set(whoHeader, a.whoami(r))
			r.Header.Del(ownerHeader)
			owner, err := a.owner(r)
			if err != nil { // taken for someone else's, resolves would mark nothing and a subscription would end
				whoIsDown(w, r)
				return
			}
			if owner {
				r.Header.Set(ownerHeader, "1")
			}
			node, bot := a.device(r)
			r.Header.Set(nodeHeader, node)
			r.Header.Del(botHeader)
			if bot {
				r.Header.Set(botHeader, "1")
			}
			mcpHandler.ServeHTTP(w, r)
		}))
	}
	return hostGuard(a.AppURL, csrfGuard(a.AppURL, a.botGuard(mux)))
}

func (a *App) describe(r *http.Request, m *store.Meta) map[string]any {
	_, bot := a.device(r)
	store.ForBot(m, bot)
	out := map[string]any{"artifact": m, "view_url": a.ViewURL(m), "entry_url": a.FileURL(m, m.Entry), "related": a.relatedRows(r, m)}
	if m.Unread() && a.isOwner(r) { // the owner's alone, as ownersRows
		out["unread"] = true
	}
	return out
}

type relatedRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// relatedRows are the artifacts related to m both ways (those it names, those naming it) that the asker sees,
// newest first: the list's pages don't hold them all.
// ponytail: reads every meta.json, as the list does; an index of who names whom if that gets slow.
func (a *App) relatedRows(r *http.Request, m *store.Meta) []relatedRow {
	list, err := a.Store.List("", "", "")
	if err != nil {
		return nil
	}
	out := []relatedRow{}
	for _, x := range a.visibleTo(r, list) {
		if x.ID != m.ID && (slices.Contains(m.Related, x.ID) || slices.Contains(x.Related, m.ID)) {
			out = append(out, relatedRow{x.ID, x.Title})
		}
	}
	return out
}

var uploadIdle = 2 * time.Minute

// The least an upload sends a second, over each uploadIdle: one byte now and then would hold a slot for ever.
const uploadMinRate = 1 << 10

// idleBody drops an upload that stops sending, or sends less than uploadMinRate (it would hold its half-written
// files, and one of the few slots). stalled: that, or it was cut short (408: not answered, a retry's to tell)
type idleBody struct {
	r       io.ReadCloser
	rc      *http.ResponseController
	stalled bool
	since   time.Time // start of this uploadIdle
	got     int64     // read since then
}

func (b *idleBody) Read(p []byte) (int, error) {
	now := time.Now()
	if b.since.IsZero() {
		b.since = now
	} else if d := now.Sub(b.since); d >= uploadIdle {
		if float64(b.got) < uploadMinRate*d.Seconds() {
			b.stalled = true
			return 0, errors.New("upload too slow")
		}
		b.since, b.got = now, 0
	}
	b.rc.SetReadDeadline(now.Add(uploadIdle))
	n, err := b.r.Read(p)
	b.got += int64(n)
	if errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF) {
		b.stalled = true
	}
	return n, err
}

func (b *idleBody) Close() error { return b.r.Close() }

// csrfGuard rejects browser-originated cross-site writes. Auth is network
// identity (tailnet), so an artifact page must not be able to POST here.
// Non-browser clients (curl, MCP clients) send neither header.
// API reads too: another site can't read them (no CORS), but could make the server work (a backup, a thumbnail).
// Browsers say where a request came from: the app's page is same-origin, a typed URL "none". same-site is
// refused too: under <tailnet>.ts.net that's any other device's site (and artifacts are sandboxed, cross-site).
func csrfGuard(appURL string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site := r.Header.Get("Sec-Fetch-Site")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); (o != "" && o != appURL) || site == "cross-site" {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
		} else if strings.HasPrefix(r.URL.Path, "/api/") && site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "cross-site request refused", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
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

// decodeBody reads a small JSON body; false means it answered 400.
// uiOnly lets a request through only from the ArtiTail page or app: a browser says same-origin, the iOS app
// sends appHeader, and both JSON. Used for what a person decides (making something public, spending their AI
// plan). An agent's curl can fake it, but won't do it by mistake. (The tailnet is the trust boundary, as
// everywhere here.) Another site's page can't send appHeader: a custom header needs CORS, which isn't answered.
func uiOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" && r.Header.Get(appHeader) == "" || ct != "application/json" {
			http.Error(w, "this is done from the ArtiTail page only", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// decodeBody reads one JSON object into v and nothing after it (not null, which would change nothing).
// bodyWait: the longest a small body (JSON, an MCP call) may take to arrive. A client that stops sending would
// otherwise hold its request open for as long as it likes.
var bodyWait = 30 * time.Second

// readBy runs read, which reads the body to its end, under a read deadline of d. net/http lifts it there
// (startBackgroundRead): left on, it would cancel the request while the handler works on (Ask). A failed read
// keeps it, so the server doesn't wait for the rest of the body to answer. HTTP/2 can't take one: none.
func readBy(w http.ResponseWriter, d time.Duration, read func() error) error {
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
	return read()
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBodyOf(w, r, v, 64<<10, bodyWait)
}

// decodeBodyOf is decodeBody for a body of up to max bytes, in up to wait.
func decodeBodyOf(w http.ResponseWriter, r *http.Request, v any, max int64, wait time.Duration) bool {
	var raw json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	err := readBy(w, wait, func() error { return dec.Decode(&raw) })
	if errors.Is(err, os.ErrDeadlineExceeded) { // not all came (408): not refused, the page sends it again as it was
		http.Error(w, "the request stopped sending", http.StatusRequestTimeout)
		return false
	} else if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	if _, err := dec.Token(); err != io.EOF || raw[0] != '{' {
		http.Error(w, "one JSON object only", http.StatusBadRequest)
		return false
	}
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields() // a typo like "tag" would otherwise change nothing, silently
	if err := dec.Decode(v); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// writeBigJSON is writeJSON gzipped for a client that takes it: the list (~7x smaller), read again each time the
// app comes back, and an artifact, read every 30 s while it's open. Only for what holds no secret (share tokens):
// a compressed secret next to text a publisher chose can be guessed from the size (BREACH).
func writeBigJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Add("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, v)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	zw := gzip.NewWriter(w)
	json.NewEncoder(zw).Encode(v)
	zw.Close()
}

// idleWriter drops a download the client stopped reading (it would hold its file and connection).
type idleWriter struct {
	http.ResponseWriter
	rc *http.ResponseController
}

func (w idleWriter) Write(p []byte) (int, error) {
	w.rc.SetWriteDeadline(time.Now().Add(uploadIdle))
	return w.ResponseWriter.Write(p)
}

// serverErr logs the cause and answers 500 without it (it names paths on this Mac).
func serverErr(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("%s: %q", what, err) // quoted: it can carry file names, which can hold a newline
	http.Error(w, diskErrMsg.in(r), http.StatusInternalServerError)
}

var diskErrMsg = words{"この Mac での読み書きに失敗しました（くわしくはこの Mac のログに）", "Couldn't read or write on this Mac (the Mac's log says why)"}

// diskErr says whether err comes from the disk: it names a path on this Mac (the data folder is in the home
// folder, named after the user), so it is logged and never sent.
func diskErr(err error) bool {
	pe, le, se := (*fs.PathError)(nil), (*os.LinkError)(nil), (*os.SyscallError)(nil)
	return errors.As(err, &pe) || errors.As(err, &le) || errors.As(err, &se)
}

// The page speaks Japanese or English, as the device's language is (ui/js does the same with
// navigator.languages[0]): the language the request likes best, Japanese when it says none (curl, tests), but over
// MCP, whose tools' errors are English.
func japanese(r *http.Request) bool {
	h := r.Header.Get("Accept-Language")
	if strings.TrimSpace(h) == "" {
		return r.URL.Path != "/mcp"
	}
	best, bq := "", -1.0
	for _, part := range strings.Split(h, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		if q > bq { // the first of equals wins
			best, bq = strings.ToLower(strings.TrimSpace(tag)), q
		}
	}
	return best == "ja" || strings.HasPrefix(best, "ja-")
}

// words is a text for a person, in the page's two languages (store.Words, which store's errors are). As an
// error it says the English (agents, logs).
type words store.Words

func (m words) Error() string  { return m.En }
func (m words) JaText() string { return m.Ja }

// in is m in r's language.
func (m words) in(r *http.Request) string {
	if japanese(r) {
		return m.Ja
	}
	return m.En
}

// errBot: what a bot may do, said when it tries anything else.
var errBot = errors.New("this device is a bot (a tagged tailnet device): it may publish new artifacts, and list, read, edit and publish new versions of the ones it published itself; nothing else (no deleting, comments, sharing, Ask or backups)")

// jaErrs are what the page says in Japanese for errors a person can cause there. Others say it in English
// (err.Error()), and so does an error not listed (an agent's curl causes those).
var jaErrs = []struct {
	err  error
	text string
}{
	{store.ErrNotFound, "見つかりません"},
	{store.ErrNoFiles, "ファイルがありません"},
	{store.ErrNoTitle, "タイトルを空にはできません"},
	{store.ErrBadProject, "プロジェクト名は 64 文字までで、改行などは使えません"},
	{store.ErrMetaText, fmt.Sprintf("タイトル、説明、タグが長すぎます（合わせて %d KB まで）", store.MetaMaxText>>10)},
	{store.ErrMetaSize, "版とファイルが多すぎます。古い版を削除してください"},
	{store.ErrOnlyVersion, "ただ一つの版は削除できません。成果物ごと削除してください"},
	{store.ErrTooManyComments, fmt.Sprintf("コメントは %d 件までです。いくつか削除してから付けてください", store.CommentsMax)},
	{store.ErrCommentText, fmt.Sprintf("コメントが空か、%d 文字を超えています", store.CommentMaxText)},
	{store.ErrNotZip, "zip ファイルではありません"},
	{store.ErrNoArtifacts, "ArtiTail のバックアップではありません（成果物が入っていません）"},
	{store.ErrTooManyFiles, "ファイルが多すぎて読み込めません"},
	{store.ErrBadBackup, "バックアップとして読めません"},
}

// pageText is what the page says for err, in r's language.
func pageText(r *http.Request, err error) string {
	if !japanese(r) {
		return err.Error()
	}
	if j := (interface{ JaText() string })(nil); errors.As(err, &j) {
		return j.JaText()
	}
	for _, e := range jaErrs {
		if errors.Is(err, e.err) {
			return e.text
		}
	}
	return err.Error()
}

func (a *App) httpErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		if errors.Is(err, store.ErrNotYours) {
			refused(a.whoami(r), "%s %q (a bot's: not its own)", r.Method, r.URL.Path)
		}
		http.Error(w, pageText(r, err), http.StatusNotFound)
		return
	}
	if errors.Is(err, store.ErrStale) || errors.Is(err, store.ErrBehind) || errors.Is(err, store.ErrStaleDone) || errors.Is(err, store.ErrBack) || errors.Is(err, store.ErrCommentID) {
		http.Error(w, pageText(r, err), http.StatusConflict)
		return
	}
	if errors.Is(err, errBot) || errors.Is(err, store.ErrOverOwner) {
		http.Error(w, pageText(r, err), http.StatusForbidden)
		return
	}
	if errors.Is(err, store.ErrWhoIs) {
		whoIsDown(w, r)
		return
	}
	if errors.Is(err, store.ErrGone) {
		http.Error(w, pageText(r, err), http.StatusGone)
		return
	}
	if errors.Is(err, store.ErrBotFull) {
		http.Error(w, words(store.ErrBotFull).in(r), http.StatusInsufficientStorage)
		return
	}
	if errors.Is(err, store.ErrDiskFull) {
		http.Error(w, errDiskFull.in(r), http.StatusInsufficientStorage)
		return
	}
	if mb := (*http.MaxBytesError)(nil); errors.As(err, &mb) {
		n := mb.Limit >> 20
		http.Error(w, words{fmt.Sprintf("大きすぎます（%d MB まで）", n), fmt.Sprintf("Too large (%d MB at most)", n)}.in(r), http.StatusRequestEntityTooLarge)
		return
	}
	if diskErr(err) {
		serverErr(w, r, "error", err)
		return
	}
	logLimited(a.whoami(r), "error: %q", err)
	http.Error(w, pageText(r, err), http.StatusBadRequest)
}

// ownerOnly lets through only the person who owns this ArtiTail (AI に聞く spends their plan; comments steer
// their agent).
func (a *App) ownerOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ok, err := a.owner(r); err != nil {
			whoIsDown(w, r) // not refused as someone else: can't tell yet
			return
		} else if !ok {
			refused(a.whoami(r), "%s (owner only)", r.Pattern) // the pattern: a path can hold a link's token
			http.Error(w, words{"これは、この ArtiTail の持ち主だけができます", "Only the owner of this ArtiTail can do this"}.in(r), http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// audit logs who deleted, exported, imported or shared something, as one line starting "audit:" (what someone was
// refused: refused, a few a minute). The log stays on this Mac.
func audit(who, format string, args ...any) {
	log.Printf("audit: %q "+format, append([]any{who}, args...)...)
}

func (a *App) isOwner(r *http.Request) bool { ok, _ := a.owner(r); return ok }

func (a *App) owner(r *http.Request) (bool, error) {
	if a.Owner == nil {
		return false, nil
	}
	return a.Owner(r)
}

// whoIsDown answers 503 when a device or owner lookup failed: tried again, it is told (the page retries on 503).
func whoIsDown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "5")
	http.Error(w, pageText(r, store.ErrWhoIs), http.StatusServiceUnavailable)
}
