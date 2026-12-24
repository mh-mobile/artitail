package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The command that names the project (publish_artifact's description, the skill): the repository's folder, the same in
// a worktree; a submodule's own name, not the folder it is in
func TestProjectCommand(t *testing.T) {
	line := regexp.MustCompile(`d=\$\(git rev-parse [^\n` + "`" + `]*`)
	src, _ := os.ReadFile("mcp.go")
	skill, _ := os.ReadFile("../../skills/artitail/SKILL.md")
	cmd := line.FindString(string(src))
	if cmd == "" || line.FindString(string(skill)) != cmd {
		t.Fatalf("not one command:\n%s\n%s", cmd, line.FindString(string(skill)))
	}
	top, _ := filepath.EvalSymlinks(t.TempDir())
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "protocol.file.allow=always", "-c", "user.name=x", "-c", "user.email=x@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	main, part := filepath.Join(top, "main"), filepath.Join(top, "part")
	for _, d := range []string{main, part} {
		git(top, "init", "-q", d)
		git(d, "commit", "-q", "--allow-empty", "-m", "x")
	}
	git(main, "submodule", "add", "-q", part, "lib/sub")
	git(main, "commit", "-q", "-m", "sub")
	tree := filepath.Join(top, "elsewhere", "wt")
	git(main, "worktree", "add", "-q", tree)
	git(tree, "submodule", "update", "-q", "--init")
	subTree := filepath.Join(top, "wt2")
	git(filepath.Join(main, "lib/sub"), "worktree", "add", "-q", subTree)
	// A bare repository in the project's folder, its worktrees beside it; and a path that looks like a submodule's
	proj, plain := filepath.Join(top, "proj"), filepath.Join(top, "worktrees/x/modules/plain")
	git(top, "clone", "-q", "--bare", main, filepath.Join(proj, ".bare"))
	bareTree := filepath.Join(proj, "wt")
	git(filepath.Join(proj, ".bare"), "worktree", "add", "-q", bareTree)
	git(bareTree, "submodule", "update", "-q", "--init")
	git(top, "init", "-q", plain)
	for dir, want := range map[string]string{bareTree: "proj", filepath.Join(bareTree, "lib/sub"): "sub", plain: "plain", main: "main", tree: "main", filepath.Join(main, "lib"): "main", filepath.Join(main, "lib/sub"): "sub", filepath.Join(tree, "lib/sub"): "sub", subTree: "sub", top: ""} {
		for _, sh := range []string{"/bin/bash", "/bin/sh", "bash", "zsh"} { // macOS's own bash is 3.2
			if _, err := exec.LookPath(sh); err != nil {
				continue
			}
			for _, line := range []string{cmd, `p="$(` + cmd + `)"; echo "$p"`} { // an agent puts it in another command, too
				c := exec.Command(sh, "-c", line)
				c.Dir = dir
				out, _ := c.Output()
				if got := strings.TrimSpace(string(out)); got != want {
					t.Errorf("%s in %s: %q, want %q (%s)", sh, dir, got, want, line)
				}
			}
		}
	}
}
