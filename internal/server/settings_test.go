package server

import (
	"os"
	"strings"
	"testing"

	"artitail/internal/store"
)

// A settings file that can't be read stops a change, with a word why, instead of writing the other switches off
func TestSettingsUnreadable(t *testing.T) {
	a, app, _ := askApp(t, askInit+"\n"+askDone)
	a.Settings.Update(func(s *store.Settings) { s.Share, s.Ask = true, false })
	os.Chmod(a.Settings.Path, 0o200) // can't be read
	t.Cleanup(func() { os.Chmod(a.Settings.Path, 0o600) })
	if res, _ := ask(app, "/api/ask", `{"on":true}`); res.Code != 500 || strings.TrimSpace(res.Body.String()) != diskErrMsg.Ja {
		t.Errorf("%d %s", res.Code, res.Body)
	}
	os.Chmod(a.Settings.Path, 0o600)
	if s := a.Settings.Load(); !s.Share || s.Ask {
		t.Errorf("%+v", s)
	}
}
