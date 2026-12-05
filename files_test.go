package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceView(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "S"}, map[string]string{"index.html": "<script>alert(1)</script>", "x.bin": "a\x00b"})
	var got struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
	get := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		files.ServeHTTP(rec, httptest.NewRequest("GET", "/"+got.Artifact.ID+"/v1/"+name+"?source", nil))
		return rec
	}
	rec := get("index.html")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "<script>") || !strings.Contains(rec.Body.String(), "&lt;script&gt;alert(1)") {
		t.Fatalf("source not escaped: %d %s", rec.Code, rec.Body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox;") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("csp: %q", csp)
	}
	if rec := get("x.bin"); rec.Code != 415 {
		t.Fatalf("binary: %d", rec.Code)
	}
}
