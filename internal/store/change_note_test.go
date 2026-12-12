package store

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestChangeNoteVersionsAndBackup(t *testing.T) {
	s := newTestStore(t)
	put := func(in *Meta) (*Meta, error) {
		return s.Publish(in, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	}
	first, err := put(&Meta{ChangeNote: "初版", RequestID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	again, err := put(&Meta{ChangeNote: "ignored retry", RequestID: "one"})
	if err != nil || again.ID != first.ID || again.Versions[0].ChangeNote != "初版" {
		t.Fatalf("retry: %+v %v", again, err)
	}
	second, err := put(&Meta{ID: first.ID, ChangeNote: strings.Repeat("あ", 200), BaseVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	third, err := put(&Meta{ID: first.ID, BaseVersion: 2})
	if err != nil || third.Versions[2].ChangeNote != "" || third.Versions[0].ChangeNote != "初版" {
		t.Fatalf("inherit: %+v %v", third, err)
	}
	for _, note := range []string{strings.Repeat("あ", 201), "a\nb", "a\rb", "a\tb", "a\x00b", "a\u2028b", string([]byte{255})} {
		if _, err := put(&Meta{ID: first.ID, ChangeNote: note}); err == nil {
			t.Errorf("accepted %q", note)
		}
	}
	if m, _ := s.Get(first.ID); m.Version != 3 {
		t.Fatal("invalid publish changed version")
	}
	var b bytes.Buffer
	if _, err := s.Export(&b); err != nil {
		t.Fatal(err)
	}
	restored := newTestStore(t)
	r, err := restored.Import(bytes.NewReader(b.Bytes()), int64(b.Len()), true)
	if err != nil || len(r.Added) != 1 || len(r.Failed) != 0 {
		t.Fatalf("restore: %+v %v", r, err)
	}
	m, err := restored.Get(first.ID)
	if err != nil || m.Versions[1].ChangeNote != second.Versions[1].ChangeNote || m.Versions[2].ChangeNote != "" {
		t.Fatalf("notes lost: %+v %v", m, err)
	}
	m.Versions[0].ChangeNote = strings.Repeat("x", 201)
	if checkMeta(m) == nil {
		t.Fatal("import validation accepts long note")
	}
}
