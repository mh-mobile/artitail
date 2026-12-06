package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A link to several photos opens a page of all of them (the share dialog says この版の画像 N 枚), in the viewer's
// order, with nothing else of the version and no script. One photo, or a page, still opens the file itself.
func TestShareGallery(t *testing.T) {
	_, app, sh := newShareApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "<b>旅行</b>"},
		map[string]string{"image.png": "x", "image-2.png": "x", "image-10.png": "x", "notes.txt": "x"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	tok := makeShare(t, app, out.Artifact.ID, `{"days":1}`).Token
	p := "/s/" + tok + "/"
	for _, root := range []string{p, "/s/" + tok} { // srcs are absolute: the root without its slash works too
		rec := do(sh, "GET", root, "")
		page := rec.Body.String()
		at := func(s string) int { return strings.Index(page, `src="`+p+s+`"`) }
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
			rec.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src "+shareBase {
			t.Fatalf("%s: %d %v", root, rec.Code, rec.Header())
		}
		if !(at("image.png") >= 0 && at("image.png") < at("image-2.png") && at("image-2.png") < at("image-10.png")) ||
			strings.Contains(page, "notes.txt") || strings.Contains(page, "<script") || strings.Contains(page, "<b>") ||
			!strings.Contains(page, "<h1>&lt;b&gt;旅行&lt;/b&gt;</h1>") {
			t.Errorf("%s:\n%s", root, page)
		}
	}
	for _, f := range []string{"image.png", "image-2.png", "image-10.png"} {
		if rec := do(sh, "GET", p+f, ""); rec.Code != 200 {
			t.Errorf("%s: %d", f, rec.Code)
		}
	}
	for _, files := range []map[string]string{{"one.png": "x", "notes.txt": "x"}, {"index.html": "x", "a.png": "x", "b.png": "x"}} {
		m := publish(t, app, "", files)
		q := "/s/" + makeShare(t, app, m.ID, `{"days":1}`).Token + "/"
		if rec := do(sh, "GET", q, ""); rec.Code != 302 || rec.Header().Get("Location") != q+m.Entry {
			t.Errorf("%v: %d %s", files, rec.Code, rec.Header().Get("Location"))
		}
	}
}
