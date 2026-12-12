package agent

import "github.com/backyardbit/claudesaurus/go/internal/protocol"

// ranks orders the agents' permission modes from the most careful to the least, so that one
// agent's mode can be compared with another's.
var ranks = map[string]int{
	"plan":              0,
	"read-only":         0,
	"default":           1,
	"acceptEdits":       2,
	"accept-edits":      2,
	"auto_edit":         2,
	"autoEdit":          2,
	"workspace-write":   2,
	"auto":              3,
	"agent":             3,
	"yolo":              3,
	"bypassPermissions": 4,
	"agent-full-access": 4,
	"full-access":       4,
}

// ModeRank is how much a mode lets an agent do without asking. A mode it does not know ranks
// with "default".
func ModeRank(value string) int {
	if rank, ok := ranks[value]; ok {
		return rank
	}
	return 1
}

// asksInAuto are the agents that still ask permission in their auto mode, by the id of that
// mode: the chat answers for them.
var asksInAuto = map[string]string{"antigravity-acp": "auto"}

// ApprovesEverything reports whether the chat allows every permission request of an agent in
// this mode without showing it: Antigravity in its auto mode, which asks all the same. An empty
// mode is one not known yet.
func ApprovesEverything(agentID, mode string) bool {
	return mode != "" && asksInAuto[agentID] == mode
}

// ModeOption is the session's mode option, when it has one and it is a list of choices.
func ModeOption(options []protocol.SessionConfigOption) *protocol.SessionConfigOption {
	option := findOption(options, func(o protocol.SessionConfigOption) bool { return o.CategoryText() == "mode" })
	if option == nil || option.Type != protocol.ConfigSelect {
		return nil
	}
	return option
}

// byRank picks the choice of the highest rank, the first of them, or of the lowest, the last.
func byRank(choices []protocol.ConfigChoice, highest bool) protocol.ConfigChoice {
	best := choices[0]
	for _, choice := range choices[1:] {
		if (ModeRank(choice.Value) > ModeRank(best.Value)) == highest {
			best = choice
		}
	}
	return best
}

func firstOfRank(choices []protocol.ConfigChoice, rank int) *protocol.ConfigChoice {
	for i := range choices {
		if ModeRank(choices[i].Value) == rank {
			return &choices[i]
		}
	}
	return nil
}

// AutoMode is the change that puts a session in its agent's auto mode: the mode of rank 3, or
// failing that of rank 4. With a ceiling (a subagent's, set by its parent's mode) only modes at
// or under it count, and the broadest of them is the fallback. It is nil when there is nothing
// to change.
func AutoMode(options []protocol.SessionConfigOption, ceiling *int) *ConfigChange {
	option := ModeOption(options)
	if option == nil {
		return nil
	}
	allowed := option.Choices()
	if ceiling != nil {
		within := []protocol.ConfigChoice{}
		for _, choice := range allowed {
			if ModeRank(choice.Value) <= *ceiling {
				within = append(within, choice)
			}
		}
		allowed = within
	}
	pick := firstOfRank(allowed, 3)
	if pick == nil {
		pick = firstOfRank(allowed, 4)
	}
	if pick == nil && ceiling != nil && len(allowed) > 0 {
		broadest := byRank(allowed, true)
		pick = &broadest
	}
	if pick == nil || pick.Value == option.CurrentValue.Text {
		return nil
	}
	return &ConfigChange{ConfigID: option.ID, Value: pick.Value}
}

// ModeWithin is the change that brings a session's mode down to a ceiling: to the broadest mode
// at or under it, or when there is none to the most careful mode there is. It is nil when the
// mode is within the ceiling already.
func ModeWithin(options []protocol.SessionConfigOption, ceiling int) *ConfigChange {
	option := ModeOption(options)
	if option == nil || ModeRank(option.CurrentValue.Text) <= ceiling {
		return nil
	}
	choices := option.Choices()
	if len(choices) == 0 {
		return nil
	}
	allowed := []protocol.ConfigChoice{}
	for _, choice := range choices {
		if ModeRank(choice.Value) <= ceiling {
			allowed = append(allowed, choice)
		}
	}
	pick := byRank(choices, false)
	if len(allowed) > 0 {
		pick = byRank(allowed, true)
	}
	return &ConfigChange{ConfigID: option.ID, Value: pick.Value}
}
