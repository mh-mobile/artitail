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
	if !strings.Contains(csp, "connect-src 'self' "+a.filesURL+";") || strings.Contains(csp, "blob:") {
		t.Errorf("csp: %s", csp)
	}
}

// A key that no longer matches would leave <script src> in the page: uiCSP would then hash an empty script
// and TestUICSPMatchesScript would still pass on a page that does nothing.
func TestUIAssembled(t *testing.T) {
	page := string(indexHTML)
	if strings.Count(page, "<style>") != 1 || strings.Count(page, "<script") != 1 || strings.Contains(page, "app.js") || strings.Contains(page, "app.css") {
		t.Fatal("ui/app.css or ui/app.js not put into the page")
	}
	_, rest, _ := strings.Cut(page, "<script>")
	if script, _, _ := strings.Cut(rest, "</script>"); script != "\n"+appJS {
		t.Error("the page's script isn't ui/app.js")
	}
	if strings.Contains(appJS, "</script") || strings.Contains(appCSS, "</style") {
		t.Error("ui/app.js or ui/app.css would end its tag early")
	}
}
