package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	dir := t.TempDir()
	cmd := exec.Command(bin, "--headless", "--remote-debugging-port=0", "--remote-allow-origins=*", "--user-data-dir="+dir,
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "about:blank")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() }) // before its folder goes (cleanups run last first)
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
	var out struct {
		Result           struct{ Value any }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	if err := p.b.call(p.session, "Runtime.evaluate", map[string]any{"expression": js, "awaitPromise": true, "returnByValue": true}, &out); err != nil {
		p.t.Fatal(err)
	}
	if e := out.ExceptionDetails; e != nil {
		p.t.Fatalf("%s: %s %s", js, e.Text, e.Exception.Description)
	}
	return out.Result.Value
}

func (p *tab) is(js string) bool { p.t.Helper(); return p.eval("!!("+js+")") == true }

// waitFor waits till js is true in the page
func (p *tab) waitFor(js string) {
	p.t.Helper()
	for end := time.Now().Add(10 * time.Second); !p.is(js); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			p.t.Fatalf("still not so: %s", js)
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
		s.losing("POST /api/artifacts/" + m.ID + "/comments")
		p.eval(`$("#cm-go").click()`)
		p.waitFor(`$("#ai-st").textContent === t("送れませんでした") && !$("#cm-go").disabled`)
		if s.losing("") == 0 {
			t.Fatal("the answer wasn't lost")
		}
		p.eval(`$("#cm-go").click()`)
		p.waitFor(`!$("#cm-q").value && document.querySelectorAll("#cm-log .cmt").length === 1`)
		if got, _ := s.Store.Get(m.ID); len(got.Comments) != 1 {
			t.Errorf("%d comments", len(got.Comments))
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
	})
}
