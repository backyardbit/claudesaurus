package style

import (
	"os/exec"
	"testing"
)

func TestCompiledStyles(t *testing.T) {
	if b, err := exec.Command("node", "compile.mjs", "--check").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
}
