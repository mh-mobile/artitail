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

// scripts/release.sh, failed after its tag: run again, it goes on from there, each step done once in all; not on
// another commit. git is real (a repository of its own, the tap too); brew, gh, curl and what the gate runs are stand-ins
func TestReleaseGoesOnFromItsTag(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sed -i '' is macOS's")
	}
	top := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{top}, p...)...) }
	write := func(name, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(name), 0o700)
		if err := os.WriteFile(name, []byte(s), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "PATH="+at("bin")+":"+os.Getenv("PATH"), "TOP="+top, "PLAYWRIGHT_BROWSERS_PATH="+at("pw"), "ARTITAIL_URL=https://a.example",
		"ARTITAIL_DATA="+at("data"), "ARTITAIL_BACKUPS="+at("backups"), "GIT_CONFIG_GLOBAL="+at("gitconfig"), "GIT_CONFIG_SYSTEM=/dev/null", "GATE_ONLY=")
	run := func(dir, name string, args ...string) (string, error) {
		c := exec.Command(name, args...)
		c.Dir, c.Env = dir, env
		out, err := c.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	must := func(dir, name string, args ...string) string {
		t.Helper()
		out, err := run(dir, name, args...)
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return out
	}
	write(at("gitconfig"), "[user]\nname=x\nemail=x@example.com\n[init]\ndefaultBranch=main\n")
	write(at("pw/chromium_headless_shell-1/chrome-headless-shell-mac/chrome-headless-shell"), "")
	// each says what it was called for in calls; one named in the file fail fails
	stub := func(name, body string) {
		write(at("bin", name), "#!/bin/bash\necho \"${0##*/} $*\" >>\"$TOP/calls\"\nif [ -f \"$TOP/fail\" ] && [[ \"${0##*/} $*\" == $(cat \"$TOP/fail\")* ]]; then exit 1; fi\n"+body+"\n")
	}
	for _, n := range []string{"go", "gofmt", "ffmpeg", "node", "govulncheck", "tmutil", "sleep"} {
		stub(n, "")
	}
	stub("brew", `case $1 in
--prefix) echo "$TOP/prefix";;
--repo) echo "$TOP/tap";;
upgrade) V=$(sed -nE 's|.*/v([0-9.]+)\.tar\.gz.*|\1|p' "$TOP/tap/Formula/artitail.rb"); printf '#!/bin/bash\necho artitail v%s\n' "$V" >"$TOP/prefix/opt/artitail/bin/artitail";;
services) "$TOP/prefix/opt/artitail/bin/artitail" -version | cut -d' ' -f2 >"$TOP/running";;
esac`)
	stub("gh", `case "$1 $2" in "run list") echo 7;; "release view") [ -f "$TOP/released" ];; "release create") touch "$TOP/released";; esac`)
	stub("curl", `case "$*" in *tar.gz*) echo tarball;; *) echo "{\"version\":\"$(cat "$TOP/running")\",\"artifacts\":[]}";; esac`)
	write(at("prefix/opt/artitail/bin/artitail"), "#!/bin/bash\necho artitail v1.2.2\n")
	write(at("running"), "v1.2.2\n")
	write(at("data/aa/meta.json"), `{"versions":[]}`)
	for _, r := range []string{"repo", "tap"} {
		must(top, "git", "init", "-q", "--bare", r+".git")
		must(top, "git", "clone", "-q", r+".git", r)
	}
	script, _ := os.ReadFile("scripts/release.sh")
	write(at("repo/scripts/release.sh"), string(script))
	write(at("repo/scripts/copy-data.sh"), "#!/bin/bash\ncp -R \"$1\" \"$2\"\n")
	write(at("tap/Formula/artitail.rb"), "class Artitail < Formula\n  url \"old\"\n  sha256 \"old\"\nend\n")
	for _, r := range []string{"repo", "tap"} {
		must(at(r), "git", "add", ".")
		must(at(r), "git", "commit", "-q", "-m", "first")
		must(at(r), "git", "push", "-q", "origin", "HEAD:main")
	}
	release := func(fail string) (string, string, error) {
		os.Remove(at("calls"))
		os.Remove(at("fail"))
		if fail != "" {
			write(at("fail"), fail)
		}
		out, err := run(at("repo"), "bash", "scripts/release.sh", "1.2.3")
		calls, _ := os.ReadFile(at("calls"))
		return out, string(calls), err
	}
	for i, fail := range []string{"curl -sfL", "brew upgrade", "brew test", "brew services", "curl -sf --max-time 5"} {
		out, calls, err := release(fail)
		if err == nil || !strings.Contains(out, "goes on from here") {
			t.Errorf("%s failed: %v %s", fail, err, out)
		}
		if gate := strings.Contains(calls, "go vet"); gate != (i == 0) {
			t.Errorf("%s: the gate run: %v", fail, gate)
		}
		// Copied again till the new version runs: a run gone on with days later would leave what came since in no copy
		if !strings.Contains(out, "backup: ") {
			t.Errorf("%s: the data not copied: %s", fail, out)
		}
	}
	if out, _, err := release(""); err != nil || !strings.Contains(out, "live: v1.2.3") || !strings.Contains(out, "github: release v1.2.3") || strings.Contains(out, "backup: ") {
		t.Errorf("in the end: %v %s", err, out)
	}
	if out, _, err := release(""); err != nil {
		t.Errorf("all out, run again: %v %s", err, out)
	}
	env = append(env, "GATE_ONLY=1")
	if out, calls, err := release(""); err != nil || !strings.Contains(out, "gate: ok") || !strings.Contains(calls, "go vet") || strings.Contains(calls, "brew") {
		t.Errorf("the gate alone, on a tagged commit: %v %s", err, out)
	}
	env = append(env, "GATE_ONLY=")
	if n := must(at("tap.git"), "git", "log", "--format=%s", "main"); n != "artitail 1.2.3\nfirst" {
		t.Errorf("the tap: %q", n)
	}
	if a, b := must(at("repo.git"), "git", "rev-parse", "v1.2.3^{commit}"), must(at("repo"), "git", "rev-parse", "HEAD"); a != b {
		t.Errorf("tagged %s, not %s", a, b)
	}
	must(at("repo"), "git", "commit", "-q", "--allow-empty", "-m", "more")
	if out, calls, err := release(""); err == nil || !strings.Contains(out, "on another commit") || strings.Contains(calls, "brew") {
		t.Errorf("another commit: %v %s", err, out)
	}
	// A formula the edit doesn't fit is said
	write(at("tap/Formula/artitail.rb"), "class Artitail < Formula\nend\n")
	must(at("repo"), "git", "reset", "-q", "--hard", "HEAD~")
	if out, _, err := release(""); err == nil || !strings.Contains(out, "didn't take the new url") {
		t.Errorf("a formula without a url: %v %s", err, out)
	}
}
