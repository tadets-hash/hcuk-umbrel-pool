package web

import (
	"os/exec"
	"testing"
)

func TestPoolLinksResolver(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	cmd := exec.Command(node, "pool_links_test.js")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pool link resolver tests failed: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
