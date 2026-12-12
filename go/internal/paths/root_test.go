package paths

import "testing"

func TestAppRoot(t *testing.T) {
	for program, want := range map[string]string{
		"/my checkout/go/internal/page/cef/out/claudesaurus.app/Contents/MacOS/claudesaurus": "/my checkout",
		"/opt/app/bin/claudesaurus":                                  "/opt/app",
		"/Applications/claudesaurus.app/Contents/MacOS/claudesaurus": "/Applications/claudesaurus.app/Contents",
	} {
		if got := AppRoot(program); got != want {
			t.Errorf("AppRoot(%q) = %q, want %q", program, got, want)
		}
	}
}
