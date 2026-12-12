package agent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
)

// src/main/connectors.test.ts and src/main/launch.test.ts, case for case.

var (
	testClaude = ClaudeInstall{NodePath: "node", AdapterEntry: "builtin.js", Version: "0.110.0"}
	testCodex  = RegistryAgent{
		ID: "codex-acp", Name: "Codex", Version: "2.14.0",
		Npx: &Package{Package: "@agentclientprotocol/codex-acp@2.14.0"},
	}
)

// connectorPanes makes the connectors of panes that share one cache folder.
func connectorPanes(t *testing.T) func(overrides func(options *ConnectorOptions)) *Connectors {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_PATH", "")
	return func(overrides func(options *ConnectorOptions)) *Connectors {
		options := ConnectorOptions{
			Home:           home,
			BundledVersion: testClaude.Version,
			Verify:         func(Release) error { return nil },
			Registry:       func(bool) ([]RegistryAgent, error) { return []RegistryAgent{testCodex}, nil },
			LatestCLI:      func() (string, error) { return "0.177.3", nil },
		}
		if overrides != nil {
			overrides(&options)
		}
		pane := NewConnectors(options)
		t.Cleanup(pane.Stop)
		return pane
	}
}

func resolved(t *testing.T, pane *Connectors, id string) Release {
	t.Helper()
	release, err := pane.Resolve(id)
	if err != nil {
		t.Fatal(err)
	}
	return release
}

func cliOf(release Release) string {
	if release.CLI == nil {
		return "null"
	}
	return *release.CLI
}

func TestACLIOnlyUpgradeReachesNewCodexPanesAndPromptsExistingOnesToReconnect(t *testing.T) {
	pane := connectorPanes(t)
	first, second := pane(nil), pane(nil)
	old := Release{Entry: testCodex, CLI: ptr("0.176.1")}
	first.Connected(old)
	second.Connected(resolved(t, second, testCodex.ID))
	sameJSON(t, first.State().Connectors, `[{"id":"codex-acp","name":"Codex","version":"2.14.0","cli":"0.176.1","changes":["CLI 0.176.1 → 0.177.3"],"status":"available"}]`)
	equal(t, first.Update(testCodex.ID), true)
	equal(t, second.State().Connectors[0].Status, "reconnect")
	fresh := pane(nil)
	release := resolved(t, fresh, testCodex.ID)
	prepared, err := PrepareLaunch(release, testClaude, &fakeInstaller{}, func(string) {}, "")
	equal(t, err, error(nil))
	if !strings.Contains(" "+strings.Join(prepared.Launch.Args, " ")+" ", " @openai/codex@0.177.3 ") {
		t.Errorf("got %v", prepared.Launch.Args)
	}
	equal(t, prepared.Launch.Env, []acp.EnvVariable{{Name: "CODEX_PATH", Value: "codex"}})
	first.Connected(release)
	equal(t, first.State().Connectors[0].Status, "current")
}

func TestTwoPanesCannotInstallOverOneAnotherAndAFailedHandshakeLeavesTheOldVersionUsable(t *testing.T) {
	pane := connectorPanes(t)
	started, rejectCheck := make(chan struct{}), make(chan error)
	first := pane(func(options *ConnectorOptions) {
		options.Verify = func(Release) error {
			close(started)
			return <-rejectCheck
		}
	})
	second := pane(nil)
	first.Connected(Release{Entry: testCodex, CLI: ptr("0.176.1")})
	second.Check()
	result := make(chan bool)
	go func() { result <- first.Update(testCodex.ID) }()
	<-started
	equal(t, first.State().Connectors[0].Status, "installing")
	equal(t, second.Update(testCodex.ID), false)
	rejectCheck <- errors.New("Could not initialize")
	equal(t, <-result, false)
	failed := first.State().Connectors[0]
	equal(t, failed.Status, "failed")
	equal(t, *failed.Problem, "Could not initialize")
	equal(t, cliOf(resolved(t, pane(nil), testCodex.ID)), "0.176.1")
	equal(t, second.Update(testCodex.ID), true)
	equal(t, cliOf(resolved(t, pane(nil), testCodex.ID)), "0.177.3")
}

func TestClaudeStartsBundledUpdatesIndependentlyAndDefersToANewerBundle(t *testing.T) {
	pane := connectorPanes(t)
	entry := RegistryAgent{
		ID: "claude-acp", Name: "Claude", Version: "0.117.1",
		Npx: &Package{Package: "@agentclientprotocol/claude-agent-acp@0.117.1"},
	}
	app := pane(func(options *ConnectorOptions) {
		options.Registry = func(bool) ([]RegistryAgent, error) { return []RegistryAgent{entry, testCodex}, nil }
	})
	bundled := resolved(t, app, entry.ID)
	prepared, err := PrepareLaunch(bundled, testClaude, &fakeInstaller{}, func(string) {}, "")
	equal(t, err, error(nil))
	equal(t, prepared.Launch.Args, []string{"builtin.js"})
	app.Connected(bundled)
	ids := []string{}
	for _, connector := range app.State().Connectors {
		ids = append(ids, connector.ID)
	}
	equal(t, ids, []string{entry.ID})
	equal(t, app.Update(entry.ID), true)
	equal(t, resolved(t, pane(nil), entry.ID).Entry.Version, "0.117.1")
	newerBundle := pane(func(options *ConnectorOptions) { options.BundledVersion = "0.119.0" })
	equal(t, resolved(t, newerBundle, entry.ID).Entry.Version, "0.119.0")
}

func TestRegistryOutagesLeaveCLIChecksWorkingAndNeverDowngradeTheAdapter(t *testing.T) {
	pane := connectorPanes(t)
	app := pane(func(options *ConnectorOptions) {
		options.Registry = func(bool) ([]RegistryAgent, error) { return nil, errors.New("offline") }
	})
	later := testCodex
	later.Version = "2.16.0"
	app.Connected(Release{Entry: later, CLI: ptr("0.176.1")})
	if problem := app.State().Problem; problem == nil || !strings.Contains(*problem, "registry") {
		t.Errorf("got %v", problem)
	}
	equal(t, app.Update(testCodex.ID), true)
	second := pane(nil)
	second.Check()
	equal(t, second.State().Connectors[0].Version, "2.16.0")
	equal(t, second.State().Connectors[0].Status, "current")
}

func TestCursorUpdatesAcrossZeroPaddedCalendarDates(t *testing.T) {
	pane := connectorPanes(t)
	target := CurrentTarget()
	if target == "" {
		target = "other"
	}
	cursor := RegistryAgent{
		ID: "cursor", Name: "Cursor", Version: "2026.12.10",
		Binary: map[string]BinaryTarget{target: {Archive: "cursor.tar.gz", Cmd: "cursor"}},
	}
	if CurrentTarget() == "" {
		t.Skip("the registry has no name for this computer, so no binary runs here")
	}
	app := pane(func(options *ConnectorOptions) {
		options.Registry = func(bool) ([]RegistryAgent, error) {
			later := cursor
			later.Version = "2027.01.02"
			return []RegistryAgent{later}, nil
		}
	})
	app.Connected(Release{Entry: cursor})
	equal(t, app.State().Connectors[0].Changes, []string{"2026.12.10 → 2027.01.02"})
}

func TestACustomCodexExecutableStaysOutsideManagedCLIUpdates(t *testing.T) {
	pane := connectorPanes(t)
	t.Setenv("CODEX_PATH", "/custom/codex")
	app := pane(nil)
	app.Connected(resolved(t, app, testCodex.ID))
	sameJSON(t, app.State().Connectors, `[{"id":"codex-acp","name":"Codex","version":"2.14.0","cli":null,"changes":[],"status":"current"}]`)
}

// This runs test/fixtures/questionAgent.mjs, as the TypeScript test does, so it needs node.
func TestTheUpdateProbeRequiresAnACPHandshake(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	fakeAgent, err := filepath.Abs(filepath.Join("..", "..", "..", "test", "fixtures", "questionAgent.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fakeAgent); err != nil {
		t.Skip("the fixture is gone")
	}
	equal(t, VerifyLaunch(LaunchCommand{Command: node, Args: []string{fakeAgent}}, nil), error(nil))
	err = VerifyLaunch(LaunchCommand{Command: node, Args: []string{"-e", "process.exit(1)"}}, nil)
	if err == nil || err.Error() != "Connector stopped during initialization." {
		t.Errorf("got %v", err)
	}
	if err := VerifyLaunch(LaunchCommand{Command: filepath.Join(t.TempDir(), "none")}, nil); err == nil {
		t.Error("a program that is not there passed")
	}
}

// A release is kept as the TypeScript app writes it, and one it wrote is read.
func TestAReleaseIsKeptInTheFormTheTypeScriptAppReads(t *testing.T) {
	pane := connectorPanes(t)
	app := pane(nil)
	app.Connected(Release{Entry: testCodex, CLI: ptr("0.176.1")})
	file := app.file(testCodex.ID)
	saved, err := os.ReadFile(file)
	equal(t, err, error(nil))
	equal(t, string(saved), `{"entry":{"id":"codex-acp","name":"Codex","version":"2.14.0","distribution":{"npx":{"package":"@agentclientprotocol/codex-acp@2.14.0"}}},"cli":"0.176.1"}`)
	for written, want := range map[string]string{
		`{"entry":{"id":"codex-acp","name":"Codex","version":"2.15.0","distribution":{"npx":{"package":"codex-acp@2.15.0","args":[]}}},"cli":null}`: "2.15.0 null",
		// No CLI named at all, a CLI that is no version, another agent's entry, and one that
		// cannot run here are not releases of this agent.
		`{"entry":{"id":"codex-acp","name":"Codex","version":"2.15.0","distribution":{"npx":{"package":"codex-acp@2.15.0"}}}}`:                "",
		`{"entry":{"id":"codex-acp","name":"Codex","version":"2.15.0","distribution":{"npx":{"package":"codex-acp@2.15.0"}}},"cli":"latest"}`: "",
		`{"entry":{"id":"cursor","name":"Cursor","version":"2.15.0","distribution":{"npx":{"package":"cursor"}}},"cli":null}`:                 "",
		`{"entry":{"id":"codex-acp","name":"Codex","version":"2.15.0","distribution":{}},"cli":null}`:                                         "",
		`not JSON`: "",
	} {
		if err := os.WriteFile(file, []byte(written), 0o644); err != nil {
			t.Fatal(err)
		}
		got := ""
		if release := app.installed(testCodex.ID); release != nil {
			got = release.Entry.Version + " " + cliOf(*release)
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", written, got, want)
		}
	}
}

// A build with no copy of Claude's adapter on this computer fetches the bundled version.
func TestABuildWithoutTheAdapterFetchesTheBundledVersion(t *testing.T) {
	pane := connectorPanes(t)
	app := pane(func(options *ConnectorOptions) {
		options.BundledPackage = "@agentclientprotocol/claude-agent-acp@0.110.0"
	})
	bundled := resolved(t, app, ClaudeID)
	claude := ClaudeInstall{NodePath: "node", Version: testClaude.Version}
	reports := []string{}
	prepared, err := PrepareLaunch(bundled, claude, &fakeInstaller{}, func(detail string) { reports = append(reports, detail) }, "")
	equal(t, err, error(nil))
	equal(t, prepared, Prepared{Name: "Claude", Launch: LaunchCommand{Command: "npx", Args: []string{"--yes", "@agentclientprotocol/claude-agent-acp@0.110.0"}}})
	equal(t, reports, []string{"Starting Claude, which npx may first download…"})
	app.Connected(bundled)
	sameJSON(t, app.State().Connectors, `[{"id":"claude-acp","name":"Claude","version":"0.110.0","cli":null,"changes":[],"status":"current"}]`)
}

var codexPackage = Package{Package: "@agentclientprotocol/codex-acp@2.14.0", Args: []string{}}

func TestCodexResolvesTheCurrentCLIInsteadOfTheAdaptersCachedDependency(t *testing.T) {
	t.Setenv("CODEX_PATH", "")
	equal(t, NpmLaunch("codex-acp", "node", codexPackage, nil), LaunchCommand{
		Command: "npx",
		Args: []string{
			"--yes", "--package", "@agentclientprotocol/codex-acp@2.14.0",
			"--package", "@openai/codex@latest", "--", "codex-acp",
		},
		Env: []acp.EnvVariable{{Name: "CODEX_PATH", Value: "codex"}},
	})
}

func TestCodexKeepsAnExplicitCLIOverride(t *testing.T) {
	t.Setenv("CODEX_PATH", "/custom/codex")
	launch := NpmLaunch("codex-acp", "node", codexPackage, nil)
	equal(t, launch.Env, []acp.EnvVariable{{Name: "CODEX_PATH", Value: "/custom/codex"}})
	equal(t, launch.Args, []string{"--yes", "@agentclientprotocol/codex-acp@2.14.0"})
}

func TestOtherNpmAgentsKeepTheirRegistryCommand(t *testing.T) {
	equal(t, NpmLaunch("opencode", "node", Package{Package: "opencode@1.0.0", Args: []string{"acp"}}, nil), LaunchCommand{
		Command: "npx",
		Args:    []string{"--yes", "opencode@1.0.0", "acp"},
	})
}
