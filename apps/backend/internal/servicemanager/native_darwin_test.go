package servicemanager

import (
	"os/exec"
	"strings"
	"testing"
)

func TestPlist(t *testing.T) {
	p := renderPlist(Options{Executable: "/Applications/A & B/cohesion", User: "test", StateRoot: "/data/<local>"})
	cmd := exec.Command("/usr/bin/plutil", "-lint", "-")
	cmd.Stdin = strings.NewReader(p)
	if out, e := cmd.CombinedOutput(); e != nil || !strings.Contains(p, "A &amp; B") {
		t.Fatal(string(out), e)
	}
}
