package main

import (
	"os"
	"testing"
)

// One data folder, one artitail; and only this user can look into it
func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o755) // made by an older version
	f, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Errorf("data folder: %v", st.Mode())
	}
	if g, err := lockDir(dir); err == nil {
		g.Close()
		t.Fatal("locked twice")
	}
	f.Close()
	if g, err := lockDir(dir); err != nil {
		t.Errorf("not free after close: %v", err)
	} else {
		g.Close()
	}
}
