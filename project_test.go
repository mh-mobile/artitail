package main

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProjects(t *testing.T) {
	a, app, _ := newTestApp(t)
	pub := func(f map[string]string) *Meta {
		body, ct := multipartBody(t, f, map[string]string{"index.html": "x"})
		return publishOK(t, app, body, ct)
	}
	m1 := pub(map[string]string{"title": "a", "project": " artitail "})
	if m1.Project != "artitail" {
		t.Fatalf("new: %q", m1.Project)
	}
	// Another spelling joins the existing project
	if m := pub(map[string]string{"title": "b", "project": "ArtiTail"}); m.Project != "artitail" {
		t.Fatalf("spelling: %q", m.Project)
	}
	none := pub(map[string]string{"title": "c"})
	if none.Project != "" {
		t.Fatalf("default: %q", none.Project)
	}
	// A new version from another repository does not move it
	if m := pub(map[string]string{"id": m1.ID, "project": "other"}); m.Version != 2 || m.Project != "artitail" {
		t.Fatalf("new version: %+v", m)
	}
	for _, bad := range []string{"a\tb", strings.Repeat("p", 65)} {
		body, ct := multipartBody(t, map[string]string{"title": "x", "project": bad}, map[string]string{"index.html": "x"})
		if rec := post(app, body, ct); rec.Code != 400 {
			t.Errorf("project %q: %d", bad, rec.Code)
		}
	}

	list := func(q, project string) int {
		l, err := a.store.List(q, "", project)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if list("", "ARTITAIL") != 2 || list("", "other") != 0 || list("", "") != 3 || list("artitail", "") != 2 {
		t.Fatal("list filter")
	}

	patch := func(body string) int {
		r := httptest.NewRequest("PATCH", "/api/artifacts/"+none.ID, strings.NewReader(body))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec.Code
	}
	if c := patch(`{"project":"Artitail"}`); c != 200 {
		t.Fatalf("move: %d", c)
	}
	if m, _ := a.store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("moved: %q", m.Project)
	}
	if c := patch(`{"project":"x\u0000"}`); c != 400 {
		t.Fatalf("bad move: %d", c)
	}
	if c := patch(`{"title":"t"}`); c != 200 {
		t.Fatal("title edit")
	}
	if m, _ := a.store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("an edit without project moved it: %q", m.Project)
	}
	patch(`{"project":""}`)
	if m, _ := a.store.Get(none.ID); m.Project != "" {
		t.Fatalf("clear: %q", m.Project)
	}
}

// An artifact can change its own project's case; a restored one joins the spelling here.
func TestProjectSpellingNotItself(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "a", "project": "artitail"}, map[string]string{"index.html": "x"})
	m := publishOK(t, app, body, ct)
	p := "ArtiTail"
	if e, err := a.store.Edit(m.ID, nil, nil, nil, &p); err != nil || e.Project != "ArtiTail" {
		t.Errorf("its own case: %v %+v", err, e)
	}
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, func(m *Meta) { m.Project = "ARTITAIL" }, "index.html"), badID + "/v1/index.html": "x"})
	if _, err := a.store.Import(bytes.NewReader(z), int64(len(z))); err != nil {
		t.Fatal(err)
	}
	if r, _ := a.store.Get(badID); r == nil || r.Project != "ArtiTail" {
		t.Errorf("restored: %+v", r)
	}
}
