package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// scripts/copy-data.sh, the data folder's copy before a release: a version published as its artifact was copied (in the
// copied meta.json, its folder not) is copied again; one with no files in the data folder either is said, not waited for.
func TestCopyData(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("cp -c is macOS's")
	}
	data, dir := t.TempDir(), t.TempDir()
	write := func(name, s string) {
		p := filepath.Join(data, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(s), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("aa/meta.json", `{"versions":[{"version":1},{"version":2}],"comments":[{"id":"c1","images":1}]}`)
	write("aa/comments/c1-1.jpg", "p")
	write("aa/v1/a.txt", "1")
	write("aa/v2/a.txt", "2")
	write("bb/meta.json", `{"versions":[{"version":1}]}`)
	write(".shares.json", "{}")
	write(".tmp/up-1/x", "x")
	path := os.Getenv("PATH")
	run := func(cp string) (string, error) {
		copyTo := filepath.Join(dir, "copy")
		os.RemoveAll(copyTo)
		c := exec.Command("scripts/copy-data.sh", data, copyTo)
		c.Env = append(os.Environ(), "CP="+cp, "PATH="+path)
		out, err := c.CombinedOutput()
		var got []string
		filepath.WalkDir(copyTo, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(copyTo, p)
				got = append(got, rel)
			}
			return nil
		})
		return fmt.Sprint(got, " ", strings.TrimSpace(string(out))), err
	}
	// a cp that misses a part of aa, the first times it is run on it
	racing := func(times int, part string) string {
		p, n := filepath.Join(t.TempDir(), "cp"), filepath.Join(t.TempDir(), "n")
		os.WriteFile(p, fmt.Appendf(nil, "#!/bin/bash\n/bin/cp \"$@\"\ncase $2 in */aa) echo x >>%q; [ $(wc -l <%q) -gt %d ] || rm -r \"$3/aa/%s\";; esac\n", n, n, times, part), 0o700)
		return p
	}
	want := "[.shares.json aa/comments/c1-1.jpg aa/meta.json aa/v1/a.txt aa/v2/a.txt bb/meta.json] warning: bb has no v1, in " + data + " either"
	for _, times := range []int{0, 1, 2} {
		for _, part := range []string{"v2", "comments/c1-1.jpg"} {
			if got, err := run(racing(times, part)); err != nil || got != want {
				t.Errorf("%s missed %d times: %v\n%s\n%s", part, times, err, got, want)
			}
		}
	}
	if got, err := run(racing(100, "v2")); err == nil || !strings.HasPrefix(got, "[]") || !strings.Contains(got, "kept missing") {
		t.Errorf("missed always: %v %s", err, got)
	}
	// Not checked, not a copy; and one that is there isn't written over
	broken := t.TempDir()
	os.WriteFile(filepath.Join(broken, "python3"), []byte("#!/bin/bash\nexit 1\n"), 0o700)
	path = broken + ":" + path
	if got, err := run("/bin/cp"); err == nil || !strings.HasPrefix(got, "[]") {
		t.Errorf("not checked: %v %s", err, got)
	}
	path = os.Getenv("PATH")
	there := t.TempDir()
	os.WriteFile(filepath.Join(there, "kept"), nil, 0o600)
	out, err := exec.Command("scripts/copy-data.sh", data, there).CombinedOutput()
	if _, gone := os.Stat(filepath.Join(there, "kept")); err == nil || gone != nil {
		t.Errorf("written over: %v %v %s", err, gone, out)
	}
	data = t.TempDir()
	if got, err := run("/bin/cp"); err == nil || !strings.HasPrefix(got, "[]") {
		t.Errorf("no artifacts: %v %s", err, got)
	}
}
