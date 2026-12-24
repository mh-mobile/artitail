package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"go/scanner"
	"go/token"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"artitail/internal/store"
)

func TestUICSPMatchesScript(t *testing.T) {
	if n := strings.Count(string(indexHTML), "<script"); n != 1 {
		t.Fatalf("CSP hashes exactly one inline script; found %d <script> tags", n)
	}
	_, app, _ := newTestApp(t)
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	csp := rr.Header().Get("Content-Security-Policy")
	_, rest, _ := strings.Cut(string(indexHTML), "<script>")
	body, _, _ := strings.Cut(rest, "</script>")
	sum := sha256.Sum256([]byte(body))
	if !strings.Contains(csp, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP doesn't pin the UI script: %s", csp)
	}
}

func TestUINotCached(t *testing.T) {
	_, app, _ := newTestApp(t)
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	if rr.Header().Get("Cache-Control") != "no-store" { // no-cache let iPhone Safari reopen an old page
		t.Fatalf("UI must never be kept: %v", rr.Header())
	}
	// An artifact that opens the app in a tab gets no handle on it
	if rr.Header().Get("Cross-Origin-Opener-Policy") != "same-origin" {
		t.Errorf("no COOP: %v", rr.Header())
	}
}

func TestUICSPFetchesFiles(t *testing.T) {
	a, _, _ := newTestApp(t)
	csp := a.uiCSP()
	if !strings.Contains(csp, "connect-src 'self' "+a.FilesURL+";") || strings.Contains(csp, "blob:") {
		t.Errorf("csp: %s", csp)
	}
}

// A key that no longer matches would leave <script src> in the page: uiCSP would then hash an empty script
// and TestUICSPMatchesScript would still pass on a page that does nothing.
func TestUIAssembled(t *testing.T) {
	page := string(indexHTML)
	if strings.Count(page, "<style>") != 1 || strings.Count(page, "<script") != 1 || strings.Contains(page, "app.js") || strings.Contains(page, "app.css") {
		t.Fatal("ui/app.css or ui/js not put into the page")
	}
	_, rest, _ := strings.Cut(page, "<script>")
	if script, _, _ := strings.Cut(rest, "</script>"); script != "\n"+enJS+appJS {
		t.Error("the page's script isn't ui/en.js and ui/js")
	}
	if strings.Contains(enJS+appJS, "</script") || strings.Contains(appCSS, "</style") {
		t.Error("ui/js or ui/app.css would end its tag early")
	}
}

// One word per concept in the page and the app: 追加, タイトル, テキスト, 公開リンク (the share sheet stays 共有), 削除した版; and
// comments wait for the agent to be asked (it doesn't pick them up by itself). The machine it runs on is the server:
// not always a Mac, and never the phone it is read on.
func TestUIWords(t *testing.T) {
	said := map[string][]string{"the page": pageTexts(t), "the app": nil, "the server": nil}
	for _, v := range enTexts(t) {
		said["the page"] = append(said["the page"], v)
	}
	b, err := os.ReadFile("../../ios/ArtiTail/Localizable.xcstrings")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`"((?:[^"\\\n]|\\.)*)"`).FindAllStringSubmatch(string(b), -1) {
		said["the app"] = append(said["the app"], m[1])
	}
	src, _ := filepath.Glob("*.go")
	st, _ := filepath.Glob("../store/*.go")
	for _, f := range append(src, st...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var sc scanner.Scanner
		fs := token.NewFileSet()
		sc.Init(fs.AddFile(f, -1, len(b)), b, nil, 0)
		for _, tok, lit := sc.Scan(); tok != token.EOF; _, tok, lit = sc.Scan() {
			if tok == token.STRING {
				said["the server"] = append(said["the server"], lit)
			}
		}
	}
	for who, words := range map[string][]string{
		"the page":   {"アップロード", "登録", "題名", "文字のファイル", "消した版", "削除済み", "Enter で追加", "共有用", "共有がオ", "共有の", "拾います", "書いておくと", "なくなった", "Edge"},
		"the app":    {"写真やビデオ", "なくなった", "この iPhone", "this iPhone", "Edge", "’"},
		"the server": nil,
	} {
		if len(said[who]) < 150 {
			t.Fatalf("read %d of %s's texts: the patterns no longer match", len(said[who]), who)
		}
		for _, s := range said[who] {
			for _, w := range append(words, "この Mac", "this Mac", "the Mac") {
				if strings.Contains(s, w) {
					t.Errorf("%s says %q: %s", who, w, s)
				}
			}
			if strings.Contains(strings.ReplaceAll(s, "サーバー", ""), "サーバ") {
				t.Errorf("%s says サーバ: %s", who, s)
			}
		}
	}
}

// The page's list is rows, not whole artifacts: every version's files and the comments of a large library ran to
// megabytes on every open. The viewer reads those from GET /api/artifacts/{id}.
func TestListRows(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := pub(t, app, map[string]string{"title": "写真", "tags": "photo", "description": "旅行"}, map[string]string{"note.md": "x", "b.jpg": "y", "a.webp": "z"})
	m = publish(t, app, m.ID, map[string]string{"note.md": "x2", "b.jpg": "y", "a.webp": "z"})
	a.Store.AddComment(m.ID, "", 2, store.Spot{}, "open", "local")
	c, _ := a.Store.AddComment(m.ID, "", 2, store.Spot{}, "done", "local")
	a.Store.SetCommentDone(m.ID, c.Comments[1].ID, true)
	rec := do(app, "GET", "/api/artifacts", "")
	var out struct {
		Version   *string
		FilesURL  string `json:"files_url"`
		Artifacts []map[string]any
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Version == nil || out.FilesURL != a.FilesURL || len(out.Artifacts) != 1 {
		t.Fatalf("list: %v %s", err, rec.Body)
	}
	row := out.Artifacts[0]
	for _, k := range []string{"versions", "files", "comments"} {
		if _, ok := row[k]; ok {
			t.Errorf("the list carries %s: %s", k, rec.Body)
		}
	}
	// What the rows show and search; the picture is the first image the list leads with (a.webp sorts first)
	if row["id"] != m.ID || row["title"] != "写真" || row["description"] != "旅行" || row["entry"] != "note.md" || row["version"] != 2.0 ||
		row["image"] != "a.webp" || row["open_comments"] != 1.0 || row["updated"] == nil || len(row["tags"].([]any)) != 1 {
		t.Errorf("row: %v", row)
	}
}

// A row says which device first published it (a later version from another device doesn't change that), and the
// list, over HTTP and MCP, can be kept to one device's: any case, as project.
func TestListByDevice(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Who = func(r *http.Request) string { return r.Header.Get("X-Device") }
	from := func(id, device string) *store.Meta {
		body, ct := multipartBody(t, map[string]string{"id": id}, map[string]string{"a.html": device})
		rec := post(app, body, ct, "X-Device", device)
		var out struct{ Artifact *store.Meta }
		if json.Unmarshal(rec.Body.Bytes(), &out); out.Artifact == nil {
			t.Fatalf("publish: %d %s", rec.Code, rec.Body)
		}
		return out.Artifact
	}
	m := from("", "macbook-pro")
	from(m.ID, "iphone-duo")
	g := from("", "grokbot-user-1")
	rows := func(q string) (ids []string, devices []string) {
		var out struct{ Artifacts []listRow }
		json.Unmarshal(do(app, "GET", "/api/artifacts"+q, "").Body.Bytes(), &out)
		for _, r := range out.Artifacts {
			ids, devices = append(ids, r.ID), append(devices, r.Device)
		}
		return
	}
	if _, d := rows(""); strings.Join(d, ",") != "grokbot-user-1,macbook-pro" {
		t.Errorf("devices: %v", d)
	}
	cs := mcpClient(t, a)
	for q, want := range map[string]string{"MacBook-Pro": m.ID, "iphone-duo": "", "grokbot-user-1": g.ID, "": g.ID + "," + m.ID} {
		if ids, _ := rows("?device=" + q); strings.Join(ids, ",") != want {
			t.Errorf("?device=%s: %v", q, ids)
		}
		var l ListOut
		text, _ := call(t, cs, "list_artifacts", map[string]any{"device": q})
		json.Unmarshal([]byte(text), &l)
		var ids []string
		for _, m := range l.Artifacts {
			ids = append(ids, m.ID)
		}
		if l.Total != len(l.Artifacts) || strings.Join(ids, ",") != want {
			t.Errorf("list_artifacts device %q: %s", q, text)
		}
	}
}

// The page, the list and an artifact go gzipped to a client that takes it (the app reads them again and again),
// as they are to one that doesn't; what holds share tokens never does (BREACH).
func TestGzipped(t *testing.T) {
	_, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	for _, p := range []string{"/", "/api/artifacts", "/api/artifacts/" + m.ID} {
		plain := do(app, "GET", p, "")
		rec := do(app, "GET", p, "", "Accept-Encoding", "gzip, deflate, br")
		zr, err := gzip.NewReader(rec.Body)
		if err != nil || rec.Header().Get("Content-Encoding") != "gzip" || plain.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s: %v %v", p, err, rec.Header())
		}
		if b, _ := io.ReadAll(zr); !bytes.Equal(b, plain.Body.Bytes()) || len(b) < 10 {
			t.Errorf("%s: %q", p, b[:min(len(b), 80)])
		}
	}
	if rec := do(app, "GET", "/api/shares", "", "Accept-Encoding", "gzip"); rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("share links: %v", rec.Header())
	}
}

// A board's text, ids and keys are anyone's on the tailnet, and the page is the trusted origin: 14-board.js puts
// them in as text and keeps them in Maps, never as markup, an element's id or a selector.
func TestBoardScriptMakesNoMarkup(t *testing.T) {
	b, err := jsFiles.ReadFile("ui/js/14-board.js")
	if err != nil {
		t.Fatal(err)
	}
	conflicts, err := jsFiles.ReadFile("ui/js/14-board-conflict.js")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, conflicts...)
	ink, err := jsFiles.ReadFile("ui/js/15-ink.js") // whiteboards and handwriting, the same rules
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, ink...)
	for _, w := range []string{`innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document\.write`, `createContextualFragment`, `DOMParser`,
		`\.id\s*=[^=]`, `el\("\w+", \{[^}]*\bid:`, `setAttribute\("id"`, "querySelector\\w*\\(`", `\beval\(`, `new Function`, `javascript:`, `setAttribute\("on`, `srcdoc`} {
		if regexp.MustCompile(w).Match(b) {
			t.Errorf("board scripts have %s", w)
		}
	}
}

// The page says which build of the server it came with, outside the script the CSP pins: one left open across an
// upgrade compares the list's answers with it and offers a reload (02-list.js newVersion)
func TestUIBuild(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	Version = `1.2.3"<` // as main sets it, after the page was put together
	_, app, _ := newTestApp(t)
	for _, enc := range []string{"", "gzip"} {
		rec := do(app, "GET", "/", "", "Accept-Encoding", enc)
		body := rec.Body.Bytes()
		if enc != "" {
			zr, _ := gzip.NewReader(rec.Body)
			body, _ = io.ReadAll(zr)
		}
		if !bytes.Contains(body, []byte(`<html lang="ja" data-build="1.2.3&#34;&lt;">`)) {
			t.Errorf("%q: %.120s", enc, body)
		}
	}
}

// en.js is one object: a text in it twice says the last one's English, whatever the first says
func TestUIEnglishOnce(t *testing.T) {
	key := regexp.MustCompile(`^\s*("(?:[^"\\]|\\.)*"):`)
	seen := map[string]bool{}
	for _, l := range strings.Split(enJS, "\n") {
		if m := key.FindStringSubmatch(l); m != nil {
			if seen[m[1]] {
				t.Errorf("en.js: %s twice", m[1])
			}
			seen[m[1]] = true
		}
	}
}

// English that read wrong: a count that can be 1 ("1 lines"), a sentence after another (t("。")) in lower case, one
// thing called two names (線を外す: an arrow, then a line taken off)
func TestUIEnglishReads(t *testing.T) {
	en := enTexts(t)
	for k, want := range map[string]string{
		"未対応のコメント {0}": "Open comments: {0}", "{0} 行": "Unchanged lines: {0}",
		"{0} 件はもうあるので飛ばしました": "Skipped {0} already here", "{0} 件は読み込めませんでした：": "Couldn't import {0}: ",
		"線を外す": "Remove a line", "外す線をクリック": "Click the line to remove", "外す": "Remove",
	} {
		if en[k] != want {
			t.Errorf("en.js %q: %q, want %q", k, en[k], want)
		}
	}
}

// Words are read against what is under them (4.5:1), in the light and in the dark: white on the fills, the accent's and
// the danger's on the list, a card, and their own tint. The accent itself, under white words or as words, isn't.
func TestUIContrast(t *testing.T) {
	light, dark, ok := strings.Cut(appCSS, "@media (prefers-color-scheme: dark)")
	if !ok {
		t.Fatal("no dark colors")
	}
	vars := map[string]string{}
	set := func(css string) {
		root, _, _ := strings.Cut(css, "}")
		for _, m := range regexp.MustCompile(`--([\w-]+):(#[0-9a-f]+|var\(--[\w-]+\))`).FindAllStringSubmatch(root, -1) {
			vars[m[1]] = m[2]
		}
	}
	rgb := func(v string) [3]float64 { // a color, or a name of one
		for !strings.HasPrefix(v, "#") {
			n := strings.TrimSuffix(strings.TrimPrefix(v, "var(--"), ")")
			if v = vars[n]; v == "" {
				t.Fatalf("no --%s", n)
			}
		}
		if v = v[1:]; len(v) == 3 {
			v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
		}
		n, err := strconv.ParseUint(v, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		return [3]float64{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)}
	}
	lum := func(c [3]float64) float64 {
		for i, x := range c {
			if x /= 255; x <= .03928 {
				c[i] = x / 12.92
			} else {
				c[i] = math.Pow((x+.055)/1.055, 2.4)
			}
		}
		return .2126*c[0] + .7152*c[1] + .0722*c[2]
	}
	for _, scheme := range []string{light, dark} {
		set(scheme)
		type over struct {
			color string
			part  float64
		}
		ink := "#000"
		if scheme == dark {
			ink = "#fff"
		}
		hover, pill := over{ink, .04}, over{ink, .07} // --hover and --fill, at their most (the dark's)
		if scheme == light {
			hover.part, pill.part = .035, .05
		}
		for _, c := range []struct {
			fg, bg string
			tints  []over
		}{{"#fff", "go", nil}, {"#fff", "stop", nil}, {"accent-fg", "side", nil}, {"accent-fg", "sel", nil}, {"accent-fg", "side", []over{{"accent", .16}}}, {"accent-fg", "card", []over{{"accent", .12}}},
			{"accent-fg", "side", []over{hover, pill}}, {"muted", "side", []over{hover, pill}}, {"muted", "card", []over{pill}},
			{"danger", "side", nil}, {"danger", "card", nil}, {"danger", "card", []over{{"danger", .12}}}} {
			bg := rgb(c.bg)
			for _, o := range c.tints {
				for i, x := range rgb(o.color) {
					bg[i] = x*o.part + bg[i]*(1-o.part)
				}
			}
			a, b := lum(rgb(c.fg)), lum(bg)
			if r := (max(a, b) + .05) / (min(a, b) + .05); r < 4.5 {
				t.Errorf("%s on %s %v: %.2f:1", c.fg, c.bg, c.tints, r)
			}
		}
		// Marks (the unread dot, what is selected on a board): 3:1
		for _, bg := range []string{"side", "sel", "card", "stage", "bg"} {
			a, b := lum(rgb("accent-fg")), lum(rgb(bg))
			if r := (max(a, b) + .05) / (min(a, b) + .05); r < 3 {
				t.Errorf("a mark on %s: %.2f:1", bg, r)
			}
		}
	}
	for _, rule := range regexp.MustCompile(`[^{}]*\{[^{}]*\}`).FindAllString(appCSS, -1) {
		if strings.Contains(rule, "color:#fff") && regexp.MustCompile(`background:var\(--(accent|danger)\)`).MatchString(rule) || regexp.MustCompile(`[^-\w]color:var\(--accent\)`).MatchString(rule) {
			t.Errorf("words with the accent or the danger as it is: %s", strings.TrimSpace(rule))
		}
		if strings.Contains(rule, "var(--accent)") && !regexp.MustCompile(`--accent-fg:var\(--accent\)|srgb, var\(--accent\)`).MatchString(rule) {
			t.Errorf("a mark in the accent as it is, too light on a light page: %s", strings.TrimSpace(rule))
		}
	}
}
