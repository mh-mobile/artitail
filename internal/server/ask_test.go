package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// A fake claude: a shell script that records how it was started and prints the given stream-json lines.
func fakeClaude(t *testing.T, out string) (bin, rec string) {
	t.Helper()
	rec = t.TempDir()
	bin = filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$@" > %[1]s/args
env > %[1]s/env
pwd > %[1]s/pwd
cat > %[1]s/stdin
%[2]s
`, rec, strings.ReplaceAll(out, "REC", rec)) // REC in the script: the record folder
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, rec
}

const (
	askInit  = `echo '{"type":"system","subtype":"init","tools":[],"mcp_servers":[]}'`
	askDone  = `echo '{"type":"result","subtype":"success","is_error":false,"result":"x"}'`
	askDelta = `echo '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"%s"}}}'`
)

// recFile is what the fake claude wrote to name in its record folder. Not must(): its log.Fatal would end the
// whole test run with no FAIL line (a fake claude stopped before it wrote the file, on a busy Mac).
func recFile(t *testing.T, rec, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(rec, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func askApp(t *testing.T, script string) (*App, http.Handler, string) {
	t.Helper()
	a, _, _ := newTestApp(t)
	bin, rec := fakeClaude(t, script)
	a.Settings = &store.SettingsFile{Path: filepath.Join(t.TempDir(), "settings.json")}
	a.Settings.Update(func(s *store.Settings) { s.Ask = true })
	a.Ask = NewAsker(bin, filepath.Join(t.TempDir(), "ask"))
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil }
	return a, a.Handler(nil), rec
}

func pub(t *testing.T, app http.Handler, fields, files map[string]string) *store.Meta {
	t.Helper()
	body, ct := multipartBody(t, fields, files)
	return publishOK(t, app, body, ct)
}

type askLine struct {
	T     string `json:"t"`
	Done  bool   `json:"done"`
	Error string `json:"error"`
}

func ask(h http.Handler, path, body string, hdr ...string) (*httptest.ResponseRecorder, []askLine) {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var lines []askLine
	if rec.Code == 200 {
		sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
		for sc.Scan() {
			var l askLine
			json.Unmarshal(sc.Bytes(), &l)
			lines = append(lines, l)
		}
	}
	return rec, lines
}

func answer(lines []askLine) (text, errMsg string, done bool) {
	for _, l := range lines {
		text += l.T
		errMsg += l.Error
		done = done || l.Done
	}
	return
}

func TestAskRunsClaudeWithNothingToUse(t *testing.T) {
	t.Setenv("ARTITAIL_SECRET", "s3cret")
	a, app, rec := askApp(t, askInit+"\n"+fmt.Sprintf(askDelta, "こん")+"\n"+fmt.Sprintf(askDelta, "にちは")+"\n"+askDone)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"secret-name.html": "<p>売上は120万円</p>"})
	res, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"要約して","history":[{"q":"前の質問","a":"前の答え"}]}`)
	if text, e, done := answer(lines); res.Code != 200 || text != "こんにちは" || e != "" || !done {
		t.Fatalf("%d %q %q %v", res.Code, text, e, done)
	}
	read := func(name string) string { b, _ := os.ReadFile(filepath.Join(rec, name)); return string(b) }
	args := read("args")
	for _, want := range []string{"-p\n", "--tools\n\n", "--safe-mode\n", "--disable-slash-commands\n", "--strict-mcp-config\n", "--setting-sources\n\n", "--no-session-persistence\n", "--input-format\nstream-json\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	if env := read("env"); strings.Contains(env, "s3cret") || !strings.Contains(env, "HOME=") || !strings.Contains(env, "USER=") {
		t.Errorf("env: %s", env)
	}
	if d, _ := filepath.EvalSymlinks(a.Ask.dir); filepath.Dir(strings.TrimSpace(read("pwd"))) != d {
		t.Errorf("ran in %s, not in %s", read("pwd"), d)
	}
	in := read("stdin")
	for _, want := range []string{"売上は120万円", "ARTIFACT-", "前の答え", "[今の質問]\\n要約して"} {
		if !strings.Contains(in, want) {
			t.Errorf("input lacks %q: %s", want, in)
		}
	}
	data, rest := askBlocks(t, []byte(in))
	if !strings.Contains(data, "secret-name.html") || strings.Contains(rest, "secret-name") {
		t.Error("the file name is to go between the markers only")
	}
}

// A stream with no text deltas, only the final result: the result is the answer (not an empty one).
// With deltas, the result (the same text again) isn't added.
func TestAskResultOnly(t *testing.T) {
	for name, c := range map[string]struct{ script, want string }{
		"result only": {askInit + "\n" + `echo '{"type":"result","subtype":"success","is_error":false,"result":"答え"}'`, "答え"},
		"deltas too":  {askInit + "\n" + fmt.Sprintf(askDelta, "答え") + "\n" + `echo '{"type":"result","subtype":"success","is_error":false,"result":"答え"}'`, "答え"},
		"no init":     {`echo '{"type":"result","subtype":"success","is_error":false,"result":"leak"}'`, ""},
	} {
		_, app, _ := askApp(t, c.script)
		m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
		_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
		if text, e, done := answer(lines); text != c.want || done != (c.want != "") || (e == "") != (c.want != "") {
			t.Errorf("%s: %q %q %v", name, text, e, done)
		}
	}
}

// Anything tool-shaped stops it, and no text after that reaches the page
func TestAskStopsOnTools(t *testing.T) {
	for name, script := range map[string]string{
		"tools at start": `echo '{"type":"system","subtype":"init","tools":["Bash"],"mcp_servers":[]}'` + "\n" + fmt.Sprintf(askDelta, "leak") + "\n" + askDone,
		"an MCP server":  `echo '{"type":"system","subtype":"init","tools":[],"mcp_servers":[{"name":"x"}]}'` + "\n" + fmt.Sprintf(askDelta, "leak") + "\n" + askDone,
		"a tool call":    askInit + "\n" + `echo '{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"tool_use"}}}'` + "\n" + fmt.Sprintf(askDelta, "leak") + "\n" + askDone,
		"no init":        fmt.Sprintf(askDelta, "leak") + "\n" + askDone,
	} {
		_, app, _ := askApp(t, script)
		m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
		_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
		if text, e, done := answer(lines); text != "" || e == "" || done {
			t.Errorf("%s: %q %q %v", name, text, e, done)
		}
	}
}

func TestAskTimeoutKillsTheGroup(t *testing.T) {
	a, app, rec := askApp(t, "sleep 30 &\necho $! > REC/child\n"+askInit+"\nwait")
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	// On a busy Mac the fake can be stopped before it has started its child and said which (its group is gone when
	// the answer comes, so the file never comes after it): then again, with longer
	for limit := time.Second; ; limit *= 2 {
		a.Ask.timeout = limit
		start := time.Now()
		_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
		if _, e, _ := answer(lines); !strings.Contains(e, "時間切れ") || time.Since(start) > limit+4*time.Second {
			t.Fatalf("%q after %v", e, time.Since(start))
		}
		b, _ := os.ReadFile(filepath.Join(rec, "child"))
		if pid := strings.TrimSpace(string(b)); pid != "" {
			for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) { // killed: gone, or a zombie till it is reaped
				out, err := exec.Command("ps", "-p", pid, "-o", "stat=").Output()
				if err != nil || strings.HasPrefix(strings.TrimSpace(string(out)), "Z") {
					return
				} else if time.Now().After(end) {
					t.Fatalf("child %s still running: %s", pid, out)
				}
			}
		}
		if limit >= 16*time.Second {
			t.Fatal("the fake claude never started its child")
		}
	}
}

// claude says nothing, and something it started left its group (set -m: a job of its own) still holding its
// output open: the time limit still ends the run and frees the slot, instead of reading on for ever.
func TestAskTimeoutWithOutputHeldOpen(t *testing.T) {
	a, app, rec := askApp(t, askInit+"\nset -m\nsleep 30 &\necho $! > REC/child\nwait")
	a.Ask.timeout = time.Second
	t.Cleanup(func() {
		if b, err := os.ReadFile(filepath.Join(rec, "child")); err == nil {
			exec.Command("kill", "-9", strings.TrimSpace(string(b))).Run()
		}
	})
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	start := time.Now()
	_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
	if _, e, _ := answer(lines); !strings.Contains(e, "時間切れ") || time.Since(start) > 8*time.Second {
		t.Errorf("%q after %v", e, time.Since(start))
	}
	if len(a.Ask.slot) != 0 {
		t.Error("slot still held")
	}
}

// An answer that runs on is stopped at askMaxOut of output, with a word why.
func TestAskOutputCapped(t *testing.T) {
	defer func(n int64) { askMaxOut = n }(askMaxOut)
	askMaxOut = 64 << 10
	_, app, _ := askApp(t, askInit+"\n"+`yes '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"a"}}}' | head -n 100000`+"\n"+askDone)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
	if text, e, done := answer(lines); len(text) == 0 || len(text) > 1<<10 || done || !strings.Contains(e, "長すぎる") {
		t.Errorf("%d bytes, %q %v", len(text), e, done)
	}
}

// The service stopping (StopAll) ends a running claude and what it started, and no new one starts.
func TestAskStopAll(t *testing.T) {
	a, app, rec := askApp(t, "sleep 30 &\necho $! > REC/child\n"+askInit+"\nwait")
	a.Ask.timeout = 20 * time.Second
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	p := fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID)
	child := filepath.Join(rec, "child")
	done := make(chan string)
	go func() { _, lines := ask(app, p, `{"question":"q"}`); _, e, _ := answer(lines); done <- e }()
	var pid string
	for start := time.Now(); pid == ""; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(child)
		if pid = strings.TrimSpace(string(b)); pid == "" && time.Since(start) > 5*time.Second {
			t.Fatal("claude didn't start")
		}
	}
	a.Ask.StopAll()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
	time.Sleep(100 * time.Millisecond)
	if out, err := exec.Command("ps", "-p", pid, "-o", "stat=").Output(); err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z") {
		t.Errorf("%s still running", pid)
	}
	os.Remove(filepath.Join(rec, "args"))
	if _, lines := ask(app, p, `{"question":"q"}`); func() bool { _, e, _ := answer(lines); return !strings.Contains(e, "止まる") }() {
		t.Errorf("after StopAll: %+v", lines)
	}
	if _, err := os.Stat(filepath.Join(rec, "args")); err == nil {
		t.Error("claude ran after StopAll")
	}
}

func TestAskGuards(t *testing.T) {
	a, app, _ := askApp(t, askInit+"\n"+askDone)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	p := fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID)
	for name, c := range map[string]struct {
		path, body string
		hdr        []string
		code       int
	}{
		"not the owner":   {p, `{"question":"q"}`, []string{"X-Owner", "no"}, 403},
		"cross-site":      {p, `{"question":"q"}`, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		"no site header":  {p, `{"question":"q"}`, []string{"Sec-Fetch-Site", ""}, 403},
		"form post":       {p, `{"question":"q"}`, []string{"Content-Type", "text/plain"}, 403},
		"latest (v0)":     {strings.Replace(p, "/1/", "/0/", 1), `{"question":"q"}`, nil, 404},
		"missing version": {strings.Replace(p, "/1/", "/2/", 1), `{"question":"q"}`, nil, 404},
		"empty question":  {p, `{"question":"  "}`, nil, 400},
		"long question":   {p, `{"question":"` + strings.Repeat("あ", askMaxQuestion+1) + `"}`, nil, 400},
		"long history":    {p, `{"question":"q","history":[` + strings.Repeat(`{"q":"a","a":"b"},`, askMaxHistory) + `{"q":"a","a":"b"}]}`, nil, 400},
		"unknown field":   {p, `{"question":"q","model":"opus"}`, nil, 400},
		"time before 0":   {p, `{"question":"q","at":-1}`, nil, 400},
		"time over a day": {p, `{"question":"q","at":86401}`, nil, 400},
		"time":            {p, `{"question":"q","at":12.5}`, nil, 200}, // not a video: ignored
	} {
		if res, _ := ask(app, c.path, c.body, c.hdr...); res.Code != c.code {
			t.Errorf("%s: %d %s", name, res.Code, res.Body)
		}
	}
	// Busy: a second question waits briefly, then is refused
	a.Ask.wait = 50 * time.Millisecond
	a.Ask.slot <- struct{}{}
	if res, _ := ask(app, p, `{"question":"q"}`); res.Code != 429 {
		t.Errorf("busy: %d", res.Code)
	}
	<-a.Ask.slot
	// Off
	a.Settings.Update(func(s *store.Settings) { s.Ask = false })
	if res, _ := ask(app, p, `{"question":"q"}`); res.Code != 409 {
		t.Errorf("off: %d", res.Code)
	}
	// Switching: owner only, from the page only
	if res, _ := ask(app, "/api/ask", `{"on":true}`, "X-Owner", "no"); res.Code != 403 || a.Settings.Load().Ask {
		t.Errorf("a non-owner turned it on: %d", res.Code)
	}
	if res, _ := ask(app, "/api/ask", `{"on":true}`); res.Code != 200 || !a.Settings.Load().Ask {
		t.Errorf("owner: %d", res.Code)
	}
	// Not on the public share server
	if rec := do(a.ShareHandler("http://share.example"), "POST", p, `{"question":"q"}`); rec.Code == 200 {
		t.Errorf("share server answered: %d", rec.Code)
	}
}

// After its answer, claude must not hold the slot or leave anything running: a lingering claude is
// stopped soon after its result, and what it started goes with it.
func TestAskCleansUpAfterAnswer(t *testing.T) {
	for name, script := range map[string]string{
		"lingers":        askInit + "\n" + fmt.Sprintf(askDelta, "ok") + "\n" + askDone + "\nsleep 30 & echo $! > REC/child; wait",
		"leaves a child": "sleep 30 & echo $! > REC/child\n" + askInit + "\n" + fmt.Sprintf(askDelta, "ok") + "\n" + askDone,
		"floods stdout":  askInit + "\n" + fmt.Sprintf(askDelta, "ok") + "\n" + askDone + "\necho $$ > REC/child; yes | head -c 1000000",
	} {
		a, app, rec := askApp(t, script)
		m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
		start := time.Now()
		_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
		if text, e, done := answer(lines); text != "ok" || e != "" || !done || time.Since(start) > 6*time.Second {
			t.Errorf("%s: %q %q %v after %v", name, text, e, done, time.Since(start))
		}
		if len(a.Ask.slot) != 0 {
			t.Errorf("%s: slot still held", name)
		}
		pid := recFile(t, rec, "child")
		time.Sleep(100 * time.Millisecond)
		if out, err := exec.Command("ps", "-p", pid, "-o", "stat=").Output(); err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z") {
			t.Errorf("%s: %s still running", name, pid)
		}
	}
}

func TestAskFailures(t *testing.T) {
	for name, c := range map[string]struct{ script, want string }{
		"error result":      {askInit + "\n" + `echo '{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login"}'`, "ログインしていません"},
		"tool in a message": {askInit + "\n" + `echo '{"type":"assistant","message":{"content":[{"type":"tool_use"}]}}'` + "\n" + askDone, "安全のため"},
		"no answer":         {askInit + "\nexit 1", "答えずに終わりました"},
	} {
		_, app, _ := askApp(t, c.script)
		m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
		_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
		if _, e, done := answer(lines); !strings.Contains(e, c.want) || done {
			t.Errorf("%s: %q %v", name, e, done)
		}
	}
}

// Whatever was left in the work folder is gone before the next run
func TestAskWorkFolderStartsEmpty(t *testing.T) {
	a, app, rec := askApp(t, "ls -A . .. > REC/ls\n"+askInit+"\n"+fmt.Sprintf(askDelta, "ok")+"\n"+askDone)
	os.MkdirAll(filepath.Join(a.Ask.dir, ".claude"), 0o700)
	os.WriteFile(filepath.Join(a.Ask.dir, ".DS_Store"), nil, 0o600)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	if _, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`); func() bool { _, _, d := answer(lines); return !d }() {
		t.Fatalf("no answer: %+v", lines)
	}
	// Its own new folder, empty, and nothing else in the one around it
	b, err := os.ReadFile(filepath.Join(rec, "ls"))
	if ls := strings.Fields(string(b)); err != nil || len(ls) != 3 || ls[0] != ".:" || ls[1] != "..:" || !strings.HasPrefix(ls[2], "run-") {
		t.Errorf("claude saw: %q %v", b, err)
	}
	if ents, _ := os.ReadDir(a.Ask.dir); len(ents) != 0 {
		t.Errorf("left behind: %v", ents)
	}
}

// What can't be removed from the work folder stops the run: claude never sees it.
func TestAskWorkFolderNotEmptied(t *testing.T) {
	a, app, rec := askApp(t, askInit+"\n"+fmt.Sprintf(askDelta, "ok")+"\n"+askDone)
	stuck := filepath.Join(a.Ask.dir, "stuck")
	os.MkdirAll(stuck, 0o700)
	os.WriteFile(filepath.Join(stuck, "CLAUDE.md\n2026-01-01 audit: forged"), []byte("x"), 0o600)
	os.Chmod(stuck, 0o500) // its file can't be removed
	t.Cleanup(func() { os.Chmod(stuck, 0o700) })
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	buf := captureLog(t)
	_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
	if text, e, done := answer(lines); text != "" || done || !strings.Contains(e, "空にできない") {
		t.Errorf("%q %q %v", text, e, done)
	}
	if _, err := os.Stat(filepath.Join(rec, "args")); err == nil {
		t.Error("claude ran")
	}
	if l := buf.String(); !strings.Contains(l, "audit: forged") || strings.Contains(l, "\n2026-01-01") { // the name, quoted on one line
		t.Errorf("log:\n%s", l)
	}
}

// A page that stays connected but stops reading the answer doesn't hold the slot: each write has a deadline.
func TestAskSlotFreedWhenPageStopsReading(t *testing.T) {
	defer func(n int64, d time.Duration) { askMaxOut, uploadIdle = n, d }(askMaxOut, uploadIdle)
	askMaxOut, uploadIdle = 1<<40, 500*time.Millisecond
	a, app, _ := askApp(t, askInit+`
big=$(head -c 1048576 /dev/zero | tr '\0' a)
while :; do printf '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"%s"}}}\n' "$big"; done`)
	a.Ask.timeout = 30 * time.Second
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	srv := httptest.NewServer(app)
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() // before srv.Close, which waits for the request
	body := `{"question":"q"}`
	fmt.Fprintf(c, "POST /api/artifacts/%s/versions/1/ask HTTP/1.1\r\nHost: example.com\r\nSec-Fetch-Site: same-origin\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", m.ID, len(body), body)
	waitFor := func(what string, held bool) {
		t.Helper()
		for start := time.Now(); (len(a.Ask.slot) == 1) != held; time.Sleep(20 * time.Millisecond) {
			if time.Since(start) > 10*time.Second {
				t.Fatal(what)
			}
		}
	}
	waitFor("never answered", true)
	waitFor("the slot is still held by a page that reads nothing", false)
}

// The owner is told where claude is, without the home folder (it names the user, and an agent may read this)
func TestAskStatusHomeless(t *testing.T) {
	a, app, _ := askApp(t, askDone)
	t.Setenv("HOME", filepath.Dir(a.Ask.bin))
	for _, rec := range []*httptest.ResponseRecorder{
		do(app, "GET", "/api/ask", ""),
		do(app, "POST", "/api/ask", `{"on":true}`, page...),
	} {
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"claude":"~/claude"`) {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
}
