package rex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// ThemeEnv is the variable a pane reads its terminal theme from.
const ThemeEnv = "CLAUDESAURUS_THEME"

// Theme is the terminal theme of the chat: an agent.TerminalTheme, seen from here so that the
// agent package can use this one. A nil Theme is no theme (see agent.RexTheme).
type Theme interface {
	// JSON is the theme as the value of CLAUDESAURUS_THEME: JSON.stringify(theme).
	JSON() string
	// SetThemeArgs is the JSON argument of Rex's set_theme: JSON.stringify(rexSetThemeArgs(theme)).
	SetThemeArgs() string
}

// ThemeEnvArgs is the --env argument that hands a new pane the theme.
func ThemeEnvArgs(theme Theme) []string {
	if theme == nil {
		return nil
	}
	return []string{"--env", ThemeEnv + "=" + theme.JSON()}
}

// ErrNoCommand is what ClaudesaurusCommand returns when CLAUDESAURUS_COMMAND is unusable.
var ErrNoCommand = errors.New("Claudesaurus does not know how to start itself here.")

// ClaudesaurusCommand reads the command line that starts Claudesaurus from the value of
// CLAUDESAURUS_COMMAND, a JSON array of strings.
func ClaudesaurusCommand(raw string, set bool) ([]string, error) {
	if !set {
		raw = "[]"
	}
	command, ok := jsfmt.AsStrings(json.RawMessage(raw))
	if !ok || len(command) == 0 {
		return nil, ErrNoCommand
	}
	return command, nil
}

// Client makes rex calls for one chat.
type Client struct {
	Runner Runner
	// Block is the chat's own pane, the value of REX_BLOCK. Empty when not in Rex.
	Block string
	// Command gives the command line that starts Claudesaurus.
	Command func() ([]string, error)
}

// FromEnv is the Client of this process: the real rex, REX_BLOCK and CLAUDESAURUS_COMMAND.
func FromEnv() *Client {
	return &Client{
		Runner: Exec{},
		Block:  os.Getenv("REX_BLOCK"),
		Command: func() ([]string, error) {
			raw, set := os.LookupEnv("CLAUDESAURUS_COMMAND")
			return ClaudesaurusCommand(raw, set)
		},
	}
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	return c.Runner.Run(ctx, args)
}

// Run makes a rex call of the caller's own, for the few that have no method here (copying files
// to another machine, say), and returns what it printed.
func (c *Client) Run(ctx context.Context, args ...string) ([]byte, error) {
	return c.run(ctx, args...)
}

// On is the client for another of the user's machines, by its label in `rex hosts`: every call
// it makes is made there (`rex -S host …`). Its Block is still the chat's own pane, on this
// machine. An empty host is this machine, and gives the client itself.
func (c *Client) On(host string) *Client {
	if host == "" {
		return c
	}
	there := *c
	there.Runner = hostRunner{Runner: c.Runner, host: host}
	return &there
}

// hostRunner runs every call on another machine.
type hostRunner struct {
	Runner
	host string
}

func (r hostRunner) Run(ctx context.Context, args []string) ([]byte, error) {
	return r.Runner.Run(ctx, append([]string{"-S", r.host}, args...))
}

func (r hostRunner) Stream(ctx context.Context, args []string) (io.ReadCloser, error) {
	return r.Runner.Stream(ctx, append([]string{"-S", r.host}, args...))
}

func (c *Client) object(ctx context.Context, args ...string) (jsfmt.Object, error) {
	stdout, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	parsed, ok := jsfmt.AsObject(stdout)
	if !ok {
		return nil, errUnexpected
	}
	return parsed, nil
}

var errUnexpected = errors.New("rex printed something unexpected")

// SetBlockTheme recolours a pane. Without a theme it does nothing; a failure is ignored.
func (c *Client) SetBlockTheme(ctx context.Context, block string, theme Theme) {
	if theme == nil {
		return
	}
	_, _ = c.run(ctx, "block", "call", "-s", block, "-b", block, "set_theme", theme.SetThemeArgs())
}

func (c *Client) splitWithClaudesaurus(
	ctx context.Context, cwd, label string, args []string, theme Theme,
) (string, error) {
	if c.Block == "" {
		return "", errors.New("Opening a pane needs Rex.")
	}
	command, err := c.Command()
	if err != nil {
		return "", err
	}
	full := []string{"split", "-b", c.Block, "--cwd", cwd, "--label", label}
	full = append(full, ThemeEnvArgs(theme)...)
	full = append(full, "--json", "--")
	full = append(full, command...)
	full = append(full, args...)
	parsed, err := c.object(ctx, full...)
	if err != nil {
		return "", err
	}
	blocks, ok := parsed.Strings("block_ids")
	if !ok {
		return "", errUnexpected
	}
	if len(blocks) == 0 || blocks[0] == "" {
		return "", nil
	}
	go c.SetBlockTheme(context.WithoutCancel(ctx), blocks[0], theme)
	return blocks[0], nil
}

// OpenInClient opens a URL on the computer the user sits at.
func (c *Client) OpenInClient(ctx context.Context, url string) error {
	_, err := c.run(ctx, "open", url)
	return err
}

// FocusPane brings a pane to the front: it focuses the block, then selects its session and
// window. Failures are ignored.
func (c *Client) FocusPane(ctx context.Context, block string) {
	_, _ = c.run(ctx, "focus", "-s", block, block)
	place, err := c.object(ctx, "block", "inspect", "-s", block, block, "--json")
	if err != nil {
		return
	}
	session, ok := place.String("session_id")
	inner, okBlock := place.Object("block")
	window, okWindow := inner.String("window_id")
	if !ok || !okBlock || !okWindow {
		return
	}
	_, _ = c.run(ctx, "do", "session.select", "session_id="+session, "window_id="+window)
}

// OpenChatPane opens another Claudesaurus chat in a split beside this one, with a draft in its
// composer if draft is not nil. It returns the new pane's block, or "" if Rex named none.
func (c *Client) OpenChatPane(ctx context.Context, cwd string, draft *string, theme Theme) (string, error) {
	var args []string
	if draft != nil {
		folder, err := os.MkdirTemp("", "claudesaurus-draft-")
		if err != nil {
			return "", err
		}
		file := filepath.Join(folder, "draft.md")
		if err := os.WriteFile(file, []byte(*draft), 0o644); err != nil {
			return "", err
		}
		args = append(args, "--draft-file", file)
	}
	return c.splitWithClaudesaurus(ctx, cwd, "Claudesaurus", args, theme)
}

// OpenProjectsPane opens the Claude Projects viewer on a project in a split beside this chat.
// It returns the new pane's block, or "" if Rex named none.
func (c *Client) OpenProjectsPane(ctx context.Context, cwd, projectID string, theme Theme) (string, error) {
	return c.splitWithClaudesaurus(ctx, cwd, "Claude Projects", []string{"projects", projectID}, theme)
}

// TakeDraftFile reads a draft or prompt file handed over on the command line and removes its
// folder. It returns nil when there is no file or it cannot be read.
func TakeDraftFile(file string) *string {
	if file == "" {
		return nil
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	_ = os.RemoveAll(filepath.Dir(file))
	value := string(text)
	return &value
}

// EnvVar is one variable of a Launch.
type EnvVar struct{ Name, Value string }

// Launch is a command to run in a pane: the LaunchCommand of the TypeScript, with its
// variables in the order they were set.
type Launch struct {
	Command string
	Args    []string
	Env     []EnvVar
}

// PaneArgs is the rex command line that runs a command in a pane below the chat and waits for
// it to finish.
func PaneArgs(block string, command Launch, cwd, label string) []string {
	args := []string{
		"split", "-b", block, "--split=below", "--ratio=40", "--label=" + label, "--cwd=" + cwd,
		"--wait", "--", "env",
	}
	for _, variable := range command.Env {
		args = append(args, variable.Name+"="+variable.Value)
	}
	args = append(args, command.Command)
	return append(args, command.Args...)
}

// OpenPane runs a command in a pane below the chat and waits for it. inRex is false, and
// nothing runs, when the chat is not in Rex; otherwise ok tells whether the command exited
// with success.
func (c *Client) OpenPane(ctx context.Context, command Launch, cwd, label string) (ok, inRex bool) {
	if c.Block == "" {
		return false, false
	}
	_, err := c.run(ctx, PaneArgs(c.Block, command, cwd, label)...)
	return err == nil, true
}

// BlockExists reports whether a pane is still there. Only Rex saying that the block is not
// found (exit code 3) counts as gone: when Rex cannot be reached the pane may well be alive.
func BlockExists(ctx context.Context, runner Runner, id string) bool {
	_, err := runner.Run(ctx, []string{"block", "inspect", "-s", id, id})
	var exit *ExitError
	return !(errors.As(err, &exit) && exit.Code == 3 && strings.Contains(exit.Stderr, "not found"))
}

// BlockExists is BlockExists with the client's runner.
func (c *Client) BlockExists(ctx context.Context, id string) bool {
	return BlockExists(ctx, c.Runner, id)
}
