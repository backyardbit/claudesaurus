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

func TestCompilerRejectsUnsupportedCSS(t *testing.T) {
	for _, css := range []string{"p{float:left}", "p{position:sticky}", "p{width:2in}", "p{padding:clamp(1px,2px,3px)}", "p{color:red!important}", "p:nth-child(2){color:red}", "@supports(display:grid){p{display:grid}}"} {
		if err := exec.Command("node", "compile.mjs", "--validate", css).Run(); err == nil {
			t.Errorf("accepted %s", css)
		}
	}
}
