package store

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// A board is read on every request: what is refused costs little, and the largest one drawn is read in a few MB.
func TestParseBoardCost(t *testing.T) {
	alloc := func(b []byte) uint64 { // the bytes read from the file aren't counted
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		ParseBoard(b)
		runtime.ReadMemStats(&m1)
		return m1.TotalAlloc - m0.TotalAlloc
	}
	var empty, keys, big strings.Builder
	empty.WriteString(`{"nodes":[`) // 2 MB of {}: refused at the 2,001st
	for empty.Len() < BoardMax-10 {
		empty.WriteString(`{},`)
	}
	empty.WriteString(`{}]}`)
	keys.WriteString(`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1`) // a node with 2 MB of keys
	for i := 0; keys.Len() < BoardMax-20; i++ {
		fmt.Fprintf(&keys, `,"%x":0`, i)
	}
	keys.WriteString(`}]}`)
	big.WriteString(`{"nodes":[`) // the largest drawn: 2,000 notes of 250 characters, 4,000 edges
	for i := range 2000 {
		fmt.Fprintf(&big, `%s{"id":"n%d","type":"text","x":%d,"y":%d,"width":200,"height":100,"text":"%s"}`, map[bool]string{true: ",", false: ""}[i > 0], i, i%50*250, i/50*150, strings.Repeat("あ", 250))
	}
	big.WriteString(`],"edges":[`)
	for i := range 4000 {
		fmt.Fprintf(&big, `%s{"id":"e%d","fromNode":"n%d","toNode":"n%d"}`, map[bool]string{true: ",", false: ""}[i > 0], i, i%2000, (i*7+1)%2000)
	}
	big.WriteString(`]}`)
	if _, err := ParseBoard([]byte(big.String())); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		b   string
		max uint64
	}{"2 MB of {}": {empty.String(), 1 << 20}, "a node's 2 MB of keys": {keys.String(), 1 << 20}, "the largest drawn": {big.String(), 24 << 20}} {
		a := alloc([]byte(c.b))
		if a > c.max {
			t.Errorf("%s (%d bytes): %d KB read, %d KB at most", name, len(c.b), a>>10, c.max>>10)
		}
	}
}
