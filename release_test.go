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
	write("aa/meta.json", `{"versions":[{"version":1},{"version":2}]}`)
	write("aa/v1/a.txt", "1")
	write("aa/v2/a.txt", "2")
	write("bb/meta.json", `{"versions":[{"version":1}]}`)
	write(".shares.json", "{}")
	write(".tmp/up-1/x", "x")
	run := func(cp string) (string, error) {
		copyTo := filepath.Join(dir, "copy")
		c := exec.Command("scripts/copy-data.sh", data, copyTo)
		c.Env = append(os.Environ(), "CP="+cp)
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
	// a cp that misses v2, the first times it is run on aa
	racing := func(times int) string {
		p, n := filepath.Join(t.TempDir(), "cp"), filepath.Join(t.TempDir(), "n")
		os.WriteFile(p, fmt.Appendf(nil, "#!/bin/bash\n/bin/cp \"$@\"\ncase $2 in */aa) echo x >>%q; [ $(wc -l <%q) -gt %d ] || rm -r \"$3/aa/v2\";; esac\n", n, n, times), 0o700)
		return p
	}
	want := "[.shares.json aa/meta.json aa/v1/a.txt aa/v2/a.txt bb/meta.json] warning: bb v1 has no files, in " + data + " either"
	for _, times := range []int{0, 1, 2} {
		if got, err := run(racing(times)); err != nil || got != want {
			t.Errorf("missed %d times: %v\n%s\n%s", times, err, got, want)
		}
	}
	if got, err := run(racing(100)); err == nil || !strings.HasPrefix(got, "[]") || !strings.Contains(got, "kept missing") {
		t.Errorf("missed always: %v %s", err, got)
	}
	data = t.TempDir()
	if got, err := run("/bin/cp"); err == nil || !strings.HasPrefix(got, "[]") {
		t.Errorf("no artifacts: %v %s", err, got)
	}
}
