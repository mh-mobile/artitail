package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"artitail/internal/store"
)

// The page in a real browser, for its wiring that testdata/*.cjs's stand-in DOM can't see: a key going from a dialog
// to the window, a <dialog>'s own Esc, two tabs' storage, an answer lost on the wire. Playwright's cached headless
// Chromium, driven over the DevTools protocol, against the app on httptest's ports.

// chromium is Playwright's headless Chromium where `npx playwright install chromium` keeps it; "" when there's none
func chromium() string {
	dir := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if dir == "" {
		c, _ := os.UserCacheDir() // ~/Library/Caches on a Mac, ~/.cache on Linux
		dir = filepath.Join(c, "ms-playwright")
	}
	for _, p := range []string{"chromium_headless_shell-*/chrome-headless-shell-*/chrome-headless-shell",
		"chromium-*/chrome-mac*/Chromium.app/Contents/MacOS/Chromium", "chromium-*/chrome-linux*/chrome"} {
		if m, _ := filepath.Glob(filepath.Join(dir, p)); len(m) > 0 {
			return m[len(m)-1]
		}
	}
	return ""
}

type cdpMsg struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct{ Message string }
}

// browser is a Chromium for a test, its DevTools connection and the tabs open in it (by their session)
type browser struct {
	ws   *websocket.Conn
	mu   sync.Mutex
	n    int
	wait map[int]chan cdpMsg // nil once the connection is gone
	tabs map[string]*tab
}

func launch(t *testing.T) *browser {
	bin := chromium()
	if bin == "" && os.Getenv("ARTITAIL_STRICT") != "" { // as toolOrSkip
		t.Fatal("no Chromium: npx playwright install chromium (ARTITAIL_STRICT is set)")
	} else if bin == "" {
		t.Skip("no Chromium: npx playwright install chromium")
	}
	// Not t.TempDir: the browser's helpers, ending a moment after it, may write there as it is removed, which fails the test
	dir, err := os.MkdirTemp("", "artitail-chromium")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--headless", "--remote-debugging-port=0", "--remote-allow-origins=*", "--user-data-dir="+dir,
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "about:blank")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		for i := 0; os.RemoveAll(dir) != nil && i < 50; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	})
	var ws string
	for end := time.Now().Add(20 * time.Second); ws == ""; time.Sleep(20 * time.Millisecond) {
		// the port it took, and the browser's path: written once it listens
		if l := strings.Split(strings.TrimSpace(readFile(filepath.Join(dir, "DevToolsActivePort"))), "\n"); len(l) == 2 {
			ws = "ws://127.0.0.1:" + l[0] + l[1]
		} else if time.Now().After(end) {
			t.Fatal("Chromium didn't start")
		}
	}
	conn, err := websocket.Dial(ws, "", "http://127.0.0.1/")
	if err != nil {
		t.Fatal(err)
	}
	conn.MaxPayloadBytes = 64 << 20
	b := &browser{ws: conn, wait: map[int]chan cdpMsg{}, tabs: map[string]*tab{}}
	t.Cleanup(func() { conn.Close() })
	go b.read()
	return b
}

func readFile(name string) string { b, _ := os.ReadFile(name); return string(b) }

func (b *browser) read() {
	for {
		var m cdpMsg
		if err := websocket.JSON.Receive(b.ws, &m); err != nil {
			b.mu.Lock()
			for _, c := range b.wait {
				close(c)
			}
			b.wait = nil
			b.mu.Unlock()
			return
		}
		b.mu.Lock()
		c, p := b.wait[m.ID], b.tabs[m.SessionID]
		delete(b.wait, m.ID)
		b.mu.Unlock()
		if m.ID != 0 && c != nil {
			c <- m
		} else if m.ID == 0 && p != nil {
			p.event(m)
		}
	}
}

// call sends a DevTools command (to a tab's session, or the browser's: "") and reads its result into out
func (b *browser) call(session, method string, params, out any) error {
	if params == nil {
		params = struct{}{}
	}
	msg := map[string]any{"method": method, "params": params}
	if session != "" {
		msg["sessionId"] = session
	}
	c := make(chan cdpMsg, 1)
	b.mu.Lock()
	if b.wait == nil {
		b.mu.Unlock()
		return errors.New("the browser is gone")
	}
	b.n++
	msg["id"] = b.n
	b.wait[b.n] = c
	err := websocket.JSON.Send(b.ws, msg)
	b.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case m, ok := <-c:
		if !ok {
			return errors.New("the browser is gone")
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-time.After(30 * time.Second):
		return fmt.Errorf("%s: no answer", method)
	}
}

// tab is a page open in the browser: the alerts and confirms it showed (each answered OK), what it threw
type tab struct {
	b       *browser
	t       *testing.T
	session string
	mu      sync.Mutex
	dialogs []string
	errs    []string
}

func (b *browser) open(t *testing.T, url string) *tab {
	t.Helper()
	var tg struct{ TargetID string }
	var at struct{ SessionID string }
	if err := b.call("", "Target.createTarget", map[string]any{"url": "about:blank"}, &tg); err != nil {
		t.Fatal(err)
	}
	if err := b.call("", "Target.attachToTarget", map[string]any{"targetId": tg.TargetID, "flatten": true}, &at); err != nil {
		t.Fatal(err)
	}
	p := &tab{b: b, t: t, session: at.SessionID}
	b.mu.Lock()
	b.tabs[p.session] = p
	b.mu.Unlock()
	t.Cleanup(func() {
		b.call("", "Target.closeTarget", map[string]any{"targetId": tg.TargetID}, nil)
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, e := range p.errs {
			t.Errorf("the page threw: %s", e)
		}
	})
	p.do("Page.enable", nil)
	p.do("Runtime.enable", nil)
	p.do("Page.navigate", map[string]any{"url": url})
	p.waitFor(`typeof loaded !== "undefined" && loaded`)
	return p
}

func (p *tab) event(m cdpMsg) {
	switch m.Method {
	case "Page.javascriptDialogOpening":
		var d struct{ Message string }
		json.Unmarshal(m.Params, &d)
		p.mu.Lock()
		p.dialogs = append(p.dialogs, d.Message)
		p.mu.Unlock()
		go p.b.call(p.session, "Page.handleJavaScriptDialog", map[string]any{"accept": true}, nil) // not on the reader
	case "Runtime.exceptionThrown":
		var e struct {
			ExceptionDetails struct {
				Text      string
				Exception struct{ Description string }
			}
		}
		json.Unmarshal(m.Params, &e)
		p.mu.Lock()
		p.errs = append(p.errs, e.ExceptionDetails.Text+" "+e.ExceptionDetails.Exception.Description)
		p.mu.Unlock()
	}
}

func (p *tab) do(method string, params any) {
	p.t.Helper()
	if err := p.b.call(p.session, method, params, nil); err != nil {
		p.t.Fatal(err)
	}
}

// eval runs js in the page (a promise awaited) and gives its value
func (p *tab) eval(js string) any {
	p.t.Helper()
	v, err := p.try(js)
	if err != nil {
		p.t.Fatal(err)
	}
	return v
}

// try is eval, with the browser's own error given back: the page left as it was asked
func (p *tab) try(js string) (any, error) {
	p.t.Helper()
	var out struct {
		Result           struct{ Value any }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	if err := p.b.call(p.session, "Runtime.evaluate", map[string]any{"expression": js, "awaitPromise": true, "returnByValue": true}, &out); err != nil {
		return nil, err
	}
	if e := out.ExceptionDetails; e != nil {
		p.t.Fatalf("%s: %s %s", js, e.Text, e.Exception.Description)
	}
	return out.Result.Value, nil
}

func (p *tab) is(js string) bool { p.t.Helper(); return p.eval("!!("+js+")") == true }

// waitFor waits till js is true in the page, one being loaded again too
func (p *tab) waitFor(js string) {
	p.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(30 * time.Millisecond) {
		v, err := p.try("!!(" + js + ")")
		if v == true {
			return
		}
		if err != nil && !strings.Contains(err.Error(), "navigated") && !strings.Contains(err.Error(), "context") {
			p.t.Fatal(err)
		}
		if time.Now().After(end) {
			p.t.Fatalf("still not so: %s\n%v", js, p.eval(`JSON.stringify({ open: [...document.querySelectorAll("dialog[open]")].map(d => d.id + ": " + d.innerText.slice(0, 300)),
				hash: location.hash, cur: cur && cur.id + "/v" + cur.version, all: typeof all === "undefined" ? null : all.map(a => a.id + "/v" + a.version), offline: !document.querySelector("#offline").hidden,
				asked: performance.getEntriesByType("resource").slice(-12).map(e => Math.round(e.startTime) + "+" + Math.round(e.duration) + " " + e.responseStatus + " " + e.name) })`))
		}
	}
}

// key presses a key as the user does (a trusted event, to what has focus)
func (p *tab) key(key string, code int) {
	p.t.Helper()
	for _, typ := range []string{"rawKeyDown", "keyUp"} {
		p.do("Input.dispatchKeyEvent", map[string]any{"type": typ, "key": key, "code": key, "windowsVirtualKeyCode": code})
	}
}

func jsString(s string) string { b, _ := json.Marshal(s); return string(b) }

func (p *tab) typeText(s string) { p.t.Helper(); p.do("Input.insertText", map[string]any{"text": s}) }

func (p *tab) said() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.dialogs...)
}

// site is the app and its files host on httptest's ports, as the owner sees them. Answers to requests lose names
// (method and path) are lost on the wire while it is set: done, then the connection cut.
type site struct {
	*App
	h    http.Handler // the app's
	curl http.Handler // as an agent's curl reaches it (pub, do)
	url  string
	mu   sync.Mutex
	lose string
	lost int
}

func newSite(t *testing.T) *site {
	a, _, _ := newTestApp(t)
	a.Owner = theOwner
	a.Settings = &store.SettingsFile{Path: filepath.Join(t.TempDir(), "settings.json")}
	a.Shares, _ = LoadShares(filepath.Join(t.TempDir(), "shares.json"))
	a.Store.Deleted = a.Shares.Forget
	a.Share = &ShareNode{st: ShareStatus{On: true, State: "on", URL: shareBase}}
	a.Ask = &asker{} // its status says who the owner is: comments, 完了, the events
	app, files := httptest.NewUnstartedServer(nil), httptest.NewUnstartedServer(nil)
	s := &site{App: a, url: "http://" + app.Listener.Addr().String()}
	a.AppURL, a.FilesURL = s.url, "http://"+files.Listener.Addr().String()
	s.h = a.Handler(nil) // made again with the addresses: its CSP and host checks name them
	s.curl = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = strings.TrimPrefix(s.url, "http://")
		s.h.ServeHTTP(w, r)
	})
	app.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		lose := s.lose == r.Method+" "+r.URL.Path
		if lose {
			s.lost++
		}
		s.mu.Unlock()
		if !lose {
			s.h.ServeHTTP(w, r)
			return
		}
		s.h.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	})
	files.Config.Handler = a.FilesHandler()
	app.Start()
	files.Start()
	t.Cleanup(func() {
		app.CloseClientConnections() // the page's event stream
		app.Close()
		files.Close()
	})
	return s
}

// losing sets the requests whose answers are lost ("" none) and says how many were lost till now
func (s *site) losing(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lose = what
	return s.lost
}

func TestPageInBrowser(t *testing.T) {
	b := launch(t)
	board := `{"nodes":[{"id":"n1","type":"text","text":"one","x":0,"y":0,"width":200,"height":80}],"edges":[]}`
	boardReady := `bd?.box.isConnected && bd.read && cur`
	// A note added with メモを追加 and written in, as one does
	addNote := func(p *tab, text string) {
		p.t.Helper()
		p.eval(`[...document.querySelectorAll(".board .tools button.go")].at(-1).click()`)
		p.waitFor(`document.activeElement?.matches("textarea.write")`)
		p.typeText(text)
		p.eval(`document.activeElement.blur()`)
		p.waitFor(`bd.draft`)
	}

	// 182: Esc in a dialog opened in full screen closes the dialog only; the next one ends full screen
	t.Run("EscInFullScreen", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>hi</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && !$("#more").hidden`)
		p.eval(`$("#full").click()`)
		p.waitFor(`document.body.classList.contains("full")`)
		p.eval(`$("#edit").click()`)
		p.waitFor(`$("#ed").open && $("#ed").contains(document.activeElement)`)
		p.key("Escape", 27)
		p.waitFor(`!$("#ed").open`)
		if !p.is(`document.body.classList.contains("full")`) {
			t.Fatal("the Esc that closed the dialog ended full screen too")
		}
		p.key("Escape", 27) // at once: the closed dialog's field may still have focus (Chrome moves it at the next frame)
		p.waitFor(`!document.body.classList.contains("full")`)
	})

	// A page's own copy button and full screen: another origin's frame has neither unless the page gives them
	t.Run("ArtifactMayCopy", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": `<script>setInterval(() => parent.postMessage({ may: ["clipboard-write", "fullscreen"].filter(f => document.featurePolicy.allowsFeature(f)).join() }, "*"), 50)</script>`})
		p := b.open(t, s.url+"/#"+m.ID)
		p.eval(`addEventListener("message", e => { if (e.data?.may !== undefined) window.may = e.data.may; })`)
		p.waitFor(`window.may !== undefined`)
		if got := p.eval(`may`); got != "clipboard-write,fullscreen" {
			t.Errorf("the page may only %q", got)
		}
	})

	// The three places: ストック takes it off the inbox, a new version leaves it there with a dot on it (gone once it is
	// read), 完了 takes it on, and back. A search in the inbox says where each is
	t.Run("ThreePlaces", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "weather"}, map[string]string{"index.html": "<p>one</p>"})
		o := pub(t, s.curl, map[string]string{"title": "news"}, map[string]string{"index.html": "<p>news</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		rows := func(want string) {
			t.Helper()
			p.waitFor(`[...document.querySelectorAll("#items .t")].map(e => e.textContent).join() === ` + jsString(want))
		}
		at := func(n string) string {
			return `[...document.querySelectorAll("#places button")].map(b => b.querySelector(".n").textContent + (b.querySelector(".unread") ? "*" : "") + (b.getAttribute("aria-pressed") === "true" ? "<" : "")).join() === ` + jsString(n)
		}
		rows("news,weather")
		if !p.is(`$("#places").hidden`) {
			t.Error("the places are offered with everything in the inbox")
		}
		p.waitFor(`cur && !cur.unread && !$("#vkept").hidden`)
		p.eval(`$("#vkept").click()`)
		rows("news")
		p.waitFor(`!$("#places").hidden && ` + at("1<,1,0") + ` && $("#vkept").getAttribute("aria-pressed") === "true"`)
		p.eval(`location.hash = "` + o.ID + `"`)
		p.waitFor(`cur?.id === "` + o.ID + `"`)
		publish(t, s.curl, m.ID, map[string]string{"index.html": "<p>two</p>"})
		p.eval(`load()`) // as the server's word of it does
		p.waitFor(at("1<,1*,0"))
		rows("news")
		p.eval(`$("#p-kept").focus(); $("#p-kept").click()`)
		rows("weather")
		if !p.is(at("1,1*<,0") + ` && document.activeElement === $("#p-kept") && document.querySelector("#items .unread")`) {
			t.Error("ストック: its one unread, and the button still focused")
		}
		p.eval(`location.hash = "` + m.ID + `"`)
		p.waitFor(at("1,1<,0") + ` && !document.querySelector("#items .unread")`) // read: the dot on the place too
		p.eval(`markUnread(cur)`)
		p.waitFor(at("1,1*<,0"))
		p.eval(`$("#vdone").click()`)
		p.waitFor(at("1,0<,1") + ` && $("#vkept").getAttribute("aria-pressed") === "false" && $("#items .empty")`)
		p.eval(`$("#p-inbox").click()`)
		rows("news")

		// Read, then moved, on another device: the open one read again says so to the places
		post := func(what, body string) {
			t.Helper()
			p.eval(`fetch("/api/artifacts/` + m.ID + `/` + what + `, headers: { "Content-Type": "application/json" }, body: ` + jsString(body) + ` }).then(r => { if (!r.ok) throw new Error(r.status) })`)
		}
		post(`kept", { method: "PATCH"`, `{"kept":true}`)
		publish(t, s.curl, m.ID, map[string]string{"index.html": "<p>three</p>"})
		p.eval(`location.hash = ""; $("#p-kept").click()`)
		p.waitFor(at("1,1*<,0"))
		post(`seen", { method: "POST"`, `{"version":3}`)
		p.eval(`location.hash = "` + m.ID + `"`)
		p.waitFor(at("1,1<,0") + ` && !document.querySelector("#items .unread")`)
		post(`kept", { method: "PATCH"`, `{"kept":false}`)
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(at("2,0<,0") + ` && $("#items .empty")`)
		post(`done", { method: "PATCH"`, `{"done":true,"latest":3}`)
		p.eval(`Object.assign($("#items").style, { flex: "none", height: "20px" }); $("#p-inbox").click()`)
		rows("news")
		p.waitFor(at("1<,0,1"))
		if got := p.eval(`$("#items").scrollTop = 9; const was = $("#items").scrollTop; $("#p-done").click(); was + " " + $("#items").scrollTop`); got != "9 0" {
			t.Errorf("another place, from its newest: scrolled %v", got)
		}
		rows("weather")
		// As with a place: a project, a device, a tag picked or let go, the search (read by the page's own refresh first, too),
		// and what follow switches to, on a phone too, where the artifact open hides the list; read again, it stays
		for _, c := range []struct{ do, want string }{
			{`setProj("nope")`, "0"}, {`setProj("")`, "0"}, {`setDev("nope")`, "0"}, {`setDev("")`, "0"}, {`pickTag("nope")`, "0"},
			{`$("#tags button").click()`, "0"}, {`pickTag("nope")`, "0"}, {`clearTags()`, "0"},
			{`$("#q").value = "weath"; typed()`, "0"}, {`$("#q").value = "weath "; typed()`, "9"}, {`$("#q").value = ""; load()`, "0"}, {`load()`, "9"},
			{`follow({ ...cur, kept: false, done: true })`, "9"}, {`follow({ ...cur, kept: true, done: false })`, "0"},
			{`document.body.classList.add("full"); follow({ ...cur, kept: false, done: true })`, "0"},
		} {
			p.waitFor(`listed === loadSeq`)
			p.eval(`$("#items").scrollTop = 9; seqWas = loadSeq; ` + c.do)
			p.waitFor(`loadSeq > seqWas && listed === loadSeq`)
			if got := p.eval(`document.body.classList.remove("full"); "" + $("#items").scrollTop`); got != c.want {
				t.Errorf("%s: scrolled %v, want %s", c.do, got, c.want)
			}
		}
		p.waitFor(`listed === loadSeq`)
		p.eval(`$("#items").style = ""; $("#p-inbox").click()`)
		rows("news")

		p.eval(`$("#q").value = "weather"; $("#q").dispatchEvent(new Event("input"))`)
		rows("weather")
		p.waitFor(`$("#items .donem").textContent === t("完了")`)
		p.eval(`$("#vkept").click()`) // from 完了
		p.waitFor(`$("#items .donem").textContent === t("ストック")`)
		if p.eval(`follow(cur); where + $("#q").value`) != "inboxweather" { // edited, say: the search in the inbox finds it still
			t.Error("a kept one a search in the inbox found: the search is left")
		}
		p.eval(`$("#q").value = ""; $("#q").dispatchEvent(new Event("input"))`)
		rows("news")
		p.eval(`$("#vkept").click()`)
		rows("weather,news") // back, where its version puts it
		p.waitFor(`$("#places").hidden`)
	})

	// Everything in the row of a viewer beside the list: under the title in one row, ⋯ not alone in another
	t.Run("ButtonsInTwoRows", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "週次レポート 2026年12月の天気と予定", "project": "artitail"}, map[string]string{"index.html": "<p>one</p>"})
		publish(t, s.curl, m.ID, map[string]string{"index.html": "<p>two</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && aiSt?.owner`)
		p.eval(`aiSt = { ...aiSt, on: true, available: true }; show()`)
		for _, w := range []int{744, 820, 834, 910, 1024} {
			p.do("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": 900, "deviceScaleFactor": 1, "mobile": false})
			p.waitFor(`innerWidth === ` + fmt.Sprint(w))
			if got := p.eval(`show(), new Set([...document.querySelectorAll("#vh .acts > *")].filter(e => e.getClientRects().length && !e.matches("[popover]")).map(e => { const r = e.getBoundingClientRect(); return Math.round(r.top + r.height / 2); })).size`); got != 1.0 {
				t.Errorf("%d px: %v rows of buttons", w, got)
			}
			if got := p.eval(`$("#places").hidden = false, ["#q", "#places"].map(q => $("#list").getBoundingClientRect().right - $(q).getBoundingClientRect().right).join()`); got != "12,12" {
				t.Errorf("%d px: the search and the places end %v px from the list's edge", w, got)
			}
		}
	})

	// An answer is added to as it comes: set again whole each time, a screen reader reads it from the start each time
	t.Run("AnswerAddedTo", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>hi</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur`)
		got := p.eval(`(async () => {
			aiFor = cur.id + "/1"; $("#ai-q").value = "q";
			const real = window.fetch; let removed = 0;
			window.fetch = () => Promise.resolve(new Response('{"t":"one "}\n{"t":"two "}\n{"t":"three"}\n{"done":true}\n'));
			const o = new MutationObserver(ms => { for (const m of ms) removed += m.removedNodes.length; });
			o.observe($("#ai-log"), { childList: true, subtree: true });
			await aiAsk(); window.fetch = real;
			await new Promise(r => setTimeout(r));
			return removed + " " + $("#ai-log .a").textContent;
		})()`)
		if got != "0 one two three" {
			t.Errorf("nodes taken out, and the answer: %q", got)
		}
	})

	// A photo added goes without where it was taken, and otherwise as it is
	t.Run("PhotoWithoutItsPlace", func(t *testing.T) {
		s := newSite(t)
		tiff := "MM\x00*\x00\x00\x00\x08" + "\x00\x02" + // orientation 6, then the GPS directory at 38
			"\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00" + "\x88\x25\x00\x04\x00\x00\x00\x01\x00\x00\x00\x26" + "\x00\x00\x00\x00" +
			"\x00\x02" + "\x00\x01\x00\x02\x00\x00\x00\x02N\x00\x00\x00" + "\x00\x02\x00\x05\x00\x00\x00\x03\x00\x00\x00\x44" + "\x00\x00\x00\x00" +
			"LATITUDE-24-BYTES-of-it." + "after"
		app1 := func(s string) string {
			return "\xff\xe1" + string([]byte{byte((len(s) + 2) >> 8), byte(len(s) + 2)}) + s
		}
		photo := "\xff\xd8" + app1("Exif\x00\x00"+tiff) + app1(`http://ns.adobe.com/xap/1.0/`+"\x00"+`<x exif:GPSLatitude="35,41.1N" drone-dji:GpsLongitude='139.76' a="kept"/>`) + "\xff\xd9"
		p := b.open(t, s.url)
		p.eval(`ask([{ file: new File([Uint8Array.from(atob("` + base64.StdEncoding.EncodeToString([]byte(photo)) + `"), c => c.charCodeAt(0))], "a.jpg", { type: "image/jpeg" }), name: "a.jpg" }], "")`)
		p.waitFor(`!$("#up-go").disabled`)
		p.eval(`$("#up-go").click()`)
		p.waitFor(`cur`)
		id := p.eval(`cur.id`).(string)
		got := readFile(filepath.Join(s.Store.Dir(), id, "v1", "a.jpg"))
		want := strings.NewReplacer("LATITUDE-24-BYTES-of-it.", strings.Repeat("\x00", 24), "35,41.1N", strings.Repeat(" ", 8), "139.76", strings.Repeat(" ", 6)).Replace(photo)
		gps := strings.Index(want, tiff[:8]) + 38
		want = want[:gps] + strings.Repeat("\x00", 26) + want[gps+26:]
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})

	// A board whose name has a quote, a line break and a space first, saved from the page: the board, not another file
	// beside it; and a file added keeps its name
	t.Run("BoardNameWithAQuote", func(t *testing.T) {
		s := newSite(t)
		name, pic := " a \"b\"\n.canvas", `my "pic".png`
		m, err := s.Store.Publish(&store.Meta{Title: "board"}, func(put func(string, io.Reader) error) error { return put(name, strings.NewReader(board)) })
		if err != nil {
			t.Fatal(err)
		}
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		addNote(p, "two")
		p.eval(`[...document.querySelectorAll(".board .bar button.go")].at(-1).click()`)
		p.waitFor(`!bd.busy && !bd.draft`)
		got, _ := s.Store.Get(m.ID)
		if got.Version != 2 || !slices.Equal(got.Files, []string{name}) || !strings.Contains(readFile(filepath.Join(s.Store.Dir(), m.ID, "v2", name)), "two") {
			t.Errorf("v%d %q", got.Version, got.Files)
		}
		p.eval(`ask([{ file: new File(["x"], "a.png"), name: ` + jsString(pic) + ` }], "pic")`)
		p.eval(`$("#up-go").click()`)
		p.waitFor(`cur?.title === "pic"`)
		if got := p.eval(`cur.entry`); got != pic {
			t.Errorf("added as %q", got)
		}
	})

	// By touch (a finger is captured by what it lands on, till the board takes it): a note is dragged all the way, and
	// after つなぐ ended by a tap (the board drawn again under the finger) one finger still drags, not a pinch
	t.Run("TouchOnABoard", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": `{"nodes":[{"id":"n1","type":"text","text":"one","x":0,"y":0,"width":200,"height":80},{"id":"n2","type":"text","text":"two","x":0,"y":200,"width":200,"height":80}],"edges":[]}`})
		p := b.open(t, s.url+"/#"+m.ID)
		p.do("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true})
		p.waitFor(boardReady)
		touch := func(typ string, at ...map[string]any) {
			t.Helper()
			p.do("Input.dispatchTouchEvent", map[string]any{"type": typ, "touchPoints": append([]map[string]any{}, at...)})
		}
		finger := func(id string, dx, dy float64) map[string]any { // on the note, moved by
			t.Helper()
			at := p.eval(`(() => { const r = bd.els.get(` + jsString(id) + `).getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`).([]any)
			return map[string]any{"x": at[0].(float64) + dx, "y": at[1].(float64) + dy}
		}
		drag := func(id string) {
			t.Helper()
			from := finger(id, 0, 0)
			before := p.eval(`bd.at.get(` + jsString(id) + `).x`).(float64)
			touch("touchStart", from)
			for i := 1.0; i <= 6; i++ {
				touch("touchMove", map[string]any{"x": from["x"].(float64) + 20*i, "y": from["y"]})
			}
			touch("touchEnd")
			p.waitFor(`!bd.drag`)
			if got := p.eval(`(bd.at.get(` + jsString(id) + `).x - ` + fmt.Sprint(before) + `) * bd.view.k`).(float64); got < 100 {
				t.Errorf("%s dragged by 120 px moved %.0f", id, got)
			}
		}
		drag("n1")
		p.eval(`bdSelect("n1"); [...document.querySelectorAll(".board .tools button")].find(b => b.textContent === t("つなぐ")).click()`)
		p.waitFor(`bd.joining`)
		touch("touchStart", finger("n2", 0, 0))
		touch("touchEnd")
		p.waitFor(`bd.data.edges.length === 1`)
		drag("n2")
	})

	// ⌘S with a note under the pointer: not saved now (its answer would put the note back where it was)
	t.Run("SaveKeyWhileDragging", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		addNote(p, "two")
		id := p.eval(`bd.data.nodes.at(-1).id`).(string)
		at := p.eval(`(() => { const r = bd.els.get(` + jsString(id) + `).getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2, bd.at.get(` + jsString(id) + `).x]; })()`).([]any)
		mouse := func(typ string, dx float64, buttons int) {
			p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at[0].(float64) + dx, "y": at[1], "button": "left", "buttons": buttons, "clickCount": 1})
		}
		save := func() {
			p.do("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "s", "code": "KeyS", "windowsVirtualKeyCode": 83, "modifiers": 4})
		}
		mouse("mousePressed", 0, 1)
		mouse("mouseMoved", 30, 1)
		mouse("mouseMoved", 60, 1)
		p.waitFor(`bd.drag?.moved`)
		save()
		if p.is(`bd.busy || !bd.draft`) {
			t.Error("saved with the note under the pointer")
		}
		mouse("mouseReleased", 60, 0)
		p.waitFor(`!bd.drag`)
		if x := p.eval(`bd.at.get(` + jsString(id) + `).x`).(float64); x <= at[2].(float64) {
			t.Errorf("the note went back: %v, from %v", x, at[2])
		}
		// Pressed, let go of outside the board: nothing follows the pointer as it comes back
		mouse("mousePressed", 60, 1)
		p.do("Input.dispatchMouseEvent", map[string]any{"type": "mouseReleased", "x": 2, "y": 2, "button": "left", "buttons": 0, "clickCount": 1})
		for _, dx := range []float64{90, 120} { // "none": with "left" it would be held
			p.do("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": at[0].(float64) + dx, "y": at[1], "button": "none", "buttons": 0})
		}
		if p.is(`bd.drag`) {
			t.Error("the note stuck to the pointer")
		}
		save()
		p.waitFor(`!bd.busy && !bd.draft`)
		if got, _ := s.Store.Get(m.ID); got.Version != 2 {
			t.Errorf("v%d", got.Version)
		}
	})

	// A version opened by its address: 完了 is up to the latest there was as it was gone to. One published since is unseen
	// (refused); gone to again, it is known; and with the latest deleted, up to the one left
	t.Run("DoneAtAnAddress", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>1</p>"})
		next := func() {
			pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>more</p>"})
		}
		next()
		p := b.open(t, s.url+"/#"+m.ID+"/v1")
		p.waitFor(`cur?.version === 2`)
		done := func() bool {
			p.eval(`setDoneOf(cur)`)
			got, err := s.Store.Get(m.ID)
			if err != nil {
				t.Fatal(err)
			}
			return got.Done
		}
		next()
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 3`)
		if done() || len(p.said()) != 1 {
			t.Error("done with v3 unseen")
		}
		p.eval(`location.hash = ""`)
		p.waitFor(`!document.body.classList.contains("open")`)
		p.eval(`location.hash = "#` + m.ID + `/v1"`)
		p.waitFor(`cur?.version === 3 && location.hash.endsWith("/v1") && document.body.classList.contains("open")`)
		if !done() {
			t.Errorf("not done, v3 known: %q", p.said())
		}
		p.waitFor(`cur.done`)
		if done() {
			t.Error("done still")
		}
		p.waitFor(`!cur.done`)
		if _, err := s.Store.DeleteVersion(m.ID, 3); err != nil {
			t.Fatal(err)
		}
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 2`)
		if !done() {
			t.Errorf("not done, v3 deleted: %q", p.said())
		}
	})

	// A board saved, its answer lost: the page said so; opened again, the save is known as its own (one version, no
	// conflict asked, the draft gone)
	t.Run("BoardSaveAnswerLost", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		addNote(p, "two")
		s.losing("POST /api/artifacts")
		p.eval(`[...document.querySelectorAll(".board .bar button.go")].at(-1).click()`) // 保存
		p.waitFor(`!bd.busy`)
		if n := s.losing(""); n == 0 || len(p.said()) != 1 {
			t.Fatalf("the save's answer wasn't lost (%d), or the page didn't say (%q)", n, p.said())
		}
		if got, _ := s.Store.Get(m.ID); got.Version != 2 {
			t.Fatalf("v%d after the save", got.Version)
		}
		p.eval(`window.before = true`) // the page before: not taken for the one loaded again
		p.do("Page.reload", nil)
		p.waitFor(`!window.before && typeof loaded !== "undefined" && loaded`)
		key := `"artitail.board.` + m.ID + `"`
		p.waitFor(boardReady + ` && bd.saved === 2 && !localStorage.getItem(` + key + `) && !localStorage.getItem(` + key + ` + ".save")`)
		if p.is(`document.querySelector("dialog[open]")`) || len(p.said()) != 1 {
			t.Errorf("asked again after the reload: %q", p.said())
		}
		if got, _ := s.Store.Get(m.ID); got.Version != 2 || len(got.Versions) != 2 {
			t.Errorf("v%d, %d versions", got.Version, len(got.Versions))
		}
	})

	// The other saves, each made again by the page as it is sent again: the real server takes them for the same request
	// (its answer lost, then answered), and makes one version. The stand-in server of testdata/*.cjs can't tell that
	png := `atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")`
	pngFile := `new File([Uint8Array.from(` + png + `, c => c.charCodeAt(0))], "p.png", { type: "image/png" })`
	lost := func(t *testing.T, s *site, id string, versions int) {
		t.Helper()
		if s.losing("") == 0 {
			t.Fatal("no answer was lost")
		}
		if got, _ := s.Store.Get(id); got == nil || len(got.Versions) != versions {
			t.Fatalf("after the answer lost: %+v", got)
		}
	}
	t.Run("BoardWithAPictureAnswerLost", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		p.eval(`bdPaste(` + pngFile + `, [300, 300])`)
		p.waitFor(`bd.draft?.files`)
		s.losing("POST /api/artifacts")
		p.eval(`bdSave()`)
		p.waitFor(`!bd.busy`)
		lost(t, s, m.ID, 2)
		p.eval(`bdSave()`)
		p.waitFor(`!bd.busy && !bd.draft && bd.saved === 2`)
		if got, _ := s.Store.Get(m.ID); len(got.Versions) != 2 || len(got.Files) != 2 || len(p.said()) != 1 {
			t.Errorf("%d versions, files %q, said %q", len(got.Versions), got.Files, p.said())
		}
	})
	t.Run("WhiteboardAnswerLost", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p := b.open(t, s.url+"/#"+m.ID)
		draw := func(y int) {
			t.Helper()
			p.eval(`(() => { const r = document.querySelector(".inkstage").getBoundingClientRect(); window.at = [r.x + r.width / 2, r.y + r.height / 2]; })()`)
			at := p.eval(`window.at`).([]any)
			for i, typ := range []string{"mousePressed", "mouseMoved", "mouseMoved", "mouseReleased"} {
				p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at[0].(float64) + float64(20*i), "y": at[1].(float64) + float64(y), "button": "left", "buttons": 1, "clickCount": 1})
			}
		}
		p.waitFor(`inkOn?.save && cur`)
		draw(0)
		p.waitFor(`!inkOn.save.disabled`)
		s.losing("POST /api/artifacts")
		p.eval(`inkOn.save.click()`)
		p.waitFor(`!inkOn.busy && localStorage.getItem(inkRecKey(cur.id))`)
		lost(t, s, m.ID, 2)
		// Loaded again, the version is there: the save sent again by itself, nothing left to save
		p.eval(`window.before = true`)
		p.do("Page.reload", nil)
		p.waitFor(`!window.before && typeof inkOn !== "undefined" && inkOn?.save && cur && !localStorage.getItem(inkRecKey(cur.id)) && !inkOn.busy && inkOn.save.disabled`)
		if got, _ := s.Store.Get(m.ID); len(got.Versions) != 2 || len(p.said()) != 1 || p.is(`localStorage.getItem("artitail.ink." + cur.id)`) {
			t.Errorf("%d versions, said %q", len(got.Versions), p.said())
		}
		// Another, its answer lost, drawn on since: both saved, the second on the first
		draw(40)
		s.losing("POST /api/artifacts")
		p.eval(`inkOn.save.click()`)
		p.waitFor(`!inkOn.busy && localStorage.getItem(inkRecKey(cur.id))`)
		lost(t, s, m.ID, 3)
		draw(80)
		p.eval(`inkOn.save.click()`)
		p.waitFor(`!inkOn.busy && inkOn.save.disabled && !localStorage.getItem(inkRecKey(cur.id))`)
		p.waitFor(`document.querySelector("body > .told")?.textContent === t("v{0} を保存しました", 4)`)
		got, _ := s.Store.Get(m.ID)
		if n := strings.Count(readFile(filepath.Join(s.Store.Dir(), m.ID, "v4", "w.ink")), `"id"`); len(got.Versions) != 4 || n != 3 || len(p.said()) != 2 {
			t.Errorf("%d versions, %d strokes in v4, said %q", len(got.Versions), n, p.said())
		}
	})
	// A page an agent puts over a whiteboard with a draft: the draft stays as it is (its undo too), the page said beside it
	t.Run("PageOverAWhiteboardsDraft", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`inkOn?.save && cur`)
		at := p.eval(`(() => { const r = document.querySelector(".inkstage").getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`).([]any)
		for i, typ := range []string{"mousePressed", "mouseMoved", "mouseMoved", "mouseReleased"} {
			p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at[0].(float64) + float64(20*i), "y": at[1].(float64), "button": "left", "buttons": 1, "clickCount": 1})
		}
		p.waitFor(`!inkOn.save.disabled`)
		p.eval(`window.was = inkOn; 0`)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2</p>"})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 2 && !$("#vnote").hidden && $("#vnote").textContent.includes("v2")`)
		if !p.is(`inkOn === was && was.box.isConnected && !inkOn.save.disabled`) {
			t.Error("the whiteboard was built again")
		}
		p.eval(`[...document.querySelectorAll(".inkv button")].find(b => b.ariaLabel === t("取り消し")).click()`) // undone: the board stays, to go on
		p.eval(`show(); 0`)
		if !p.is(`inkOn === was && was.box.isConnected && !!inkDraft(cur.id)`) {
			t.Error("undone, the page took the whiteboard's place")
		}
		p.eval(`[...document.querySelectorAll(".inkv button")].find(b => b.ariaLabel === t("やり直す")).click()`)
		p.eval(`$("#vnote button").click()`)
		p.waitFor(`$("#body iframe") && $("#vnote").hidden && location.hash.endsWith("/v2")`)
		p.eval(`location.hash = cur.id`)
		p.waitFor(`inkOn?.box.isConnected && !inkOn.save.disabled && !$("#vnote").hidden`)
		// Undone to what is saved, then another whiteboard version: that one, not the old one as a draft
		p.eval(`document.querySelector(".inkv button.clear").click(); 0`)
		p.waitFor(`inkDraft(cur.id)?.same`)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"w.ink": `{"ink":1,"strokes":[{"id":"z","tool":"pen","color":"ink","width":4,"points":[0,0,9,9]}]}`})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 3 && inkOn?.v === 3 && inkOn.p.P.strokes.length === 1 && inkOn.save.disabled && !inkDraft(cur.id)`)
		// Its first line being drawn as the page comes: kept too
		m = pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p.eval(`location.hash = ` + jsString(m.ID))
		p.waitFor(`cur?.id === ` + jsString(m.ID) + ` && inkOn?.id === cur.id && inkOn.save?.disabled`)
		line := func(typ string, d float64) {
			p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at[0].(float64) + d, "y": at[1].(float64), "button": "left", "buttons": 1, "clickCount": 1})
		}
		line("mousePressed", 0)
		line("mouseMoved", 20)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2</p>"})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 2`)
		line("mouseMoved", 40)
		line("mouseReleased", 40)
		p.waitFor(`inkOn.box.isConnected && !inkOn.save.disabled && inkDraft(cur.id)?.strokes.length === 1 && !$("#vnote").hidden`)
		// The app is told as the first line is drawn, not once it ends (it would put the page over it); and as it is let go of
		// with nothing kept. Looking around, or a pinch, tells it nothing
		m = pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p.eval(`window.told = []; window.webkit = { messageHandlers: { artitail: { postMessage: m => told.push(m.draft === cur?.id ? m.base : "other") } } }; location.hash = ` + jsString(m.ID))
		p.waitFor(`cur?.id === ` + jsString(m.ID) + ` && inkOn?.id === cur.id && inkOn.save?.disabled`)
		tells := func(when, want string) {
			t.Helper()
			if got := p.eval(`JSON.stringify(told.splice(0))`); got != want {
				t.Errorf("%s: told %v, not %s", when, got, want)
			}
		}
		p.eval(`told.length = 0`)
		p.eval(`inkOn.p.tool = "hand"; 0`)
		line("mousePressed", 0)
		line("mouseMoved", 20)
		line("mouseReleased", 20)
		tells("moved around", "[]")
		p.eval(`inkOn.p.tool = "pen"; 0`)
		p.do("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5})
		touch := func(typ string, ds ...float64) {
			pts := []map[string]any{}
			for i, d := range ds {
				pts = append(pts, map[string]any{"x": at[0].(float64) + d, "y": at[1], "id": i + 1})
			}
			p.do("Input.dispatchTouchEvent", map[string]any{"type": typ, "touchPoints": pts})
		}
		touch("touchStart", 0, 60) // both at once: the second later than 150 ms, on a slow machine, is a hand let be
		touch("touchMove", 0, 90)
		touch("touchEnd")
		tells("pinched", "[]")
		touch("touchStart", 0)
		touch("touchMove", 30)
		tells("a line in hand", "[1]")
		touch("touchCancel")
		tells("let go", "[null]")
		touch("touchStart", 0)
		touch("touchMove", 30)
		touch("touchMove", 60)
		touch("touchEnd")
		tells("drawn", "[1]")
	})
	t.Run("AddedAnswerLost", func(t *testing.T) {
		s := newSite(t)
		p := b.open(t, s.url)
		p.waitFor(`loaded`)
		p.eval(`ask([{ file: ` + pngFile + `, name: "p.png" }, { file: new File(["b"], "b.txt"), name: "b.txt" }], "two")`)
		s.losing("POST /api/artifacts")
		p.eval(`$("#up-go").click()`)
		p.waitFor(`$("#up-err").textContent && !$("#up-go").disabled`)
		if s.losing("") == 0 {
			t.Fatal("no answer was lost")
		}
		p.eval(`$("#up-go").click()`)
		p.waitFor(`cur?.title === "two" && !$("#up").open`)
		if all, _ := s.Store.List("", "", ""); len(all) != 1 || len(all[0].Files) != 2 {
			t.Errorf("%d artifacts", len(all))
		}
	})

	// A comment sent, its answer lost, sent again: one comment
	t.Run("CommentAnswerLost", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>hi</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && !$("#cmt").hidden`)
		p.eval(`$("#cmt").click()`)
		p.waitFor(`$("#ai").open && $("#ai").dataset.mode === "cm"`)
		p.eval(`$("#cm-q").focus()`)
		p.typeText("a larger title")
		p.eval(`cmPicAdd([` + pngFile + `])`)
		p.waitFor(`cmPics.get(cur.id)?.length === 1`)
		s.losing("POST /api/artifacts/" + m.ID + "/comments")
		p.eval(`$("#cm-go").click()`)
		p.waitFor(`$("#ai-st").textContent === t("送れませんでした") && !$("#cm-go").disabled`)
		if s.losing("") == 0 {
			t.Fatal("the answer wasn't lost")
		}
		p.eval(`$("#cm-go").click()`)
		p.waitFor(`!$("#cm-q").value && document.querySelectorAll("#cm-log .cmt").length === 1`)
		if got, _ := s.Store.Get(m.ID); len(got.Comments) != 1 || got.Comments[0].Images != 1 {
			t.Errorf("comments: %+v", got.Comments)
		}
	})

	// A link made, or a part deleted, its answer lost, then asked for again: one link; and what is gone isn't an error
	t.Run("LinkAndDeletesAnswerLost", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>1</p>"})
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2</p>"})
		c, _ := s.Store.AddComment(m.ID, "", 2, store.Spot{}, "one", "me")
		at := "/api/artifacts/" + m.ID
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur?.version === 2 && aiSt?.owner`)
		twice := func(what, click, failed, done string) {
			t.Helper()
			before := s.losing(what)
			p.eval(click)
			p.waitFor(failed)
			if s.losing("") == before {
				t.Fatalf("%s: no answer was lost", what)
			}
			p.eval(click)
			p.waitFor(done)
		}
		p.eval(`$("#share").click()`)
		p.waitFor(`$("#shm").open`)
		p.eval(`$("#shm-link").click()`)
		p.waitFor(`$("#sh").open && !$("#sh-make").disabled`)
		twice("POST "+at+"/shares", `$("#sh-make").click()`, `$("#sh-err").textContent && !$("#sh-make").disabled`, `!$("#sh-err").textContent && !$("#sh-make").disabled`)
		links := s.Shares.List(m.ID)
		if len(links) != 1 {
			t.Fatalf("%d links", len(links))
		}
		p.eval(`$("#sh-make").click()`) // answered: another now is another
		p.waitFor(`document.querySelectorAll("#sh-list li").length === 2`)
		s.losing("POST " + at + "/shares")
		p.eval(`$("#sh-make").click()`)
		p.waitFor(`$("#sh-err").textContent && !$("#sh-make").disabled && document.querySelectorAll("#sh-list li").length === 3`)
		s.losing("")
		once := func(answer string) string { // the next request about links is answered so, not by the server
			return `window.asked = fetch; window.fetch = (u, o) => /shares/.test(u) ? (window.fetch = asked, ` + answer + `) : asked(u, o); `
		}
		p.eval(once(`Promise.resolve(new Response("not ready", { status: 409 }))`) + `$("#sh-err").textContent = ""; $("#sh-make").click()`) // refused: tells nothing of the one before
		p.waitFor(`$("#sh-err").textContent.includes("not ready") && !$("#sh-make").disabled`)
		p.eval(`$("#sh").close(); $("#share").click(); ` + once(`Promise.reject(new Error("offline"))`) + `$("#shm-link").click()`) // opened again, its list not read
		p.waitFor(`$("#sh").open && $("#sh-err").textContent`)
		p.eval(`$("#sh-make").disabled = false; $("#sh-make").click()`)
		p.waitFor(`!$("#sh-err").textContent && document.querySelectorAll("#sh-list li").length === 3`)
		s.losing("POST " + at + "/shares")
		p.eval(`$("#sh-make").click()`)
		p.waitFor(`$("#sh-err").textContent && !$("#sh-make").disabled && document.querySelectorAll("#sh-list li").length === 4`)
		s.losing("")
		p.eval(`$("#sh").close(); $("#share").click(); $("#shm-link").click()`) // opened again, with what was made in its list: another
		p.waitFor(`$("#sh").open && document.querySelectorAll("#sh-list li").length === 4`)
		p.eval(`$("#sh-make").click()`)
		p.waitFor(`document.querySelectorAll("#sh-list li").length === 5`)
		p.eval(`window.revoke = [...document.querySelectorAll("#sh-list button")].at(-1)`) // its row, kept: a list read meanwhile has none
		twice("DELETE /api/shares/"+links[0].Token, `revoke.click()`, `$("#sh-err").textContent`, `!$("#sh-err").textContent && document.querySelectorAll("#sh-list li").length === 4`)
		p.eval(`$("#sh").close()`)

		p.eval(`$("#cmt").click()`)
		p.waitFor(`document.querySelectorAll("#cm-log .cmt").length === 1`)
		gone := `cmAct({ id: "` + c.Comments[0].ID + `" }, "DELETE")`
		twice("DELETE "+at+"/comments/"+c.Comments[0].ID, gone, `$("#ai-st").textContent && !cmBusy.size`, `!$("#ai-st").textContent && !cmBusy.size && !cur.comments?.length`)
		p.eval(`$("#ai").close()`)

		rm := `$("#rm-go").click()`
		p.eval(`$("#del").click()`)
		twice("DELETE "+at+"/versions/2", rm, `$("#rm-err").textContent && !$("#rm-go").disabled`, `!$("#rm").open && cur?.version === 1`)
		p.eval(`$("#del").click()`)
		twice("DELETE "+at, rm, `$("#rm-err").textContent && !$("#rm-go").disabled`, `!$("#rm").open && !all.length`)

		p.eval(`$("#gear").click()`)
		p.eval(`$("#trash").open = true; trashRead()`)
		p.waitFor(`document.querySelectorAll("#trash-list button.danger").length === 1`)
		tr, _ := s.Store.Trash()
		p.eval(`window.drop = document.querySelector("#trash-list button.danger")`)
		twice("DELETE /api/trash/"+tr[0].Key, `window.over = false; drop.onclick().then(() => { over = true })`, `over && $("#trash-err").textContent`, `over && !$("#trash-err").textContent && !document.querySelectorAll("#trash-list li").length`)
	})

	// A dialog closed and opened again before the browser says it closed (a frame later): it holds what it was opened
	// for, and its button works
	t.Run("OpenedAgainAtOnce", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>1</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && aiSt?.owner`)
		for d, c := range map[string][2]string{
			"#rm":  {`$("#del").click()`, `rmTarget?.id === cur.id`},
			"#ed":  {`$("#edit").click()`, `edId === cur.id`},
			"#shm": {`$("#share").click()`, `!job.ctl.signal.aborted`},
			"#up":  {`ask([{ file: new File(["x"], "a.txt"), name: "a.txt" }])`, `upFiles.length === 1`},
			"#lb":  {`viewPhotos(0, [new Image()])`, `$("#lb-s").children.length === 1`},
		} {
			if p.eval(c[0]+`; $("`+d+`").open`) != true {
				t.Errorf("%s not open", d)
			}
			if p.eval(`(async () => { const d = $("`+d+`"); d.close(); `+c[0]+`; await new Promise(r => d.addEventListener("close", () => setTimeout(r, 30), { once: true })); return d.open && !!(`+c[1]+`); })()`) != true {
				t.Errorf("%s, opened again at once, lost what it is for", d)
			}
			p.eval(`$("` + d + `").close(); new Promise(r => setTimeout(r, 50))`)
		}
	})

	// What failed is said as it was: no answer, refused (the server's words) or not told; a proxy's page, or the
	// browser's own words, aren't shown
	t.Run("WhyItFailed", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		m2 := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "x"})
		w := pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady + ` && aiSt?.owner`)
		// answer: how the requests whose method and path match re are answered, till heal
		p.eval(`{ const real = fetch; window.fake = null; window.fetch = (u, o) => fake && fake[0].test((o?.method || "GET") + " " + u) ? fake[1]() : real(u, o); }`)
		answer := func(re, js string) { t.Helper(); p.eval(`fake = [` + re + `, async () => { ` + js + ` }]; 0`) }
		heal := func() { t.Helper(); p.eval(`fake = null`) }
		has := func(sel, want string) { // sel's text has it, in the page's language
			t.Helper()
			p.waitFor(`$("` + sel + `").textContent.includes(` + want + `)`)
		}
		alerted := func(want, not string) {
			t.Helper()
			all := p.said()
			if s := all[len(all)-1]; !strings.Contains(s, p.eval(want).(string)) || not != "" && strings.Contains(s, p.eval(not).(string)) {
				t.Errorf("said %q", s)
			}
		}
		const none, full, kept = `throw new TypeError("Failed to fetch")`, `Storage.prototype`, `t("下書きは残っています")`

		addNote(p, "two")
		answer(`/^POST .*artifacts$/`, none)
		p.eval(`bdSave()`)
		p.waitFor(`!bd.busy`)
		alerted(kept, `"Failed"`)
		alerted(`t("接続できません")`, "")
		answer(`/^POST .*artifacts$/`, `return new Response("<html>nginx</html>", { status: 502 })`)
		p.eval(`bdSave()`)
		p.waitFor(`!bd.busy`)
		alerted(`"502"`, `"nginx"`)
		answer(`/^POST .*artifacts$/`, none)
		p.eval(`{ const set = ` + full + `.setItem; ` + full + `.setItem = () => { throw new Error("full"); }; bdEdit(b => { b.nodes[0].text = "three"; }); bdSave().then(() => { ` + full + `.setItem = set; window.unkept = true; }); }`)
		p.waitFor(`window.unkept && !bd.busy`)
		alerted(`t("接続できません")`, kept) // this browser doesn't keep it: not promised
		p.eval(`bdRetryStorage()`)

		// A board not read, opened: said, its draft too, and asked for again by hand
		p.eval(`location.hash = "` + m2.ID + `"`)
		p.waitFor(`cur?.id === "` + m2.ID + `" && !document.querySelector(".board")`)
		answer(`/\.canvas/`, none)
		p.eval(`location.hash = "` + m.ID + `"`)
		has("#body .empty", kept)
		heal()
		p.eval(`document.querySelector("#body .empty button").click()`)
		p.waitFor(boardReady + ` && bd.draft`)

		// Its save answered OK, cut off as it was read: not heard, kept to be sent again as it was
		p.eval(`{ const cutOff = () => new Response(new ReadableStream({ start(c) { c.error(new TypeError("cut")); } })); fake = [/^POST .*artifacts$/, async () => cutOff()]; } bdSave()`)
		p.waitFor(`!bd.busy`)
		alerted(kept, `"cut"`)
		alerted(`t("接続できません")`, "")
		heal()

		// A whiteboard, the same; and its save not heard
		p.eval(`localStorage.setItem("artitail.ink.` + w.ID + `", JSON.stringify({ base: 1, entry: "w.ink", text: '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,9,9]}]}' })); 0`)
		answer(`/\.ink/`, `return new Response("gone away", { status: 503 })`)
		p.eval(`location.hash = "` + w.ID + `"`)
		has("#body .empty", kept)
		has("#body .empty", `"gone away"`)
		answer(`/^POST .*artifacts$/`, none)
		p.eval(`document.querySelector("#body .empty button").click()`)
		p.waitFor(`inkOn?.save && !inkOn.save.disabled`)
		p.eval(`inkOn.save.click()`)
		p.waitFor(`!inkOn.busy && localStorage.getItem(inkRecKey(cur.id))`)
		alerted(kept, `"Failed"`)
		answer(`/^POST .*artifacts$/`, `return new Response(new ReadableStream({ start(c) { c.error(new TypeError("cut")); } }))`)
		p.eval(`inkOn.save.click()`)
		p.waitFor(`!inkOn.busy && localStorage.getItem(inkRecKey(cur.id))`)
		alerted(`t("接続できません")`, `"cut"`)
		heal()
		p.eval(`location.hash = "` + m.ID + `"`)
		p.waitFor(boardReady + ` && cur.id === "` + m.ID + `"`)

		// The banner: the list's words, not Tailscale; no answer, that; the artifact open, itself, till it is read or left
		answer(`/^GET .*artifacts\?/`, `return new Response("disk trouble", { status: 500 })`)
		p.eval(`load()`)
		has("#offline", `"disk trouble"`)
		if p.is(`$("#offline").textContent.includes("Tailscale")`) {
			t.Error("a list refused, blamed on Tailscale")
		}
		answer(`/^GET .*artifacts\?/`, none)
		p.eval(`load()`)
		has("#offline", `"Tailscale"`)
		answer(`/^GET .*artifacts\/`+m.ID+`$/`, `return new Response("meta trouble", { status: 500 })`)
		p.eval(`load()`)
		has("#offline", `t("この成果物を読み込めませんでした：") + "meta trouble"`)
		p.eval(`location.hash = "` + m2.ID + `"`)
		p.waitFor(`$("#offline").hidden && cur?.id === "` + m2.ID + `"`)
		p.eval(`location.hash = "` + m.ID + `"`)
		has("#offline", `"meta trouble"`)
		p.eval(`location.hash = ""`)
		p.waitFor(`$("#offline").hidden`)
		p.eval(`location.hash = "` + m.ID + `"`)
		has("#offline", `"meta trouble"`)
		heal()
		p.eval(`fetchOne("` + m.ID + `")`)
		p.waitFor(`$("#offline").hidden && cur?.id === "` + m.ID + `"`)

		// On a phone it is over the comments' sheet, not under it
		p.do("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 800, "deviceScaleFactor": 1, "mobile": true})
		p.eval(`$("#cmt").click(); offline("one", "x")`)
		p.waitFor(`(() => { const r = $("#offline").getBoundingClientRect(), a = $("#ai").getBoundingClientRect(); return $("#ai").open && r.bottom <= a.top && r.top >= $("#vh").getBoundingClientRect().bottom && $("#offline").contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); })()`)
		// With a tall header on a low screen, and in full screen (no header, a ✕): nothing of theirs or the sheet's under it
		clear := `(() => { const hit = s => { const e = document.querySelector(s), r = e.getBoundingClientRect(); return e.contains(document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)); }, vhb = parseFloat(document.documentElement.style.getPropertyValue("--vhb")); return `
		p.do("Emulation.setDeviceMetricsOverride", map[string]any{"width": 375, "height": 553, "deviceScaleFactor": 1, "mobile": true})
		p.eval(`$("#vh").style.minHeight = "200px"`)
		p.waitFor(clear + `vhb >= 200 && hit("#ai-min") && hit("#ai-x") && hit("#offline") && $("#ai").getBoundingClientRect().height > 200; })()`)
		p.eval(`$("#vh").style.minHeight = ""; full(true)`)
		p.waitFor(clear + `vhb === 0 && hit("#unfull") && hit("#ai-min") && hit("#offline"); })()`)
		p.eval(`full(false)`)
		p.do("Emulation.clearDeviceMetricsOverride", nil)
		p.eval(`$("#ai").close(); offline("one")`)

		// The settings, with the owner not told: not "the owner only"; told later, the links' state is read by itself
		p.eval(`aiSt = false`)
		answer(`/\/api\/ask$/`, `return new Response("try again", { status: 503 })`)
		p.eval(`$("#gear").click()`)
		has("#set-ask-st", `"try again"`)
		has("#set-share-st", `"try again"`)
		heal()
		p.eval(`aiStatus()`)
		has("#set-share-st", `"`+shareBase+`"`)
		// Known already, one that fails later changes nothing
		answer(`/\/api\/ask$/`, none)
		if p.eval(`aiStatus().then(() => !!aiSt.owner)`) != true {
			t.Error("the owner forgotten")
		}
		// A link's error in its own line, there after the list is read again; not in the backup's
		answer(`/^POST .*\/api\/share$/`, `return new Response("no funnel", { status: 409 })`)
		p.eval(`$("#set-share").dispatchEvent(new Event("change"))`)
		has("#set-share-msg", `"no funnel"`)
		if p.eval(`refreshShares().then(() => $("#set-share-msg").textContent + "|" + $("#set-msg").textContent)`).(string) != p.eval(`t("切り替えられませんでした：") + "no funnel|"`) {
			t.Error("the link's error gone, or in the backup's line")
		}
		// Its row's own: in that line too. In the share dialog, there still when the list can't be read either
		p.eval(`{ window.row = shareRow({ token: "x", version: 1, id: cur.id, url: "u" }, true); window.confirm = () => true; }`)
		revoke := `[...row.querySelectorAll("button")].at(-1).click()`
		answer(`/\/api\/shares/`, none)
		p.eval(revoke)
		has("#set-share-msg", `t("取り消せませんでした：")`)
		has("#set-share-st", `t("公開リンクの状態を読めませんでした：")`)
		p.eval(`$("#set").close(); shareFor = { id: cur.id, v: 1, title: "t", files: [] }; $("#sh-err").textContent = ""; $("#sh").showModal(); window.row = shareRow({ token: "x", version: 1, id: cur.id, url: "u" }); ` + revoke)
		has("#sh-err", `t("取り消せませんでした：")`)
		if s := p.eval(`refreshShares().then(() => $("#sh-err").textContent)`).(string); !strings.Contains(s, p.eval(`t("取り消せませんでした：")`).(string)) {
			t.Errorf("a link not revoked, said as %q", s)
		}
		p.eval(`$("#sh").close(); $("#gear").click()`)
		// The files to share, not reached
		answer(`/^HEAD /`, none)
		p.eval(`prepareSend(job = { id: cur.id, v: 1, files: ["a"], ctl: new AbortController() })`)
		has("#shm-err", `t("接続できません")`)
		// Answers cut off: not heard, and what was pressed can be again
		cutOff := `return new Response(new ReadableStream({ start(c) { c.error(new TypeError("cut")); } }))`
		answer(`/^PATCH /`, cutOff)
		p.eval(`$("#set").close(); $("#edit").click(); $("#ed-title").value += "x"; save()`)
		p.waitFor(`$("#ed-err").textContent && !$("#ed-go").disabled`)
		p.eval(`$("#ed").close(); $("#gear").click()`)
		answer(`/api\/import/`, cutOff)
		p.eval(`{ const d = new DataTransfer(); d.items.add(new File(["x"], "a.zip")); $("#imp").files = d.files; $("#imp").dispatchEvent(new Event("change")); }`)
		const half = `t("返事が途中で切れました。表示を更新したので、届いたか確かめてください")` // a write done, most likely
		has("#set-msg", half)
		p.waitFor(`!importing`)
		answer(`/^POST .*api\/(colors|ask)$/`, cutOff)
		p.eval(`document.querySelector("#set-colors .kreset").onclick()`)
		has("#set-colors-st", half)
		p.eval(`colorRows(true)`) // the settings' own read, come late
		has("#set-colors-st", half)
		p.eval(`$("#set-ask").dispatchEvent(new Event("change"))`)
		has("#set-ask-st", half)
		answer(`/\/done$/`, cutOff)
		p.eval(`setDoneOf(cur)`)
		alerted(half, "")
		// The nodes' state not told: said, and a key's end said before stays; not the owner's: nothing
		answer(`/isolation/`, `return new Response("try later", { status: 503 })`)
		p.eval(`isoStatus()`)
		has("#set-warn", `"try later"`)
		p.eval(`isoWarned = true; $("#set-warn").textContent = "key"; isoStatus()`)
		has("#iso-err", `"try later"`)
		if p.eval(`$("#set-warn").textContent`) != "key" {
			t.Error("the key's end written over")
		}
		answer(`/isolation/`, `return new Response("no", { status: 403 })`)
		p.eval(`isoStatus()`)
		p.waitFor(`!$("#set-warn").textContent && !$("#iso-err").textContent`)
		// What came of a backup while the settings were closed is there as they are opened, once
		p.eval(`$("#set").close(); impSay("2 failed"); $("#gear").click()`)
		has("#set-msg", `"2 failed"`)
		p.eval(`$("#set").close(); $("#gear").click()`)
		p.waitFor(`!$("#set-msg").textContent`)
		p.eval(`$("#set").close()`)

		// The delivery not told: said with a comment open, not with none
		answer(`/delivery/`, none)
		p.eval(`cur.comments = []; cmReadDelivery()`)
		p.waitFor(`cmDeliveryError && $("#cm-delivery").hidden`)
		p.eval(`cur.comments = [{ id: "c", created: "" }]; renderCmDelivery()`)
		p.waitFor(`!$("#cm-delivery").hidden && $("#cm-delivery").textContent`)
		p.eval(`cur.comments = []; renderCmDelivery()`)

		// An answer that isn't the server's, and one cut off
		for body, want := range map[string]string{`"{\"t\":\"a\"}\n<html>\n"`: "答えを読めませんでした", `new ReadableStream({ start(c) { c.error(new TypeError("cut")); } })`: "途中で切れました"} {
			answer(`/\/ask$/`, `return new Response(`+body+`)`)
			p.eval(`$("#ai-log").replaceChildren(); aiFor = cur.id + "/1"; $("#ai-q").value = "q"; aiAsk()`)
			has("#ai-log", `t("`+want+`")`)
		}
		heal()
		// A folder that can't be read, dropped
		p.eval(`dispatchEvent(Object.assign(new Event("drop"), { dataTransfer: { types: ["Files"], files: [], items: [{ kind: "file", webkitGetAsEntry: () => ({ isDirectory: true, name: "d", createReader: () => ({ readEntries: (ok, no) => no(new Error("x")) }) }) }] } })); new Promise(r => setTimeout(r, 50))`)
		alerted(`t("ドロップしたものを読み込めませんでした")`, "")
	})

	// Tags edited as an agent added one meanwhile: it stays
	t.Run("TagsEditedMeanwhile", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page", "tags": "a,b"}, map[string]string{"index.html": "<p>1</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur`)
		p.eval(`$("#edit").click()`)
		p.waitFor(`$("#ed").open`)
		tags := []string{"a", "b", "bot"}
		s.Store.Edit(m.ID, store.Device{}, nil, nil, &tags, nil, nil)
		p.eval(`edTags.set(["b", "c"]); $("#ed-go").click()`)
		p.waitFor(`!$("#ed").open`)
		if got, _ := s.Store.Get(m.ID); strings.Join(got.Tags, ",") != "b,bot,c" {
			t.Errorf("tags %q", got.Tags)
		}
	})

	// What is typed in a dialog and not sent is there again, the page closed (or dropped by iOS) and opened: the paste's
	// text, the title and tags of the same files, what is edited, a link's note. Added, saved or thrown away, it isn't
	t.Run("TypedAndThePageGone", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page", "tags": "a,b", "description": "old"}, map[string]string{"index.html": "<p>1</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		again := func() {
			p.t.Helper()
			p.eval(`window.before = true; void setTimeout(() => location.reload())`)
			p.waitFor(`!window.before && typeof loaded !== "undefined" && loaded && cur && aiSt`)
		}
		typed := func(at, text string) {
			p.t.Helper()
			p.eval(`$("` + at + `").focus(); $("` + at + `").select()`)
			p.typeText(text)
		}
		kept := func(want string) { // of the paste's, as the browser has it (written a moment after it is typed)
			p.t.Helper()
			var got any
			for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
				if got = p.eval(`picDB("readonly", s => s.get("paste")).then(k => k?.join("|") || "")`); got == want {
					return
				}
			}
			p.t.Fatalf("kept %q, not %q", got, want)
		}
		p.waitFor(`cur && aiSt`)

		p.eval(`$("#addm-paste").click()`)
		typed("#pa-text", "# notes\n\nwords")
		p.eval(`$("#pa-kind").value = "html"; $("#pa-kind").dispatchEvent(new Event("change"))`)
		kept("# notes\n\nwords|html")
		again()
		p.eval(`$("#addm-paste").click()`)
		p.waitFor(`$("#pa-text").value === "# notes\n\nwords" && $("#pa-kind").value === "html"`)
		p.eval(`$("#pa-kind").value = "md"; $("#pa-kind").dispatchEvent(new Event("change"))`)
		kept("# notes\n\nwords|md")
		p.eval(`$("#pa-go").click()`)
		p.waitFor(`$("#up").open && $("#up-title").value === "notes"`)
		typed("#up-title", "mine")
		typed("#up-tags", "x,")
		typed("#up-tags", "half")
		if got := p.eval(`$("#up-tags").value`); got != "half" {
			t.Errorf("a tag still being typed was taken: %q left", got)
		}
		again()
		p.eval(`ask([{ file: new File(["other"], "note.md"), name: "note.md" }], "notes")`)
		if got := p.eval(`$("#up-title").value`); got != "notes" {
			t.Errorf("another file got the title typed for the first: %q", got)
		}
		p.eval(`$("#up-no").click()`)
		p.waitFor(`!$("#up").open && !upFiles.length`)
		// Left before what is kept is read, or its kind picked: neither takes it away
		p.eval(`$("#addm-paste").click(); $("#pa-no").click()`)
		p.waitFor(`!$("#pa").open`)
		kept("# notes\n\nwords|md")
		p.eval(`$("#addm-paste").click(); $("#pa-kind").value = "svg"; $("#pa-kind").dispatchEvent(new Event("change"))`)
		p.waitFor(`$("#pa-text").value`)
		kept("# notes\n\nwords|md")
		p.eval(`$("#pa").close()`)
		p.eval(`$("#addm-paste").click()`)
		p.waitFor(`$("#pa-text").value`)
		p.eval(`$("#pa-go").click()`)
		p.waitFor(`$("#up").open && $("#up-title").value === "mine"`)
		typed("#up-tags", "X") // one there already, in another case: not twice
		if got := p.eval(`JSON.parse(drafted("up", ""))[2].join()`); got != "x,half" {
			t.Errorf("tags kept: %q", got)
		}
		p.eval(`$("#up-go").click()`)
		p.waitFor(`!$("#up").open && cur?.title === "mine" && cur.tags.join() === "x,half"`)
		kept("")
		p.waitFor(`!drafted("up", "")`)
		p.eval(`$("#addm-paste").click()`)
		typed("#pa-text", "no")
		kept("no|")
		p.eval(`$("#pa-no").click()`)
		p.waitFor(`!$("#pa").open`)
		kept("")

		p.eval(`location.hash = ` + jsString(m.ID))
		p.waitFor(`cur?.id === ` + jsString(m.ID))
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "mine")
		p.eval(`[...document.querySelectorAll("#ed .tagbox button")].find(b => b.textContent.includes("#a")).click()`) // taken off
		typed("#ed-tags", "half")
		if !p.is(`$("#ed-tags").value === "half" && $("#ed-again").hidden`) {
			t.Error("the tag still being typed was taken, or said to be back")
		}
		tags, desc := []string{"a", "b", "bot"}, "new"
		s.Store.Edit(m.ID, store.Device{}, nil, &desc, &tags, nil, nil)
		again()
		p.eval(`$("#edit").click()`)
		if !p.is(`$("#ed-title").value === "mine" && $("#ed-desc").value === "new" && !$("#ed-again").hidden && $("#ed-again").textContent === t("書きかけの内容を戻しました。その間に、ほかで変更されています")`) {
			t.Errorf("not back as it was typed: %v", p.eval(`JSON.stringify([edRead(edTags.peek()), $("#ed-again").textContent])`))
		}
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open`)
		if got, _ := s.Store.Get(m.ID); strings.Join(got.Tags, ",") != "b,bot,half" || got.Title != "mine" || got.Description != "new" {
			t.Errorf("saved: %q %q %q", got.Title, got.Description, got.Tags)
		}
		p.waitFor(`!drafted(cur.id, "#ed") && cur.title === "mine"`)
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "no")
		p.eval(`$("#ed-no").click()`)
		p.waitFor(`!$("#ed").open`)
		p.waitFor(`!drafted(cur.id, "#ed")`)

		// Put back, then typed as it was before an agent changed it: sent all the same
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "other")
		theirs := "theirs"
		s.Store.Edit(m.ID, store.Device{}, &theirs, nil, nil, nil, nil)
		again()
		p.eval(`$("#edit").click()`)
		p.waitFor(`$("#ed-title").value === "other"`)
		typed("#ed-title", "mine")
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open && cur.title === "mine"`)
		if got, _ := s.Store.Get(m.ID); got.Title != "mine" {
			t.Errorf("an edit back to what it was wasn't saved: %q", got.Title)
		}
		// A slow answer for one closed: another's dialog, open by now, isn't its
		o := pub(t, s.curl, map[string]string{"title": "another"}, map[string]string{"index.html": "x"})
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "slow")
		hold := `(() => { const real = window.fetch; window.fetch = (u, o) => o?.method === "PATCH" ? new Promise(ok => { window.answer = async no => { window.fetch = real; ok(no ? new Response("no", { status: 500 }) : await real(u, o)); }; }) : real(u, o); })();`
		p.eval(hold + `$("#ed-go").click(); $("#ed-no").click(); location.hash = ` + jsString(o.ID))
		p.waitFor(`!$("#ed").open && cur?.id === ` + jsString(o.ID))
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "words")
		p.eval(`answer()`)
		p.waitFor(`all.find(x => x.id === ` + jsString(m.ID) + `)?.title === "slow"`)
		time.Sleep(100 * time.Millisecond)
		if !p.is(`$("#ed").open && $("#ed-title").value === "words" && !!drafted(cur.id, "#ed") && !$("#ed-go").disabled`) {
			t.Error("another's answer closed the dialog, or took what was typed in it")
		}
		p.eval(hold + `$("#ed-go").click(); $("#ed-no").click(); location.hash = ` + jsString(m.ID))
		p.waitFor(`!$("#ed").open && cur?.id === ` + jsString(m.ID))
		p.eval(`$("#edit").click(); answer(true)`)
		time.Sleep(100 * time.Millisecond)
		if got := p.eval(`$("#ed-err").textContent`); got != "" {
			t.Errorf("another's failure told in the dialog: %q", got)
		}
		p.eval(`$("#ed-no").click(); location.hash = ` + jsString(o.ID))
		p.waitFor(`!$("#ed").open && cur?.id === ` + jsString(o.ID))
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "words")
		// Written on while it was being saved: there still, to be saved
		p.eval(hold + `$("#ed-go").click()`)
		typed("#ed-title", "words on")
		p.eval(`answer()`)
		p.waitFor(`!$("#ed-go").disabled || !$("#ed").open`)
		if !p.is(`$("#ed").open && $("#ed-title").value === "words on"`) {
			t.Error("what was written while it was being saved is gone")
		}
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open && cur.title === "words on" && !drafted(cur.id, "#ed")`)
		p.eval(`location.hash = ` + jsString(m.ID))
		p.waitFor(`cur?.id === ` + jsString(m.ID))

		link := func() {
			p.t.Helper()
			p.eval(`$("#share").click(); $("#shm-link").click()`)
			p.waitFor(`$("#sh").open && !$("#sh-make").disabled`)
		}
		link()
		typed("#sh-note", "for them")
		again()
		link()
		if got := p.eval(`$("#sh-note").value`); got != "for them" {
			t.Errorf("a link's note: %q", got)
		}
		p.eval(`$("#sh-make").click()`)
		p.waitFor(`$("#sh-list li")?.textContent.includes("for them") && !$("#sh-note").value && !drafted(cur.id, "#sh-note")`)
	})

	// Written on while an edit is saved, then saved again: what is on the screen is what the server has. A dialog left with
	// nothing done in it, or before what is kept is read, takes nothing away
	t.Run("WrittenOnWhileSaved", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page", "tags": "a"}, map[string]string{"index.html": "<p>1</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && aiSt`)
		typed := func(at, text string) {
			p.t.Helper()
			p.eval(`$("` + at + `").focus(); $("` + at + `").select()`)
			p.typeText(text)
		}
		kept := `picDB("readonly", s => s.get("paste")).then(k => k?.join("|") || "")`
		hold := `(() => { const real = window.fetch; window.fetch = (u, o) => o?.method === "PATCH" ? new Promise(ok => { window.answer = async () => { window.fetch = real; ok(await real(u, o)); }; }) : real(u, o); })();`
		again := func() {
			p.t.Helper()
			p.eval(`answer()`)
			p.waitFor(`!$("#ed-go").disabled`)
			p.eval(`$("#ed-go").click()`)
			p.waitFor(`!$("#ed").open`)
		}
		p.eval(`$("#edit").click()`)
		typed("#ed-title", "wrong")
		p.eval(hold + `$("#ed-go").click()`)
		typed("#ed-title", "page") // as it was before it
		again()
		if got, _ := s.Store.Get(m.ID); got.Title != "page" {
			t.Errorf("typed back while it was saved: %q", got.Title)
		}
		p.waitFor(`cur.title === "page"`)
		p.eval(`$("#edit").click()`)
		typed("#ed-tags", "x,")
		p.eval(hold + `$("#ed-go").click(); [...document.querySelectorAll("#ed .tagbox button")].find(b => b.textContent.includes("#x")).click()`)
		typed("#ed-tags", "y,")
		again()
		if got, _ := s.Store.Get(m.ID); strings.Join(got.Tags, ",") != "a,y" {
			t.Errorf("a tag taken off again while it was saved: %q", got.Tags)
		}
		p.eval(`$("#edit").click(); localStorage.setItem("artitail.text." + cur.id + "#ed", '{"title":["page","theirs"]}'); $("#ed-no").click()`)
		p.waitFor(`!$("#ed").open`)
		if p.eval(`drafted(cur.id, "#ed")`) == "" {
			t.Error("another tab's edit is gone")
		}

		// What is being added isn't changed while it goes: refused, it can be again
		p.eval(`window.XHR = XMLHttpRequest; window.XMLHttpRequest = class { upload = {}; open() {} setRequestHeader() {} send() { window.sent = this; } abort() {} }`)
		p.eval(`ask([{ file: new File(["x"], "a.md"), name: "a.md" }], "one"); $("#up-title").focus(); $("#up-go").click()`)
		p.typeText("two")
		if got := p.eval(`$("#up-title").value + " " + $("#up-meta").inert`); got != "one true" {
			t.Errorf("changed while it is sent: %q", got)
		}
		p.eval(`sent.status = 400; sent.responseText = "no"; sent.onload(); $("#up-title").focus()`)
		p.typeText("two")
		if got := p.eval(`$("#up-title").value`); got != "onetwo" {
			t.Errorf("not changed after it was refused: %q", got)
		}
		p.eval(`window.XMLHttpRequest = XHR; $("#up").close()`)
		p.waitFor(`!upFiles.length`)

		p.eval(`$("#edit").click(); $("#ed").close(); $("#edit").click(); $("#ed").close()`) // its two close events come after both: the second finds it done with
		p.waitFor(`!edId`)

		p.eval(`picDB("readwrite", s => s.put(["T", ""], "paste"))`)
		p.eval(`$("#addm-paste").click(); $("#pa-kind").value = "svg"; $("#pa-kind").dispatchEvent(new Event("change")); $("#pa-no").click()`)
		if got := p.eval(kept); got != "T|" {
			t.Errorf("a kind picked, and left: %q kept", got)
		}
		p.eval(`$("#addm-paste").click(); $("#pa-no").click(); $("#addm-paste").click()`)
		p.waitFor(`$("#pa-text").value`)
		p.eval(kept) // after both reads
		if got := p.eval(`$("#pa-text").value`); got != "T" {
			t.Errorf("left and opened again at once: %q", got)
		}
	})

	// ソース and back: the board as it was (undo, selection, where it was looked at); the whiteboard's too. Another tab
	// wrote the draft meanwhile: told as it comes back
	t.Run("SourceKeepsTheEditor", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		addNote(p, "two")
		p.eval(`bdSelect("n1"); bdZoom(10, 10, 1.25); window.was = [bd.box, bd.past.length, bd.view.k]`)
		p.eval(`$("#src").click()`)
		p.waitFor(`$("#body iframe")?.src.includes("?source")`)
		p.eval(`$("#src").click()`)
		p.waitFor(`bd.box.isConnected`)
		if !p.is(`bd.box === was[0] && bd.past.length === was[1] && bd.past.length > 0 && bd.view.k === was[2] && bd.sel === "n1" && $("#full").href.includes("?render")`) {
			t.Errorf("built anew: %v", p.eval(`JSON.stringify([bd.box === was[0], bd.past.length, was[1], bd.view.k, was[2], bd.sel])`))
		}
		q := b.open(t, s.url+"/#"+m.ID)
		q.waitFor(boardReady)
		q.eval(`$("#src").click()`)
		q.waitFor(`$("#body iframe")`)
		p.eval(`bdSelect(null)`)
		addNote(p, "three")
		q.eval(`$("#src").click()`)
		q.waitFor(`bd.box.isConnected && document.querySelector(".board .bar").textContent.includes(t("別のタブでこの下書きが変わりました。このタブでは編集できません。"))`)
		// Its source left for the list: the board parked is no more, and another tab's draft is the one opened again
		m2 := pub(t, s.curl, map[string]string{"title": "board 2"}, map[string]string{"board.canvas": board})
		q.eval(`location.hash = ` + jsString(m2.ID))
		q.waitFor(boardReady + ` && bd.art === ` + jsString(m2.ID))
		q.eval(`$("#src").click()`)
		q.waitFor(`$("#body iframe")`)
		q.eval(`location.hash = ""`)
		q.waitFor(`!cur`)
		p.eval(`location.hash = ` + jsString(m2.ID))
		p.waitFor(boardReady + ` && bd.art === ` + jsString(m2.ID))
		addNote(p, "four")
		q.eval(`location.hash = ` + jsString(m2.ID))
		q.waitFor(`$("#body iframe")`) // its source still asked for
		q.eval(`$("#src").click()`)
		q.waitFor(boardReady + ` && bd.art === ` + jsString(m2.ID))
		if !q.is(`bd.data.nodes.some(n => n.text === "four") && !document.querySelector(".board .bar").textContent.includes(t("別のタブでこの下書きが変わりました。このタブでは編集できません。"))`) {
			t.Error("a board whose source was left was taken as another tab's: read-only")
		}

		w := pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"whiteboard.ink": `{"ink":1,"strokes":[]}`})
		p.eval(`location.hash = ` + jsString(w.ID))
		p.waitFor(`inkOn?.id === ` + jsString(w.ID) + ` && inkOn.box.isConnected && inkOn.save`)
		p.eval(`inkOn.p.P.tool = "eraser"; window.was = [inkOn.box, inkOn.p.P]`)
		p.eval(`$("#src").click()`)
		p.waitFor(`$("#body iframe")?.src.includes("?source")`)
		p.eval(`$("#src").click()`)
		p.waitFor(`inkOn.box.isConnected`)
		if !p.is(`inkOn.box === was[0] && inkOn.p.P === was[1] && inkOn.p.P.tool === "eraser"`) {
			t.Error("the whiteboard was built anew")
		}
	})

	// A new version doesn't take away a page being written in or read (the focus in it), and says so beside it; the button
	// keeps the keyboard's focus as the page is refreshed, and opens it
	t.Run("PageInUseStays", func(t *testing.T) {
		s := newSite(t)
		page := map[string]string{"index.html": `<input id="i"><div id="w"></div><script>const r = w.attachShadow({mode:"open"}); r.innerHTML = "<input id=s>"; addEventListener("message", e => { if (e.data === "s") r.querySelector("input").focus(); if (e.data === "i") i.focus(); })</script>`}
		m := pub(t, s.curl, map[string]string{"title": "page"}, page)
		p := b.open(t, s.url+"/#"+m.ID)
		say := func(what string) { // the focus put in the page
			p.eval(`$("#body iframe").focus(); $("#body iframe").contentWindow.postMessage(` + jsString(what) + `, "*")`)
			p.waitFor(`document.activeElement === $("#body iframe")`)
		}
		next := func(v int) {
			pub(t, s.curl, map[string]string{"id": m.ID}, page)
			p.eval(`fetchOne(cur.id)`)
			p.waitFor(fmt.Sprintf(`cur?.version === %d`, v))
		}
		p.waitFor(`shown === cur?.id + "/1"`)
		time.Sleep(300 * time.Millisecond) // the page's script
		next(2)
		p.waitFor(`shown === cur.id + "/2" && $("#vnote").hidden`) // not in use: the new one, as ever
		time.Sleep(300 * time.Millisecond)
		say("i")
		p.do("Input.dispatchKeyEvent", map[string]any{"type": "char", "text": "x"})
		p.waitFor(`$("#body iframe").held`)
		p.eval(`window.f = $("#body iframe"); $("#q").focus()`) // the focus gone from it
		next(3)
		p.waitFor(`!$("#vnote").hidden && $("#vnote button")`)
		if !p.is(`$("#body iframe") === f && shown === cur.id + "/2"`) {
			t.Fatal("the page written in was taken away")
		}
		p.eval(`$("#vnote button").focus()`)
		p.eval(`fetchOne(cur.id); show()`)
		if !p.is(`document.activeElement === $("#vnote button")`) {
			t.Error("the button lost the focus as the page was refreshed")
		}
		next(4)
		p.eval(`$("#vnote button").click()`)
		p.waitFor(`shown === cur.id + "/4" && $("#vnote").hidden && $("#body iframe") !== f`)
		// Read (a click in it): kept, and once it is said so, not taken away as the focus goes
		time.Sleep(300 * time.Millisecond)
		say("s")
		next(5)
		p.waitFor(`!$("#vnote").hidden`)
		p.eval(`$("#q").focus(); show()`)
		if !p.is(`shown === cur.id + "/4" && !$("#vnote").hidden`) {
			t.Error("taken away though a newer one was said to be there")
		}
		// ⌥E in a field in a component of the page's: an accent being typed, not 完了
		p.eval(`window.keys = 0; addEventListener("message", e => { if (e.data?.artitailKey) keys++; })`)
		say("s")
		p.do("Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "Dead", "code": "KeyE", "windowsVirtualKeyCode": 69, "modifiers": 1})
		time.Sleep(300 * time.Millisecond)
		if p.is(`keys`) {
			t.Error("done by an accent typed in a component's field")
		}
	})

	// The letters with Caps Lock on, or ⇧; ⌘-click on 全画面 with several photos: a tab, not the photo viewer
	t.Run("CapsLockAndCommandClick", func(t *testing.T) {
		s := newSite(t)
		raw, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
		png := string(raw)
		m1 := pub(t, s.curl, map[string]string{"title": "one"}, map[string]string{"a.png": png, "b.png": png})
		m2 := pub(t, s.curl, map[string]string{"title": "two"}, map[string]string{"index.html": "x"})
		p := b.open(t, s.url+"/#"+m2.ID)
		p.waitFor(`cur && items.length === 2 && aiSt?.owner`)
		press := func(key string, code int) {
			p.do("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": key, "code": "Key" + key, "windowsVirtualKeyCode": code, "modifiers": 8, "text": key})
		}
		press("J", 'J')
		p.waitFor(`cur?.id === ` + jsString(m1.ID) + ` && $("#body .gallery")`)
		p.eval(`addEventListener("click", e => { window.left = e.defaultPrevented; e.preventDefault(); }, { once: true })`)
		p.eval(`$("#full").dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, metaKey: true }))`)
		if p.is(`left || $("#lb").open`) {
			t.Error("⌘-click opened the photo viewer")
		}
		p.eval(`$("#full").click()`)
		p.waitFor(`$("#lb").open`)
		p.eval(`$("#lb").close()`)
		press("E", 'E')
		p.waitFor(`cur?.id !== ` + jsString(m1.ID))
		p.waitFor(`!items.some(x => x.id === ` + jsString(m1.ID) + `)`)
		if got, _ := s.Store.Get(m1.ID); !got.Done {
			t.Error("E with ⇧ didn't mark it done")
		}
	})

	// A backup being read in: the page left or loaded again asks first. One that was deleted since it was picked: said so
	t.Run("ImportUnderWay", func(t *testing.T) {
		p := b.open(t, newSite(t).url+"/")
		p.waitFor(`loaded`)
		asks := `(() => { const e = new Event("beforeunload", { cancelable: true }); dispatchEvent(e); return e.defaultPrevented; })()`
		got := p.eval(`(async () => {
			const real = window.fetch, out = [` + asks + `]; let fail;
			window.fetch = u => u === "/api/import" ? new Promise((_, no) => { fail = no; }) : real(u);
			const f = Object.assign(new File(["x"], "back.zip"), { slice: () => ({ arrayBuffer: () => Promise.reject(new Error("gone")) }) });
			Object.defineProperty($("#imp"), "files", { value: [f] });
			$("#imp").dispatchEvent(new Event("change"));
			out.push(` + asks + `);
			fail(new TypeError("Load failed"));
			while (importing) await new Promise(r => setTimeout(r, 10));
			window.fetch = real;
			return [...out, ` + asks + `, $("#set-msg").textContent].join(" ");
		})()`).(string)
		if !strings.HasPrefix(got, "false true false ") || !strings.Contains(got, "back.zip") {
			t.Errorf("%q", got)
		}
	})

	// Read here, then put back as unread on another device: it stays unread on this page left open on it, till looked at again
	t.Run("UnreadElsewhere", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "x"})
		unread := func() bool { got, _ := s.Store.Get(m.ID); return got.Unread() }
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && !cur.unread && seenAt.said`)
		if unread() {
			t.Fatal("not read after 3 s")
		}
		p.eval(`load()`)
		p.waitFor(`seenV.size === 0`)
		if err := s.Store.SetUnread(m.ID); err != nil {
			t.Fatal(err)
		}
		p.eval(`load()`)
		p.waitFor(`cur.unread && all[0].unread`)
		time.Sleep(3500 * time.Millisecond)
		p.eval(`show()`)
		time.Sleep(300 * time.Millisecond)
		if !unread() {
			t.Error("read again by the page left open")
		}
		p.eval(`dispatchEvent(new Event("focus"))`)
		p.waitFor(`!cur.unread`)
	})

	// By keyboard and screen reader: what a button came to is said, which of several is on, and the focus isn't lost
	// with the row or the pane it was in; a row's tags are no part of its link
	t.Run("ByEarAndKeyboard", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page", "tags": "one, two"}, map[string]string{"index.html": "x"})
		gone := []string{}
		for _, title := range []string{"a", "b", "c"} {
			gone = append(gone, pub(t, s.curl, map[string]string{"title": title}, map[string]string{"index.html": "x"}).ID)
		}
		for _, text := range []string{"first", "second", "third"} {
			if _, err := s.Store.AddComment(m.ID, "", 1, store.Spot{}, text, "local"); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Millisecond) // one after another
		}
		for _, id := range gone {
			if err := s.Store.Delete(id, 1); err != nil {
				t.Fatal(err)
			}
		}
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && aiSt && !$("#cmt").hidden`)
		has := func(what, js string) {
			t.Helper()
			if !p.is(js) {
				t.Errorf("%s: %v", what, p.eval(`document.activeElement.outerHTML.slice(0, 300)`))
			}
		}
		has("the names", `$("#viewer").ariaLabel && $("#up-bar").ariaLabel && $("#vt").matches("[role=heading][aria-level='1']")`)
		has("the open comments", `document.querySelector("#items .cmn").ariaLabel === t("未対応のコメント {0}", 3) && document.querySelector("#items .cmn").role === "img"`)
		has("a row's link and tags", `document.querySelectorAll("#items .row .tag").length === 3 && !document.querySelector("#items a button, #items a [role=button]") && document.querySelector("#items a").textContent === "page"`)
		// All of the row goes to it, but a tag, which picks itself
		p.eval(`location.hash = ""`)
		at := func(sel string) string {
			return `(() => { const r = document.querySelector("` + sel + `").getBoundingClientRect(); return document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); })()`
		}
		has("the picture is the link's", at("#items .lead")+`.matches("#items a")`)
		has("the tag is its own", at("#items .tag")+`.matches("button.tag")`)
		p.eval(`document.querySelector("#items .cmn").click()`)
		p.waitFor(`cur?.id === "` + m.ID + `"`)
		p.eval(`location.hash = ""`)
		p.eval(`document.querySelector("#items .tag").click()`)
		p.waitFor(`picked.has("one")`)
		has("a tag clicked doesn't open the row", `!location.hash`)
		p.eval(`pickTag("one"); location.hash = "` + m.ID + `"`)
		p.waitFor(`cur?.id === "` + m.ID + `" && !$("#cmt").hidden`)

		// A comment done, or deleted: the button of the one now in its place; none left, the panel's own
		p.eval(`$("#cmt").click(); window.confirm = () => true`)
		p.waitFor(`$("#ai").open && document.querySelectorAll("#cm-log .cmt").length === 3`)
		row := func(i int, text, btn string) string {
			return fmt.Sprintf(`document.activeElement === document.querySelectorAll("#cm-log .cmt")[%d]?.querySelectorAll(".cm-a button")[%s] && document.activeElement.closest(".cmt").textContent.includes(%q)`, i, btn, text)
		}
		p.eval(`{ const b = document.querySelectorAll("#cm-log .cmt")[0].querySelector(".cm-a button"); b.focus(); b.click(); }`) // the newest: third
		p.waitFor(row(0, "second", "0"))
		p.eval(`{ const b = document.querySelectorAll("#cm-log .cmt")[0].querySelectorAll(".cm-a button")[1]; b.focus(); b.click(); }`)
		p.waitFor(row(0, "first", "1"))
		for range 2 {
			p.eval(`document.querySelectorAll("#cm-log .cmt")[0].querySelectorAll(".cm-a button")[1].focus()`)
			n := p.eval(`document.querySelectorAll("#cm-log .cmt").length`)
			p.eval(`document.activeElement.click()`)
			p.waitFor(fmt.Sprintf(`document.querySelectorAll("#cm-log .cmt").length < %v && !cmBusy.size`, n))
		}
		p.waitFor(`document.activeElement === $("#ai-x")`)
		p.eval(`$("#ai").close()`)

		// Drawn anew by what comes from elsewhere: on the same comment's button still; and not taken from one writing
		for _, text := range []string{"fourth", "fifth"} {
			if _, err := s.Store.AddComment(m.ID, "", 1, store.Spot{}, text, "local"); err != nil {
				t.Fatal(err)
			}
			if text == "fourth" {
				p.eval(`$("#cmt").click(); fetchOne(cur.id)`)
				p.waitFor(`$("#ai").open && document.querySelectorAll("#cm-log .cmt").length === 1`)
				p.eval(`document.querySelectorAll("#cm-log .cm-a button")[1].focus()`)
			}
			p.eval(`fetchOne(cur.id)`)
		}
		p.waitFor(`document.querySelectorAll("#cm-log .cmt").length === 2`)
		has("a comment came: the focus on the one it was on", row(1, "fourth", "1"))
		p.eval(`{ const b = document.querySelectorAll("#cm-log .cm-a button")[0]; b.focus(); b.click(); $("#cm-q").focus(); }`)
		p.waitFor(`document.querySelectorAll("#cm-log .cmt.done").length === 1 && !cmBusy.size`)
		has("written in meanwhile: left there", `document.activeElement === $("#cm-q")`)
		// Gone on to another comment's while the answer is waited for: on that one after it
		p.eval(`window.of = window.fetch; window.fetch = async (...a) => { const r = await of(...a); if (a[1]?.method) await new Promise(r => { window.go = r; }); return r; }
			{ const b = document.querySelectorAll("#cm-log .cmt")[1].querySelector(".cm-a button"); b.focus(); b.click(); }`)
		p.waitFor(`cmBusy.size && window.go`)
		p.eval(`window.fetch = of; { const b = document.querySelectorAll("#cm-log .cmt")[0].querySelectorAll(".cm-a button")[1]; window.on = b.closest(".cmt").rowKey; b.focus(); } go()`)
		p.waitFor(`!cmBusy.size`)
		has("gone on to another's: there", `document.activeElement.closest(".cmt")?.rowKey === on && document.activeElement.classList.contains("danger")`)
		p.eval(`{ const b = [...document.querySelectorAll("#cm-log .cm-a button")].find(b => b.closest(".cmt").rowKey !== on && !b.classList.contains("danger")); b.focus(); b.click(); }`) // as it was
		p.waitFor(`!cmBusy.size && document.querySelectorAll("#cm-log .cmt.done").length === 1`)
		// Clicked with the mouse: none is held for the next Space
		p.eval(`document.documentElement.classList.add("ptr"); { const b = document.querySelectorAll("#cm-log .cm-a button")[0]; b.focus(); b.click(); }`)
		p.waitFor(`document.querySelectorAll("#cm-log .cmt.done").length === 2 && !cmBusy.size`)
		has("clicked: held on none", `document.activeElement === document.body`)
		p.eval(`document.documentElement.classList.remove("ptr"); $("#ai").close()`)

		// The trash: put back, then deleted for good, till none is left
		p.eval(`$("#gear").click(); $("#set-trash-open").click()`)
		p.waitFor(`$("#trash").open && document.querySelectorAll("#trash-list li").length === 3`)
		for i, k := range []int{0, 1, 1} {
			p.eval(fmt.Sprintf(`{ const b = document.querySelectorAll("#trash-list li")[0].querySelectorAll(".b button")[%d]; b.focus(); b.click(); }`, k))
			p.waitFor(fmt.Sprintf(`document.querySelectorAll("#trash-list li").length === %d`, 2-i))
			if i < 2 {
				p.waitFor(fmt.Sprintf(`document.activeElement === document.querySelectorAll("#trash-list li")[0].querySelectorAll(".b button")[%d]`, k))
			}
		}
		p.waitFor(`document.activeElement === $("#trash-no")`)
		p.eval(`$("#trash").close()`)

		// Copied: said in the dialog it is in
		p.eval(`navigator.clipboard.writeText = async () => {}; $("#gear").click(); $("#set-agents-open").click(); document.querySelector("#set-agents button").click()`)
		p.waitFor(`document.querySelector("#agents > .told[role=status]")?.textContent === t("コピーしました")`)
		p.eval(`navigator.clipboard.writeText = async () => { throw 0; }; document.querySelector("#set-agents button").click()`)
		p.waitFor(`document.querySelector("#agents > .told").textContent === t("コピーできませんでした")`)
		p.eval(`$("#agents").close()`)

		// Emptied at once, too
		back := slices.IndexFunc(gone, func(id string) bool { _, err := s.Store.Get(id); return err == nil }) // any of them: deleted in one second
		if err := s.Store.Delete(gone[back], 1); err != nil {
			t.Fatal(err)
		}
		p.eval(`$("#gear").click(); $("#set-trash-open").click()`)
		p.waitFor(`$("#trash").open && document.querySelectorAll("#trash-list li").length === 1`)
		p.eval(`$("#trash-all").focus(); $("#trash-all").click()`)
		p.waitFor(`document.activeElement === $("#trash-no")`)
		p.eval(`$("#trash").close()`)

		// A mark clicked with ⌘: the row in a tab of its own, as its link
		p.eval(`document.querySelector("#items .lead") && (window.went = null, addEventListener("click", e => { if (e.target.closest("#items a")) { went = e.metaKey; e.preventDefault(); } }), pickTag("one"))`)
		p.waitFor(`document.querySelector("#items [title]:not(.tag)")`)
		p.eval(`document.querySelector("#items [title]:not(.tag)").dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, metaKey: true }))`)
		has("⌘ kept", `went === true`)
		p.do("Page.reload", nil)
		p.waitFor(`typeof went === "undefined" && typeof loaded !== "undefined" && loaded && cur`)

		// One pane at a time: the title, then the row left
		p.do("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 800, "deviceScaleFactor": 1, "mobile": true})
		p.waitFor(`narrow.matches`)
		p.eval(`location.hash = ""`)
		p.waitFor(`document.activeElement?.matches('#items a[href="#` + m.ID + `"]')`)
		p.eval(`document.activeElement.click()`)
		p.waitFor(`document.activeElement === $("#vt")`)
		p.eval(`$("#vt").blur(); show()`)
		has("shown again (every key in the search does): not taken", `document.activeElement === document.body`)
		p.eval(`window.before = true`)
		p.do("Page.reload", nil)
		p.waitFor(`!window.before && typeof loaded !== "undefined" && loaded && cur && $("#vt").textContent`)
		has("the page opened at it: not taken", `narrow.matches && document.activeElement === document.body`)
	})

	// A sound with its script: its player and its words are there to use (their styles were taken by another's name once)
	t.Run("SoundWithAScript", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "talk"}, map[string]string{"talk.mp3": "x", "talk.md": "A: hello\n\nB: hi there"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`document.querySelector("#body .script")`)
		for _, sel := range []string{"#body audio", "#body .script p"} {
			if !p.is(`(() => { const e = document.querySelector("` + sel + `"), r = e.getBoundingClientRect(); return e.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)); })()`) {
				t.Errorf("%s isn't seen", sel)
			}
		}
	})

	// A board's and a whiteboard's buttons say which is on; what became of a save is said
	t.Run("BoardByEar", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"b.canvas": `{"nodes":[{"id":"n1","type":"text","text":"one","color":"1","x":0,"y":0,"width":200,"height":80},{"id":"n2","type":"text","text":"two","x":300,"y":0,"width":200,"height":80}],"edges":[{"id":"e","fromNode":"n1","toNode":"n2"}]}`})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		on := func(what, group, want string) {
			t.Helper()
			if got := p.eval(`[...document.querySelectorAll('` + group + `')].map(b => b.ariaPressed === String(b.classList.contains("on")) ? +(b.ariaPressed === "true") : "?").join("")`); got != want {
				t.Errorf("%s: on %v, want %s", what, got, want)
			}
		}
		if !p.is(`bd.box.role === "group" && bd.box.ariaLabel`) {
			t.Error("the board has no name")
		}
		p.eval(`bdSelect("n1")`)
		on("a note's color", ".board .tools .colors button", "0100000")
		p.eval(`bd.sel = null; bd.line = "e"; bdBars()`)
		on("a line's arrows", ".board .tools .colors button", "0101000000")
		p.eval(`bdLine(bd.data, "e").toEnd = "none"; bdBars()`)
		on("a line with no arrow", ".board .tools .colors button", "1001000000")
		p.eval(`delete bdLine(bd.data, "e").toEnd`)
		p.eval(`bd.line = null; bdBars()`)
		addNote(p, "x")
		p.eval(`window.tells = []; { const f = tell; tell = (s, at) => { tells.push(s); f(s, at); }; } bdSave()`)
		p.waitFor(`document.querySelector("body > .told[role=status]")?.textContent === t("v{0} を保存しました", 2)`)

		p.eval(`bdBars(); bdBars()`)
		if got := p.eval(`JSON.stringify(tells) === JSON.stringify([t("保存中…"), t("v{0} を保存しました", 2)])`); got != true {
			t.Errorf("told %v", p.eval(`JSON.stringify(tells)`))
		}
		// Opened from the list on a phone, the focus on its title: the board's keys are the board's
		p.eval(`$("#vt").focus(); bdSelect("n1"); 0`)
		p.key("Delete", 46)
		p.waitFor(`!bdNode(bd.data, "n1")`)

		w := pub(t, s.curl, map[string]string{"title": "ink"}, map[string]string{"w.ink": `{"ink":1,"strokes":[]}`})
		p.eval(`location.hash = "` + w.ID + `"`)
		p.waitFor(`inkOn?.save && cur?.id === "` + w.ID + `"`)
		on("the tools", ".inktools .tool:not(.clear)", "10000")
		on("the colors", ".inktools .sw", "1000000")
		p.eval(`document.querySelectorAll(".inktools .tool")[2].click()`)
		on("the tools, another picked", ".inktools .tool:not(.clear)", "00100")
		on("the rubber's", ".inksub button", "10")
		// The editor of a board's handwriting has its keys from the start: Space the hand, not キャンセル
		p.eval(`window.d = inkEdit([], { title: "x", done: async () => true }); 0`)
		p.key(" ", 32)
		if !p.is(`d.open && document.activeElement === d.querySelector(".inkbody[role=group][aria-label=x]")`) {
			t.Error("the editor's Space, before a line, presses キャンセル")
		}
		p.eval(`d.close()`)
		// Space holds the hand, but on a button outside it, which it presses; a link has no use for it
		if p.eval(`(() => { const a = document.querySelector("#items a"); a.focus(); const e = new KeyboardEvent("keydown", { key: " ", bubbles: true, cancelable: true }); a.dispatchEvent(e); a.dispatchEvent(new KeyboardEvent("keyup", { key: " ", bubbles: true })); return e.defaultPrevented; })()`) != true {
			t.Error("Space with the focus on the row the whiteboard was opened from isn't the whiteboard's")
		}
		p.eval(`window.hit = 0; const b = $("#reload"); b.onclick = () => { hit++; }; b.focus(); 0`)
		if p.eval(`(() => { const e = new KeyboardEvent("keydown", { key: " ", bubbles: true, cancelable: true }); $("#reload").dispatchEvent(e); return e.defaultPrevented; })()`) != false {
			t.Error("Space on a button of the page is the whiteboard's")
		}
	})

	// A version that comes while a line is being drawn from a note: the line goes on, the version drawn once it ends
	t.Run("VersionWhileALineIsDrawn", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		p.eval(`bdSelect("n1")`)
		at := p.eval(`(() => { const r = $("#body .dot").getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`).([]any)
		mouse := func(typ string, d float64, buttons int) {
			p.do("Input.dispatchMouseEvent", map[string]any{"type": typ, "x": at[0].(float64), "y": at[1].(float64) - d, "button": "left", "buttons": buttons, "clickCount": 1})
		}
		mouse("mousePressed", 0, 1)
		mouse("mouseMoved", 3, 1)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"board.canvas": strings.Replace(board, "one", "uno", 1)})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`bd.v === 2`)
		if !p.is(`bd.link?.path.isConnected && bd.data.nodes[0].text === "one"`) {
			t.Error("drawn anew under the line")
		}
		mouse("mouseReleased", 60, 0) // a new note there, joined: on the version it was begun on, whose draft it makes
		p.waitFor(`!bd.link && !bd.later && bd.draft?.base === 1 && bd.data.edges.length === 1 && bd.latest === 2`)
		// A page come over it: the same (it took the board's place, and the line with it)
		m = pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p.eval(`location.hash = ` + jsString(m.ID))
		p.waitFor(boardReady + ` && bd.art === ` + jsString(m.ID))
		p.eval(`bdSelect("n1")`)
		mouse("mousePressed", 0, 1)
		mouse("mouseMoved", 3, 1)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2</p>"})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 2`)
		mouse("mouseReleased", 60, 0)
		p.waitFor(`bd?.box.isConnected && bd.draft?.base === 1 && bd.data.edges.length === 1`)
	})

	// By touch, on a board: what is written in a note stays, on the version it was begun on, as another comes and two
	// fingers pinch (or one touches another note); a pinch, or a hand under the pencil, joins and zooms nothing
	t.Run("PinchWhileWritingAndJoining", func(t *testing.T) {
		s := newSite(t)
		two := strings.Replace(board, `}],`, `},{"id":"n2","type":"text","text":"two","x":0,"y":200,"width":200,"height":80}],`, 1)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": two})
		p := b.open(t, s.url+"/#"+m.ID)
		p.do("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5})
		p.waitFor(boardReady)
		touch := func(typ string, at ...map[string]any) {
			p.do("Input.dispatchTouchEvent", map[string]any{"type": typ, "touchPoints": append([]map[string]any{}, at...)})
		}
		on := func(id string, n int) map[string]any {
			c := p.eval(`(() => { const r = bd.els.get(` + jsString(id) + `).getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height - 8]; })()`).([]any)
			return map[string]any{"x": c[0], "y": c[1], "id": n}
		}
		off := func(f map[string]any, dx float64) map[string]any {
			return map[string]any{"x": f["x"].(float64) + dx, "y": f["y"].(float64) + 30, "id": 2}
		}
		p.eval(`bdSelect("n1"); [...document.querySelectorAll(".board .tools button")].find(b => b.textContent === t("つなぐ")).click()`)
		p.waitFor(`bd.joining`)
		f := on("n2", 1)
		touch("touchStart", f)
		touch("touchStart", f, off(f, 40))
		touch("touchMove", f, off(f, 80))
		touch("touchEnd")
		if !p.is(`!(bd.data.edges || []).length && bd.joining === "n1" && !bd.draft`) {
			t.Error("a pinch joined the note its first finger landed on")
		}
		f = on("n2", 1)
		touch("touchStart", f)
		touch("touchMove", map[string]any{"x": f["x"].(float64) + 40, "y": f["y"], "id": 1}) // the board moved, by one finger from a note
		touch("touchEnd")
		if !p.is(`!(bd.data.edges || []).length && bd.joining === "n1"`) {
			t.Error("a drag joined the note it began on")
		}
		if !p.is(`(() => { const k = bd.view.k, r = bd.box.getBoundingClientRect(), at = { clientX: r.x + 5, clientY: r.y + r.height / 2, bubbles: true, cancelable: true };
			const g = (type, scale) => bd.box.dispatchEvent(Object.assign(new MouseEvent(type, at), { scale }));
			bd.box.dispatchEvent(new PointerEvent("pointerdown", { ...at, pointerId: 77, pointerType: "pen", button: 0, buttons: 1 }));
			g("gesturestart", 1); g("gesturechange", 1.4);
			const still = bd.view.k === k;
			bd.box.dispatchEvent(new PointerEvent("pointerup", { ...at, pointerId: 77, pointerType: "pen" }));
			g("gesturestart", 1); g("gesturechange", 1.4);
			return still && bd.view.k > k; })()`) {
			t.Error("a hand under the pencil zoomed it, or Safari's pinch doesn't")
		}
		p.eval(`bdSelect(null); bdFit(); bdWrite("n1"); 0`)
		p.typeText(" mine")
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"board.canvas": strings.Replace(two, "one", "uno", 1)})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`bd.v === 2 && bd.later`)
		f = on("n2", 1)
		touch("touchStart", f)
		touch("touchStart", f, off(f, 40))
		touch("touchMove", f, off(f, 80))
		touch("touchEnd")
		if !p.is(`bd.writing && document.querySelector("textarea.write")?.value.endsWith(" mine")`) {
			t.Fatal("the pinch took what was being written")
		}
		p.eval(`bdEdit(b => { b.nodes.find(n => n.id === "n2").x += 5; }); 0`) // done meanwhile, kept with it
		p.eval(`bd.writing(true); 0`)
		if !p.is(`!bd.writing && bd.draft?.base === 1 && bd.data.nodes.find(n => n.id === "n1").text === "one mine" && bd.data.nodes.find(n => n.id === "n2").x === 5 && bd.past.length === 2`) {
			t.Errorf("after it: %v", p.eval(`JSON.stringify([bd.draft, bd.data.nodes, bd.past.length])`))
		}
	})

	// A line drawn from the note being written, by touch: what is written is kept, the new note at its end written next.
	// At the version's own address, no longer the latest's, a drag meanwhile and the draft are kept
	t.Run("TouchWhileWriting", func(t *testing.T) {
		s := newSite(t)
		two := strings.Replace(board, `}],`, `},{"id":"n2","type":"text","text":"two","x":0,"y":200,"width":200,"height":80}],`, 1)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": two})
		p := b.open(t, s.url+"/#"+m.ID+"/v1")
		p.do("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5})
		p.waitFor(boardReady)
		touch := func(typ, at string, dx, dy float64) map[string]any {
			t.Helper()
			var pts []map[string]any
			if at != "" {
				c := p.eval(`(() => { const r = ` + at + `.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`).([]any)
				pts = append(pts, map[string]any{"x": c[0].(float64) + dx, "y": c[1].(float64) + dy, "id": 1})
			}
			p.do("Input.dispatchTouchEvent", map[string]any{"type": typ, "touchPoints": append([]map[string]any{}, pts...)})
			if pts == nil {
				return nil
			}
			return pts[0]
		}
		p.eval(`bdEdit(b => { b.nodes[1].text = "two mine"; }); bdSelect("n1"); bdWrite("n1"); 0`)
		p.typeText(" mine")
		f := touch("touchStart", `bd.els.get("n2")`, 0, 0)
		move := func(dx float64, more ...map[string]any) {
			p.do("Input.dispatchTouchEvent", map[string]any{"type": "touchMove", "touchPoints": append([]map[string]any{{"x": f["x"].(float64) + dx, "y": f["y"], "id": 1}}, more...)})
		}
		move(30)
		move(60)
		p.waitFor(`bd.drag?.moved`)
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"board.canvas": strings.Replace(two, "one", "uno", 1)})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`cur.version === 2 && !bdOnLatest()`)
		touch("touchEnd", "", 0, 0)
		p.eval(`bd.writing?.(true); 0`)
		if !p.is(`(ns => ns[0].text === "one mine" && ns[1].text === "two mine" && ns[1].x > 0)(bd.draft.board.nodes)`) {
			t.Errorf("the draft: %v", p.eval(`JSON.stringify(bd.draft)`))
		}
		p.eval(`bdDiscard(); location.hash = cur.id; 0`)
		p.waitFor(`bdOnLatest() && !bd.draft && bd.v === 2`)
		p.eval(`bdFit(); bdSelect("n1"); bdWrite("n1"); 0`)
		p.typeText(" too")
		f = touch("touchStart", `bd.els.get("n2")`, 0, 0)
		move(30)
		move(60)
		p.do("Input.dispatchTouchEvent", map[string]any{"type": "touchStart", "touchPoints": []map[string]any{{"x": f["x"].(float64) + 60, "y": f["y"], "id": 1}, {"x": f["x"].(float64) + 90, "y": f["y"], "id": 2}}})
		if !p.is(`bd.writing && !bd.drag && parseFloat(bd.els.get("n2").style.left) === bd.data.nodes[1].x`) {
			t.Error("a move taken back is drawn still")
		}
		if !p.is(`!!document.querySelector("#body .dot")`) {
			t.Error("the dots of the note selected are gone")
		}
		touch("touchEnd", "", 0, 0)
		// The same as another version waits, with no draft
		pub(t, s.curl, map[string]string{"id": m.ID}, map[string]string{"board.canvas": strings.Replace(two, "one", "eins", 1)})
		p.eval(`fetchOne(cur.id)`)
		p.waitFor(`bd.v === 3 && bd.later && !bd.draft`)
		touch("touchStart", `bd.els.get("n2")`, 0, 0)
		move(30)
		move(60)
		p.waitFor(`bd.drag?.moved`)
		p.do("Input.dispatchTouchEvent", map[string]any{"type": "touchStart", "touchPoints": []map[string]any{{"x": f["x"].(float64) + 60, "y": f["y"], "id": 1}, {"x": f["x"].(float64) + 90, "y": f["y"], "id": 2}}})
		if !p.is(`bd.writing && !bd.drag && parseFloat(bd.els.get("n2").style.left) === 0 && bd.at.get("n2").x === 0 && !!document.querySelector("#body .dot")`) {
			t.Error("a move taken back as a version waits is drawn still")
		}
		touch("touchEnd", "", 0, 0)
		if !p.is(`!!bd.writing`) {
			t.Fatal("the writing ended")
		}
		p.eval(`bdSelect("n1")`)
		f = touch("touchStart", `[...document.querySelectorAll("#body .dot")].find(d => d.dataset.side === "right")`, 0, 0)
		move(60)
		touch("touchEnd", "", 0, 0)
		p.waitFor(`bd.data.nodes.length === 3 && bd.data.edges.length === 1 && bd.data.nodes[0].text === "uno too" && bd.writing && document.querySelectorAll("textarea.write").length === 1 && document.querySelector("textarea.write").value === ""`)
		p.typeText("new")
		if !p.is(`(bdSave(), !bd.writing)`) { // what is being written goes with it, and v3 is asked about
			t.Error("saved without what is being written")
		}
		p.waitFor(`!bd.busy && $("dialog[open]") && !bd.writing && bd.draft.base === 2 && bd.draft.board.nodes.some(n => n.text === "new")`)
	})

	// iOS drops a page in the background without telling it: a note being written is in the draft by then, and as it is
	// typed, without being ended; put back (Esc), typed back to what it was or left empty, nothing of it stays
	t.Run("NoteWrittenThenDropped", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		kept := `JSON.parse(localStorage.getItem(bdKey(cur.id)) || "null")?.board.nodes.map(n => n.text).join()`
		// hidden: as iOS says it when another app comes in front
		hidden := `Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true }); document.dispatchEvent(new Event("visibilitychange")); delete document.visibilityState`
		p.eval(`bdWrite("n1")`)
		p.typeText(" more")
		p.eval(hidden)
		if got := p.eval(kept); got != "one more" {
			t.Errorf("hidden: kept %v", got)
		}
		p.typeText(" still")
		p.waitFor(kept + ` === "one more still"`) // by itself, soon
		if !p.is(`document.activeElement.matches("textarea.write") && !bd.draft && !bd.past.length`) {
			t.Error("the writing ended, or is a change already")
		}
		p.eval(`window.old = 1`)
		p.do("Page.reload", nil) // without a pagehide it would be the same: what is kept is there already
		p.waitFor(`!window.old && typeof loaded !== "undefined" && loaded && ` + boardReady)
		p.waitFor(`bd.data.nodes[0].text === "one more still"`)
		p.eval(`bdDiscard()`)
		for name, end := range map[string]func(){
			"Esc": func() { p.typeText("x"); p.eval(hidden); p.key("Escape", 27) },
			"as it was": func() {
				p.typeText("x")
				p.eval(hidden + `; document.activeElement.value = "one"; document.activeElement.blur()`)
			},
		} {
			p.eval(`bdWrite("n1")`)
			end()
			if got := p.eval(`localStorage.getItem(bdKey(cur.id))`); got != nil {
				t.Errorf("%s: kept %v", name, got)
			}
		}
		p.eval(`bdAdd()`)
		p.typeText("x")
		p.eval(hidden + `; document.activeElement.value = ""; document.activeElement.blur()`)
		if got := p.eval(`localStorage.getItem(bdKey(cur.id))`); got != nil {
			t.Errorf("a note left empty: kept %v", got)
		}
		// not kept, then kept: said and not said, as it is written
		p.eval(`bdWrite("n1"); window.set = Storage.prototype.setItem; Storage.prototype.setItem = () => { throw new Error("full") }`)
		p.typeText("x")
		p.eval(hidden)
		if !p.is(`document.querySelector(".draft-warning")`) {
			t.Error("not said that the note isn't kept")
		}
		p.eval(`Storage.prototype.setItem = window.set; ` + hidden)
		if p.is(`document.querySelector(".draft-warning")`) {
			t.Error("kept, and said not to be")
		}
		p.key("Escape", 27)
		p.eval(`bdWrite("n1")`)
		p.typeText(" end")
		p.eval(hidden + `; document.activeElement.blur()`)
		if got := p.eval(kept + ` + "|" + bd.past.length`); got != "one end|1" {
			t.Errorf("ended: %v", got)
		}
	})

	// A question no word of an answer came for is there when its artifact is opened again, or the page is; one answered
	// isn't. What this browser has no room to keep is said to be so
	t.Run("QuestionNotAnswered", func(t *testing.T) {
		s := newSite(t)
		m, o := pub(t, s.curl, map[string]string{"title": "one"}, map[string]string{"a.html": "x"}), pub(t, s.curl, map[string]string{"title": "two"}, map[string]string{"a.html": "y"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && !$("#more").hidden`)
		// Asking on, as the server says it each time: off, the panel is closed (and the question stopped) once that is known
		p.waitFor(`aiSt`)
		p.eval(`window.real = window.fetch; window.fetch = async (u, o) => u !== "/api/ask" ? real(u, o) : new Response(JSON.stringify({ ...await (await real(u, o)).json(), on: true, available: true })); aiStatus()`)
		p.waitFor(`!$("#ask").hidden`)
		p.eval(`window.said = window.fetch; window.fetch = (u, o) => String(u).endsWith("/versions/1/ask") ? new Promise((ok, no) => { window.say = ok; o.signal.addEventListener("abort", () => no(o.signal.reason)); }) : said(u, o);
			openPanel("ask"); $("#ai-q").value = "why"; $("#ai-q").dispatchEvent(new Event("input")); void aiAsk()`)
		if !p.is(`$("#ai-q").value === "" && drafted(` + jsString(m.ID) + `, "#ai-q") === "why"`) {
			t.Error("sent, and nothing kept while it waits")
		}
		p.eval(`$("#ai-q").focus()`)
		p.typeText("x")
		p.key("Backspace", 8)
		if got := p.eval(`$("#ai-q").value + "|" + drafted(cur.id, "#ai-q")`); got != "|why" { // the page may go now
			t.Errorf("a character typed and deleted while it waits: %q", got)
		}
		p.eval(`location.hash = ` + jsString(o.ID))
		p.waitFor(`cur?.id === ` + jsString(o.ID) + ` && idOf(aiFor) === cur.id`)
		if got := p.eval(`$("#ai-q").value`); got != "" {
			t.Errorf("on the other artifact: %q", got)
		}
		p.eval(`location.hash = ` + jsString(m.ID))
		p.waitFor(`cur?.id === ` + jsString(m.ID) + ` && $("#ai-q").value === "why"`)
		// stopped here: back in the field
		p.eval(`void aiAsk()`)
		p.eval(`void aiAsk()`)
		p.waitFor(`!aiCtl && $("#ai-q").value === "why"`)
		// answered: gone
		p.eval(`void aiAsk()`)
		p.eval(`say(new Response('{"t":"so"}\n{"done":true}\n'))`)
		p.waitFor(`!aiCtl`)
		if got := p.eval(`$("#ai-q").value + drafted(cur.id, "#ai-q")`); got != "" {
			t.Errorf("answered, still there: %q", got)
		}
		// the next one written before the first word comes stays; one that failed is back in the field, and kept
		ask := `$("#ai-q").value = "why"; $("#ai-q").dispatchEvent(new Event("input")); void aiAsk()`
		p.eval(ask + `; $("#ai-q").value = "next"; $("#ai-q").dispatchEvent(new Event("input")); say(new Response('{"t":"so"}\n{"done":true}\n'))`)
		p.waitFor(`!aiCtl`)
		if got := p.eval(`$("#ai-q").value + "|" + drafted(cur.id, "#ai-q")`); got != "next|next" {
			t.Errorf("written meanwhile: %q", got)
		}
		p.eval(ask + `; $("#ai-q").value = "x"; $("#ai-q").dispatchEvent(new Event("input")); $("#ai-q").value = ""; $("#ai-q").dispatchEvent(new Event("input")); say(new Response("", { status: 500 }))`)
		p.waitFor(`!aiCtl`)
		if got := p.eval(`$("#ai-q").value + "|" + drafted(cur.id, "#ai-q")`); got != "why|why" {
			t.Errorf("failed: %q", got)
		}
		p.eval(ask + `; say(new Response('{"t":"so"}\n{"done":true}\n'))`)
		p.waitFor(`!aiCtl`)
		// no room
		p.eval(`localStorage.setItem("x", ""); for (let n = 1 << 20; n; n >>= 1) try { for (;;) localStorage.setItem("x", localStorage.getItem("x") + "x".repeat(n)); } catch {}`)
		p.eval(`openPanel("cm"); $("#cm-q").focus()`)
		p.typeText("a comment")
		if !p.is(`!$("#ai-long").hidden && $("#ai-long").textContent === t("このブラウザの空きが足りず、書きかけを残せません。送る前にページを閉じると消えます") && aiLong() === false`) {
			t.Error("not said that it isn't kept")
		}
		p.eval(`$("#ai-q").value = "why"; openPanel("ask"); $("#ai-q").dispatchEvent(new Event("input"))`)
		if p.is(`$("#ai-long").hidden`) {
			t.Error("a question: not said that it isn't kept")
		}
		p.eval(`void aiAsk()`)
		if !p.is(`$("#ai-long").hidden`) {
			t.Error("sent, and said still")
		}
		p.eval(`say(new Response('{"t":"so"}\n{"done":true}\n'))`)
		p.waitFor(`!aiCtl`)
		p.eval(`openPanel("cm"); $("#cm-q").focus()`)
		p.eval(`localStorage.removeItem("x")`)
		p.typeText("s")
		if !p.is(`$("#ai-long").hidden && drafted(cur.id, "#cm-q") === "a comments"`) {
			t.Error("said still, once there is room")
		}
		p.eval(`window.fetch = real`)
	})

	// Two tabs on one board: one edits, the other is told and edits no more
	t.Run("TwoTabsOneDraft", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "board"}, map[string]string{"board.canvas": board})
		p, q := b.open(t, s.url+"/#"+m.ID), b.open(t, s.url+"/#"+m.ID)
		p.waitFor(boardReady)
		q.waitFor(boardReady)
		addNote(p, "two")
		q.waitFor(`document.querySelector(".board .bar").textContent.includes(t("別のタブでこの下書きが変わりました。このタブでは編集できません。"))`)
		if q.is(`bdEditable()`) || !p.is(`bdEditable()`) {
			t.Error("the other tab still edits, or this one doesn't")
		}
		p.eval(`draft(cur.id, "#cm-q", "words")`) // of no board: nothing for the other tab (it threw)
		q.waitFor(`drafted(cur.id, "#cm-q") === "words"`)
	})

	// The add and edit dialogs know the names of every place: with the list empty too
	t.Run("NamesOfEveryPlace", func(t *testing.T) {
		s := newSite(t)
		done := pub(t, s.curl, map[string]string{"title": "done", "tags": "ZReport", "project": "Finished"}, map[string]string{"index.html": "<p>1</p>"})
		kept := pub(t, s.curl, map[string]string{"title": "kept", "tags": "shelf", "project": "Kept"}, map[string]string{"index.html": "<p>2</p>"})
		if _, err := s.Store.SetDone(done.ID, 1, true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Store.SetKept(kept.ID, true); err != nil {
			t.Fatal(err)
		}
		p := b.open(t, s.url)
		p.waitFor(`loaded && aiSt && facets && !facets.all`)
		p.eval(`ask([{ file: new File(["x"], "a.md"), name: "a.md" }], "new")`)
		offered := `[...document.querySelectorAll("#up .tagsug button")].map(b => b.textContent).join()`
		if got := p.eval(offered); got != "+ #ZReport,+ #shelf,Finished,Kept" {
			t.Errorf("offered %q", got)
		}
		p.eval(`$("#up-tags").focus()`)
		p.typeText("zreport")
		p.eval(`$("#up-go").click()`)
		p.waitFor(`!$("#up").open && cur?.title === "new"`)
		if got := p.eval(`cur.tags.join()`); got != "ZReport" {
			t.Errorf("added with %q", got)
		}
		p.eval(`$("#edit").click(); $("#ed-tags").focus()`)
		p.typeText("SHELF")
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open && cur.tags.length === 2`)
		if got := p.eval(`cur.tags.join()`); got != "ZReport,shelf" {
			t.Errorf("edited to %q", got)
		}
		p.eval(`$("#edit").click(); $("#ed-tags").focus()`)
		p.typeText("solo")
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open && facets.all_tags.some(x => x.name === "solo")`)
		p.eval(`$("#edit").click(); [...document.querySelectorAll("#ed .tagbox button")].find(b => b.textContent.includes("#solo")).click(); $("#ed-tags").focus()`)
		if !p.is(`[...document.querySelectorAll("#ed .tagsug button")].some(b => b.textContent === "+ #solo")`) {
			t.Error("taken off, and not offered back")
		}
		p.typeText("Solo") // its own, in another case
		p.eval(`$("#ed-go").click()`)
		p.waitFor(`!$("#ed").open`)
		if got, _ := s.Store.Get(p.eval(`cur.id`).(string)); strings.Join(got.Tags, ",") != "ZReport,shelf,Solo" {
			t.Errorf("its case changed: %q", got.Tags)
		}
	})

	// What was pressed is turned off while it is sent, and the focus is the page's: Esc asks still, each time (Chrome
	// closes a dialog at the second one it hears itself, whatever was answered)
	t.Run("EscAgainAfterSending", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>hi</p>"})
		p := b.open(t, s.url+"/#"+m.ID)
		p.waitFor(`cur && aiSt`)
		p.eval(`window.noes = 0; window.confirm = () => { noes++; return false; }; 0`)
		stays := func(what, dialog string, asks bool) {
			p.t.Helper()
			p.waitFor(`document.activeElement === document.body`)
			p.eval(`noes = 0`)
			for i := 1; i <= 3; i++ {
				p.key("Escape", 27)
				p.eval(`new Promise(done => setTimeout(done))`)
				if !p.is(`document.querySelector("` + dialog + `")?.open`) {
					p.t.Fatalf("%s: closed at Esc %d, answered no", what, i)
				}
				if n := p.eval(`noes`); asks && n != float64(i) {
					p.t.Fatalf("%s: asked %v times at Esc %d", what, n, i)
				}
			}
		}
		p.eval(`window.realFetch = fetch; window.fetch = (u, o) => o?.method === "PATCH" ? new Promise((_, no) => { window.fail = () => no(new Error()); }) : realFetch(u, o); 0`)
		p.eval(`$("#edit").click(); $("#ed-desc").focus()`)
		p.typeText("written")
		p.eval(`$("#ed-go").focus(); $("#ed-go").click()`)
		stays("an edit being saved", "#ed", true)
		p.eval(`fail()`)
		p.waitFor(`$("#ed-err").textContent && !$("#ed-go").disabled`)
		stays("an edit not saved", "#ed", true)
		if got := p.eval(`$("#ed-desc").value + drafted(cur.id, "#ed")`); got != `written{"description":["","written"]}` {
			t.Errorf("of the edit: %q", got)
		}
		p.eval(`window.fetch = realFetch; window.confirm = () => { noes++; return true; }; 0`)
		p.key("Escape", 27) // yes: closed
		p.waitFor(`!$("#ed").open && !drafted(cur.id, "#ed")`)
		p.eval(`window.confirm = () => { noes++; return false; }; 0`)

		p.eval(`window.XHR = XMLHttpRequest; window.stopped = 0; window.XMLHttpRequest = class { upload = {}; open() {} setRequestHeader() {} send() { window.sent = this; } abort() { stopped++; } }; 0`)
		p.eval(`ask([{ file: new File(["x"], "a.md"), name: "a.md" }], "one"); $("#up-title").focus()`)
		p.typeText("two")
		p.eval(`$("#up-go").focus(); $("#up-go").click()`)
		stays("an upload under way", "#up", true)
		p.eval(`sent.onerror()`)
		p.waitFor(`$("#up-err").textContent && !$("#up-go").disabled`)
		stays("an upload that failed", "#up", true)
		if got := p.eval(`$("#up-title").value + upFiles.length + stopped`); got != "onetwo10" {
			t.Errorf("of the upload: %q", got)
		}
		p.eval(`window.XMLHttpRequest = XHR; $("#up").close()`)

		p.eval(`localStorage.setItem("artitail.hand.esc", JSON.stringify({ text: '{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,9,9]}]}' }))`)
		p.eval(`window.d = inkEdit([], { title: "x", draft: "esc", done: () => new Promise(ok => { window.fail = () => ok(false); }) }); window.go = d.querySelector(".go"); go.focus(); go.click()`)
		stays("handwriting being saved", ".inked", false)
		p.eval(`fail()`)
		p.waitFor(`!go.disabled`)
		stays("handwriting not saved", ".inked", true)
		if !p.is(`inkKept("artitail.hand.esc")`) {
			t.Error("the handwriting's draft is gone")
		}
	})

	// A comment written in two tabs is one: its words and pictures go over from each to the other, and neither writes
	// its own over the other's
	t.Run("TwoTabsOneComment", func(t *testing.T) {
		s := newSite(t)
		m := pub(t, s.curl, map[string]string{"title": "page"}, map[string]string{"index.html": "<p>hi</p>"})
		n := pub(t, s.curl, map[string]string{"title": "other"}, map[string]string{"index.html": "<p>ho</p>"})
		// Of its own color, n: told apart
		pic := func(n int) string {
			return `await new Promise(ok => { const c = document.createElement("canvas"); c.width = c.height = 8; const x = c.getContext("2d"); x.fillStyle = "rgb(` + fmt.Sprint(n*60) + `,0,0)"; x.fillRect(0, 0, 8, 8); c.toBlob(b => ok(new File([b], "p.png", { type: "image/png" }))); })`
		}
		add := func(p *tab, n int) {
			p.t.Helper()
			p.eval(`(async () => { await cmPicAdd([` + pic(n) + `]); await cmPicsWork; })()`)
		}
		stored := `picDB("readonly", s => s.get("` + m.ID + `")).then(l => (l || []).length)`
		open := func() *tab {
			p := b.open(t, s.url+"/#"+m.ID)
			p.waitFor(`cur && aiSt && !$("#cmt").hidden`)
			p.eval(`$("#cmt").click()`)
			p.waitFor(`$("#ai").open && $("#ai").dataset.mode === "cm" && cmPics.has(cur.id)`)
			return p
		}
		p, q := open(), open()
		p.eval(`$("#cm-q").focus()`)
		p.typeText("words of A")
		add(p, 1)
		add(p, 2)
		q.waitFor(`$("#cm-q").value === "words of A" && $("#cm-pics").children.length === 2`)
		if got, want := q.eval(`drafted(cur.id, "#cm-on")`), p.eval(`drafted(cur.id, "#cm-on")`); got != want {
			t.Errorf("what it is about: %q, not %q", got, want)
		}
		add(q, 3)
		q.eval(`$("#cm-q").focus(); $("#cm-q").setSelectionRange(99, 99)`)
		q.typeText("x")
		p.waitFor(`$("#cm-q").value === "words of Ax" && $("#cm-pics").children.length === 3`)
		p.eval(`$("#cm-pics button").click()`)
		q.waitFor(`$("#cm-pics").children.length === 2`)

		// Both add one at the same time, neither having heard of the other's: none is lost
		p.eval(`cmTabs.onmessage = null`)
		q.eval(`cmTabs.onmessage = null`)
		add(p, 4)
		add(q, 1)
		if got := q.eval(stored); got != 4.0 {
			t.Errorf("%v pictures kept, not 4", got)
		}
		q.waitFor(`$("#cm-pics").children.length === 4`)
		add(p, 0) // a fifth, for all this tab knew: told
		if said := p.said(); len(said) == 0 || !strings.Contains(said[len(said)-1], "4") {
			t.Errorf("a fifth picture: said %q", said)
		}
		p.waitFor(`$("#cm-pics").children.length === 4`)

		// The browser keeps none for a while: here still, and kept with the next
		p.eval(`window.realPut = IDBObjectStore.prototype.put; IDBObjectStore.prototype.put = function () { this.transaction.abort(); }; $("#cm-pics button").click()`)
		p.waitFor(`cmUnkept.has(cur.id) && !$("#ai-long").hidden`)
		p.eval(`IDBObjectStore.prototype.put = realPut; $("#cm-pics button").click()`)
		p.waitFor(`!cmUnkept.has(cur.id) && $("#ai-long").hidden && $("#cm-pics").children.length === 2`)

		// One taken off, the last, and the browser didn't: it doesn't come back with the next
		p.eval(`window.realDelete = IDBObjectStore.prototype.delete; IDBObjectStore.prototype.delete = function () { this.transaction.abort(); }; picDB("readwrite", s => s.put(["data:,only"], "gone")).then(() => cmPicsLoad("gone"))`)
		p.waitFor(`cmPics.get("gone")?.length === 1`)
		p.eval(`(async () => { await cmPicsEdit("gone", () => []); IDBObjectStore.prototype.delete = realDelete; await cmPicsEdit("gone", l => [...l, "data:,next"]); })()`)
		if got := p.eval(`cmPics.get("gone").join()`); got != "data:,next" {
			t.Errorf("after one taken off: %q", got)
		}

		// One not kept, and four of the other tab's by the time it is tried again: refused, and said, once
		p.eval(`IDBObjectStore.prototype.put = function () { this.transaction.abort(); }; cmPicsEdit("four", Object.assign(l => l.length < 4 ? [...l, "data:,mine"] : l, { url: "data:,mine" }))`)
		if !p.is(`cmUnkept.has("four") && cmPics.get("four").join() === "data:,mine"`) {
			t.Error("not kept, and not here either")
		}
		n4 := len(p.said())
		p.eval(`IDBObjectStore.prototype.put = realPut; picDB("readwrite", s => s.put(["data:,1", "data:,2", "data:,3", "data:,4"], "four")).then(() => cmPicsLoad("four"))`)
		if p.eval(`cmPicsLoad("four"); cmPicsWork.then(() => cmPics.get("four").length + " " + cmUnkept.has("four"))`) != "4 false" || len(p.said()) != n4+1 {
			t.Errorf("tried again with no room: %v, said %q", p.eval(`cmPics.get("four").join()`), p.said()[n4:])
		}

		// One that has another artifact open by now
		q = open()
		q.waitFor(`$("#cm-q").value === "words of Ax" && $("#cm-pics").children.length === 2`)
		q.eval(`location.hash = "` + n.ID + `"`)
		q.waitFor(`cur?.id === "` + n.ID + `" && idOf(aiFor) === cur.id && !$("#cm-q").value && !$("#cm-pics").children.length`)
		add(p, 4)
		q.eval(`location.hash = "` + m.ID + `"`)
		q.waitFor(`idOf(aiFor) === "` + m.ID + `" && $("#cm-pics").children.length === 3`)

		// Sent in one: gone from both, and made once
		p.eval(`cmTabs.onmessage = e => { if (cmPics.has(e.data)) cmPicsLoad(e.data); }; $("#cm-go").click()`)
		for _, x := range []*tab{p, q} {
			x.waitFor(`!$("#cm-q").value && !$("#cm-pics").children.length && !drafted(cur.id, "#cm-on")`)
		}
		if got, _ := s.Store.Get(m.ID); len(got.Comments) != 1 || got.Comments[0].Images != 3 || got.Comments[0].Text != "words of Ax" {
			t.Errorf("comments: %+v", got.Comments)
		}
		if got := q.eval(stored); got != 0.0 {
			t.Errorf("%v pictures kept once sent", got)
		}

		// A question too; and what is written here isn't changed by what the other tab wrote on something else
		for _, x := range []*tab{p, q} { // asking on, as the server would say
			x.eval(`window.real = window.fetch; window.fetch = async (u, o) => u !== "/api/ask" ? real(u, o) : new Response(JSON.stringify({ ...await (await real(u, o)).json(), on: true, available: true })); aiStatus()`)
			x.waitFor(`!$("#ask").hidden`)
			x.eval(`openPanel("ask")`)
		}
		p.eval(`$("#ai-q").focus()`)
		p.typeText("why")
		q.waitFor(`$("#ai-q").value === "why"`)
		q.eval(`$("#ai-q").value = "mine"`)
		p.typeText("?")
		p.eval(`0`)
		q.waitFor(`drafted(cur.id, "#ai-q") === "why?"`)
		q.eval(`new Promise(done => setTimeout(done, 50))`) // told by now
		if got := q.eval(`$("#ai-q").value`); got != "mine" {
			t.Errorf("written over: %q", got)
		}

		// One waiting for its answer here, its field empty: what the other tab writes on it is here too
		p.eval(`window.realFetch = fetch; window.fetch = (u, o) => /\/ask$/.test(u) && o?.method === "POST" ? new Promise((_, no) => { window.fail = () => no(new Error()); }) : realFetch(u, o); $("#ai-go").click()`)
		p.waitFor(`!$("#ai-q").value && aiWaits`)
		q.eval(`$("#ai-q").value = "why?"; $("#ai-q").focus(); $("#ai-q").setSelectionRange(9, 9)`)
		q.typeText("x")
		p.waitFor(`$("#ai-q").value === "why?x"`)
		q.key("Backspace", 8) // the one that waits again, and on from there
		p.waitFor(`$("#ai-q").value === "why?"`)
		q.typeText(" and how")
		p.waitFor(`$("#ai-q").value === "why? and how"`)
		p.eval(`$("#ai-q").focus(); $("#ai-q").setSelectionRange(99, 99)`)
		p.typeText("!")
		q.waitFor(`$("#ai-q").value === "why? and how!"`)
		p.eval(`fail()`)
		p.waitFor(`!aiCtl`)
		if got := p.eval(`$("#ai-q").value + drafted(cur.id, "#ai-q")`); got != "why? and how!why? and how!" {
			t.Errorf("after no answer: %q", got)
		}
	})
}
