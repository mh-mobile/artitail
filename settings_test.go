package main

import (
	"path/filepath"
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
