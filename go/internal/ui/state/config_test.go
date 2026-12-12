package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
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

func TestConfigTimer(t *testing.T) {
	var sent []p.UiMessage
	c := NewChat(func(m p.UiMessage) { sent = append(sent, m) })
	now := int64(100)
	c.Now = func() int64 { return now }
	o := selectOption("thought_level", "low", "medium", "high")
	c.Apply(&p.MainConfigOptions{ConfigOptions: []p.SessionConfigOption{o}})
	c.Effort.Move(c.State, o.ID, 1)
	now += 200
	c.Effort.Move(c.State, o.ID, 2)
	now += 249
	c.Tick()
	eq(t, len(sent), 1)
	now++
	c.Tick()
	eq(t, sent[1], p.UiSetConfig{ConfigID: o.ID, Value: p.TextValue("high")})
	now += 3000
	c.Tick()
	eq(t, c.Effort.ID, "")
}
