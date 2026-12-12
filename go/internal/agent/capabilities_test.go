package agent

import (
	"encoding/json"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/capabilities.test.ts.

func features(t *testing.T, initialized string) protocol.AgentFeatures {
	t.Helper()
	var response acp.InitializeResponse
	if err := json.Unmarshal([]byte(initialized), &response); err != nil {
		t.Fatal(err)
	}
	return AgentFeatures(response)
}

func TestClaudeAndCodexCanResumeSteerAndTakeTheSystemPrompt(t *testing.T) {
	got := features(t, `{
		"protocolVersion": 1,
		"agentCapabilities": {
			"loadSession": true,
			"promptCapabilities": {"image": true, "embeddedContext": true},
			"sessionCapabilities": {"list": {}, "resume": {}, "systemPrompt": {}}
		},
		"_meta": {"steering": {"supported": true}}
	}`)
	equal(t, got, protocol.AgentFeatures{Resume: true, Steer: true, SystemPrompt: true, EmbeddedContext: true})
}

func TestGrokResumesButCannotSteerOrTakeTheSystemPrompt(t *testing.T) {
	got := features(t, `{
		"protocolVersion": 1,
		"agentCapabilities": {
			"loadSession": true,
			"promptCapabilities": {"embeddedContext": true},
			"sessionCapabilities": {"list": {}, "resume": {}, "close": {}},
			"_meta": {"x.ai/fs_notify": true}
		},
		"_meta": {"agentVersion": "1.0.93"}
	}`)
	equal(t, got, protocol.AgentFeatures{Resume: true, Steer: false, SystemPrompt: false, EmbeddedContext: true})
}

func TestAntigravitysOwnSystemPromptFlagDoesNotCountSinceItIgnoresThePrompt(t *testing.T) {
	got := features(t, `{
		"protocolVersion": 1,
		"agentCapabilities": {
			"loadSession": true,
			"promptCapabilities": {"embeddedContext": true},
			"sessionCapabilities": {"list": {}},
			"_meta": {"antigravity": {"tier": true, "systemPrompt": {"append": true}}}
		}
	}`)
	equal(t, []bool{got.Resume, got.SystemPrompt, got.EmbeddedContext}, []bool{true, false, true})
}

func TestAnAgentThatAdvertisesNothingGetsTheBaseline(t *testing.T) {
	equal(t, features(t, `{"protocolVersion": 1}`), protocol.AgentFeatures{})
	loadOnly := features(t, `{"protocolVersion": 1, "agentCapabilities": {"loadSession": true}}`)
	equal(t, loadOnly.Resume, false)
	steerOff := features(t, `{"protocolVersion": 1, "_meta": {"steering": {"supported": false}}}`)
	equal(t, steerOff.Steer, false)
}

type choice struct{ value, name string }

func selectOption(id, category string, choices ...choice) protocol.SessionConfigOption {
	option := protocol.SessionConfigOption{
		ID: id, Name: id, Category: &category, Type: protocol.ConfigSelect,
		CurrentValue: protocol.TextValue("a"), Options: []protocol.ConfigEntry{},
	}
	for i, c := range choices {
		if i == 0 {
			option.CurrentValue = protocol.TextValue(c.value)
		}
		if c.name == "" {
			c.name = c.value
		}
		option.Options = append(option.Options, protocol.ConfigEntry{ConfigChoice: protocol.ConfigChoice{Value: c.value, Name: c.name}})
	}
	return option
}

func TestAppliesCommandLineSettingsToTheOptionsTheSessionHas(t *testing.T) {
	options := []protocol.SessionConfigOption{selectOption("model", "model"), selectOption("reasoning", "thought_level")}
	requested := []StartupSetting{{"model", "gpt-6"}, {"effort", "high"}, {"mode", "plan"}}
	applied, skipped := PickStartupConfig(requested, options)
	equal(t, applied, []ConfigChange{{"model", "gpt-6"}, {"reasoning", "high"}})
	equal(t, skipped, []string{"mode"})
	applied, skipped = PickStartupConfig(nil, options)
	equal(t, applied, []ConfigChange{})
	equal(t, skipped, []string{})
}

func TestLeavesOutValuesTheAgentDoesNotOfferSuchAsAClaudeModelOnAntigravity(t *testing.T) {
	options := []protocol.SessionConfigOption{
		selectOption("model", "model", choice{"gemini-3.8-flash", "Gemini 3.8 Flash"}, choice{"gemini-4-neon", "Gemini 4 Neon"}),
		selectOption("thinking_level", "thought_level", choice{value: "low"}, choice{value: "high"}),
	}
	applied, skipped := PickStartupConfig([]StartupSetting{{"model", "haiku"}, {"effort", "LOW"}}, options)
	equal(t, applied, []ConfigChange{{"thinking_level", "low"}})
	equal(t, skipped, []string{})
}

func TestMatchesAChoiceByDisplayNameWhenTheValueDiffers(t *testing.T) {
	options := []protocol.SessionConfigOption{selectOption("model", "model", choice{"gemini-3.8-flash", "Gemini 3.8 Flash"})}
	applied, skipped := PickStartupConfig([]StartupSetting{{"model", "Gemini 3.8 Flash"}}, options)
	equal(t, applied, []ConfigChange{{"model", "gemini-3.8-flash"}})
	equal(t, skipped, []string{})
}
