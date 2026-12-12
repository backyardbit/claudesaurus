// Command acp-smoke checks the Go agent session against the real Claude adapter: it starts
// claude-agent-acp, opens a session in an empty temporary directory, sends one small prompt,
// prints every message the page would get as a line of JSON, and exits when the turn ends.
//
//	go run ./cmd/acp-smoke            # from the repository, after pnpm install
//
// It uses this computer's Claude Code sign-in, so each run costs one small request.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const adapterEntry = "node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js"

// findAdapter looks for the adapter in the directory given, or in the working directory and
// each directory above it.
func findAdapter(repo string) (string, error) {
	if repo != "" {
		entry := filepath.Join(repo, adapterEntry)
		if _, err := os.Stat(entry); err != nil {
			return "", fmt.Errorf("no adapter at %s: run pnpm install --frozen-lockfile", entry)
		}
		return entry, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		entry := filepath.Join(dir, adapterEntry)
		if _, err := os.Stat(entry); err == nil {
			return entry, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s here or above: run pnpm install --frozen-lockfile, or give -repo", adapterEntry)
		}
		dir = parent
	}
}

func run() error {
	repo := flag.String("repo", "", "the repository whose node_modules holds claude-agent-acp (default: found from the working directory)")
	node := flag.String("node", "node", "the Node binary to run the adapter with")
	prompt := flag.String("prompt", "Reply with the word pong", "the prompt to send")
	guide := flag.Bool("guide", false, "append the chat's guide to the system prompt, as the app does")
	timeout := flag.Duration("timeout", 3*time.Minute, "how long to wait for the turn to end")
	flag.Parse()

	entry, err := findAdapter(*repo)
	if err != nil {
		return err
	}
	nodePath, err := exec.LookPath(*node)
	if err != nil {
		return err
	}
	cwd, err := os.MkdirTemp("", "acp-smoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(cwd)

	systemPrompt := ""
	if *guide {
		systemPrompt = agent.SystemPromptAppend
	}
	var once sync.Once
	finished := make(chan error, 1)
	finish := func(err error) { once.Do(func() { finished <- err }) }
	session := agent.NewSession(agent.Options{
		Cwd:   cwd,
		Agent: protocol.AgentIdentity{ID: agent.ClaudeID, Name: agent.AgentName(agent.ClaudeID, nil)},
		Prepare: func(report func(string)) (agent.Prepared, error) {
			// The adapter in the checkout, whatever its version.
			claude := agent.ClaudeInstall{NodePath: nodePath, AdapterEntry: entry, Version: "checkout"}
			release := agent.Release{Entry: agent.RegistryAgent{ID: agent.ClaudeID, Name: "Claude", Version: claude.Version}}
			return agent.PrepareLaunch(release, claude, nil, report, "")
		},
		DefaultMode:        agent.ModeDefault,
		SystemPromptAppend: systemPrompt,
		FirstPrompt:        prompt,
		OpenTerminal:       func(agent.LaunchCommand, string) (<-chan bool, bool) { return nil, false },
		OpenInBrowser:      func(string) {},
		Emit: func(message protocol.MainMessage) {
			line, err := protocol.EncodeMainMessage(message)
			if err != nil {
				finish(err)
				return
			}
			fmt.Println(string(line))
			switch m := message.(type) {
			case protocol.MainTurnEnded:
				if m.StopReason == protocol.StopError {
					finish(fmt.Errorf("the turn failed"))
				} else {
					finish(nil)
				}
			case protocol.MainAuth:
				finish(fmt.Errorf("Claude Code is not signed in on this computer"))
			case protocol.MainError:
				if m.Fatal {
					finish(fmt.Errorf("%s", m.Message))
				}
			}
		},
	})
	defer session.Dispose()
	go session.Start()
	select {
	case err := <-finished:
		return err
	case <-time.After(*timeout):
		return fmt.Errorf("no end of turn after %s", *timeout)
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "acp-smoke:", err)
		os.Exit(1)
	}
}
