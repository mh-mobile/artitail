package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// A retry of an upload made writes nothing: answered though the disk is full, which refuses another.
func TestUploadRetryOnFullDisk(t *testing.T) {
	a, app, _ := newTestApp(t)
	defer func(d int64) { store.DiskSpare = d }(store.DiskSpare)
	send := func(key string) int {
		body, ct := multipartBody(t, nil, map[string]string{"a.txt": "x"})
		return post(app, body, ct, "Idempotency-Key", key).Code
	}
	if c := send("k1"); c != 200 {
		t.Fatal(c)
	}
	store.DiskSpare = 1 << 62
	if c, d := send("k1"), send("k2"); c != 200 || d != http.StatusInsufficientStorage {
		t.Errorf("disk full: the retry %d, another %d", c, d)
	}
	if l, _ := a.Store.List("", "", ""); len(l) != 1 {
		t.Errorf("%d listed", len(l))
	}
}

// A retry of one that can't be read now (its meta.json damaged, a disk error) is the server's error, 500, from an
// agent's curl and the page alike: neither published again nor said to be gone; a comment sent again whose picture
// can't be read too, not said to have other contents.
func TestRetryOfOneUnreadable(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	send := func(hdr ...string) int {
		body, ct := multipartBody(t, nil, map[string]string{"a.txt": "x"})
		return post(app, body, ct, append(hdr, "Idempotency-Key", "k1")...).Code
	}
	if c := send(); c != 200 {
		t.Fatal(c)
	}
	l, _ := a.Store.List("", "", "")
	id := l[0].ID
	comment := func() int {
		b, _ := json.Marshal(map[string]any{"id": "0000000a", "version": 1, "text": "c", "images": [][]byte{jpegOf(2, 2)}})
		return do(app, "POST", "/api/artifacts/"+id+"/comments", string(b), page...).Code
	}
	if c := comment(); c != 200 {
		t.Fatal(c)
	}
	meta := filepath.Join(a.Store.Dir(), id, "meta.json")
	good, _ := os.ReadFile(meta)
	os.WriteFile(meta, []byte("{"), 0o600)
	if c, d := send(), send("Sec-Fetch-Site", "same-origin"); c != 500 || d != 500 {
		t.Errorf("meta.json damaged: an agent's retry %d, the page's %d", c, d)
	}
	os.WriteFile(meta, good, 0o600)
	os.Remove(filepath.Join(a.Store.Dir(), id, "comments", "0000000a-1.jpg"))
	if c := comment(); c != 500 {
		t.Errorf("its picture gone, the comment again: %d", c)
	}
	if l, _ := a.Store.List("", "", ""); len(l) != 1 {
		t.Errorf("%d listed", len(l))
	}
}

// An upload is bounded: in size, by the disk's free space, and in time without sending.
func TestUploadBounds(t *testing.T) {
	a, app, _ := newTestApp(t)
	defer func(m, d int64, i time.Duration) { uploadMax, store.DiskSpare, uploadIdle = m, d, i }(uploadMax, store.DiskSpare, uploadIdle)
	listed := func() int { l, _ := a.Store.List("", "", ""); return len(l) }

	uploadMax = 1 << 10
	body, ct := multipartBody(t, nil, map[string]string{"big.txt": strings.Repeat("x", 2<<10)})
	if rr := post(app, body, ct); rr.Code != http.StatusRequestEntityTooLarge || listed() != 0 {
		t.Errorf("too big: %d %s, %d listed", rr.Code, rr.Body, listed())
	}
	uploadMax = 8 << 30

	store.DiskSpare = 1 << 62
	body, ct = multipartBody(t, nil, map[string]string{"a.txt": "x"})
	if rr := post(app, body, ct); rr.Code != http.StatusInsufficientStorage || listed() != 0 {
		t.Errorf("disk full: %d, %d listed", rr.Code, listed())
	}
	store.DiskSpare = 2 << 30

	// Sends a part, then nothing: dropped, and nothing is published
	uploadIdle = 200 * time.Millisecond
	srv := httptest.NewServer(app)
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "POST /api/artifacts HTTP/1.1\r\nHost: example.com\r\nContent-Type: multipart/form-data; boundary=B\r\nContent-Length: 100000\r\n\r\n"+
		"--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhalf")
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	start := time.Now()
	line, _ := bufio.NewReader(c).ReadString('\n') // the server gives up on it and answers
	if d := time.Since(start); d > 3*time.Second || !strings.Contains(line, " 408 ") || listed() != 0 {
		t.Errorf("a stalled upload held on for %v (%q); %d listed", d, line, listed())
	}
	if left, _ := os.ReadDir(filepath.Join(a.Store.Dir(), ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// A retry of a publish made, its body stopped or cut short on the way, is answered 408 (not heard), not refused: the
// page and the app keep its key to send it again, and get the version it made
func TestUploadRetryCutShort(t *testing.T) {
	_, app, _ := newTestApp(t)
	defer func(i time.Duration) { uploadIdle = i }(uploadIdle)
	uploadIdle = 200 * time.Millisecond
	body, ct := multipartBody(t, nil, map[string]string{"a.txt": "x"})
	if rr := post(app, body, ct, "Idempotency-Key", "K", "Sec-Fetch-Site", "same-origin"); rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()
	for _, cut := range []bool{false, true} {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(c, "POST /api/artifacts HTTP/1.1\r\nHost: example.com\r\nSec-Fetch-Site: same-origin\r\nIdempotency-Key: K\r\nContent-Type: multipart/form-data; boundary=B\r\nContent-Length: 100000\r\n\r\n"+
			"--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhalf")
		if cut {
			c.(*net.TCPConn).CloseWrite()
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if line, _ := bufio.NewReader(c).ReadString('\n'); !strings.Contains(line, " 408 ") {
			t.Errorf("cut short %v: %q", cut, line)
		}
		c.Close()
	}
}

// An upload that fails on the disk doesn't tell the client where the data folder is
func TestUploadErrorNamesNoPath(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{strings.Repeat("n", 300) + ".html": "x"}) // too long a name for the disk
	rr := post(app, body, ct)
	if rr.Code < 400 || strings.Contains(rr.Body.String(), a.Store.Dir()) || strings.Contains(rr.Body.String(), "/") {
		t.Errorf("%d %s", rr.Code, rr.Body)
	}
}

// A field over 64 KB is refused, not cut (a cut can end mid-character and drop the rest unseen).
func TestUploadFieldTooLong(t *testing.T) {
	_, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"description": strings.Repeat("a", 64<<10+1)}, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != 400 || !strings.Contains(rec.Body.String(), `field "description" is too long`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	body, ct = multipartBody(t, map[string]string{"description": strings.Repeat("a", 60<<10)}, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != 200 {
		t.Errorf("60 KB: %d %s", rec.Code, rec.Body)
	}
}

// Deleting the whole artifact names the newest version the person saw: one published meanwhile (by an agent,
// while the dialog was open) is not deleted unseen.
func TestDeleteRefusesUnseenVersion(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "one"})
	publish(t, app, m.ID, map[string]string{"a.html": "two"})
	for q, want := range map[string]int{"": 400, "?latest=x": 400, "?latest=1": 409} {
		if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+q, ""); rec.Code != want {
			t.Errorf("%q: %d %s", q, rec.Code, rec.Body)
		}
	}
	if got, err := a.Store.Get(m.ID); err != nil || len(got.Versions) != 2 {
		t.Fatalf("deleted: %v", err)
	}
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=2", ""); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

// A form field that can't be read whole is an error, never saved cut short.
func TestUploadFieldReadError(t *testing.T) {
	a, app, _ := newTestApp(t)
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	p, _ := w.CreatePart(textproto.MIMEHeader{"Content-Disposition": []string{`form-data; name="title"`}, "Content-Transfer-Encoding": []string{"quoted-printable"}})
	io.WriteString(p, "Full title\x01 and more") // a control byte isn't quoted-printable: reading fails there
	p, _ = w.CreateFormFile("file", "index.html")
	io.WriteString(p, "x")
	w.Close()
	if rec := post(app, &b, w.FormDataContentType()); rec.Code != 400 {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if l, _ := a.Store.List("", "", ""); len(l) != 0 {
		t.Errorf("published as %q", l[0].Title)
	}
}

// postLong is post with a body whose length isn't said (curl's from a pipe), as a long one takes its turn
func postLong(h http.Handler, body *bytes.Buffer, ct string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/artifacts", io.MultiReader(body))
	r.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// A small one (a board saved) isn't behind long ones: it has turns of its own, a few too.
func TestSmallUploadBesideLongOnes(t *testing.T) {
	defer func(d time.Duration) { uploadWait = d }(uploadWait)
	uploadWait = 100 * time.Millisecond
	_, app, _ := newTestApp(t)
	fill := func(sem chan struct{}) func() {
		for range cap(sem) {
			sem <- struct{}{}
		}
		return func() {
			for range cap(sem) {
				<-sem
			}
		}
	}
	defer fill(uploadSem)()
	body, ct := multipartBody(t, nil, map[string]string{"b.canvas": `{"nodes":[],"edges":[]}`})
	if rec := post(app, body, ct); rec.Code != 200 {
		t.Errorf("a small one beside long ones: %d %s", rec.Code, rec.Body)
	}
	defer fill(smallSem)()
	body, ct = multipartBody(t, nil, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != 503 {
		t.Errorf("past the small ones' turns: %d", rec.Code)
	}
}

// Only a few uploads write at once; the others wait their turn (each is checked against the free space then).
func TestUploadsTakeTurns(t *testing.T) {
	a, app, _ := newTestApp(t)
	post := postLong
	for range cap(uploadSem) {
		uploadSem <- struct{}{}
	}
	done := make(chan int)
	go func() {
		body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
		done <- post(app, body, ct).Code
	}()
	free := func() {
		for len(uploadSem) > 0 {
			<-uploadSem
		}
	}
	defer free()
	select {
	case c := <-done:
		t.Fatalf("didn't wait: %d", c)
	case <-time.After(200 * time.Millisecond):
	}
	<-uploadSem
	if c := <-done; c != 200 {
		t.Errorf("after its turn: %d", c)
	}
	if l, _ := a.Store.List("", "", ""); len(l) != 1 {
		t.Errorf("%d published", len(l))
	}
}

// An upload that can't get a turn soon is told to try again later, instead of waiting silently.
func TestUploadWaitsAWhileOnly(t *testing.T) {
	defer func(d time.Duration) { uploadWait = d }(uploadWait)
	uploadWait = 100 * time.Millisecond
	_, app, _ := newTestApp(t)
	post := postLong
	for range cap(uploadSem) {
		uploadSem <- struct{}{}
	}
	defer func() {
		for len(uploadSem) > 0 {
			<-uploadSem
		}
	}()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
		done <- post(app, body, ct)
	}()
	select {
	case rec := <-done:
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), "もう一度") {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	case <-time.After(5 * time.Second):
		t.Error("still waiting")
	}
}

// keep_files over HTTP keeps the previous version's other files, as over MCP; without it, dropped names them.
func TestUploadKeepFilesAndDropped(t *testing.T) {
	_, app, _ := newTestApp(t)
	b, ct := multipartBody(t, map[string]string{"title": "t"}, map[string]string{"a.html": "a", "b.html": "b"})
	v1 := publishOK(t, app, b, ct)
	b, ct = multipartBody(t, map[string]string{"id": v1.ID, "keep_files": "true"}, map[string]string{"c.html": "c"})
	if v2 := publishOK(t, app, b, ct); strings.Join(v2.Files, ",") != "a.html,b.html,c.html" {
		t.Errorf("kept: %v", v2.Files)
	}
	b, ct = multipartBody(t, map[string]string{"id": v1.ID}, map[string]string{"a.html": "a2"})
	rec := post(app, b, ct)
	var out struct{ Dropped []string }
	if json.Unmarshal(rec.Body.Bytes(), &out); strings.Join(out.Dropped, ",") != "b.html,c.html" {
		t.Errorf("dropped: %v (%s)", out.Dropped, rec.Body)
	}
}

// A field misspelled (or a file sent without "@") is said and nothing is published: dropped unseen, the new
// version would lose its files (keep_file) or its title.
func TestUploadUnknownField(t *testing.T) {
	a, app, _ := newTestApp(t)
	for k, v := range map[string]string{"titel": "x", "keep_file": "true", "file": "a.html", "request_id": "r", "keep_files": "yes"} {
		body, ct := multipartBody(t, map[string]string{k: v}, map[string]string{"a.html": "x"})
		if rec := post(app, body, ct); rec.Code != 400 || !strings.Contains(rec.Body.String(), k) {
			t.Errorf("%s: %d %s", k, rec.Code, rec.Body)
		}
	}
	if l := mustList(t, a); len(l) != 0 {
		t.Errorf("published: %d", len(l))
	}
	all := map[string]string{"title": "a;b <c>", "description": "d", "tags": "x,y", "project": "p", "related": "", "entry": "a.html", "change_note": "n", "keep_files": "false", "resolves": ""}
	body, ct := multipartBody(t, all, map[string]string{"a.html": "x"})
	m := publishOK(t, app, body, ct)
	body, ct = multipartBody(t, map[string]string{"id": m.ID, "base_version": "1", "keep_files": "1"}, map[string]string{"b.html": "x"})
	if m = publishOK(t, app, body, ct); len(m.Files) != 2 || m.Title != "a;b <c>" {
		t.Errorf("%+v", m)
	}
}
