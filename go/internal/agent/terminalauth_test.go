package agent

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
)

// The cases of src/main/terminalAuth.test.ts.

var (
	claudeLaunch = LaunchCommand{
		Command: "/usr/local/bin/node",
		Args:    []string{"/app/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js"},
	}
	subscription = acp.AuthMethod{Args: []string{"--cli", "auth", "login", "--claudeai"}}
)

func TestATerminalSignInRunsTheAgentWithTheMethodsArgumentsAndVariables(t *testing.T) {
	equal(t, TerminalLogin(claudeLaunch, subscription), LaunchCommand{
		Command: "/usr/local/bin/node",
		Args: []string{
			"/app/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js",
			"--cli",
			"auth",
			"login",
			"--claudeai",
		},
		Env: []acp.EnvVariable{},
	})
	binary := LaunchCommand{
		Command: "/cache/agents/kiro/3.0.0/kiro",
		Args:    []string{"acp"},
		Env:     []acp.EnvVariable{{Name: "KIRO_MODE", Value: "acp"}},
	}
	login := TerminalLogin(binary, acp.AuthMethod{Args: []string{"login"}, Env: []acp.EnvVariable{{Name: "KIRO_MODE", Value: "login"}, {Name: "A", Value: "1"}}})
	equal(t, login.Args, []string{"acp", "login"})
	equal(t, login.Env, []acp.EnvVariable{{Name: "KIRO_MODE", Value: "login"}, {Name: "A", Value: "1"}})
	equal(t, binary.Env, []acp.EnvVariable{{Name: "KIRO_MODE", Value: "acp"}})
}

func TestShowsASignInCommandTheWayItWouldBeTypedInAShell(t *testing.T) {
	login := TerminalLogin(claudeLaunch, subscription)
	equal(t, ShellCommand(login), "/usr/local/bin/node /app/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js --cli auth login --claudeai")
	odd := LaunchCommand{
		Command: "/Users/me/My Agents/agent",
		Args:    []string{"--name=it's"},
		Env:     []acp.EnvVariable{{Name: "TOKEN_HINT", Value: "a b"}},
	}
	equal(t, ShellCommand(odd), `TOKEN_HINT='a b' '/Users/me/My Agents/agent' '--name=it'\''s'`)
}
