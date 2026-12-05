package main

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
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
	if rr.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("UI must revalidate: %v", rr.Header())
	}
}

func TestUICSPFetchesFiles(t *testing.T) {
	a, _, _ := newTestApp(t)
	csp := a.uiCSP()
	if !strings.Contains(csp, "connect-src 'self' "+a.filesURL+";") || strings.Contains(csp, "blob:") {
		t.Errorf("csp: %s", csp)
	}
}
