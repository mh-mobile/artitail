package server

import (
	"os/exec"
	"testing"
)

// Exercise the actual comments script with a small DOM surface and deferred network responses. Keeping
// the row/button/text nodes alive matters for keyboard focus and selection during delivery polling.
func TestCommentDeliveryUI(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	if out, err := exec.Command(node, "testdata/comments.cjs").CombinedOutput(); err != nil {
		t.Fatalf("comment UI: %v\n%s", err, out)
	}
}
