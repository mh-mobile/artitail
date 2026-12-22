package store

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

func newTestStore(t testing.TB) *Store {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// publish adds files as a new artifact (id "") or a new version of id, as an upload of them with no other
// fields does (server's POST /api/artifacts).
func publish(t testing.TB, s *Store, id string, files map[string]string) *Meta {
	t.Helper()
	m, err := s.Publish(&Meta{ID: id, CreatedBy: "local"}, func(put func(string, io.Reader) error) error {
		for name, body := range files {
			if err := put(name, strings.NewReader(body)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	return m
}

// thumbCode is what GET /api/artifacts/{id}/thumb?v=1 answers (server): 200 with a thumbnail, 404 without.
func thumbCode(s *Store, id string) int {
	if _, err := s.Thumb(context.Background(), id, 1); errors.Is(err, ErrNotFound) {
		return 404
	} else if err != nil {
		return 500
	}
	return 200
}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func captureLog(t *testing.T) *logBuf {
	l := &logBuf{}
	log.SetOutput(l)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return l
}

// toolOrSkip is the path of a program a test needs. Without it the test is skipped, or fails where none may be
// (ARTITAIL_STRICT=1: the release's gate, scripts/release.sh).
func toolOrSkip(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil && os.Getenv("ARTITAIL_STRICT") != "" {
		t.Fatalf("%s is not installed (ARTITAIL_STRICT is set)", name)
	} else if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return p
}
