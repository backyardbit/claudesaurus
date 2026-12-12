package agent

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The cases of src/main/registry.test.ts.

const registryIndex = `{
  "version": "1.0.0",
  "agents": [
    {
      "id": "antigravity-acp",
      "name": "Google Antigravity",
      "version": "1.5.2",
      "description": "Google’s AI coding agent",
      "distribution": {
        "binary": {
          "darwin-aarch64": {
            "archive": "https://dl.google.com/agy-acp-server-1.5.2-darwin-arm64.zip",
            "cmd": "./agy_acp_server.par",
            "sha256": "123a16d5c40a8ac99e20f01a62b68dd860fd96b1c528dfb8eaa37ca8733d4845"
          },
          "linux-x86_64": {
            "archive": "https://dl.google.com/agy-acp-server-1.5.2-linux-x86_64.zip",
            "cmd": "./agy_acp_server.par",
            "args": ["--uid="]
          }
        }
      }
    },
    {
      "id": "grok-build",
      "name": "Grok Build",
      "version": "1.0.93",
      "distribution": {"npx": {"package": "@xai-official/grok@1.0.93", "args": ["agent", "stdio"]}}
    },
    {
      "id": "kilo",
      "name": "Kilo",
      "version": "7.8.32",
      "distribution": {
        "binary": {"darwin-aarch64": {"archive": "https://example.com/kilo.zip", "cmd": "./kilo"}},
        "npx": {"package": "@kilocode/cli@7.8.32", "args": ["acp"]}
      }
    },
    {"id": "broken", "distribution": "nope"}
  ],
  "extensions": []
}`

func registryAgent(t *testing.T, id string) RegistryAgent {
	t.Helper()
	for _, entry := range ParseRegistry(registryIndex) {
		if entry.ID == id {
			return entry
		}
	}
	t.Fatalf("no %s in the test index", id)
	return RegistryAgent{}
}

func ids(agents []RegistryAgent) []string {
	found := []string{}
	for _, agent := range agents {
		found = append(found, agent.ID)
	}
	return found
}

func TestReadsTheAgentsOfAnIndexAndLeavesOutEntriesItCannotRead(t *testing.T) {
	equal(t, ids(ParseRegistry(registryIndex)), []string{"antigravity-acp", "grok-build", "kilo"})
	equal(t, registryAgent(t, "grok-build").Npx.Args, []string{"agent", "stdio"})
}

func TestLeavesOutAnEntryWhoseIdOrVersionCouldClimbOutOfTheDownloadCache(t *testing.T) {
	entry := func(id, version string) string {
		return `{"id":"` + id + `","name":"` + id + `","version":"` + version + `","distribution":{"npx":{"package":"x"}}}`
	}
	text := `{"agents":[` + entry("../escape", "1.0.0") + `,` + entry("ok", "../../x") + `,` + entry("fine", "1.2.0-rc.1") + `]}`
	equal(t, ids(ParseRegistry(text)), []string{"fine"})
}

func TestAnIndexThatIsNotJSONOrHasNoAgentsListsNone(t *testing.T) {
	equal(t, ParseRegistry("<html>"), []RegistryAgent{})
	equal(t, ParseRegistry(`{"version":"1.0.0"}`), []RegistryAgent{})
}

func TestNamesPlatformsTheWayTheRegistryDoes(t *testing.T) {
	equal(t, PlatformTarget("darwin", "arm64", false), "darwin-aarch64")
	equal(t, PlatformTarget("darwin", "x64", false), "darwin-x86_64")
	equal(t, PlatformTarget("linux", "x64", false), "linux-x86_64")
	equal(t, PlatformTarget("linux", "arm64", true), "linux-aarch64-musl")
	equal(t, PlatformTarget("win32", "x64", false), "windows-x86_64")
	equal(t, PlatformTarget("freebsd", "x64", false), "")
	equal(t, PlatformTarget("linux", "ia32", false), "")
}

func TestPicksTheBinaryForThisPlatformFirstThenTheNpmPackage(t *testing.T) {
	binary, ok := PickDistribution(registryAgent(t, "kilo"), "darwin-aarch64")
	equal(t, []any{ok, binary.Kind, binary.Target.Cmd}, []any{true, "binary", "./kilo"})
	npm, ok := PickDistribution(registryAgent(t, "kilo"), "linux-x86_64")
	equal(t, ok, true)
	equal(t, npm, Distribution{Kind: "npx", Package: "@kilocode/cli@7.8.32", Args: []string{"acp"}})
	linux, ok := PickDistribution(registryAgent(t, "antigravity-acp"), "linux-x86_64")
	equal(t, []any{ok, linux.Kind, linux.Target.Args}, []any{true, "binary", []string{"--uid="}})
}

func TestAMuslLinuxDoesNotFallBackToTheGlibcBinary(t *testing.T) {
	if _, ok := PickDistribution(registryAgent(t, "antigravity-acp"), "linux-x86_64-musl"); ok {
		t.Error("picked the glibc binary")
	}
	npm, ok := PickDistribution(registryAgent(t, "kilo"), "linux-x86_64-musl")
	equal(t, []any{ok, npm.Kind}, []any{true, "npx"})
}

func TestAnAgentWithNothingForThePlatformCannotBeRun(t *testing.T) {
	if _, ok := PickDistribution(registryAgent(t, "antigravity-acp"), "windows-aarch64"); ok {
		t.Error("picked something for a platform the agent has no build for")
	}
	if _, ok := PickDistribution(registryAgent(t, "antigravity-acp"), ""); ok {
		t.Error("picked something for no platform")
	}
}

func TestResolvesShortNamesToRegistryIdsAndPassesIdsThrough(t *testing.T) {
	equal(t, ResolveAgentID("claude"), "claude-acp")
	equal(t, ResolveAgentID("Codex"), "codex-acp")
	equal(t, ResolveAgentID("grok"), "grok-build")
	equal(t, ResolveAgentID(" antigravity "), "antigravity-acp")
	equal(t, ResolveAgentID("muse"), "muse-code")
	equal(t, ResolveAgentID("pi"), "pi-acp")
	equal(t, ResolveAgentID("grok-build"), "grok-build")
	equal(t, ResolveAgentID("goose"), "goose")
}

func TestSupportsOnlyTheListedAgents(t *testing.T) {
	for _, name := range SupportedAliases() {
		if !IsSupported(ResolveAgentID(name)) {
			t.Errorf("%s is not supported", name)
		}
	}
	equal(t, IsSupported("goose"), false)
	equal(t, IsSupported("kilo"), false)
	if !strings.Contains(UnsupportedAgent("goose"), "claude, codex, grok, cursor") {
		t.Errorf("got %q", UnsupportedAgent("goose"))
	}
}

func TestOffersOnlySupportedAgentsInTheirOrderAndOnlyWhatRunsHere(t *testing.T) {
	equal(t, ids(PickerOrder(ParseRegistry(registryIndex), "linux-aarch64")), []string{"grok-build"})
	equal(t, ids(PickerOrder(ParseRegistry(registryIndex), "darwin-aarch64")), []string{"grok-build", "antigravity-acp"})
}

func TestSupportedAgentsGetShortNamesAndOthersTheRegistrys(t *testing.T) {
	grok, kilo := registryAgent(t, "grok-build"), registryAgent(t, "kilo")
	equal(t, AgentName("claude-acp", nil), "Claude")
	equal(t, AgentName("grok-build", &grok), "Grok")
	equal(t, AgentName("antigravity-acp", nil), "Antigravity")
	equal(t, AgentName("muse-code", nil), "Muse Code")
	equal(t, AgentName("kilo", &kilo), "Kilo")
	equal(t, AgentName("unknown-agent", nil), "unknown-agent")
}

// Beyond the TypeScript cases: the schema's strictness, and fetching with a cached copy to fall
// back on.

func TestAnEntryIsReadOnlyWhenEveryFieldIsAsTheSchemaSays(t *testing.T) {
	good := `{"id":"a","name":"A","version":"1","distribution":{"binary":{"linux-x86_64":{"archive":"u","cmd":"c","env":{"Z":"1","A":"2"}}},"uvx":{"package":"p"}}}`
	agents := ParseRegistry(`{"agents":[` + good + `,` + good + `]}`)
	if len(agents) != 1 {
		t.Fatalf("read %d agents", len(agents))
	}
	env := agents[0].Binary["linux-x86_64"].Env
	equal(t, []string{env[0].Name, env[1].Name}, []string{"Z", "A"})
	python, ok := PickDistribution(agents[0], "darwin-aarch64")
	equal(t, ok, true)
	equal(t, python, Distribution{Kind: "uvx", Package: "p", Args: []string{}})
	for _, bad := range []string{
		`{"id":"a","name":"A","version":"1","description":null,"distribution":{}}`,
		`{"id":"a","name":"A","version":"1","distribution":{"npx":{"package":"p","args":"x"}}}`,
		`{"id":"a","name":"A","version":"1","distribution":{"binary":{"t":{"archive":"u"}}}}`,
		`{"id":"a","name":"A","version":"1","distribution":{"binary":{"t":{"archive":"u","cmd":"c","env":{"A":1}}}}}`,
		`{"id":"a","name":7,"version":"1","distribution":{}}`,
		`{"id":"a","name":"A","version":"1"}`,
	} {
		if got := ParseRegistry(`{"agents":[` + bad + `]}`); len(got) != 0 {
			t.Errorf("read %s", bad)
		}
	}
}

func TestFetchesTheRegistryAndFallsBackOnTheCopyItKept(t *testing.T) {
	status := http.StatusOK
	body := registryIndex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	defer server.Close()
	original := registryURL
	registryURL = server.URL
	defer func() { registryURL = original }()

	home := filepath.Join(t.TempDir(), "cache")
	if _, err := LoadRegistry(home); err != nil {
		t.Fatal(err)
	}
	kept, _ := os.ReadFile(filepath.Join(home, "registry.json"))
	equal(t, string(kept), registryIndex)

	status = http.StatusServiceUnavailable
	agents, err := LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, ids(agents), []string{"antigravity-acp", "grok-build", "kilo"})

	_, err = LoadRegistry(filepath.Join(t.TempDir(), "empty"))
	equal(t, err.Error(), "Could not fetch the ACP registry (HTTP 503), and none is cached.")
	status, body = http.StatusOK, `{"agents":[]}`
	_, err = LoadRegistry(filepath.Join(t.TempDir(), "empty"))
	equal(t, err.Error(), "Could not fetch the ACP registry (the index lists no agents), and none is cached.")
}
