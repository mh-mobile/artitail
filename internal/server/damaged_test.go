package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// Failed handshakes with the share node, which the internet can make at will, are a few lines an hour in the log.
func TestShareNodeLogsLittle(t *testing.T) {
	l := captureLog(t)
	cert := httptest.NewUnstartedServer(nil)
	cert.StartTLS()
	defer cert.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &ShareNode{Settings: &store.SettingsFile{Path: filepath.Join(t.TempDir(), "s.json")}, Handler: func(string) http.Handler { return http.NotFoundHandler() },
		Listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			return tls.NewListener(ln, &tls.Config{Certificates: cert.TLS.Certificates}), "https://share.example", func() {}, nil
		}}
	if err := n.Set(true); err != nil {
		t.Fatal(err)
	}
	defer n.Set(false)
	for range 5 * fewAnHour {
		c, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("not TLS at all\n"))
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		c.Read(make([]byte, 64)) // answered: its line is written, or about to be
		c.Close()
	}
	time.Sleep(200 * time.Millisecond)
	if n := strings.Count(l.String(), "TLS handshake error"); n < fewAnHour || n > 2*fewAnHour { // twice: over the turn of an hour
		t.Errorf("%d lines", n)
	}
	if !strings.Contains(l.String(), "left out of the log") {
		t.Error("not said that more were left out")
	}
	l2 := &fewLines{n: 99, hour: time.Now().Unix() / 3600}
	if l2.Write([]byte("http: panic serving x: y\n")); !strings.Contains(l.String(), "http: panic serving x") {
		t.Error("a panic left out")
	}
}

// Damaged settings: a switch says which file to mend, and leaves it.
func TestDamagedSaidOverHTTP(t *testing.T) {
	a, app, _ := askApp(t, "")
	f := filepath.Join(t.TempDir(), "s.json")
	os.WriteFile(f, []byte("{"), 0o600)
	a.Settings = &store.SettingsFile{Path: f}
	for path, body := range map[string]string{"/api/ask": `{"on":true}`, "/api/colors": `{"kind":"html","color":"#112233"}`} {
		if rec := do(app, "POST", path, body, "Content-Type", "application/json", "Sec-Fetch-Site", "same-origin"); rec.Code != 400 || !strings.Contains(rec.Body.String(), ".settings.json") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	on := filepath.Join(t.TempDir(), "on.json")
	a.Share = testShareNode(on)
	if err := a.Share.Set(true); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(on, []byte("{"), 0o600)
	a.Shares, _ = LoadShares(filepath.Join(t.TempDir(), "shares.json"))
	app = a.Handler(nil)
	for _, on := range []string{"false", "true"} { // off: it is off, and said so; on: refused
		rec := do(app, "POST", "/api/share", `{"on":`+on+`}`, "Content-Type", "application/json", "Sec-Fetch-Site", "same-origin")
		if want := map[string]int{"false": 500, "true": 400}[on]; rec.Code != want || !strings.Contains(rec.Body.String(), ".settings.json") || a.Share.Status().State != "off" ||
			strings.Contains(rec.Body.String(), "止めました") != (on == "false") {
			t.Errorf("share %s: %d %s", on, rec.Code, rec.Body)
		}
	}
	if b, _ := os.ReadFile(on); string(b) != "{" {
		t.Errorf("written: %s", b)
	}
	if b, _ := os.ReadFile(f); !bytes.Equal(b, []byte("{")) {
		t.Errorf("written: %s", b)
	}
}
