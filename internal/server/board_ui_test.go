package server

import (
	"os/exec"
	"testing"
)

func TestBoardUI(t *testing.T) {
	node := nodeBin(t)
	if out, err := exec.Command(node, "testdata/board.cjs").CombinedOutput(); err != nil {
		t.Fatalf("board UI: %v\n%s", err, out)
	}
}
