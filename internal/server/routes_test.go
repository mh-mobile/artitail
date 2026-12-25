package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"artitail/internal/store"
)

// Every route that writes, sent the same request twice (its answer lost, then asked again): the first changes what is
// kept, the second nothing. A route added goes in here: once, or why it may be done twice.
func TestWritesHappenOnce(t *testing.T) {
	type req struct {
		path, body string
		hdr        []string
	}
	once := map[string]func(t *testing.T, a *App, app http.Handler, m *store.Meta) req{
		"POST /api/artifacts": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			b, ct := multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"a.html": "3"})
			return req{"/api/artifacts", b.String(), []string{"Content-Type", ct, "Idempotency-Key", "k"}}
		},
		"PATCH /api/artifacts/{id}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID, `{"title":"new","tags":["b","c"],"tags_was":["a","b"]}`, nil}
		},
		"DELETE /api/artifacts/{id}/versions/{v}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/versions/1", "", nil}
		},
		"DELETE /api/artifacts/{id}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "?latest=2", "", nil}
		},
		"POST /api/artifacts/{id}/comments": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/comments", `{"id":"0000000b","version":2,"text":"two"}`, nil}
		},
		"PATCH /api/artifacts/{id}/comments/{cid}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/comments/" + m.Comments[0].ID, `{"done":true}`, nil}
		},
		"DELETE /api/artifacts/{id}/comments/{cid}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/comments/" + m.Comments[0].ID, "", nil}
		},
		"PATCH /api/artifacts/{id}/done": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/done", `{"done":true,"latest":2}`, nil}
		},
		"PATCH /api/artifacts/{id}/kept": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/kept", `{"kept":true}`, nil}
		},
		"POST /api/artifacts/{id}/seen": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/seen", `{"version":2}`, nil}
		},
		"POST /api/trash/{key}/restore": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/trash/" + trashed(t, a, m) + "/restore", "{}", nil}
		},
		"DELETE /api/trash/{key}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/trash/" + trashed(t, a, m), "", nil}
		},
		"POST /api/artifacts/{id}/shares": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/artifacts/" + m.ID + "/shares", `{"days":7}`, append([]string{"Idempotency-Key", "k"}, page...)}
		},
		"PATCH /api/shares/{token}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/shares/" + makeShare(t, app, m.ID, `{"days":7}`).Token, `{"note":"n"}`, nil}
		},
		"DELETE /api/shares/{token}": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/shares/" + makeShare(t, app, m.ID, `{"days":7}`).Token, "", nil}
		},
		"POST /api/colors": func(t *testing.T, a *App, app http.Handler, m *store.Meta) req {
			return req{"/api/colors", `{"kind":"html","color":"#112233"}`, nil}
		},
	}
	twice := map[string]string{ // why it may be
		"POST /api/ask": "a switch, set to what is said",
		"POST /api/artifacts/{id}/versions/{v}/ask": "an answer, kept nowhere",
		"POST /api/export":                          "reads",
		"POST /api/import":                          "what is there already is left as it is (TestSameAs)",
		"POST /api/artifacts/{id}/send":             "the comments wait once each, in memory",
		"POST /api/agents/stop":                     "a switch, in memory",
		"POST /api/push":                            "a phone's token, kept once",
		"POST /api/share":                           "a switch, set to what is said",
	}
	files, _ := filepath.Glob("*.go")
	route := regexp.MustCompile(`\bmux\.Handle(?:Func)?\(([^,]+),`)
	other := map[string]string{ // no method and path written there
		"commentImageRoute": "GET", "p": "GET (ui.go: the page's files)", `"/mcp"`: "MCP: its tools take request_id (mcp_test.go)",
	}
	found := map[string]bool{}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, r := range route.FindAllStringSubmatch(string(b), -1) {
			p := strings.Trim(r[1], `"`)
			if strings.HasPrefix(r[1], `"GET `) || other[r[1]] != "" {
				continue
			}
			found[p] = true
			if (once[p] == nil) == (twice[p] == "") {
				t.Errorf("%s (%s): neither tested here nor said why it may be done twice", p, f)
			}
		}
	}
	for r := range twice {
		if !found[r] {
			t.Errorf("%s: no such route", r)
		}
	}
	for r, of := range once {
		t.Run(r, func(t *testing.T) {
			if !found[r] {
				t.Fatal("no such route")
			}
			a, app, _ := newShareApp(t)
			a.Settings = &store.SettingsFile{Path: filepath.Join(a.Store.Dir(), ".settings.json")}
			b, ct := multipartBody(t, map[string]string{"tags": "a,b"}, map[string]string{"a.html": "1"})
			var out struct{ Artifact store.Meta }
			json.Unmarshal(post(app, b, ct).Body.Bytes(), &out)
			id := out.Artifact.ID
			publish(t, app, id, map[string]string{"a.html": "2"})
			m, err := a.Store.AddComment(id, "", 1, store.Spot{}, "one", "me")
			if err != nil {
				t.Fatal(err)
			}
			q := of(t, a, app, m)
			if q.hdr == nil {
				q.hdr = page
			}
			method, _, _ := strings.Cut(r, " ")
			was := kept(t, a)
			first := do(app, method, q.path, q.body, q.hdr...)
			now := kept(t, a)
			if first.Code >= 300 || now == was {
				t.Fatalf("not done: %d %s", first.Code, first.Body)
			}
			if again := do(app, method, q.path, q.body, q.hdr...); again.Code >= 500 || kept(t, a) != now {
				t.Errorf("done twice: %d %s", again.Code, again.Body)
			}
		})
	}
}

func trashed(t *testing.T, a *App, m *store.Meta) string {
	t.Helper()
	if err := a.Store.Delete(m.ID, m.Version); err != nil {
		t.Fatal(err)
	}
	l, err := a.Store.Trash()
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	return l[0].Key
}

// kept is the sum of every file kept: its name and what it holds
func kept(t *testing.T, a *App) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(a.Store.Dir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		fmt.Fprintf(h, "%q %q\n", p, b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
