// Package rex makes every call to the rex command line that the chat's main process makes: the
// port of src/main/rexPanes.ts, of the rex calls in src/main/subagents.ts and of rexPaneArgs and
// openRexPane in src/main/launch.ts. Each call passes the same arguments as the TypeScript.
package rex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// Runner runs the rex command line. The real one is Exec; tests pass a fake, so that no test
// ever reaches the user's Rex.
type Runner interface {
	// Run runs rex with args and returns what it printed. A run that exits with a failure
	// returns an *ExitError.
	Run(ctx context.Context, args []string) ([]byte, error)
	// Stream starts rex with args and returns what it prints as it prints it. Closing the
	// stream stops rex; the stream ends when rex exits.
	Stream(ctx context.Context, args []string) (io.ReadCloser, error)
}

// ExitError is a rex run that exited with a failure.
type ExitError struct {
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	if text := strings.TrimSpace(e.Stderr); text != "" {
		return text
	}
	return fmt.Sprintf("rex exited with code %d", e.Code)
}

// Exec runs a real program, rex unless Program names another.
type Exec struct {
	Program string
}

func (e Exec) program() string {
	if e.Program == "" {
		return "rex"
	}
	return e.Program
}

// Run implements Runner.
func (e Exec) Run(ctx context.Context, args []string) ([]byte, error) {
	command := exec.CommandContext(ctx, e.program(), args...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stdout.Bytes(), &ExitError{Code: exit.ExitCode(), Stderr: stderr.String()}
	}
	return stdout.Bytes(), err
}

// Stream implements Runner.
func (e Exec) Stream(ctx context.Context, args []string) (io.ReadCloser, error) {
	command := exec.CommandContext(ctx, e.program(), args...)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, err
	}
	return &stream{Reader: stdout, command: command}, nil
}

type stream struct {
	io.Reader
	command *exec.Cmd
	once    sync.Once
}

func (s *stream) Close() error {
	s.once.Do(func() {
		_ = s.command.Process.Kill()
		_ = s.command.Wait()
	})
	return nil
}
