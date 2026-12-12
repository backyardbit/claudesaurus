package agent

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/modes.test.ts.

func modes(currentValue string, values []string) []protocol.SessionConfigOption {
	option := protocol.SessionConfigOption{
		ID: "mode", Name: "Mode", Category: ptr("mode"), Type: protocol.ConfigSelect,
		CurrentValue: protocol.TextValue(currentValue),
	}
	for _, value := range values {
		option.Options = append(option.Options, protocol.ConfigEntry{ConfigChoice: protocol.ConfigChoice{Value: value, Name: value}})
	}
	return []protocol.SessionConfigOption{option}
}

var (
	claudeModes      = []string{"default", "acceptEdits", "plan", "auto", "bypassPermissions"}
	codexModes       = []string{"read-only", "workspace-write", "agent", "agent-full-access"}
	antigravityModes = []string{"default", "auto_edit", "yolo"}
	geminiModes      = []string{"default", "autoEdit", "yolo", "plan"}
	antigravity15    = []string{"default", "accept-edits", "auto", "plan"}
)

func mode(value string) *ConfigChange { return &ConfigChange{ConfigID: "mode", Value: value} }

func TestKeepsAModeAtOrUnderTheParents(t *testing.T) {
	equal(t, ModeWithin(modes("acceptEdits", claudeModes), ModeRank("auto")), (*ConfigChange)(nil))
	equal(t, ModeWithin(modes("agent", codexModes), ModeRank("auto")), (*ConfigChange)(nil))
	equal(t, ModeWithin(modes("auto_edit", antigravityModes), ModeRank("auto")), (*ConfigChange)(nil))
	equal(t, ModeWithin(modes("yolo", antigravityModes), ModeRank("auto")), (*ConfigChange)(nil))
}

func TestLowersABroaderModeToTheBroadestOneTheParentAllows(t *testing.T) {
	equal(t, ModeWithin(modes("bypassPermissions", claudeModes), ModeRank("acceptEdits")), mode("acceptEdits"))
	equal(t, ModeWithin(modes("agent", codexModes), ModeRank("default")), mode("read-only"))
	equal(t, ModeWithin(modes("agent-full-access", codexModes), ModeRank("auto")), mode("agent"))
	equal(t, ModeWithin(modes("yolo", antigravityModes), ModeRank("acceptEdits")), mode("auto_edit"))
	equal(t, ModeWithin(modes("bypassPermissions", claudeModes), ModeRank("yolo")), mode("auto"))
}

func TestPicksEachAgentsAutoModeFallingBackToYoloWhenThereIsNoAutoMode(t *testing.T) {
	equal(t, AutoMode(modes("default", claudeModes), nil), mode("auto"))
	equal(t, AutoMode(modes("workspace-write", codexModes), nil), mode("agent"))
	equal(t, AutoMode(modes("default", antigravityModes), nil), mode("yolo"))
	equal(t, AutoMode(modes("default", geminiModes), nil), mode("yolo"))
	equal(t, AutoMode(nil, nil), (*ConfigChange)(nil))
}

func TestReturnsNullWhenAlreadyInTheTargetMode(t *testing.T) {
	equal(t, AutoMode(modes("auto", claudeModes), nil), (*ConfigChange)(nil))
	equal(t, AutoMode(modes("yolo", antigravityModes), nil), (*ConfigChange)(nil))
}

func TestRespectsASubagentModeCeilingWhenChoosingAnAutoMode(t *testing.T) {
	equal(t, AutoMode(modes("default", claudeModes), ptr(ModeRank("yolo"))), mode("auto"))
	equal(t, AutoMode(modes("default", antigravityModes), ptr(ModeRank("yolo"))), mode("yolo"))
	equal(t, AutoMode(modes("default", antigravityModes), ptr(ModeRank("auto"))), mode("yolo"))
	equal(t, AutoMode(modes("default", antigravityModes), ptr(ModeRank("acceptEdits"))), mode("auto_edit"))
	equal(t, AutoMode(modes("default", claudeModes), ptr(ModeRank("acceptEdits"))), mode("acceptEdits"))
	equal(t, AutoMode(modes("default", claudeModes), ptr(ModeRank("plan"))), mode("plan"))
}

func TestPicksAntigravity15sAutoModeAndRanksItsAcceptEditsWithAcceptEdits(t *testing.T) {
	equal(t, AutoMode(modes("default", antigravity15), ptr(ModeRank("auto"))), mode("auto"))
	equal(t, AutoMode(modes("default", antigravity15), ptr(ModeRank("acceptEdits"))), mode("accept-edits"))
	equal(t, ModeWithin(modes("auto", antigravity15), ModeRank("default")), mode("default"))
}

func TestApprovesEverythingOnlyForAntigravityInItsAutoMode(t *testing.T) {
	equal(t, ApprovesEverything("antigravity-acp", "auto"), true)
	equal(t, ApprovesEverything("antigravity-acp", "default"), false)
	equal(t, ApprovesEverything("antigravity-acp", "accept-edits"), false)
	equal(t, ApprovesEverything("antigravity-acp", ""), false)
	equal(t, ApprovesEverything("claude-acp", "auto"), false)
	equal(t, ApprovesEverything("codex-acp", "auto"), false)
}
