package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/settings.test.ts, except that a user who has chosen nothing starts in
// auto mode.

func tempSettingsFile(t *testing.T) string {
	return filepath.Join(t.TempDir(), "settings.json")
}

func TestReturnsDefaultsWhenTheFileIsMissingOrMalformed(t *testing.T) {
	equal(t, LoadSettings(tempSettingsFile(t)), Settings{Drawing: "tiles", Agent: "claude", Mode: "auto"})
	broken := tempSettingsFile(t)
	os.WriteFile(broken, []byte("{not json"), 0o644)
	equal(t, LoadSettings(broken).Mode, "auto")
}

func TestKeepsValidSettingsAndFallsBackOnUnknownModeValues(t *testing.T) {
	file := tempSettingsFile(t)
	if err := SaveSettings(Settings{Drawing: protocol.DrawingPatches, Agent: "antigravity-acp", Mode: "auto"}, file); err != nil {
		t.Fatal(err)
	}
	equal(t, LoadSettings(file), Settings{Drawing: "patches", Agent: "antigravity-acp", Mode: "auto"})
	os.WriteFile(file, []byte(`{"agent":"codex-acp","mode":"bogus"}`), 0o644)
	equal(t, LoadSettings(file), Settings{Drawing: "tiles", Agent: "codex-acp", Mode: "auto"})
}

// Beyond the TypeScript cases: the file is the one JSON.stringify(settings, null, 2) writes.

func TestWritesTheSettingsFileAsTheTypeScriptDoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "nested", "settings.json")
	if err := SaveSettings(Settings{Drawing: protocol.DrawingPatches, Agent: "a<b>", Mode: "auto"}, file); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(file)
	equal(t, string(written), "{\n  \"drawing\": \"patches\",\n  \"agent\": \"a<b>\",\n  \"mode\": \"auto\"\n}\n")
	for _, text := range []string{`[]`, `"tiles"`, `null`, `{"drawing":7,"agent":null,"mode":[]}`} {
		os.WriteFile(file, []byte(text), 0o644)
		equal(t, LoadSettings(file), DefaultSettings())
	}
}

func TestTheSettingsFileIsUnderTheConfigDirectory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/config")
	equal(t, SettingsFile(), "/config/claudesaurus/settings.json")
	os.Unsetenv("XDG_CONFIG_HOME")
	t.Setenv("HOME", "/home/someone")
	equal(t, SettingsFile(), "/home/someone/.config/claudesaurus/settings.json")
}
