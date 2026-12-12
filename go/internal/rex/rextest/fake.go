// Package rextest is a fake Rex for tests: it records the rex command lines a test makes and
// answers them from a script, so no test reaches a real Rex.
package rextest

import (
	"context"
	"io"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/rex"
)

// Fake is a rex.Runner that runs nothing.
type Fake struct {
	// Reply answers a call. A nil Reply, or one that returns (nil, nil), answers "{}".
	Reply func(args []string) ([]byte, error)

	mu      sync.Mutex
	calls   [][]string
	streams []*io.PipeWriter
}

var _ rex.Runner = (*Fake)(nil)

// Run implements rex.Runner.
func (f *Fake) Run(_ context.Context, args []string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	reply := f.Reply
	f.mu.Unlock()
	if reply != nil {
		if stdout, err := reply(args); stdout != nil || err != nil {
			return stdout, err
		}
	}
	return []byte("{}"), nil
}

// Stream implements rex.Runner. What Emit writes comes out of every open stream.
func (f *Fake) Stream(_ context.Context, args []string) (io.ReadCloser, error) {
	reader, writer := io.Pipe()
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.streams = append(f.streams, writer)
	f.mu.Unlock()
	return reader, nil
}

// Emit sends one line to every stream a test's code has open.
func (f *Fake) Emit(line string) {
	f.mu.Lock()
	streams := append([]*io.PipeWriter(nil), f.streams...)
	f.mu.Unlock()
	for _, stream := range streams {
		_, _ = stream.Write([]byte(line + "\n"))
	}
}

// Calls is every command line so far, each joined with spaces.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	lines := make([]string, len(f.calls))
	for i, call := range f.calls {
		lines[i] = strings.Join(call, " ")
	}
	return lines
}

// Args is every command line so far, argument by argument.
func (f *Fake) Args() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.calls...)
}

// Called is the calls whose command line starts with prefix.
func (f *Fake) Called(prefix string) []string {
	var matching []string
	for _, line := range f.Calls() {
		if strings.HasPrefix(line, prefix) {
			matching = append(matching, line)
		}
	}
	return matching
}
