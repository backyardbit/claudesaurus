package agent

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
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

// ClaudeLaunch is where Claude's adapter is, and the Node that runs it.
type ClaudeLaunch struct {
	NodePath     string
	AdapterEntry string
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

// PrepareLaunch works out how to start an agent, downloading it first when it must: Claude
// from the adapter that ships with the app, and any other agent the app runs from the ACP
// registry, as a binary, an npm package or a Python package.
func PrepareLaunch(agentID string, claude ClaudeLaunch, installer Installer, report func(detail string)) (Prepared, error) {
	if agentID == ClaudeID {
		return Prepared{
			Name:   AgentName(agentID, nil),
			Launch: LaunchCommand{Command: claude.NodePath, Args: []string{claude.AdapterEntry}},
		}, nil
	}
	if !IsSupported(agentID) {
		return Prepared{}, errors.New(UnsupportedAgent(agentID))
	}
	report("Reading the ACP registry…")
	agents, err := LoadRegistry(CacheHome())
	if err != nil {
		return Prepared{}, err
	}
	var entry *RegistryAgent
	for i := range agents {
		if agents[i].ID == agentID {
			entry = &agents[i]
			break
		}
	}
	if entry == nil {
		return Prepared{}, fmt.Errorf("The ACP registry no longer lists %s.", AgentName(agentID, nil))
	}
	name := AgentName(agentID, entry)
	distribution, ok := PickDistribution(*entry, CurrentTarget())
	if !ok {
		return Prepared{}, fmt.Errorf("%s publishes no build for this computer.", name)
	}
	if distribution.Kind == "binary" {
		target := distribution.Target
		named := *entry
		named.Name = name
		folder, err := installer.InstallBinary(CacheHome(), named, target, report)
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
		args := append([]string{"--yes", distribution.Package}, distribution.Args...)
		return Prepared{Name: name, Launch: LaunchCommand{Command: BesideNode(claude.NodePath, "npx"), Args: args}}, nil
	}
	args := append([]string{distribution.Package}, distribution.Args...)
	return Prepared{Name: name, Launch: LaunchCommand{Command: "uvx", Args: args}}, nil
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
	agents, err := LoadRegistry(CacheHome())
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

// OpenRexPane runs a command in a new Rex pane below this one. The channel it returns gets one
// value when the pane closes: whether the command succeeded. It reports false when this is not
// running in Rex, and there is no pane to open.
func OpenRexPane(command LaunchCommand, cwd, label string) (finished <-chan bool, ok bool) {
	block := os.Getenv("REX_BLOCK")
	if block == "" {
		return nil, false
	}
	done := make(chan bool, 1)
	go func() {
		done <- exec.Command("rex", RexPaneArgs(block, command, cwd, label)...).Run() == nil
	}()
	return done, true
}

// RexPaneArgs are the arguments of `rex` that open a pane below a block, run a command in it
// with its variables, and wait for it to finish.
func RexPaneArgs(block string, command LaunchCommand, cwd, label string) []string {
	args := []string{"split", "-b", block, "--split=below", "--ratio=40", "--label=" + label, "--cwd=" + cwd, "--wait", "--", "env"}
	for _, variable := range command.Env {
		args = append(args, variable.Name+"="+variable.Value)
	}
	args = append(args, command.Command)
	return append(args, command.Args...)
}
