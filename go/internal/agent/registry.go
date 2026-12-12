package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// registryURL is the ACP registry's index. Tests point it at a server of their own.
var registryURL = "https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json"

const fetchTimeout = 8 * time.Second

// ClaudeID is the registry id of Claude, the agent that ships with the app.
const ClaudeID = "claude-acp"

// supported lists the agents the app runs: registry id, short name, display name.
var supported = [][3]string{
	{ClaudeID, "claude", "Claude"},
	{"codex-acp", "codex", "Codex"},
	{"grok-build", "grok", "Grok"},
	{"cursor", "cursor", "Cursor"},
	{"antigravity-acp", "antigravity", "Antigravity"},
	{"opencode", "opencode", "OpenCode"},
	{"kiro", "kiro", "Kiro"},
	{"muse-code", "muse", "Muse Code"},
	{"pi-acp", "pi", "Pi"},
}

// SupportedIDs are the registry ids of the agents the app runs, in the picker's order.
func SupportedIDs() []string {
	ids := make([]string, len(supported))
	for i, entry := range supported {
		ids[i] = entry[0]
	}
	return ids
}

// SupportedAliases are the short names of the agents the app runs, in the picker's order.
func SupportedAliases() []string {
	aliases := make([]string, len(supported))
	for i, entry := range supported {
		aliases[i] = entry[1]
	}
	return aliases
}

// IsSupported reports whether the app runs the agent with this registry id.
func IsSupported(agentID string) bool {
	for _, entry := range supported {
		if entry[0] == agentID {
			return true
		}
	}
	return false
}

// UnsupportedAgent is the error text for an agent the app does not run.
func UnsupportedAgent(agentID string) string {
	return fmt.Sprintf("Claudesaurus does not run %s. Use one of %s.", agentID, strings.Join(SupportedAliases(), ", "))
}

// AgentName is the name the chat shows for an agent: the app's own short name for one it runs,
// otherwise the registry's, otherwise the id.
func AgentName(agentID string, entry *RegistryAgent) string {
	for _, known := range supported {
		if known[0] == agentID {
			return known[2]
		}
	}
	if entry != nil {
		return entry.Name
	}
	return agentID
}

// BinaryTarget is an agent's download for one platform.
type BinaryTarget struct {
	Archive string
	Cmd     string
	// Args is nil when the registry gives none.
	Args []string
	// Env is in the order the registry lists it.
	Env    []acp.EnvVariable
	Sha256 *string
}

// Package is an agent published as an npm or a Python package.
type Package struct {
	Package string
	Args    []string
}

// RegistryAgent is one agent of the ACP registry.
type RegistryAgent struct {
	ID          string
	Name        string
	Version     string
	Description *string
	// Binary maps a platform, such as "darwin-aarch64", to the download for it.
	Binary map[string]BinaryTarget
	Npx    *Package
	Uvx    *Package
}

func (p Package) json() protocol.Object {
	written := protocol.Object{{Key: "package", Value: p.Package}}
	if p.Args != nil {
		written = append(written, protocol.Member{Key: "args", Value: p.Args})
	}
	return written
}

// MarshalJSON writes the agent as the registry lists it, which is the form a release is kept
// in on disk and the TypeScript app reads it in.
func (a RegistryAgent) MarshalJSON() ([]byte, error) {
	distribution := protocol.Object{}
	if a.Binary != nil {
		platforms := make([]string, 0, len(a.Binary))
		for platform := range a.Binary {
			platforms = append(platforms, platform)
		}
		sort.Strings(platforms)
		binary := protocol.Object{}
		for _, platform := range platforms {
			target := a.Binary[platform]
			written := protocol.Object{{Key: "archive", Value: target.Archive}, {Key: "cmd", Value: target.Cmd}}
			if target.Args != nil {
				written = append(written, protocol.Member{Key: "args", Value: target.Args})
			}
			if target.Env != nil {
				env := protocol.Object{}
				for _, variable := range target.Env {
					env = append(env, protocol.Member{Key: variable.Name, Value: variable.Value})
				}
				written = append(written, protocol.Member{Key: "env", Value: env})
			}
			if target.Sha256 != nil {
				written = append(written, protocol.Member{Key: "sha256", Value: *target.Sha256})
			}
			binary = append(binary, protocol.Member{Key: platform, Value: written})
		}
		distribution = append(distribution, protocol.Member{Key: "binary", Value: binary})
	}
	if a.Npx != nil {
		distribution = append(distribution, protocol.Member{Key: "npx", Value: a.Npx.json()})
	}
	if a.Uvx != nil {
		distribution = append(distribution, protocol.Member{Key: "uvx", Value: a.Uvx.json()})
	}
	written := protocol.Object{{Key: "id", Value: a.ID}, {Key: "name", Value: a.Name}, {Key: "version", Value: a.Version}}
	if a.Description != nil {
		written = append(written, protocol.Member{Key: "description", Value: *a.Description})
	}
	return protocol.Marshal(append(written, protocol.Member{Key: "distribution", Value: distribution}))
}

// ReadRegistryAgent reads one agent as the registry lists it, and reports false for what is
// not one.
func ReadRegistryAgent(raw json.RawMessage) (RegistryAgent, bool) {
	if !json.Valid(raw) {
		return RegistryAgent{}, false
	}
	return readRegistryAgent(raw)
}

// Distribution is how an agent is run on this computer. Kind is "binary", "npx" or "uvx".
type Distribution struct {
	Kind    string
	Target  BinaryTarget
	Package string
	Args    []string
}

// pathSegment is what an id or a version must look like to be used as a directory name in the
// download cache.
var pathSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// The readers below take a value only when it is exactly as the registry's schema says. A key
// that is there with the wrong type, null included, makes the whole entry unreadable.

func optionalStrings(raw json.RawMessage) ([]string, bool) {
	if raw == nil {
		return nil, true
	}
	items, ok := protocol.AsArray(raw)
	if !ok {
		return nil, false
	}
	texts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := protocol.AsString(item)
		if !ok {
			return nil, false
		}
		texts = append(texts, text)
	}
	return texts, true
}

func readPackage(raw json.RawMessage) (*Package, bool) {
	if raw == nil {
		return nil, true
	}
	name, ok := protocol.AsString(protocol.Field(raw, "package"))
	if !ok {
		return nil, false
	}
	args, ok := optionalStrings(protocol.Field(raw, "args"))
	if !ok {
		return nil, false
	}
	return &Package{Package: name, Args: args}, true
}

func readBinaryTarget(raw json.RawMessage) (BinaryTarget, bool) {
	var target BinaryTarget
	var okArchive, okCmd, okArgs bool
	target.Archive, okArchive = protocol.AsString(protocol.Field(raw, "archive"))
	target.Cmd, okCmd = protocol.AsString(protocol.Field(raw, "cmd"))
	target.Args, okArgs = optionalStrings(protocol.Field(raw, "args"))
	if !okArchive || !okCmd || !okArgs {
		return target, false
	}
	if env := protocol.Field(raw, "env"); env != nil {
		members, ok := protocol.ObjectMembers(env)
		if !ok {
			return target, false
		}
		for _, member := range members {
			value, ok := protocol.AsString(member.Value)
			if !ok {
				return target, false
			}
			target.Env = append(target.Env, acp.EnvVariable{Name: member.Key, Value: value})
		}
	}
	if sum := protocol.Field(raw, "sha256"); sum != nil {
		if target.Sha256 = protocol.OptionalString(sum); target.Sha256 == nil {
			return target, false
		}
	}
	return target, true
}

func readRegistryAgent(raw json.RawMessage) (RegistryAgent, bool) {
	var agent RegistryAgent
	var okID, okName, okVersion bool
	agent.ID, okID = protocol.AsString(protocol.Field(raw, "id"))
	agent.Name, okName = protocol.AsString(protocol.Field(raw, "name"))
	agent.Version, okVersion = protocol.AsString(protocol.Field(raw, "version"))
	if !okID || !okName || !okVersion || !pathSegment.MatchString(agent.ID) || !pathSegment.MatchString(agent.Version) {
		return agent, false
	}
	if description := protocol.Field(raw, "description"); description != nil {
		if agent.Description = protocol.OptionalString(description); agent.Description == nil {
			return agent, false
		}
	}
	distribution := protocol.Field(raw, "distribution")
	if !protocol.IsObject(distribution) {
		return agent, false
	}
	if binary := protocol.Field(distribution, "binary"); binary != nil {
		members, ok := protocol.ObjectMembers(binary)
		if !ok {
			return agent, false
		}
		agent.Binary = map[string]BinaryTarget{}
		for _, member := range members {
			target, ok := readBinaryTarget(member.Value)
			if !ok {
				return agent, false
			}
			agent.Binary[member.Key] = target
		}
	}
	var okNpx, okUvx bool
	agent.Npx, okNpx = readPackage(protocol.Field(distribution, "npx"))
	agent.Uvx, okUvx = readPackage(protocol.Field(distribution, "uvx"))
	return agent, okNpx && okUvx
}

// ParseRegistry reads the registry's index, leaving out the entries it cannot read and any id
// that appears a second time. Anything that is not an index reads as no agents.
func ParseRegistry(text string) []RegistryAgent {
	agents := []RegistryAgent{}
	entries, ok := protocol.AsArray(protocol.Field([]byte(text), "agents"))
	if !ok {
		return agents
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		agent, ok := readRegistryAgent(entry)
		if !ok || seen[agent.ID] {
			continue
		}
		seen[agent.ID] = true
		agents = append(agents, agent)
	}
	return agents
}

// PlatformTarget names a platform the way the registry does, from Node's names for the system
// and the processor. It is "" for a platform the registry has no name for.
func PlatformTarget(platform, arch string, musl bool) string {
	system := map[string]string{"darwin": "darwin", "linux": "linux", "win32": "windows"}[platform]
	cpu := map[string]string{"arm64": "aarch64", "x64": "x86_64"}[arch]
	if system == "" || cpu == "" {
		return ""
	}
	if system == "linux" && musl {
		return system + "-" + cpu + "-musl"
	}
	return system + "-" + cpu
}

// CurrentTarget is the registry's name for this computer, or "".
func CurrentTarget() string {
	platform := map[string]string{"windows": "win32"}[runtime.GOOS]
	if platform == "" {
		platform = runtime.GOOS
	}
	arch := map[string]string{"amd64": "x64", "386": "ia32"}[runtime.GOARCH]
	if arch == "" {
		arch = runtime.GOARCH
	}
	return PlatformTarget(platform, arch, runtime.GOOS == "linux" && isMusl())
}

// isMusl reports whether this Linux runs on musl rather than glibc: it has musl's loader and
// not glibc's.
func isMusl() bool {
	musl, _ := filepath.Glob("/lib/ld-musl-*")
	if len(musl) == 0 {
		return false
	}
	for _, pattern := range []string{"/lib64/ld-linux-*", "/lib/ld-linux-*", "/lib/*-linux-gnu/ld-linux-*"} {
		if glibc, _ := filepath.Glob(pattern); len(glibc) > 0 {
			return false
		}
	}
	return true
}

// PickDistribution chooses how to run an agent on a platform: its binary for that platform, or
// failing that its npm package, or its Python package. It reports false when there is no way.
func PickDistribution(agent RegistryAgent, target string) (Distribution, bool) {
	if target != "" {
		if build, ok := agent.Binary[target]; ok {
			return Distribution{Kind: "binary", Target: build}, true
		}
	}
	if agent.Npx != nil {
		return packaged("npx", agent.Npx), true
	}
	if agent.Uvx != nil {
		return packaged("uvx", agent.Uvx), true
	}
	return Distribution{}, false
}

func packaged(kind string, published *Package) Distribution {
	args := published.Args
	if args == nil {
		args = []string{}
	}
	return Distribution{Kind: kind, Package: published.Package, Args: args}
}

// ResolveAgentID turns what a user typed for an agent into a registry id: a short name becomes
// its id whatever its case, and anything else is taken to be an id already.
func ResolveAgentID(name string) string {
	trimmed := jsfmt.Trim(name)
	lower := strings.ToLower(trimmed)
	for _, entry := range supported {
		if entry[1] == lower || entry[0] == lower {
			return entry[0]
		}
	}
	return trimmed
}

// PickerOrder lists the agents to offer: those the app runs, in its order, that the registry
// lists and that can run on the platform.
func PickerOrder(agents []RegistryAgent, target string) []RegistryAgent {
	order := []RegistryAgent{}
	for _, entry := range supported {
		for _, agent := range agents {
			if agent.ID != entry[0] {
				continue
			}
			if _, ok := PickDistribution(agent, target); ok {
				order = append(order, agent)
			}
			break
		}
	}
	return order
}

func fetchRegistry() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, registryURL, nil)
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
	return string(body), err
}

// LoadRegistry fetches the registry's index and keeps a copy in home (the cache folder,
// usually). When it cannot be fetched, the copy kept last time is used.
func LoadRegistry(home string) ([]RegistryAgent, error) { return LoadRegistryFrom(home, true) }

// LoadRegistryFrom is LoadRegistry for a caller that may not want the copy kept last time: one
// that looks for what is new.
func LoadRegistryFrom(home string, allowCached bool) ([]RegistryAgent, error) {
	file := filepath.Join(home, "registry.json")
	agents, err := func() ([]RegistryAgent, error) {
		text, err := fetchRegistry()
		if err != nil {
			return nil, err
		}
		agents := ParseRegistry(text)
		if len(agents) == 0 {
			return nil, errors.New("the index lists no agents")
		}
		if err := WriteAtomic(file, text, nil); err != nil {
			return nil, err
		}
		return agents, nil
	}()
	if err == nil {
		return agents, nil
	}
	if !allowCached {
		return nil, err
	}
	if cached, readErr := os.ReadFile(file); readErr == nil {
		if agents := ParseRegistry(string(cached)); len(agents) > 0 {
			return agents, nil
		}
	}
	return nil, fmt.Errorf("Could not fetch the ACP registry (%s), and none is cached.", ErrorMessage(err))
}
