package state

import (
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"testing"
)

func TestConfigChips(t *testing.T) {
	t.Run("shows on/off settings as off then on, however the adapter lists them", func(t *testing.T) {
		for _, a := range [][]string{{"off", "on"}, {"on", "off"}} {
			o := SettingChoices(selectOption("fast", a...))
			eq(t, o[0].Value, "off")
			eq(t, o[1].Value, "on")
		}
	})
	t.Run("keeps the adapter's order for other settings", func(t *testing.T) {
		o := selectOption("agent", "default", "on", "off")
		eq(t, SettingChoices(o), o.Choices())
	})
	t.Run("places model options on the shelf and keeps effort, mode and other settings in the bar", func(t *testing.T) {
		s := play()
		s.ConfigOptions = []p.SessionConfigOption{selectOption("mode", "default", "auto"), selectOption("model", "sonnet", "opus"), selectOption("thought_level", "low", "high"), selectOption("fast", "off", "on")}
		v := s.Config(nil)
		eq(t, v.Models[0].ID, "model")
		eq(t, v.Primary[0].ID, "thought_level")
		eq(t, v.Primary[1].ID, "mode")
		eq(t, v.Rest[0].ID, "fast")
	})
}
