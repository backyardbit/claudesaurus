package state

import (
	"slices"
	"strings"
	"testing"
	"time"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

var past = []p.PastSession{{SessionID: "aaaa-1", Title: p.Ptr("Fix the scroll jump")}, {SessionID: "bbbb-2", Title: p.Ptr("Add a resume picker")}, {SessionID: "cccc-3"}}
var models = []p.ConfigChoice{{Value: "opus", Name: "Opus 5.5", Description: p.Ptr("For complex work and everyday tasks")}, {Value: "sonnet", Name: "Sonnet 5.5"}, {Value: "haiku", Name: "Haiku 5.5", Description: p.Ptr("Fastest for quick answers")}, {Value: "fast-preview", Name: "Fast Preview"}}

func selectOption(cat string, values ...string) p.SessionConfigOption {
	o := p.SessionConfigOption{ID: cat, Category: &cat, Type: "select", CurrentValue: p.TextValue(values[0])}
	for _, v := range values {
		o.Options = append(o.Options, p.ConfigEntry{ConfigChoice: p.ConfigChoice{Name: v, Value: v}})
	}
	return o
}

func TestComposer(t *testing.T) {
	t.Run("lists every session but the open one when nothing is typed", func(t *testing.T) {
		eq(t, len(MatchSessions(past, "", "")), 3)
		eq(t, MatchSessions(past, "", "aaaa-1"), past[1:])
	})
	t.Run("keeps sessions whose title or id holds every typed word", func(t *testing.T) {
		for q, i := range map[string]int{"RESUME": 1, "the jump": 0, "cccc": 2} {
			eq(t, MatchSessions(past, q, ""), past[i:i+1])
		}
		eq(t, len(MatchSessions(past, "scroll picker", "")), 0)
	})
	t.Run("says how long ago in the largest whole unit", func(t *testing.T) {
		for iso, w := range map[string]string{"2026-11-24T11:59:30Z": "just now", "2026-11-24T11:55:00Z": "5m ago", "2026-11-24T09:00:00Z": "3h ago", "2026-11-20T12:00:00Z": "4d ago", "not a date": ""} {
			eq(t, FormatAge(iso, time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC).UnixMilli()), w)
		}
	})
	t.Run("finds agents by name, id or description", func(t *testing.T) {
		a := []p.AgentChoice{{Name: "Claude", ID: "claude-acp"}, {Name: "Codex", ID: "codex-acp", Description: p.Ptr("OpenAI's coding assistant")}, {ID: "grok-build", Name: "Grok Build"}}
		eq(t, MatchAgents(a, ""), a)
		eq(t, MatchAgents(a, "GROK"), a[2:])
		eq(t, MatchAgents(a, "openai"), a[1:2])
		eq(t, MatchAgents(a, "acp"), a[:2])
	})
	t.Run("lists every model when nothing is typed", func(t *testing.T) {
		eq(t, MatchModels(models, ""), models)
		eq(t, MatchModels(models, "  "), models)
	})
	t.Run("finds models by name, value or description, words in any order", func(t *testing.T) {
		for q, i := range map[string]int{"SONNET": 1, "5.5 complex": 0, "answers quick": 2} {
			eq(t, MatchModels(models, q), models[i:i+1])
		}
		eq(t, len(MatchModels(models, "opus haiku")), 0)
	})
	t.Run("ranks name and value matches ahead of description-only ones, so Enter picks them", func(t *testing.T) {
		eq(t, MatchModels(models, "fast"), []p.ConfigChoice{models[3], models[2]})
		eq(t, MatchModels(models, "opus")[0].Value, "opus")
	})
	t.Run("offers no /model when the agent has no model option", func(t *testing.T) {
		s := play()
		s.ConfigOptions = []p.SessionConfigOption{selectOption("thought_level", "low")}
		eq(t, len(s.Config(nil).Models), 0)
		eq(t, len(s.MatchCommands("/model")), 0)
	})
	t.Run("moves through the agent tiles by row and column", func(t *testing.T) {
		for _, a := range []struct {
			i    int
			k    string
			n, w int
		}{{0, "Right", 9, 1}, {0, "Left", 9, 8}, {1, "Down", 9, 4}, {7, "Down", 9, 7}, {4, "Up", 9, 1}, {1, "Up", 9, 1}, {4, "Down", 5, 4}} {
			eq(t, MoveInGrid(a.i, "Arrow"+a.k, a.n, 3), a.w)
		}
	})
	t.Run("offers /resume only to an agent that can reopen sessions", func(t *testing.T) {
		s := play(session)
		eq(t, slices.ContainsFunc(s.MatchCommands("/res"), func(c Command) bool { return c.Name == "resume" }), false)
		s.Session.Features.Resume = true
		eq(t, s.MatchCommands("/res")[0].Name, "resume")
		eq(t, s.MatchCommands("/age")[0].Name, "agent")
	})
	t.Run("offers /model only when the agent has a model to choose, and over the agent's own", func(t *testing.T) {
		s := play()
		s.Commands = []Command{{Name: "model", Description: "The agent's own"}}
		eq(t, len(s.MatchCommands("/mo")), 0)
		s.ConfigOptions = []p.SessionConfigOption{selectOption("model", "opus")}
		eq(t, s.MatchCommands("/mo"), []Command{{Name: "model", Description: "Choose the model"}})
	})
	t.Run("offers /restart and puts it first with the version when an update is ready", func(t *testing.T) {
		s := play()
		eq(t, len(s.MatchCommands("/restart")), 1)
		s.UpdateVersion = "0.4.0"
		c := s.MatchCommands("/")[0]
		eq(t, c.Name, "restart")
		eq(t, strings.Contains(c.Description, "0.4.0"), true)
	})
}
