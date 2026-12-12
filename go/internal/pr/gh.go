package pr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
)

const (
	defaultMaxBytes = 32 * 1024 * 1024
	defaultTimeout  = 60 * time.Second
	stderrLimit     = 64 * 1024
	messageLimit    = 300
	// killGrace is how long gh gets to stop after it is asked to, before it is killed.
	killGrace = 2 * time.Second
)

var authHints = []string{
	"gh auth login",
	"not logged in",
	"authentication failed",
	"bad credentials",
	"http 401",
}

// isJSWhitespace matches what JavaScript's String.prototype.trim removes.
func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0xfeff, 0x2028, 0x2029:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func jsTrim(text string) string {
	return strings.TrimFunc(text, isJSWhitespace)
}

// GhFailureMessage turns what gh wrote to stderr into what to do about it. exitCode is nil when
// gh was stopped by a signal.
func GhFailureMessage(stderr string, exitCode *int) string {
	lower := strings.ToLower(stderr)
	for _, hint := range authHints {
		if strings.Contains(lower, hint) {
			return "The GitHub CLI is not signed in. Run `gh auth login` in a terminal, then try again."
		}
	}
	if strings.Contains(lower, "rate limit") {
		return "GitHub's API rate limit is used up. Try again later; `gh api rate_limit` says when it resets."
	}
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		if rest, ok := strings.CutPrefix(line, "gh:"); ok {
			line = rest
		}
		if line = jsTrim(line); line != "" {
			lines = append(lines, line)
		}
	}
	text := strings.Join(lines, " ")
	if text == "" {
		code := "unknown"
		if exitCode != nil {
			code = fmt.Sprint(*exitCode)
		}
		return "The GitHub CLI failed (exit code " + code + ")."
	}
	// The limit counts UTF-16 units, as a JavaScript string's length does.
	if units := utf16.Encode([]rune(text)); len(units) > messageLimit {
		text = string(utf16.Decode(units[:messageLimit-1])) + "…"
	}
	return "GitHub: " + text
}

// RunOptions are how one gh call is run.
type RunOptions struct {
	// Cwd is the folder gh runs in, which is how it knows the repository.
	Cwd string
	// Stdin is what gh reads. Nil is an empty input.
	Stdin *string
	// MaxBytes is how much output is read before gh is stopped. Zero means 32 MiB.
	MaxBytes int
	// Timeout is how long gh may take. Zero means a minute.
	Timeout time.Duration
}

// Output is what gh printed. Truncated means it printed more than MaxBytes and was stopped.
type Output struct {
	Stdout    []byte
	Truncated bool
}

// RunGhFunc runs gh. RunGh is the real one; tests pass a fake.
type RunGhFunc func(ctx context.Context, args []string, options RunOptions) (Output, error)

// ghEnv is the environment every gh call gets: no prompts, no update notice, no spinner, no
// colour.
func ghEnv() []string {
	return append(os.Environ(),
		"GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1",
		"GH_SPINNER_DISABLED=1",
		"NO_COLOR=1",
	)
}

// limitedBuffer keeps what is written to it up to a limit and drops the rest.
type limitedBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(chunk []byte) (int, error) {
	if room := b.limit - b.data.Len(); room > 0 {
		b.data.Write(chunk[:min(room, len(chunk))])
	}
	return len(chunk), nil
}

// RunGh runs the gh CLI and returns what it printed. Its errors are worded for the page.
func RunGh(ctx context.Context, args []string, options RunOptions) (Output, error) {
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = defaultMaxBytes
	}
	timeout := options.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	command := exec.Command("gh", args...)
	command.Dir = options.Cwd
	command.Env = ghEnv()
	stdin := ""
	if options.Stdin != nil {
		stdin = *options.Stdin
	}
	command.Stdin = strings.NewReader(stdin)
	stderr := &limitedBuffer{limit: stderrLimit}
	command.Stderr = stderr
	stdout, err := command.StdoutPipe()
	if err == nil {
		err = command.Start()
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return Output{}, errors.New("The GitHub CLI (gh) is not installed or not on PATH. Install it from https://cli.github.com, then run `gh auth login`.")
		}
		return Output{}, fmt.Errorf("Could not run the GitHub CLI: %s", err)
	}

	stop := func() {
		_ = command.Process.Signal(syscall.SIGTERM)
		time.AfterFunc(killGrace, func() { _ = command.Process.Kill() })
	}
	timedOut := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		close(timedOut)
		stop()
	})
	cancelled := make(chan struct{})
	defer close(cancelled)
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-cancelled:
		}
	}()

	// One byte more than the limit is enough to know there was more.
	output, _ := io.ReadAll(io.LimitReader(stdout, int64(maxBytes)+1))
	truncated := len(output) > maxBytes
	if truncated {
		output = output[:maxBytes]
		stop()
		_, _ = io.Copy(io.Discard, stdout)
	}
	waitErr := command.Wait()
	timer.Stop()

	select {
	case <-timedOut:
		return Output{}, errors.New("The GitHub CLI took too long to answer. Try again.")
	default:
	}
	if truncated {
		return Output{Stdout: output, Truncated: true}, nil
	}
	if err := ctx.Err(); err != nil {
		return Output{}, err
	}
	if waitErr != nil {
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) && exit.ExitCode() >= 0 {
			code := exit.ExitCode()
			return Output{}, errors.New(GhFailureMessage(stderr.data.String(), &code))
		}
		return Output{}, errors.New(GhFailureMessage(stderr.data.String(), nil))
	}
	return Output{Stdout: output}, nil
}

// decodeJSON reads text into the value into points at, after checking it against the shape of
// that value's type (see schema.go). what names the data in the error.
func decodeJSON(text []byte, into any, what string) error {
	var parsed any
	if err := json.Unmarshal(text, &parsed); err != nil {
		return fmt.Errorf("GitHub sent %s that is not JSON.", what)
	}
	if issue := checkShape(parsed, into); issue != nil {
		return fmt.Errorf("GitHub sent %s in a form Claudesaurus cannot read (%s: %s).", what, strings.Join(issue.path, "."), issue.message)
	}
	if err := json.Unmarshal(text, into); err != nil {
		return fmt.Errorf("GitHub sent %s in a form Claudesaurus cannot read (%s).", what, err)
	}
	return nil
}

// ghJSON runs gh and reads its output as JSON of into's shape.
func ghJSON(ctx context.Context, gh RunGhFunc, cwd string, args []string, into any, what string, stdin *string) error {
	output, err := gh(ctx, args, RunOptions{Cwd: cwd, Stdin: stdin})
	if err != nil {
		return err
	}
	if output.Truncated {
		return fmt.Errorf("GitHub sent too much %s to read.", what)
	}
	return decodeJSON(output.Stdout, into, what)
}

// variable is one GraphQL variable. A request's variables keep the order they are given in, as
// a JavaScript object's keys do.
type variable struct {
	name  string
	value any
}

type variables []variable

func (v variables) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, entry := range v {
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(marshal(entry.name))
		out.WriteByte(':')
		out.Write(marshal(entry.value))
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// marshal is JSON without HTML escaping, so text reaches GitHub as it was written.
func marshal(value any) []byte {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return []byte("null")
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

var graphqlArgs = []string{"api", "graphql", "--input", "-"}

func graphqlBody(query string, vars variables) *string {
	body := string(marshal(variables{{"query", query}, {"variables", vars}}))
	return &body
}

// graphql asks GitHub's GraphQL API and reads the answer into into.
func graphql(ctx context.Context, gh RunGhFunc, cwd, query string, vars variables, into any, what string) error {
	return ghJSON(ctx, gh, cwd, graphqlArgs, into, what, graphqlBody(query, vars))
}

// graphqlWrite runs a mutation whose answer does not matter.
func graphqlWrite(ctx context.Context, gh RunGhFunc, cwd, query string, vars variables) error {
	_, err := gh(ctx, graphqlArgs, RunOptions{Cwd: cwd, Stdin: graphqlBody(query, vars)})
	return err
}
