// Package hosts is what a chat needs to run a subagent on another of the user's machines, one
// that Rex is connected to: the ports of src/main/hosts.ts (making sure Rex and Claudesaurus
// there are new enough, and updating them when they are not), src/main/links.ts (the two
// sockets Rex forwards between the chat here and the subagent there) and src/main/hostCheck.ts
// (the check that runs on the other machine).
package hosts

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

const (
	// RexAPIForSubagents is the API revision a host's Rex must speak: the first that forwards
	// Unix sockets on its side.
	RexAPIForSubagents = 28
	// FirstRemoteVersion is the first Claudesaurus that can be a subagent on another machine.
	FirstRemoteVersion = "0.14.1"

	installTimeout = 10 * time.Minute
	checkTimeout   = 10 * time.Minute
	callTimeout    = 30 * time.Second
)

// Waits a test shortens.
var (
	restartWait = 90 * time.Second
	restartPoll = 2 * time.Second
)

// RequiredVersion is the version another machine must run for a chat of version own: its own,
// or the first that has remote subagents if that is newer.
func RequiredVersion(own string) string {
	if install.CompareVersions(own, FirstRemoteVersion) >= 0 {
		return own
	}
	return FirstRemoteVersion
}

var (
	snapshotVersion = regexp.MustCompile(`snapshot|alpha`)
	previewVersion  = regexp.MustCompile(`preview|beta|rc`)
)

// ReleaseChannel is the channel of Rex's releases that a version, as `rex version` prints it,
// comes from: another machine is updated from the channel this one runs.
func ReleaseChannel(rexVersion string) string {
	switch {
	case snapshotVersion.MatchString(rexVersion):
		return "snapshot"
	case previewVersion.MatchString(rexVersion):
		return "preview"
	}
	return "stable"
}

// SSHTarget is the ssh address of a host, from the endpoint Rex reaches it by: an ssh endpoint
// as it is, and the host of an http one. It is "" for any other endpoint.
func SSHTarget(endpoint string) string {
	if strings.HasPrefix(endpoint, "ssh://") {
		return endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || !strings.HasPrefix(parsed.Scheme, "http") || parsed.Hostname() == "" {
		return ""
	}
	name := strings.ToLower(parsed.Hostname())
	if strings.Contains(name, ":") {
		name = "[" + name + "]"
	}
	return "ssh://" + name
}

// failed is a command that did not succeed, with what it wrote to stderr.
type failed struct{ stderr string }

var errorLine = regexp.MustCompile(`(?m)^Error: .*$`)

// Error is the command's own error: the last line of what it wrote that starts with "Error: ",
// since Rex also writes the commands it runs on the way, and failing that all of it.
func (f *failed) Error() string {
	said := f.stderr
	if lines := errorLine.FindAllString(f.stderr, -1); len(lines) > 0 {
		said = lines[len(lines)-1]
	}
	return jsfmt.Trim(strings.TrimPrefix(said, "Error: "))
}

// rex runs the rex command line.
func rex(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	return run(ctx, "rex", timeout, args...)
}

// run runs a program in a process group of its own and returns what it printed. A call that
// takes longer than timeout is stopped, with everything it started.
func run(ctx context.Context, program string, timeout time.Duration, args ...string) (string, error) {
	command := exec.Command(program, args...)
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Start(); err != nil {
		return "", err
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	tookTooLong := false
	var err error
	select {
	case err = <-exited:
	case <-time.After(timeout):
		tookTooLong = true
		syscall.Kill(-command.Process.Pid, syscall.SIGTERM)
		err = <-exited
	case <-ctx.Done():
		syscall.Kill(-command.Process.Pid, syscall.SIGTERM)
		<-exited
		return "", ctx.Err()
	}
	if err == nil {
		return stdout.String(), nil
	}
	said := stderr.String()
	switch {
	case said != "":
	case tookTooLong:
		shown := args
		if len(shown) > 4 {
			shown = shown[:4]
		}
		said = program + " " + strings.Join(shown, " ") + " took too long"
	default:
		status := "null"
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			status = fmt.Sprint(exit.ExitCode())
		}
		said = program + " exited with status " + status
	}
	return "", &failed{stderr: said}
}

var errUnexpected = errors.New("rex printed something unexpected")

func apiRevision(ctx context.Context, host string) (float64, error) {
	stdout, err := rex(ctx, callTimeout, "-S", host, "server", "status", "--json")
	if err != nil {
		return 0, err
	}
	status, _ := jsfmt.AsObject([]byte(stdout))
	revision, ok := jsfmt.AsNumber(status["api_revision"])
	if !ok {
		return 0, errUnexpected
	}
	return revision, nil
}

// endpointOf is the endpoint Rex reaches a host by, "" when Rex lists none for it.
func endpointOf(ctx context.Context, host string) (string, error) {
	if strings.Contains(host, "://") {
		return host, nil
	}
	stdout, err := rex(ctx, callTimeout, "hosts", "--json")
	if err != nil {
		return "", err
	}
	listing, _ := jsfmt.AsObject([]byte(stdout))
	entries, ok := jsfmt.AsArray(listing["hosts"])
	if !ok {
		return "", errUnexpected
	}
	for _, raw := range entries {
		entry, _ := jsfmt.AsObject(raw)
		known, isHost := jsfmt.AsObject(entry["host"])
		label, okLabel := known.String("label")
		endpoints, okEndpoints := known.Strings("endpoints")
		if !isHost || !okLabel || !okEndpoints {
			return "", errUnexpected
		}
		if label == host {
			if len(endpoints) == 0 {
				return "", nil
			}
			return endpoints[0], nil
		}
	}
	return "", nil
}

// restartScript stops the Rex server on a host and starts it again, by asking it anything.
const restartScript = `sh -c 'PATH="$HOME/.local/bin:$PATH"; rex server stop; rex ls >/dev/null 2>&1; true'`

// SSHArgs are ssh's arguments for reaching a host by its ssh address, without ever asking for a
// password.
func SSHArgs(target string) []string {
	args := []string{"-o", "BatchMode=yes"}
	parsed, err := url.Parse(target)
	if err != nil {
		return append(args, target)
	}
	if port := parsed.Port(); port != "" {
		args = append(args, "-p", port)
	}
	name := parsed.Hostname()
	if user := parsed.User.Username(); user != "" {
		name = user + "@" + name
	}
	return append(args, name)
}

func updateRex(ctx context.Context, host string, api float64) error {
	endpoint, err := endpointOf(ctx, host)
	if err != nil {
		return err
	}
	tooOld := fmt.Sprintf("Rex on %s is too old for subagents (API revision %s; they need %d)", host, jsfmt.Number(api), RexAPIForSubagents)
	target := ""
	if endpoint != "" {
		target = SSHTarget(endpoint)
	}
	if target == "" {
		return errors.New(tooOld + ", and Claudesaurus has no ssh address to update it.")
	}
	version, err := rex(ctx, callTimeout, "version")
	if err != nil {
		return err
	}
	local, _, _ := strings.Cut(version, "\n")
	install := func(extra ...string) error {
		args := append([]string{"server", "install", target, "--channel", ReleaseChannel(local), "--yes"}, extra...)
		_, err := rex(ctx, installTimeout, args...)
		return err
	}
	err = install()
	if err != nil && strings.Contains(err.Error(), "already has the Rex package") {
		// Rex was installed there from the system's package, and is updated through it.
		err = install("--package")
	}
	if err != nil {
		return fmt.Errorf("%s, and updating it over %s failed: %s", tooOld, target, err)
	}
	if installed, err := apiRevision(ctx, host); err != nil || installed < RexAPIForSubagents {
		// The server there still runs the Rex it was started from.
		if _, err := run(ctx, "ssh", installTimeout, append(SSHArgs(target), restartScript)...); err != nil {
			return fmt.Errorf("%s. Claudesaurus updated it over %s, but restarting it there failed: %s", tooOld, target, err)
		}
	}
	giveUp := time.Now().Add(restartWait)
	for {
		now, err := apiRevision(ctx, host)
		if err == nil && now >= RexAPIForSubagents {
			return nil
		}
		if time.Now().After(giveUp) {
			what := "did not come back"
			if err == nil {
				what = "still speaks revision " + jsfmt.Number(now)
			}
			return fmt.Errorf("%s. Claudesaurus updated it over %s, but the server there %s.", tooOld, target, what)
		}
		select {
		case <-time.After(restartPoll):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Script is the check a chat sends to another machine and runs there with sh: the Go build's
// stand-in for dist/host-check.cjs, which a machine could only run with Node. It asks the
// Claudesaurus there to check and update itself (see Main), and judges the version of one that
// cannot.
//
//go:embed host-check.sh
var Script []byte

func checkClaudesaurus(ctx context.Context, host, session, required string) (check Check, err error) {
	local, err := os.MkdirTemp("", "claudesaurus-check-")
	if err != nil {
		return Check{}, err
	}
	defer os.RemoveAll(local)
	defer func() {
		if err != nil {
			err = fmt.Errorf("Claudesaurus could not check its version on %s: %s", host, err)
		}
	}()
	remote := "/tmp/" + filepath.Base(local)
	if err := os.WriteFile(filepath.Join(local, "host-check.sh"), Script, 0o755); err != nil {
		return Check{}, err
	}
	if _, err := rex(ctx, callTimeout, "-S", host, "cp", "-r", local, ":"+remote); err != nil {
		return Check{}, err
	}
	result := remote + "/result.json"
	if _, err := rex(ctx, checkTimeout,
		"-S", host, "run", "-s", session, "--focus=false", "--wait", "--label", "Updating Claudesaurus",
		"--", "sh", remote+"/host-check.sh", required, result,
	); err != nil {
		return Check{}, err
	}
	if _, err := rex(ctx, callTimeout, "-S", host, "cp", ":"+result, local+"/"); err != nil {
		return Check{}, err
	}
	answer, err := os.ReadFile(filepath.Join(local, "result.json"))
	if err != nil {
		return Check{}, err
	}
	check, ok := ParseCheck(answer)
	if !ok {
		return Check{}, errors.New("the check there answered in a form this chat cannot read")
	}
	return check, nil
}

// Preparer makes another machine ready for a subagent, once for each machine: its Rex first,
// then its Claudesaurus. Callers that ask about the same machine at once share one piece of
// work; a failure is forgotten, so that the next caller tries again.
type Preparer struct {
	// OwnVersion is this chat's version.
	OwnVersion string

	mu       sync.Mutex
	rexReady map[string]*preparing
	appReady map[string]*preparing
}

type preparing struct {
	done chan struct{}
	note string
	err  error
}

func (p *Preparer) once(done *map[string]*preparing, host string, work func() (string, error)) (string, error) {
	p.mu.Lock()
	if *done == nil {
		*done = map[string]*preparing{}
	}
	started, known := (*done)[host]
	if !known {
		started = &preparing{done: make(chan struct{})}
		(*done)[host] = started
		go func() {
			started.note, started.err = work()
			if started.err != nil {
				p.mu.Lock()
				if (*done)[host] == started {
					delete(*done, host)
				}
				p.mu.Unlock()
			}
			close(started.done)
		}()
	}
	p.mu.Unlock()
	<-started.done
	return started.note, started.err
}

// Rex makes sure the Rex on a host is new enough for subagents, updating it over ssh when it is
// not. It returns what to tell the agent about an update it made, "" when there was none.
func (p *Preparer) Rex(ctx context.Context, host string) (note string, err error) {
	return p.once(&p.rexReady, host, func() (string, error) {
		api, err := apiRevision(ctx, host)
		if err != nil {
			return "", fmt.Errorf("Rex cannot reach %s: %s", host, err)
		}
		if api >= RexAPIForSubagents {
			return "", nil
		}
		if err := updateRex(ctx, host, api); err != nil {
			return "", err
		}
		return "Rex on " + host + " was too old for subagents, so Claudesaurus updated it, which restarted it there.", nil
	})
}

// Claudesaurus makes sure the Claudesaurus on a host is new enough for this chat's subagents,
// with a check that runs in a pane of session there and updates it when it can. It returns what
// to tell the agent about an update, "" when there was none.
func (p *Preparer) Claudesaurus(ctx context.Context, host, session string) (note string, err error) {
	return p.once(&p.appReady, host, func() (string, error) {
		required := RequiredVersion(p.OwnVersion)
		check, err := checkClaudesaurus(ctx, host, session, required)
		if err != nil {
			return "", err
		}
		if !check.OK {
			return "", fmt.Errorf("Claudesaurus on %s must be %s or newer: %s.", host, required, check.Reason)
		}
		if check.Updated {
			return "Claudesaurus on " + host + " was updated to " + check.Version + ".", nil
		}
		return "", nil
	})
}

// Forget drops what is known of a host, so that it is checked again.
func (p *Preparer) Forget(host string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.rexReady, host)
	delete(p.appReady, host)
}
