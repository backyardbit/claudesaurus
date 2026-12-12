package state

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Option struct {
	Label, Description, Color string
	Value                     p.ConfigValue
	Selected                  bool
	Fraction                  float64
}

type Chip struct {
	ID, Name, Label, Category, Color string
	Options                          []Option
	Index                            int
}

type ConfigView struct {
	Models, Primary, Rest []Chip
	Context               Context
}

type Context struct {
	Known                        bool
	Fraction, Ring               float64
	Percent                      int
	Tone, Used, Left, Size, Hint string
}

func SettingChoices(o p.SessionConfigOption) []p.ConfigChoice {
	a := o.Choices()
	if len(a) == 2 && a[0].Value == "on" && a[1].Value == "off" {
		a[0], a[1] = a[1], a[0]
	}
	return a
}

func EffortColor(values []string, index int) string {
	if index < 0 || index >= len(values) || values[index] == "default" {
		return ""
	}
	var levels []string
	for _, v := range values {
		if v != "default" {
			levels = append(levels, v)
		}
	}
	f := 1.
	if len(levels) > 1 {
		f = float64(slices.Index(levels, values[index])) / float64(len(levels)-1)
	}
	return fmt.Sprintf("oklch(0.66 0.17 %.0f)", math.Round(235-210*f))
}

type Effort struct {
	ID    string
	Index int
	due   int64
	sent  bool
}

func (e *Effort) Move(s *State, id string, index int) {
	*e = Effort{ID: id, Index: index, due: s.Now() + 250}
}

func (e *Effort) Tick(s *State) {
	if e.ID == "" || s.Now() < e.due {
		return
	}
	if !e.sent {
		for _, o := range s.ConfigOptions {
			if o.ID != e.ID {
				continue
			}
			list := o.Choices()
			if e.Index >= 0 && e.Index < len(list) && list[e.Index].Value != o.CurrentValue.Text {
				s.SetConfig(o.ID, p.TextValue(list[e.Index].Value))
				e.sent = true
				e.due = s.Now() + 3000
				return
			}
		}
	}
	*e = Effort{}
}

func (s *State) Config(e *Effort) ConfigView {
	v := ConfigView{Context: Context{Tone: "muted", Hint: "Shows after " + cmp.Or(value(s.Agent).Name, "the agent") + "'s next reply"}}
	if u := s.Usage; u != nil && u.Size > 0 {
		f := min(1, u.Used/u.Size)
		c := Context{Known: true, Tone: "muted", Fraction: f, Percent: int(math.Round(100 * f)), Used: FormatTokens(u.Used), Left: FormatTokens(max(0, u.Size-u.Used)), Size: FormatTokens(u.Size)}
		if f > 0 {
			c.Ring = max(2, 100*f)
		}
		if f >= .9 {
			c.Tone = "red"
		} else if f >= .75 {
			c.Tone = "yellow"
		}
		v.Context = c
	}
	var modes []Chip
	for _, o := range s.ConfigOptions {
		c := Chip{ID: o.ID, Name: o.Name, Category: o.CategoryText(), Label: o.CurrentValue.Text, Index: -1}
		dst := &v.Rest
		if o.Type == "boolean" {
			c.Options = []Option{{Label: "Off", Value: p.BoolValue(false)}, {Label: "On", Value: p.BoolValue(true)}}
		} else {
			a := o.Choices()
			switch c.Category {
			case "model":
				dst = &v.Models
			case "thought_level":
				dst = &v.Primary
				if len(a) == 0 {
					continue
				}
			case "mode":
				dst = &modes
			default:
				a = SettingChoices(o)
			}
			var values []string
			for _, v := range a {
				values = append(values, v.Value)
			}
			for i, v := range a {
				opt := Option{Label: v.Name, Value: p.TextValue(v.Value), Description: value(v.Description), Fraction: 1}
				if len(a) > 1 {
					opt.Fraction = float64(i) / float64(len(a)-1)
				}
				if c.Category == "thought_level" {
					opt.Color = EffortColor(values, i)
				}
				c.Options = append(c.Options, opt)
			}
		}
		for i, opt := range c.Options {
			if opt.Value == o.CurrentValue {
				c.Index = i
				break
			}
		}
		if c.Category == "thought_level" && o.Type == "select" {
			c.Index = max(0, c.Index)
			if e != nil && e.ID == o.ID {
				c.Index = e.Index
			}
		}
		if c.Index >= 0 && c.Index < len(c.Options) {
			opt := &c.Options[c.Index]
			opt.Selected = true
			c.Label = opt.Label
			c.Color = opt.Color
		}
		*dst = append(*dst, c)
	}
	v.Primary = append(v.Primary, modes...)
	return v
}

type ConnectorRow struct {
	p.Connector
	Detail, Action, Title, Label string
	Disabled                     bool
}

type ConnectorView struct {
	Key, Problem string
	Checking     bool
	Rows         []ConnectorRow
}

func (s *State) ConnectorUpdates(menu bool, dismissed string) ConnectorView {
	v := ConnectorView{Checking: s.Connectors.Checking, Problem: value(s.Connectors.Problem)}
	var keys []string
	for _, c := range s.Connectors.Connectors {
		if c.Status != "current" {
			keys = append(keys, strings.Join(append(append([]string{c.ID}, c.Changes...), c.Status), "/"))
		} else if !menu {
			continue
		}
		r := ConnectorRow{Connector: c, Detail: strings.Join(c.Changes, " · ")}
		if len(c.Changes) == 0 {
			r.Detail = c.Version
			if value(c.CLI) != "" {
				r.Detail = strings.TrimPrefix(r.Detail+" · CLI "+*c.CLI, " · ")
			}
		}
		active := value(s.Agent).ID == c.ID
		switch {
		case c.Status == "installing":
			r.Label = "Updating…"
		case c.Status == "reconnect" && active && s.Session != nil && !s.Session.Features.Resume && len(s.Items) > 0:
			r.Label = "Next chat"
		case c.Status != "current":
			r.Action = cmp.Or(map[string]string{"reconnect": "Reconnect", "failed": "Retry"}[c.Status], "Update")
			r.Disabled = active && (s.Switching || s.Replaying || s.Phase == "connecting" || s.Running && c.Status == "reconnect")
			r.Title = r.Action + " " + c.Name
			if active && s.Running {
				r.Title = "Reconnect after this turn"
			}
		}
		v.Rows = append(v.Rows, r)
	}
	v.Key = strings.Join(keys, ",")
	if !menu && v.Key == dismissed {
		v.Rows = nil
	}
	return v
}
