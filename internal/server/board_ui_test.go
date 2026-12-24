package server

import (
	"os/exec"
	"testing"
)

func TestBoardUI(t *testing.T) {
	node := toolOrSkip(t, "node")
	for _, f := range []string{"board", "board-random", "ink-random"} { // -random: I1–I3 under random steps and faults
		if out, err := exec.Command(node, "testdata/"+f+".cjs").CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", f, err, out)
		}
	}
}
