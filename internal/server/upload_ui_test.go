package server

import (
	"os/exec"
	"testing"
)

func TestUploadUI(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	for _, f := range []string{"upload", "esc", "viewer"} {
		if out, err := exec.Command(node, "testdata/"+f+".cjs").CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", f, err, out)
		}
	}
}
