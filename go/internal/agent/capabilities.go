package agent

import (
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// AgentFeatures reads from an agent's answer to initialize what the chat can do with it.
func AgentFeatures(initialized acp.InitializeResponse) protocol.AgentFeatures {
	steer, _ := protocol.AsBool(protocol.Field(protocol.Field(initialized.Meta, "steering"), "supported"))
	return protocol.AgentFeatures{
		Resume:          initialized.LoadSession && initialized.ListSessions,
		Steer:           steer,
		SystemPrompt:    initialized.SystemPrompt,
		EmbeddedContext: initialized.EmbeddedContext,
	}
}

// startupCategories maps the command line's settings to the categories agents file them under.
var startupCategories = map[string]string{"model": "model", "effort": "thought_level", "mode": "mode"}

// StartupSetting is a setting asked for on the command line, such as --model opus.
type StartupSetting struct {
	Name  string
	Value string
}

// ConfigChange is a value to give one of a session's config options.
type ConfigChange struct {
	ConfigID string
	Value    string
}

// PickStartupConfig matches the settings asked for on the command line to the options a session
// has. A setting the session has no option for is skipped, by name. One whose value is none of
// the option's choices is left out quietly: a Claude model asked of another agent, say.
func PickStartupConfig(requested []StartupSetting, options []protocol.SessionConfigOption) (applied []ConfigChange, skipped []string) {
	applied, skipped = []ConfigChange{}, []string{}
	for _, setting := range requested {
		option := findOption(options, func(o protocol.SessionConfigOption) bool { return o.ID == setting.Name })
		if option == nil {
			category, known := startupCategories[setting.Name]
			option = findOption(options, func(o protocol.SessionConfigOption) bool {
				if !known {
					return o.Category == nil
				}
				return o.Category != nil && *o.Category == category
			})
		}
		if option == nil {
			skipped = append(skipped, setting.Name)
			continue
		}
		choices := option.Choices()
		if len(choices) == 0 {
			applied = append(applied, ConfigChange{option.ID, setting.Value})
			continue
		}
		lower := strings.ToLower(setting.Value)
		matchers := []func(protocol.ConfigChoice) bool{
			func(c protocol.ConfigChoice) bool { return c.Value == setting.Value },
			func(c protocol.ConfigChoice) bool { return strings.ToLower(c.Value) == lower },
			func(c protocol.ConfigChoice) bool { return strings.ToLower(c.Name) == lower },
		}
	matching:
		for _, matches := range matchers {
			for _, choice := range choices {
				if matches(choice) {
					applied = append(applied, ConfigChange{option.ID, choice.Value})
					break matching
				}
			}
		}
	}
	return applied, skipped
}

func findOption(options []protocol.SessionConfigOption, matches func(protocol.SessionConfigOption) bool) *protocol.SessionConfigOption {
	for i := range options {
		if matches(options[i]) {
			return &options[i]
		}
	}
	return nil
}
