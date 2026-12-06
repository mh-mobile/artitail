package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"
)

// The bundled mermaid runs on pages people open, so it is pinned: upstream's mermaid@12.3.0 dist/mermaid.min.js,
// byte for byte (as published on npm). A changed file fails here; an update changes the file, mermaidJS and
// this hash together.
func TestMermaidPinned(t *testing.T) {
	const want = "336df803d87a38b70a01e736e666c8f7601d2ce42f5e47c8fafe5d721074b9a3"
	if mermaidJS != "mermaid-12.3.0.min.js" {
		t.Errorf("mermaidJS is %s: update the hash with it", mermaidJS)
	}
	r, err := gzip.NewReader(bytes.NewReader(mermaidGz))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		t.Errorf("mermaid is %s, pinned %s", got, want)
	}
}
