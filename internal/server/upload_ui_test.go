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
	if out, err := exec.Command(node, "testdata/upload.cjs").CombinedOutput(); err != nil {
		t.Fatalf("upload UI: %v\n%s", err, out)
	}
}
