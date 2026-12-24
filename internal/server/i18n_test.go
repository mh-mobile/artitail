package server

import (
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"artitail/internal/store"
)

// Japanese, kana, kanji and full-width punctuation (（）：、。「」…)
var cjk = regexp.MustCompile(`[\x{3000}-\x{30ff}\x{4e00}-\x{9fff}\x{ff00}-\x{ffef}]`)

// enTexts is ui/en.js: Japanese → English.
func enTexts(t *testing.T) map[string]string {
	line := regexp.MustCompile(`^\s*"((?:[^"\\]|\\.)*)": "((?:[^"\\]|\\.)*)",?$`)
	en := map[string]string{}
	for _, l := range strings.Split(enJS, "\n") {
		if m := line.FindStringSubmatch(l); m != nil {
			k, err1 := strconv.Unquote(`"` + m[1] + `"`)
			v, err2 := strconv.Unquote(`"` + m[2] + `"`)
			if err1 != nil || err2 != nil {
				t.Fatalf("en.js: %s", l)
			}
			if en[k] != "" {
				t.Errorf("en.js: %q is there twice: the later one is said everywhere", k)
			}
			en[k] = v
		}
	}
	return en
}

// The page's Japanese texts: app.js's quoted strings (not its comments) and index.html's text and labels.
func pageTexts(t *testing.T) []string {
	var out []string
	comment := regexp.MustCompile(`(^|\s)//.*$`)
	var code []string
	for _, l := range strings.Split(appJS, "\n") {
		code = append(code, comment.ReplaceAllString(l, ""))
	}
	js := strings.Join(code, "\n")
	// A template or 'quoted' string isn't looked up: Japanese goes in "quotes", through t() ({0} for what varies)
	for _, s := range regexp.MustCompile("`[^`]*`|'[^'\\n]*'").FindAllString(js, -1) {
		if cjk.MatchString(s) {
			t.Errorf("app.js: Japanese in %s: write it as t(\"…{0}…\", x)", s)
		}
	}
	for _, m := range regexp.MustCompile(`"((?:[^"\\\n]|\\.)*)"`).FindAllStringSubmatch(js, -1) {
		if s, err := strconv.Unquote(`"` + m[1] + `"`); err == nil && cjk.MatchString(s) {
			out = append(out, s)
		}
	}
	for _, m := range regexp.MustCompile(`(?:title|aria-label|placeholder)="([^"]*)"|>([^<]+)<`).FindAllStringSubmatch(indexSrc, -1) {
		if s := strings.TrimSpace(html.UnescapeString(m[1] + m[2])); cjk.MatchString(s) {
			out = append(out, s)
		}
	}
	return out
}

// On a device in another language the page is English: every Japanese text it has is in en.js, in English, and
// en.js holds nothing the page no longer says.
func TestUIEnglish(t *testing.T) {
	en, texts := enTexts(t), pageTexts(t)
	if len(en) < 150 || len(texts) < 150 {
		t.Fatalf("read %d English texts and %d of the page's: the patterns no longer match", len(en), len(texts))
	}
	used := map[string]bool{}
	for _, s := range texts {
		used[s] = true
		if _, ok := en[s]; !ok {
			t.Errorf("no English for %q", s)
		}
	}
	for k, v := range en {
		if cjk.MatchString(v) || v == "" {
			t.Errorf("%q: English %q", k, v)
		}
		if !used[k] {
			t.Errorf("en.js: %q is no longer on the page", k)
		}
		if strings.Count(k, "{") != strings.Count(v, "{") {
			t.Errorf("%q: English %q fills in another number of things", k, v)
		}
	}
}

// The server answers in the language the request likes best; with none (curl, an agent) in Japanese, as before.
func TestJapanese(t *testing.T) {
	for h, want := range map[string]bool{
		"": true, "ja": true, "ja-JP,ja;q=0.9": true, "JA-jp": true, "en-US,en;q=0.9,ja;q=0.8": false,
		"en": false, "fr-FR, ja;q=0.5": false, "en;q=0.5, ja": true, "en, ja": false, "jam": false, "*": false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if h != "" {
			r.Header.Set("Accept-Language", h)
		}
		if got := japanese(r); got != want {
			t.Errorf("%q: japanese %v", h, got)
		}
	}
}

// What the page reads from the server is in its language: English to an English device, Japanese to a Japanese one.
func TestErrorsInEnglish(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := pub(t, app, map[string]string{"title": "x"}, map[string]string{"index.html": "x"})
	a.Owner = func(*http.Request) (bool, error) { return false, nil }
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/artifacts/nope", ""},                     // jaErrs
		{"PATCH", "/api/artifacts/" + m.ID, `{"title":" "}`},   // jaErrs, 400
		{"POST", "/api/artifacts/" + m.ID + "/comments", `{}`}, // ownerOnly
	} {
		for lang, wantJA := range map[string]bool{"en-US,en;q=0.9": false, "ja-JP": true} {
			rec := do(app, c.method, c.path, c.body, append(page, "Accept-Language", lang)...)
			if rec.Code < 400 {
				t.Errorf("%s %s (%s): %d %s", c.method, c.path, lang, rec.Code, rec.Body)
			}
			if cjk.MatchString(rec.Body.String()) != wantJA {
				t.Errorf("%s %s (%s): %q", c.method, c.path, lang, rec.Body)
			}
		}
	}
	// An error made of parts, and one of AI に聞く; store's are found through its exported JaText
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "en")
	for _, err := range []error{store.ErrLeftOut{"a", "b v2"}, errAskTool, errDiskFull, store.ErrBotFull, store.ErrWhoIs, fmt.Errorf("x: %w", store.ErrBotFull)} {
		if s := pageText(r, err); cjk.MatchString(s) || pageText(httptest.NewRequest("GET", "/", nil), err) == s {
			t.Errorf("%v: %q", err, s)
		}
	}
}
