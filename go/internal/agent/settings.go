package agent

import (
	"os"
	"path/filepath"

	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// Settings are the user's choices that outlive a run.
type Settings struct {
	Drawing protocol.Drawing
	// Agent is the id of the agent a new chat starts with.
	Agent string
	// Mode is "auto", the default, to start each session in the agent's auto mode, or "default"
	// to leave it in the mode the agent starts in.
	Mode string
}

const (
	ModeDefault = "default"
	ModeAuto    = "auto"
)

// DefaultSettings are the settings of a user who has chosen nothing.
func DefaultSettings() Settings {
	return Settings{Drawing: protocol.DrawingTiles, Agent: "claude", Mode: ModeAuto}
}

// SettingsFile is where the settings are kept: $XDG_CONFIG_HOME/claudesaurus/settings.json, or
// under ~/.config when that is unset.
func SettingsFile() string {
	base, ok := os.LookupEnv("XDG_CONFIG_HOME")
	if !ok {
		base = filepath.Join(paths.Home(), ".config")
	}
	return filepath.Join(base, "claudesaurus", "settings.json")
}

// LoadSettings reads the settings file. A setting that is missing or not one of its values has
// its default, and so does every setting of a file that is missing or is not a JSON object.
func LoadSettings(file string) Settings {
	settings := DefaultSettings()
	data, err := os.ReadFile(file)
	if err != nil || !protocol.IsObject(data) {
		return settings
	}
	if drawing, _ := protocol.AsString(protocol.Field(data, "drawing")); drawing == "tiles" || drawing == "patches" {
		settings.Drawing = protocol.Drawing(drawing)
	}
	if agent, ok := protocol.AsString(protocol.Field(data, "agent")); ok {
		settings.Agent = agent
	}
	if mode, _ := protocol.AsString(protocol.Field(data, "mode")); mode == ModeDefault || mode == ModeAuto {
		settings.Mode = mode
	}
	return settings
}

// SaveSettings writes the settings file, as JSON indented by two spaces.
func SaveSettings(settings Settings, file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	text, err := protocol.MarshalIndent(protocol.Object{
		{Key: "drawing", Value: settings.Drawing},
		{Key: "agent", Value: settings.Agent},
		{Key: "mode", Value: settings.Mode},
	})
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(text, '\n'), 0o666)
}
