package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// A row as the store keeps it: first published by device (a bot's when bot)
func row(id, title string, at time.Time, project, device string, bot bool, tags ...string) *store.Meta {
	return &store.Meta{ID: id, Title: title, Entry: "index.html", Project: project, Tags: tags, Updated: at, Version: 1,
		Versions: []store.VersionInfo{{Version: 1, CreatedBy: device, Bot: bot}}}
}

func ids(rows []listRow) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.ID)
	}
	return strings.Join(s, ",")
}

// Pages follow one another with nothing twice and nothing left out, rows at the same time too
func TestListPages(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	var list []*store.Meta
	for i := range 7 {
		list = append(list, row(fmt.Sprintf("a%d", i), "x", t0.Add(-time.Duration(i/3)*time.Hour), "", "mac", false)) // three at each time
	}
	slices.Reverse(list) // the order is the page's, not the store's
	var got []string
	q := listQuery{Limit: 3}
	for range 5 {
		p, err := (&App{}).listPageFor(t.Context(), slices.Clone(list), q)
		if err != nil {
			t.Fatal(err)
		}
		if p.Total != 7 {
			t.Fatalf("total %d", p.Total)
		}
		got = append(got, ids(p.Rows))
		if p.Next == "" {
			break
		}
		q.After = p.Next
	}
	if s := strings.Join(got, "|"); s != "a0,a1,a2|a3,a4,a5|a6" {
		t.Errorf("pages %s", s)
	}
}

// The status, project, device and tag filters, the search's three kinds, and done rows found by a search
func TestListFilters(t *testing.T) {
	t0 := time.Now()
	list := []*store.Meta{
		row("a", "Rails の仕組み", t0, "artitail", "mac", false, "図解", "rails"),
		row("b", "設計メモ", t0.Add(-1), "ArtiTail", "iphone", false, "memo"),
		row("c", "動画", t0.Add(-2), "", "grokbot", true),
		row("e", "News", t0.Add(-4), "x", "ipad", false),
		row("d", "Done one", t0.Add(-3), "demo", "mac", false, "memo"),
		row("k", "Kept one", t0.Add(-5), "keep", "watch", false, "keep"),
	}
	list[2].Entry = "clip.mp4"
	list[3].Entry, list[4].Done, list[5].Kept = "news.MP3", true, true
	for name, c := range map[string]struct {
		q    listQuery
		want string
	}{
		// As apps before 0.108 ask: a kept one is on their list, which has no other place for it
		"no status":             {listQuery{}, "a,b,c,e,k"},
		"inbox":                 {listQuery{Status: "inbox"}, "a,b,c,e"},
		"kept":                  {listQuery{Status: "kept"}, "k"},
		"inbox, finds the rest": {listQuery{Status: "inbox", Q: "one"}, "d,k"},
		"kept, searched":        {listQuery{Status: "kept", Q: "done"}, ""},
		"done":                  {listQuery{Status: "done"}, "d"},
		"project, any case":     {listQuery{Project: "ARTITAIL"}, "a,b"},
		"no project":            {listQuery{Project: listNone}, "c"},
		"device":                {listQuery{Device: "Mac"}, "a"},
		"tags, all of them":     {listQuery{Tags: []string{"memo"}}, "b"},
		"two tags":              {listQuery{Tags: []string{"図解", "memo"}}, ""},
		"#: tags only":          {listQuery{Q: "#mem"}, "b,d"},
		"#: not the title":      {listQuery{Q: "#rails の"}, ""},
		"@: the device":         {listQuery{Q: "@grok"}, "c"},
		"text, finds done too":  {listQuery{Q: "done"}, "d"},
		"the kind, Japanese":    {listQuery{Q: "動画"}, "c"},
		"the kind, English":     {listQuery{Q: "video"}, "c"},
		"a sound":               {listQuery{Q: "音声"}, "e"},
		"done, searched":        {listQuery{Status: "done", Q: "rails"}, ""},
	} {
		c.q.Limit = 50
		if got := ids(pageOf(nil, list, c.q, nil).Rows); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// A row its fields don't find but its files' text does is kept, with the words
	p := pageOf(nil, list, listQuery{Q: "puma", Limit: 50}, map[string]textHit{"b": {File: "index.html", Text: "Puma"}})
	if ids(p.Rows) != "b" || p.Hits["b"].Text != "Puma" {
		t.Errorf("hits: %s %v", ids(p.Rows), p.Hits)
	}
}

// What the pickers offer: of the status asked, whatever the other filters; a person's spelling of a project. The
// names a dialog offers: of every place
func TestListFacets(t *testing.T) {
	t0 := time.Now()
	list := []*store.Meta{
		row("a", "x", t0, "artitail", "grokbot", true, "memo"),
		row("b", "x", t0, "ArtiTail", "mac", false, "memo", "ios"),
		row("c", "x", t0, "", "mac", false),
		row("d", "x", t0, "demo", "iphone", false, "done"),
		row("k", "x", t0, "shelf", "ipad", false, "kept"),
		row("r", "x", t0, "shelf", "ipad", false, "kept"),
	}
	list[3].Done, list[4].Kept, list[4].Unseen, list[5].Kept = true, true, 1, true
	f := facetsOf(list, listQuery{Status: "inbox", Project: "demo", Tags: []string{"x"}})
	b, _ := json.Marshal(f)
	want := `{"all":3,"projects":[{"name":"ArtiTail","n":2}],"no_project":1,"devices":[{"name":"mac","n":2},{"name":"grokbot","n":1}],` +
		`"tags":[{"name":"memo","n":2},{"name":"ios","n":1}],"open":5,"done":1,"kept":2,"kept_unread":1,` +
		`"all_projects":[{"name":"ArtiTail","n":2},{"name":"demo","n":1},{"name":"shelf","n":2}],` +
		`"all_tags":[{"name":"kept","n":2},{"name":"memo","n":2},{"name":"done","n":1},{"name":"ios","n":1}]}`
	if string(b) != want {
		t.Errorf("facets\n%s\nwant\n%s", b, want)
	}
	if f := facetsOf(list, listQuery{Status: "done"}); f.All != 1 || len(f.Projects) != 1 || f.Projects[0].Name != "demo" {
		t.Errorf("done facets: %+v", f)
	}
	if f := facetsOf(list, listQuery{Status: "kept"}); f.All != 2 || len(f.Projects) != 1 || f.Projects[0].Name != "shelf" {
		t.Errorf("kept facets: %+v", f)
	}
	if f := facetsOf(list, listQuery{}); f.All != 5 || len(f.Projects) != 2 {
		t.Errorf("facets as apps before 0.108 ask: %+v", f)
	}
}

// A bot's page and pickers hold only what it made: never the names of the others' projects, devices or tags
func TestListPageForBot(t *testing.T) {
	_, app := botApp(t)
	body, ct := multipartBody(t, map[string]string{"project": "secret-project", "tags": "private"}, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	body, ct = multipartBody(t, map[string]string{"project": "botwork"}, map[string]string{"b.html": "x"})
	if rec := post(app, body, ct, bot1...); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	rec := do(app, "GET", "/api/artifacts?limit=50", "", bot1...)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "private") ||
		!strings.Contains(rec.Body.String(), `"botwork"`) || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Errorf("a bot's page: %d %s", rec.Code, rec.Body)
	}
	if rec := do(app, "GET", "/api/artifacts?limit=50", ""); !strings.Contains(rec.Body.String(), `"total":2`) {
		t.Errorf("the owner's page: %s", rec.Body)
	}
}

// Done is the owner's: a bot can't hide what it made. It needs the version seen, keeps the list's order, comes
// off with a new version, and is in the list (old and paged), the artifact, and MCP's list.
func TestDone(t *testing.T) {
	a, app := botApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Bot")+r.Header.Get("X-Member") == "", nil }
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	var out struct{ Artifact *store.Meta }
	if rec := post(app, body, ct, bot1...); json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Artifact == nil {
		t.Fatal(rec.Body)
	}
	m := out.Artifact
	p := "/api/artifacts/" + m.ID + "/done"
	for name, c := range map[string]struct {
		body string
		hdr  []string
		code int
	}{
		"a bot, even its own": {`{"done":true,"latest":1}`, append(slices.Clone(bot1), page...), 403},
		"another member":      {`{"done":true,"latest":1}`, append([]string{"X-Member", "1"}, page...), 403},
		"not the page":        {`{"done":true,"latest":1}`, nil, 403},
		"no done":             {`{"latest":1}`, page, 400},
		"an older version":    {`{"done":true,"latest":0}`, page, 409},
	} {
		if rec := do(app, "PATCH", p, c.body, c.hdr...); rec.Code != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := do(app, "PATCH", p, `{"done":true,"latest":1}`, page...); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"done":true`) {
		t.Fatalf("done: %d %s", rec.Code, rec.Body)
	}
	if got, _ := a.Store.Get(m.ID); !got.Done || !got.Updated.Equal(m.Updated) {
		t.Errorf("stored: done %v, updated %v (was %v)", got.Done, got.Updated, m.Updated)
	}
	for _, u := range []string{"/api/artifacts", "/api/artifacts?limit=50&status=done"} {
		if rec := do(app, "GET", u, ""); !strings.Contains(rec.Body.String(), `"done":true`) {
			t.Errorf("%s: %s", u, rec.Body)
		}
	}
	if rec := do(app, "GET", "/api/artifacts?limit=50", ""); !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Errorf("off the list: %s", rec.Body)
	}
	if text, _ := call(t, mcpClient(t, a), "list_artifacts", map[string]any{}); !strings.Contains(text, `"done":true`) {
		t.Errorf("MCP: %s", text)
	}
	// Back again: no version needed
	if rec := do(app, "PATCH", p, `{"done":false}`, page...); rec.Code != 200 {
		t.Errorf("undone: %d %s", rec.Code, rec.Body)
	}
	do(app, "PATCH", p, `{"done":true,"latest":1}`, page...)
	body, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"a.html": "y"})
	post(app, body, ct, bot1...)
	if got, _ := a.Store.Get(m.ID); got.Done || got.Version != 2 {
		t.Errorf("a new version: done %v v%d", got.Done, got.Version)
	}
}

// Kept is the owner's, as done. A new version stays there, unread, and only the owner is told how many are.
func TestKept(t *testing.T) {
	a, app := botApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Bot")+r.Header.Get("X-Member") == "", nil }
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	var out struct{ Artifact *store.Meta }
	if rec := post(app, body, ct, bot1...); json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Artifact == nil {
		t.Fatal(rec.Body)
	}
	m := out.Artifact
	p := "/api/artifacts/" + m.ID + "/kept"
	for name, c := range map[string]struct {
		body string
		hdr  []string
		code int
	}{
		"a bot, even its own": {`{"kept":true}`, append(slices.Clone(bot1), page...), 403},
		"another member":      {`{"kept":true}`, append([]string{"X-Member", "1"}, page...), 403},
		"not the page":        {`{"kept":true}`, nil, 403},
		"no kept":             {`{}`, page, 400},
	} {
		if rec := do(app, "PATCH", p, c.body, c.hdr...); rec.Code != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := do(app, "PATCH", p, `{"kept":true}`, page...); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"kept":true`) {
		t.Fatalf("kept: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"a.html": "y"})
	post(app, body, ct, bot1...)
	if got, _ := a.Store.Get(m.ID); !got.Kept || got.Version != 2 {
		t.Errorf("a new version: kept %v v%d", got.Kept, got.Version)
	}
	for u, want := range map[string]string{"": `"total":1`, "&status=inbox": `"total":0`, "&status=kept": `"total":1`, "&status=done": `"total":0`} {
		if rec := do(app, "GET", "/api/artifacts?limit=50"+u, ""); !strings.Contains(rec.Body.String(), want) || !strings.Contains(rec.Body.String(), `"kept_unread":1`) {
			t.Errorf("%q: %s", u, rec.Body)
		}
	}
	if rec := do(app, "GET", "/api/artifacts?limit=50&status=kept", "", bot1...); !strings.Contains(rec.Body.String(), `"kept":true`) || strings.Contains(rec.Body.String(), "unread") {
		t.Errorf("a bot is told what is unread: %s", rec.Body)
	}
	if text, _ := call(t, mcpClient(t, a), "list_artifacts", map[string]any{}); !strings.Contains(text, `"kept":true`) {
		t.Errorf("MCP: %s", text)
	}
	if rec := do(app, "PATCH", p, `{"kept":false}`, page...); rec.Code != 200 || strings.Contains(rec.Body.String(), `"kept":true`) {
		t.Errorf("back: %d %s", rec.Code, rec.Body)
	}
}

// The artifact says what's related to it both ways, of what the asker sees
func TestRelatedRows(t *testing.T) {
	_, app := botApp(t)
	x := publish(t, app, "", map[string]string{"a.html": "x"})
	body, ct := multipartBody(t, map[string]string{"title": "names x", "related": x.ID}, map[string]string{"b.html": "x"})
	y := publishOK(t, app, body, ct)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/api/artifacts/"+x.ID, nil))
	var got struct{ Related []relatedRow }
	if json.Unmarshal(rec.Body.Bytes(), &got); len(got.Related) != 1 || got.Related[0].ID != y.ID || got.Related[0].Title != "names x" {
		t.Errorf("related: %s", rec.Body)
	}
}
