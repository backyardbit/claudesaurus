//go:build darwin && skia

package style

import (
	l "github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"testing"
)

func TestPageIsolation(t *testing.T) {
	diff := l.El("div", "pierre")
	title := l.El("span", "text-xs")
	panel := l.El("div", "", title, diff)
	panel.Attr = map[string]string{"data-native-page": "pr"}
	root := l.El("html", "", panel)
	for _, dark := range []bool{false, true} {
		(Env{Dark: dark}).Apply(root)
		if title.S.FontSize != 11.25 || title.Vars["--muted-foreground"] == "" || diff.Vars["--diffs-added-light"] == "" || root.Vars["--diffs-added-light"] != "" || root.Vars["--primary"] != "" {
			t.Fatalf("page scope %v %q %q", title.S.FontSize, title.Vars["--muted-foreground"], diff.Vars["--diffs-added-light"])
		}
		if dark && title.Vars["--red"] != "#ef4444" {
			t.Fatalf("PR dark palette %q", title.Vars["--red"])
		}
	}
	rail := l.El("nav", "rail")
	projects := l.El("html", "", rail)
	projects.Attr = map[string]string{"data-native-page": "projects"}
	(Env{}).Apply(projects)
	if projects.S.FontSize != 13 || l.D(rail.S.Width.V) != l.D(46.8) {
		t.Fatalf("projects root %v rail %v", projects.S.FontSize, rail.S.Width)
	}
}
