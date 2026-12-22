package store

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func jpegOf(w, h int) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return b.Bytes()
}

func commentFiles(s *Store, id string) []string {
	var out []string
	ents, _ := os.ReadDir(filepath.Join(s.dir, id, commentDir))
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// Pictures go in with their comment and out with it; a comment refused leaves none.
func TestCommentImages(t *testing.T) {
	s := newTestStore(t)
	id := publish(t, s, "", map[string]string{"a.html": "x"}).ID
	a, b := jpegOf(3, 2), jpegOf(2, 3)
	var p bytes.Buffer
	png.Encode(&p, image.NewGray(image.Rect(0, 0, 2, 2)))
	for name, c := range map[string]struct {
		v    int
		text string
		pics [][]byte
		want error
	}{
		"five":             {1, "x", [][]byte{a, a, a, a, a}, ErrCommentImage},
		"a PNG":            {1, "x", [][]byte{a, p.Bytes()}, ErrCommentImage},
		"not a picture":    {1, "x", [][]byte{[]byte("<script>")}, ErrCommentImage},
		"too many bytes":   {1, "x", [][]byte{append(slices.Clone(a), make([]byte, CommentImageMax)...)}, ErrCommentImage},
		"too wide":         {1, "x", [][]byte{jpegOf(commentImageMaxSide+1, 1)}, ErrCommentImage},
		"no such version":  {2, "x", [][]byte{a}, ErrNotFound},
		"nothing in it":    {1, " ", nil, ErrCommentText},
		"a text too long":  {1, string(make([]byte, CommentMaxText+1)), [][]byte{a}, ErrCommentText},
		"no such artifact": {0, "x", [][]byte{a}, ErrNotFound},
	} {
		if _, err := s.AddComment(id, "", c.v, Spot{}, c.text, "me", c.pics...); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if f := commentFiles(s, id); f != nil {
		t.Fatalf("left by refused comments: %v", f)
	}
	m, err := s.AddComment(id, "", 1, Spot{}, "", "me", a, b) // pictures alone say enough
	if err != nil || m.Comments[0].Images != 2 {
		t.Fatalf("%v %+v", err, m)
	}
	cid := m.Comments[0].ID
	if got, err := s.CommentImage(m, cid, 2); err != nil || !bytes.Equal(got, b) {
		t.Errorf("the second: %v", err)
	}
	for _, n := range []int{-1, 0, 3} {
		if _, err := s.CommentImage(m, cid, n); !errors.Is(err, ErrNotFound) {
			t.Errorf("picture %d: %v", n, err)
		}
	}
	if _, err := s.DeleteComment(id, cid); err != nil || commentFiles(s, id) != nil {
		t.Errorf("deleted: %v, left %v", err, commentFiles(s, id))
	}
}

// At the start: the pictures no comment lists go, the others and what the store didn't make stay.
func TestSweepCommentImages(t *testing.T) {
	s := newTestStore(t)
	id := publish(t, s, "", map[string]string{"a.html": "x"}).ID
	m, _ := s.AddComment(id, "", 1, Spot{}, "x", "me", jpegOf(1, 1))
	own := m.Comments[0].ID + "-1.jpg"
	for _, n := range []string{m.Comments[0].ID + "-2.jpg", own + ".tmp", "00000000-1.jpg", "mine.txt"} {
		os.WriteFile(filepath.Join(s.dir, id, commentDir, n), nil, 0o600)
	}
	if _, err := NewStore(s.dir); err != nil {
		t.Fatal(err)
	}
	want := []string{own, "mine.txt"}
	if slices.Sort(want); !slices.Equal(commentFiles(s, id), want) {
		t.Errorf("left %v", commentFiles(s, id))
	}
}

// A backup has the pictures, and they come back only with the owner's comments.
func TestBackupCommentImages(t *testing.T) {
	s := newTestStore(t)
	id := publish(t, s, "", map[string]string{"a.html": "x"}).ID
	pic := jpegOf(5, 4)
	m, _ := s.AddComment(id, "", 1, Spot{}, "", "me", pic)
	cid := m.Comments[0].ID
	var z bytes.Buffer
	if _, err := s.Export(&z); err != nil {
		t.Fatal(err)
	}
	for _, keep := range []bool{true, false} {
		d := newTestStore(t)
		res, err := d.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), keep)
		if err != nil || len(res.Added) != 1 {
			t.Fatalf("%v %+v", err, res)
		}
		got, _ := d.Get(id)
		if !keep {
			if len(got.Comments) != 0 || commentFiles(d, id) != nil {
				t.Errorf("someone else's: %+v %v", got.Comments, commentFiles(d, id))
			}
		} else if b, err := d.CommentImage(got, cid, 1); err != nil || !bytes.Equal(b, pic) {
			t.Errorf("back: %v", err)
		}
	}
	// Unreadable ones: the backup says so, and can still be read in
	os.Remove(filepath.Join(s.dir, id, commentDir, cid+"-1.jpg"))
	s.AddComment(id, "", 1, Spot{}, "words", "me")
	z.Reset()
	if _, err := s.Export(&z); !errors.As(err, new(ErrLeftOut)) {
		t.Errorf("a picture gone, not said: %v", err)
	}
	d := newTestStore(t)
	if res, err := d.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true); err != nil || len(res.Added) != 1 {
		t.Errorf("%v %+v", err, res)
	} else if got, _ := d.Get(id); len(got.Comments) != 1 || got.Comments[0].Text != "words" {
		t.Errorf("%+v", got.Comments)
	}
	// A crafted one: the pictures it counts must be there, and be pictures
	c := Comment{ID: "0123abcd", Version: 1, Text: "t", Images: 1}
	for name, e := range map[string]map[string]string{
		"missing":       {},
		"not a picture": {badID + "/comments/0123abcd-1.jpg": "<html>"},
	} {
		e[badID+"/meta.json"] = backupMeta(badID, func(m *Meta) { m.Comments = []Comment{c} }, "a.html")
		e[badID+"/v1/a.html"] = "x"
		b := buildZip(e)
		d := newTestStore(t)
		if res, err := d.Import(bytes.NewReader(b), int64(len(b)), true); err != nil || len(res.Failed) != 1 {
			t.Errorf("%s: %v %+v", name, err, res)
		}
	}
}
