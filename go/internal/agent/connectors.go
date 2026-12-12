package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

// src/main/connectors.ts: the versions of the agents' connectors this computer runs, and
// updating them. A release that was started once is kept in a file, one per agent, which every
// pane reads: the pane that installs an update writes it, and the others find that what they
// run is no longer what is installed, and offer to reconnect.

const connectorCheckInterval = 30 * time.Minute

// codexCLIURL is where npm says which version of the Codex CLI is the latest. Tests point it at
// a server of their own.
var codexCLIURL = "https://registry.npmjs.org/@openai%2fcodex/latest"

func latestCodexCLI() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, "GET", codexCLIURL, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	version, ok := protocol.AsString(protocol.Field(body, "version"))
	if !ok || !install.IsSemver(version) {
		return "", errors.New("npm names no version of the Codex CLI")
	}
	return version, nil
}

// comparableVersion is an agent's version in a form CompareVersions orders. Cursor's is a
// date, with months and days that start with a zero.
func comparableVersion(entry RegistryAgent) string {
	if entry.ID != "cursor" {
		return entry.Version
	}
	version := entry.Version
	var plain strings.Builder
	for i := 0; i < len(version); i++ {
		if version[i] == '.' && i+2 < len(version) && version[i+1] == '0' && version[i+2] >= '0' && version[i+2] <= '9' {
			plain.WriteByte('.')
			i++
			continue
		}
		plain.WriteByte(version[i])
	}
	return plain.String()
}

// newer is the release to move to from current: the candidate's entry when it is a later
// version, and the CLI given when the agent is Codex and it is a later one.
func newer(current Release, candidate *RegistryAgent, cli *string) Release {
	entry := current.Entry
	if candidate != nil && install.CompareVersions(comparableVersion(*candidate), comparableVersion(current.Entry)) > 0 {
		entry = *candidate
	}
	if entry.ID == CodexID && cli != nil && *cli != "" &&
		(current.CLI == nil || *current.CLI == "" || install.CompareVersions(*cli, *current.CLI) > 0) {
		return Release{Entry: entry, CLI: cli}
	}
	return Release{Entry: entry, CLI: current.CLI}
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// releaseChanges says what is different between two releases, for the page to show.
func releaseChanges(before, after Release) []string {
	result := []string{}
	if before.Entry.Version != after.Entry.Version {
		result = append(result, before.Entry.Version+" → "+after.Entry.Version)
	}
	if !sameText(before.CLI, after.CLI) && after.CLI != nil && *after.CLI != "" {
		from := ""
		if before.CLI != nil && *before.CLI != "" {
			from = *before.CLI + " → "
		}
		result = append(result, "CLI "+from+*after.CLI)
	}
	return result
}

// ConnectorOptions say what a chat's connectors need of it.
type ConnectorOptions struct {
	// BundledVersion is the version of Claude's adapter this build starts by default.
	BundledVersion string
	// BundledPackage is the npm package that version is fetched as, name@version, by a build
	// that has no copy of the adapter on this computer. It is "" for a build that has one.
	BundledPackage string
	// Notify is told the state whenever it changes, from the goroutine that changed it, one
	// call at a time.
	Notify func(state protocol.ConnectorState)
	// Verify starts a release and returns an error unless it works.
	Verify func(release Release) error
	// Home is the cache folder; the app's when "".
	Home string
	// Registry reads the ACP registry; LoadRegistryFrom unless set.
	Registry func(allowCached bool) ([]RegistryAgent, error)
	// LatestCLI is the latest version of the Codex CLI; npm is asked unless set.
	LatestCLI func() (string, error)
}

// Connectors are the connectors of one chat.
type Connectors struct {
	options ConnectorOptions
	home    string
	folder  string
	bundled RegistryAgent
	// managed is whether the app picks the Codex CLI: it does unless CODEX_PATH names one.
	managed bool

	// notifying keeps the calls to Notify in the order of the changes they tell of.
	notifying sync.Mutex

	mu         sync.Mutex
	active     *Release
	entries    []RegistryAgent
	cli        *string
	checking   bool
	problem    *string
	stopTimer  chan struct{}
	stopped    bool
	installing map[string]bool
	errors     map[string]string
}

// NewConnectors makes the connectors of a chat.
func NewConnectors(options ConnectorOptions) *Connectors {
	home := options.Home
	if home == "" {
		home = paths.Cache()
	}
	target := CurrentTarget()
	if target == "" {
		target = "other"
	}
	k := &Connectors{
		options:    options,
		home:       home,
		folder:     filepath.Join(home, "connectors", target),
		bundled:    RegistryAgent{ID: ClaudeID, Name: "Claude", Version: options.BundledVersion},
		managed:    os.Getenv("CODEX_PATH") == "",
		installing: map[string]bool{},
		errors:     map[string]string{},
	}
	if options.BundledPackage != "" {
		k.bundled.Npx = &Package{Package: options.BundledPackage}
	}
	if k.options.Registry == nil {
		k.options.Registry = func(allowCached bool) ([]RegistryAgent, error) { return LoadRegistryFrom(home, allowCached) }
	}
	if k.options.LatestCLI == nil {
		k.options.LatestCLI = latestCodexCLI
	}
	return k
}

func (k *Connectors) file(id string) string { return filepath.Join(k.folder, id+".json") }

// installed is the release of an agent that is installed on this computer, or nil. For Claude
// that is the bundled one unless a later one was installed.
func (k *Connectors) installed(id string) *Release {
	raw, err := os.ReadFile(k.file(id))
	if err != nil {
		return nil
	}
	entry, ok := ReadRegistryAgent(protocol.Field(raw, "entry"))
	if !ok || entry.ID != id {
		return nil
	}
	saved := Release{Entry: entry}
	switch cli := protocol.Field(raw, "cli"); {
	case cli == nil:
		return nil
	case !protocol.IsNull(cli):
		version, ok := protocol.AsString(cli)
		if !ok || !install.IsSemver(version) {
			return nil
		}
		saved.CLI = &version
	}
	if id == ClaudeID && install.CompareVersions(saved.Entry.Version, k.bundled.Version) <= 0 {
		return &Release{Entry: k.bundled}
	}
	if _, runs := PickDistribution(saved.Entry, CurrentTarget()); runs {
		return &saved
	}
	return nil
}

// plan is an agent's connector as the page shows it, and the release an update would move it
// to. The caller holds the lock.
func (k *Connectors) plan(id string) (protocol.Connector, Release, bool) {
	var running *Release
	if k.active != nil && k.active.Entry.ID == id {
		running = k.active
	}
	saved := k.installed(id)
	if saved == nil {
		saved = running
	}
	if saved == nil {
		return protocol.Connector{}, Release{}, false
	}
	current := running
	if current == nil {
		current = saved
	}
	var candidate *RegistryAgent
	for i := range k.entries {
		if _, runs := PickDistribution(k.entries[i], CurrentTarget()); runs && k.entries[i].ID == id {
			candidate = &k.entries[i]
			break
		}
	}
	var cli *string
	if k.managed {
		cli = k.cli
	}
	target := newer(*saved, candidate, cli)
	pending := len(releaseChanges(*saved, target)) > 0
	diff := releaseChanges(*current, target)
	var problem *string
	if failure, failed := k.errors[id]; pending && failed {
		problem = &failure
	}
	status := "current"
	if len(diff) > 0 {
		status = "reconnect"
	}
	if pending {
		status = "available"
		if problem != nil {
			status = "failed"
		}
	}
	if k.installing[id] {
		status = "installing"
	}
	connector := protocol.Connector{
		ID:      id,
		Name:    AgentName(id, &current.Entry),
		Version: current.Entry.Version,
		Changes: diff,
		Status:  status,
		Problem: problem,
	}
	if k.managed {
		connector.CLI = current.CLI
	}
	return connector, target, true
}

func (k *Connectors) state() protocol.ConnectorState {
	state := protocol.ConnectorState{Connectors: []protocol.Connector{}, Checking: k.checking, Problem: k.problem}
	for _, id := range SupportedIDs() {
		if connector, _, ok := k.plan(id); ok {
			state.Connectors = append(state.Connectors, connector)
		}
	}
	return state
}

// State is every connector this chat knows of.
func (k *Connectors) State() protocol.ConnectorState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state()
}

func (k *Connectors) notify() {
	k.notifying.Lock()
	defer k.notifying.Unlock()
	if k.options.Notify != nil {
		k.options.Notify(k.State())
	}
}

// Check asks the registry, and npm for the Codex CLI when this computer runs Codex, what the
// latest versions are. It returns when it knows, or at once when a check is under way.
func (k *Connectors) Check() {
	k.mu.Lock()
	if k.checking {
		k.mu.Unlock()
		return
	}
	k.checking = true
	runsCodex := k.active != nil && k.active.Entry.ID == CodexID
	k.mu.Unlock()
	k.notify()

	checkCLI := k.managed && (runsCodex || k.installed(CodexID) != nil)
	var entries []RegistryAgent
	var registryErr, cliErr error
	var cli *string
	var asked sync.WaitGroup
	asked.Add(1)
	go func() {
		defer asked.Done()
		entries, registryErr = k.options.Registry(false)
	}()
	if checkCLI {
		version, err := k.options.LatestCLI()
		cli, cliErr = &version, err
	}
	asked.Wait()

	failed := []string{}
	k.mu.Lock()
	if registryErr == nil {
		k.entries = entries
	} else {
		failed = append(failed, "connector registry")
	}
	if cliErr == nil {
		k.cli = cli
	} else {
		failed = append(failed, "Codex CLI")
	}
	k.problem = nil
	if len(failed) > 0 {
		k.problem = protocol.Ptr("Could not check " + strings.Join(failed, " or ") + ". Try again later.")
	}
	k.checking = false
	k.mu.Unlock()
	k.notify()
}

// NeedsReconnect reports whether the release of an agent this chat runs is no longer the one
// installed: another pane updated it.
func (k *Connectors) NeedsReconnect(id string) bool {
	saved := k.installed(id)
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.active != nil && k.active.Entry.ID == id && saved != nil && len(releaseChanges(*k.active, *saved)) > 0
}

// Resolve is the release of an agent to start: the one installed, else Claude's bundled one,
// else what the registry lists, with the latest Codex CLI for Codex.
func (k *Connectors) Resolve(id string) (Release, error) {
	if !IsSupported(id) {
		return Release{}, errors.New(UnsupportedAgent(id))
	}
	if saved := k.installed(id); saved != nil {
		return *saved, nil
	}
	if id == ClaudeID {
		return Release{Entry: k.bundled}, nil
	}
	var cli *string
	var asked sync.WaitGroup
	if id == CodexID && k.managed {
		asked.Add(1)
		go func() {
			defer asked.Done()
			if version, err := k.options.LatestCLI(); err == nil {
				cli = &version
			}
		}()
	}
	index, err := k.options.Registry(true)
	asked.Wait()
	if err != nil {
		return Release{}, err
	}
	for _, entry := range index {
		if entry.ID == id {
			return Release{Entry: entry, CLI: cli}, nil
		}
	}
	return Release{}, fmt.Errorf("The ACP registry no longer lists %s.", AgentName(id, nil))
}

func (k *Connectors) save(release Release) error {
	text, err := protocol.Marshal(release)
	if err != nil {
		return err
	}
	return WriteAtomic(k.file(release.Entry.ID), string(text), nil)
}

// Connected is told the release this chat now runs. It keeps it as the installed one when
// none is, starts looking for updates every half hour, and looks once now, which it waits for.
func (k *Connectors) Connected(release Release) {
	if k.installed(release.Entry.ID) == nil {
		k.save(release)
	}
	k.mu.Lock()
	k.active = &release
	if k.stopTimer == nil && !k.stopped {
		stop := make(chan struct{})
		k.stopTimer = stop
		go func() {
			ticker := time.NewTicker(connectorCheckInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					k.Check()
				case <-stop:
					return
				}
			}
		}()
	}
	checking := k.checking
	k.mu.Unlock()
	if checking {
		k.notify()
	}
	k.Check()
}

// Stop ends the looking for updates.
func (k *Connectors) Stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.stopTimer != nil {
		close(k.stopTimer)
		k.stopTimer = nil
	}
	k.stopped = true
}

// Update installs the update of an agent's connector: it starts the new release to see that
// it works, and keeps it as the installed one. It reports whether the newest release is
// installed now, which is also so when another pane installed it and this one has only to
// reconnect.
func (k *Connectors) Update(id string) bool {
	k.mu.Lock()
	if !IsSupported(id) || k.installing[id] {
		k.mu.Unlock()
		return false
	}
	connector, target, ok := k.plan(id)
	if !ok || connector.Status == "current" {
		k.mu.Unlock()
		return false
	}
	if connector.Status == "reconnect" {
		k.mu.Unlock()
		return true
	}
	delete(k.errors, id)
	k.installing[id] = true
	k.mu.Unlock()
	k.notify()

	err := func() error {
		lock := k.file(id) + ".lock"
		if err := os.MkdirAll(k.folder, 0o777); err != nil {
			return err
		}
		if !updater.AcquireLock(lock, time.Now()) {
			return errors.New("Another pane is updating this connector. Try again shortly.")
		}
		defer os.Remove(lock)
		if err := k.options.Verify(target); err != nil {
			return err
		}
		return k.save(target)
	}()

	k.mu.Lock()
	if err != nil {
		k.errors[id] = ErrorMessage(err)
	}
	delete(k.installing, id)
	k.mu.Unlock()
	k.notify()
	return err == nil
}
