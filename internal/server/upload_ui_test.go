package server

import (
	"os/exec"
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
