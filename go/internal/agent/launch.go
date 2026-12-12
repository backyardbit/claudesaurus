package agent

import (
	"fmt"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// LaunchCommand is the command that starts an agent: a program, its arguments, and variables to
// add to its environment, in the order they were set.
type LaunchCommand struct {
	Command string
	Args    []string
	Env     []acp.EnvVariable
}

// SetEnv sets a variable: where it already is when it is set already, as a JavaScript Map does,
// and otherwise at the end.
func (c *LaunchCommand) SetEnv(name, value string) {
	for i := range c.Env {
		if c.Env[i].Name == name {
			c.Env[i].Value = value
			return
		}
	}
	c.Env = append(c.Env, acp.EnvVariable{Name: name, Value: value})
}

// Prepared is an agent ready to start: the name to show for it and the command that runs it.
type Prepared struct {
	Name   string
	Launch LaunchCommand
}

// ClaudeInstall is the copy of Claude's adapter, a Node program, that this build starts by
// default: the Node that runs it, the adapter's version, and its entry file. A build that has
// no copy of the adapter on this computer leaves AdapterEntry empty; its release of Claude then
// names the adapter's npm package, which npx fetches (see ConnectorOptions.BundledPackage).
type ClaudeInstall struct {
	NodePath     string
	AdapterEntry string
	Version      string
}

// Release is a version of an agent's connector: its entry in the ACP registry and, for Codex,
// the version of the Codex CLI to run beside it (nil for whatever is newest, or for an agent
// that has none).
type Release struct {
	Entry RegistryAgent
	CLI   *string
}

// MarshalJSON writes a release as it is kept on disk: JSON.stringify of the TypeScript's.
func (r Release) MarshalJSON() ([]byte, error) {
	var cli any
	if r.CLI != nil {
		cli = *r.CLI
	}
	return protocol.Marshal(protocol.Object{{Key: "entry", Value: r.Entry}, {Key: "cli", Value: cli}})
}

// Installer downloads agents that are published as binaries. It is the launcher's install
// package, seen from here.
type Installer interface {
	// InstallBinary makes sure an agent's binary for this platform is in the cache under home,
	// reporting what it is doing as it goes, and returns the folder it is in.
	InstallBinary(home string, agent RegistryAgent, target BinaryTarget, report func(status string)) (folder string, err error)
	// CommandPath is the path of the agent's command in its folder, and an error when the
	// command would be outside the folder.
	CommandPath(folder, cmd string) (string, error)
}

// PrepareLaunch works out how to start a release of an agent, downloading it first when it
// must: Claude from the copy of its adapter this build has, when the release is that version,
// and anything else as the registry publishes it, a binary, an npm package or a Python package.
// home is the cache folder binaries are kept in; "" is the app's.
func PrepareLaunch(release Release, claude ClaudeInstall, installer Installer, report func(detail string), home string) (Prepared, error) {
	entry := release.Entry
	agentID := entry.ID
	if home == "" {
		home = paths.Cache()
	}
	if agentID == ClaudeID && entry.Version == claude.Version && claude.AdapterEntry != "" {
		return Prepared{
			Name:   AgentName(agentID, nil),
			Launch: LaunchCommand{Command: claude.NodePath, Args: []string{claude.AdapterEntry}},
		}, nil
	}
	name := AgentName(agentID, &entry)
	distribution, ok := PickDistribution(entry, CurrentTarget())
	if !ok {
		return Prepared{}, fmt.Errorf("%s publishes no build for this computer.", name)
	}
	if distribution.Kind == "binary" {
		target := distribution.Target
		named := entry
		named.Name = name
		folder, err := installer.InstallBinary(home, named, target, report)
		if err != nil {
			return Prepared{}, err
		}
		command, err := installer.CommandPath(folder, target.Cmd)
		if err != nil {
			return Prepared{}, err
		}
		args := target.Args
		if args == nil {
			args = []string{}
		}
		return Prepared{Name: name, Launch: LaunchCommand{Command: command, Args: args, Env: append([]acp.EnvVariable(nil), target.Env...)}}, nil
	}
	report(fmt.Sprintf("Starting %s, which %s may first download…", name, distribution.Kind))
	if distribution.Kind == "npx" {
		return Prepared{Name: name, Launch: NpmLaunch(agentID, claude.NodePath, Package{Package: distribution.Package, Args: distribution.Args}, release.CLI)}, nil
	}
	args := append([]string{distribution.Package}, distribution.Args...)
	return Prepared{Name: name, Launch: LaunchCommand{Command: "uvx", Args: args}}, nil
}

// CodexID is the registry id of Codex, whose adapter runs the Codex CLI.
const CodexID = "codex-acp"

// NpmLaunch is the command that starts an agent published as an npm package, through npx.
// Codex's adapter would run whatever Codex CLI npm cached as its dependency; unless CODEX_PATH
// names a CLI of the user's own, it is started with a CLI package of its own beside it, of the
// version given or else the latest, and told to run that.
func NpmLaunch(agentID, nodePath string, distribution Package, cli *string) LaunchCommand {
	launch := LaunchCommand{Command: install.BesideNode(nodePath, "npx")}
	own := os.Getenv("CODEX_PATH")
	if agentID == CodexID && own == "" {
		version := "latest"
		if cli != nil && *cli != "" {
			version = *cli
		}
		launch.Args = append([]string{"--yes", "--package", distribution.Package, "--package", "@openai/codex@" + version, "--", "codex-acp"}, distribution.Args...)
	} else {
		launch.Args = append([]string{"--yes", distribution.Package}, distribution.Args...)
	}
	if agentID == CodexID {
		if own == "" {
			own = "codex"
		}
		launch.Env = []acp.EnvVariable{{Name: "CODEX_PATH", Value: own}}
	}
	return launch
}

// AgentChoices lists the agents to offer in the picker: Claude first, then the others the app
// runs that the registry lists and that can run here. When the registry cannot be read, Claude
// is the only choice.
func AgentChoices(claudeVersion string) []protocol.AgentChoice {
	choices := []protocol.AgentChoice{{
		ID:          ClaudeID,
		Name:        AgentName(ClaudeID, nil),
		Version:     claudeVersion,
		Description: protocol.Ptr("Anthropic's Claude Code, built in"),
	}}
	agents, err := LoadRegistry(paths.Cache())
	if err != nil {
		return choices
	}
	for _, entry := range PickerOrder(agents, CurrentTarget()) {
		if entry.ID == ClaudeID {
			continue
		}
		choices = append(choices, protocol.AgentChoice{
			ID:          entry.ID,
			Name:        AgentName(entry.ID, &entry),
			Version:     entry.Version,
			Description: entry.Description,
		})
	}
	return choices
}
