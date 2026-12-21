package server

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestUploadUI(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	// All of the page's script, joined as it is served: a name declared in two of its files stops the whole page
	check := exec.Command(node, "--check", "-")
	check.Stdin = strings.NewReader(enJS + appJS)
	if out, err := check.CombinedOutput(); err != nil {
		t.Errorf("the page's script: %v\n%s", err, out)
	}
	for _, f := range []string{"upload", "esc", "viewer"} {
		if out, err := exec.Command(node, "testdata/"+f+".cjs").CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", f, err, out)
		}
	}
}

// Every field written in is 16 px or more: under it iOS zooms the page in as it is touched, and a board can't be zoomed
// back out. And the whiteboard's tools wrap: scrolled sideways, undo was out of sight on a phone.
func TestFieldsAndToolsOnAPhone(t *testing.T) {
	css, err := os.ReadFile("ui/app.css")
	if err != nil {
		t.Fatal(err)
	}
	size := regexp.MustCompile(`font(?:-size)?:(\d+)px`)
	seen := false
	for _, m := range regexp.MustCompile(`(?m)^([^{}\n]*(?:textarea|input\[type=text\]|#cm-q|board-search input)[^{}\n]*)\{([^}]*)`).FindAllStringSubmatch(string(css), -1) {
		seen = seen || strings.Contains(m[1], "textarea.write")
		for _, px := range size.FindAllStringSubmatch(m[2], -1) {
			if n, _ := strconv.Atoi(px[1]); n < 16 {
				t.Errorf("%s: %d px", strings.TrimSpace(m[1]), n)
			}
		}
	}
	if !seen {
		t.Error("the board's note field isn't in app.css")
	}
	if tools := regexp.MustCompile(`(?m)^\.inktools \{[^}]*`).FindString(string(css)); !strings.Contains(tools, "flex-wrap:wrap") || strings.Contains(tools, "overflow") {
		t.Errorf("the tools: %s", tools)
	}
}
