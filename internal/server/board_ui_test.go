package server

import (
	"os/exec"
	"testing"
)

func TestBoardUI(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	if out, err := exec.Command(node, "testdata/board.cjs").CombinedOutput(); err != nil {
		t.Fatalf("board UI: %v\n%s", err, out)
	}
}
