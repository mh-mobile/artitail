package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
`, rec, out)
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

func askApp(t *testing.T, script string) (*App, http.Handler, string) {
	t.Helper()
	a, _, _ := newTestApp(t)
	bin, rec := fakeClaude(t, script)
	a.settings = &settingsFile{path: filepath.Join(t.TempDir(), "settings.json")}
	a.settings.Update(func(s *Settings) { s.Ask = true })
	a.ask = newAsker(bin, filepath.Join(t.TempDir(), "ask"))
	a.owner = func(r *http.Request) bool { return r.Header.Get("X-Owner") != "no" }
	return a, a.Handler(nil), rec
}

func pub(t *testing.T, app http.Handler, fields, files map[string]string) *Meta {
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
	if d, _ := filepath.EvalSymlinks(a.ask.dir); strings.TrimSpace(read("pwd")) != d {
		t.Errorf("ran in %s, not %s", read("pwd"), d)
	}
	in := read("stdin")
	for _, want := range []string{"売上は120万円", "ARTIFACT-", "前の答え", "[今の質問]\\n要約して"} {
		if !strings.Contains(in, want) {
			t.Errorf("input lacks %q: %s", want, in)
		}
	}
	if strings.Contains(in, "secret-name") {
		t.Error("the file name went to claude")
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
	a, app, rec := askApp(t, askInit+"\nsleep 30 &\necho $! > "+"REC/child\nwait")
	// the script needs its record folder for the child's pid
	os.WriteFile(a.ask.bin, []byte(strings.ReplaceAll(string(must(os.ReadFile(a.ask.bin))), "REC", rec)), 0o755)
	a.ask.timeout = 300 * time.Millisecond
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"a.md": "x"})
	start := time.Now()
	_, lines := ask(app, fmt.Sprintf("/api/artifacts/%s/versions/1/ask", m.ID), `{"question":"q"}`)
	if _, e, _ := answer(lines); !strings.Contains(e, "時間切れ") || time.Since(start) > 5*time.Second {
		t.Fatalf("%q after %v", e, time.Since(start))
	}
	pid := strings.TrimSpace(string(must(os.ReadFile(filepath.Join(rec, "child")))))
	if out, err := exec.Command("ps", "-p", pid).Output(); err == nil {
		t.Errorf("child %s still running: %s", pid, out)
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
	} {
		if res, _ := ask(app, c.path, c.body, c.hdr...); res.Code != c.code {
			t.Errorf("%s: %d %s", name, res.Code, res.Body)
		}
	}
	// Busy: a second question waits briefly, then is refused
	a.ask.wait = 50 * time.Millisecond
	a.ask.slot <- struct{}{}
	if res, _ := ask(app, p, `{"question":"q"}`); res.Code != 429 {
		t.Errorf("busy: %d", res.Code)
	}
	<-a.ask.slot
	// Off
	a.settings.Update(func(s *Settings) { s.Ask = false })
	if res, _ := ask(app, p, `{"question":"q"}`); res.Code != 409 {
		t.Errorf("off: %d", res.Code)
	}
	// Switching: owner only, from the page only
	if res, _ := ask(app, "/api/ask", `{"on":true}`, "X-Owner", "no"); res.Code != 403 || a.settings.Load().Ask {
		t.Errorf("a non-owner turned it on: %d", res.Code)
	}
	if res, _ := ask(app, "/api/ask", `{"on":true}`); res.Code != 200 || !a.settings.Load().Ask {
		t.Errorf("owner: %d", res.Code)
	}
	// Not on the public share server
	if rec := do(a.ShareHandler("http://share.example"), "POST", p, `{"question":"q"}`); rec.Code == 200 {
		t.Errorf("share server answered: %d", rec.Code)
	}
}

// What goes to claude, by kind: text (cut at a character), an image, a PDF, or nothing for a video.
func TestAskInput(t *testing.T) {
	a, app, _ := askApp(t, askInit+"\n"+askDone)
	for name, c := range map[string]struct {
		file, content string
		want, not     []string
	}{
		"long text": {"a.md", strings.Repeat("あ", askMaxText), []string{"省いています"}, nil},
		"image":     {"p.png", "\x89PNG....", []string{`"type":"image"`, `"media_type":"image/png"`}, []string{"ARTIFACT"}},
		"pdf":       {"d.pdf", "%PDF-1.4", []string{`"type":"document"`, `"media_type":"application/pdf"`}, nil},
		"video":     {"v.mp4", "\x00\x00\x00 ftyp", []string{"渡せませんでした"}, []string{"ftyp"}},
	} {
		m := pub(t, app, map[string]string{"title": "t"}, map[string]string{c.file: c.content})
		ver, _ := m.At(1)
		b, err := a.askInput(m.ID, ver, "q", nil)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if !json.Valid(b) {
			t.Errorf("%s: not JSON (cut mid-character?)", name)
		}
		for _, w := range c.want {
			if !strings.Contains(s, w) {
				t.Errorf("%s: lacks %s", name, w)
			}
		}
		for _, w := range c.not {
			if strings.Contains(s, w) {
				t.Errorf("%s: has %s", name, w)
			}
		}
	}
}

// Turning one switch keeps the other
func TestSettingsKeepEachOther(t *testing.T) {
	f := &settingsFile{path: filepath.Join(t.TempDir(), "s.json")}
	f.Update(func(s *Settings) { s.Ask = true })
	f.Update(func(s *Settings) { s.Share = true })
	f.Update(func(s *Settings) { s.Share = false })
	if s := f.Load(); !s.Ask || s.Share {
		t.Fatalf("%+v", s)
	}
}
