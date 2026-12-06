package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Turning one switch keeps the other
func TestSettingsKeepEachOther(t *testing.T) {
	f := &settingsFile{path: filepath.Join(t.TempDir(), "s.json")}
	f.Update(func(s *Settings) { s.Ask = true })
	f.Update(func(s *Settings) { s.Share = true })
	f.Update(func(s *Settings) { s.Share = false })
	if s := f.Load(); !s.Ask || s.Share {
		t.Fatalf("%+v", s)
	}
}

// A settings file that can't be read stops a change, with a word why, instead of writing the other switches off
func TestSettingsUnreadable(t *testing.T) {
	a, app, _ := askApp(t, askInit+"\n"+askDone)
	a.settings.Update(func(s *Settings) { s.Share, s.Ask = true, false })
	os.Chmod(a.settings.path, 0o200) // can't be read
	t.Cleanup(func() { os.Chmod(a.settings.path, 0o600) })
	if res, _ := ask(app, "/api/ask", `{"on":true}`); res.Code != 500 || !strings.Contains(res.Body.String(), "設定ファイルを読み書きできません") {
		t.Errorf("%d %s", res.Code, res.Body)
	}
	os.Chmod(a.settings.path, 0o600)
	if s := a.settings.Load(); !s.Share || s.Ask {
		t.Errorf("%+v", s)
	}
}
