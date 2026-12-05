package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// One version as a zip of plain files, in a folder named after the title.
func TestZipVersion(t *testing.T) {
	a, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": ` a/b:"c"` + "\n"}, map[string]string{"index.html": "<p>1", "img/x.png": "png"})
	m := publishOK(t, app, body, ct)
	body, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2"})
	publishOK(t, app, body, ct)

	rec := do(app, "GET", "/api/artifacts/"+m.ID+"/versions/1/zip", "", "Sec-Fetch-Site", "same-origin")
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %v", rec.Code, rec.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	if want := []string{"a-b--c-/img/x.png", "a-b--c-/index.html"}; !slices.Equal(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	for _, f := range z.File { // v1's files, not the latest
		if strings.HasSuffix(f.Name, "index.html") {
			r, _ := f.Open()
			if b, _ := io.ReadAll(r); string(b) != "<p>1" {
				t.Errorf("index.html = %q", b)
			}
		}
	}
	for u, want := range map[string]int{"/versions/9/zip": 404, "/versions/0/zip": 404, "/versions/x/zip": 404} {
		if rec := do(app, "GET", "/api/artifacts/"+m.ID+u, ""); rec.Code != want {
			t.Errorf("%s: %d", u, rec.Code)
		}
	}
	if rec := do(app, "GET", "/api/artifacts/"+m.ID+"/versions/1/zip", "", "Sec-Fetch-Site", "cross-site"); rec.Code != 403 {
		t.Errorf("cross-site: %d", rec.Code)
	}

	// A file gone midway: the connection is cut, not a zip that looks complete
	os.Remove(filepath.Join(a.store.dir, m.ID, "v1", "index.html"))
	srv := httptest.NewServer(app)
	defer srv.Close()
	r, _ := http.NewRequest("GET", srv.URL+"/api/artifacts/"+m.ID+"/versions/1/zip", nil)
	r.Host = "example.com"
	if res, err := http.DefaultClient.Do(r); err == nil {
		if _, rerr := io.ReadAll(res.Body); rerr == nil { // a browser would call that download finished
			t.Error("a broken version's zip ended as if complete")
		}
	}

	// ?download on the files origin: saved as the file it is, never rendered, no name in the header
	rec = do(files, "GET", "/"+m.ID+"/v1/img/x.png?download", "")
	if rec.Header().Get("Content-Disposition") != "attachment" || rec.Body.String() != "png" {
		t.Errorf("download: %v %q", rec.Header(), rec.Body)
	}
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{"": "id", " .. ": "id", "日本語 の題": "日本語 の題", "a/b\\c": "a-b-c", strings.Repeat("あ", 100): strings.Repeat("あ", 80)} {
		if got := folderName(in, "id"); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUICSPFetchesFiles(t *testing.T) {
	a, _, _ := newTestApp(t)
	csp := a.uiCSP()
	if !strings.Contains(csp, "connect-src 'self' "+a.filesURL+";") || strings.Contains(csp, "blob:") {
		t.Errorf("csp: %s", csp)
	}
}

func publishOK(t *testing.T, app http.Handler, body io.Reader, ct string) *Meta {
	t.Helper()
	rec := post(app, body, ct)
	var out struct{ Artifact *Meta }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Artifact == nil {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	return out.Artifact
}
