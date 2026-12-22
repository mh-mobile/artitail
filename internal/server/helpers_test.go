package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"strings"
	"testing"

	"artitail/internal/store"
)

func newTestApp(t *testing.T) (*App, http.Handler, http.Handler) {
	s, err := store.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Store: s, AppURL: "http://example.com", FilesURL: "http://example.com:8081"}
	return a, a.Handler(nil), a.FilesHandler()
}

func multipartBody(t *testing.T, fields map[string]string, files map[string]string) (*bytes.Buffer, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	for name, content := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
		p, _ := w.CreatePart(h)
		io.WriteString(p, content)
	}
	w.Close()
	return &b, w.FormDataContentType()
}

func post(h http.Handler, body io.Reader, ct string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/artifacts", body)
	r.Header.Set("Content-Type", ct)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func publishOK(t *testing.T, app http.Handler, body io.Reader, ct string) *store.Meta {
	t.Helper()
	rec := post(app, body, ct)
	var out struct{ Artifact *store.Meta }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Artifact == nil {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	return out.Artifact
}

// What the ArtiTail page sends; share links are made from it only
var page = []string{"Sec-Fetch-Site", "same-origin", "Content-Type", "application/json"}

func do(h http.Handler, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// theOwner makes every request the owner's (the import is theirs only)
func theOwner(*http.Request) (bool, error) { return true, nil }

// toolOrSkip is the path of a program a test needs. Without it the test is skipped, or fails where none may be
// (ARTITAIL_STRICT=1: the release's gate, scripts/release.sh).
func toolOrSkip(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil && os.Getenv("ARTITAIL_STRICT") != "" {
		t.Fatalf("%s is not installed (ARTITAIL_STRICT is set)", name)
	} else if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return p
}
