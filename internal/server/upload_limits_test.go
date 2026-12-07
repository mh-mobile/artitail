package server

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"

	"artitail/internal/store"
)

// Over the file limit, an upload is told so (400, in its language), not answered as a disk fault.
func TestTooManyFilesOverHTTP(t *testing.T) {
	_, app, _ := newTestApp(t)
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	mw.WriteField("title", "t")
	for i := range store.MaxFiles + 1 {
		w, _ := mw.CreateFormFile("file", fmt.Sprintf("f%d.txt", i))
		w.Write([]byte("x"))
	}
	mw.Close()
	rec := post(app, &b, mw.FormDataContentType())
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "10000 個まで") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
