package main

import (
	"testing"
)

// One data folder, one artitail
func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	f, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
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
