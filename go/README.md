# Claudesaurus in Go

A rewrite of Claudesaurus in Go, held to the same behaviour as the TypeScript app (`spec/` says
what that is, and `src/` is the reference). `cmd/claudesaurus` is the whole main process: the
launcher, the chat, the pull request viewer and the chat's MCP server in one program.

The CEF renderer in `internal/page/cef` draws the same React pages as the TypeScript app.
It is linked with `-tags cef`. Without the renderer the main process can run over a debug
transport, described below.

## Run the development bundle in Rex (Apple Silicon)

From the repository root, with the CEF distribution in `go/internal/page/cef/third_party`:

    pnpm install --frozen-lockfile
    pnpm build
    nice -n 19 go/internal/page/cef/build.sh claudesaurus ./cmd/claudesaurus
    go/cmd/claudesaurus/dev-run.sh --mode default --agent claude

The wrapper keeps the current working directory. Use its absolute path to work in another
project. It points new panes back at itself and sets `REX_CONFIG` inside the build directory
so the launcher leaves your Rex palette alone. The bundle finds this checkout's `dist` and
`node_modules` relative to the executable. Set `CLAUDESAURUS_PAGES` to try another build.

## Packages

One module, `github.com/backyardbit/claudesaurus/go`. It builds with Go 1.24.

| Package                                | Ports                                                                                                                                                                                                                               |
| -------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cmd/claudesaurus`                     | `bin/claudesaurus.mjs`: the program. It is `launcher.Main(app.Apps())`                                                                                                                                                              |
| `internal/app`                         | `src/main/main.ts`, `prViewer.ts` and `projectsViewer.ts`: the chat and the two viewers, which join everything below                                                                                                                |
| `internal/page`                        | `src/main/page.ts`: the page seam and its contract (`README.md`), the terminal theme of a page, and the JSON lines debug transport                                                                                                  |
| `internal/launcher`                    | `bin/claudesaurus.mjs` and the flags of `src/main/main.ts`: flags, resume files, the restart loop, the entries the program runs as                                                                                                  |
| `internal/protocol`                    | `src/shared/protocol.ts`, `src/shared/meta.ts`: messages between main process and page, byte for byte                                                                                                                               |
| `internal/acp`                         | ACP JSON-RPC client over an agent's stdio                                                                                                                                                                                           |
| `internal/agent`                       | `src/main/agent.ts`, `launch`, `registry`, `modes`, `capabilities`, `settings`, `sessionStore`, `resume`, `replay`, `status`, `background`, `workflowRuns`, `agentQuestions`, `autoClose`, `systemPrompt`, `theme`, `util`, `debug` |
| `internal/agent/agenttest`             | A stand-in for an agent, for tests                                                                                                                                                                                                  |
| `internal/subagents`                   | `src/main/subagents.ts`, `src/shared/subagents.ts`, and the chat socket's dispatch of `src/main/main.ts`                                                                                                                            |
| `internal/worktree`                    | The worktree pool of `src/main/subagents.ts`, which subagents and pull request checkouts share                                                                                                                                      |
| `internal/rex`                         | `src/main/rexPanes.ts` and every other call to the `rex` command line                                                                                                                                                               |
| `internal/chatsocket`                  | `src/main/chatSocket.ts`                                                                                                                                                                                                            |
| `internal/mcp`                         | `src/main/mcpServer.ts`: the claudesaurus MCP server                                                                                                                                                                                |
| `internal/pr`                          | `src/main/pr/*`, `src/main/prIpc.ts`: the pull request viewer's GitHub side and its page's requests                                                                                                                                 |
| `internal/hosts`                       | `src/main/hosts.ts`, `links.ts`, `hostCheck.ts`: making another machine ready for a subagent, the sockets Rex forwards to it, and the check that runs there                                                                         |
| `internal/projects`                    | `src/main/projects/*`: Claude Code Projects from Claude's servers: the client, the event stream, the sign-in (`testdata/README.md`)                                                                                                 |
| `internal/install`, `internal/updater` | `src/main/install.ts`, `bin/runtime.mjs`, `bin/rex-actions.mjs`, `src/main/updater.ts`: agent binaries, Rex's palette actions, updates (`RUNTIME.md`, `PACKAGING.md`)                                                               |
| `internal/term`                        | What PixelGUI's native engine does: Kitty graphics output, keyboard/mouse/focus/resize input, terminal colours (`NOTES.md`)                                                                                                         |
| `internal/jsfmt`, `internal/paths`     | Text cut and written as JavaScript does; the folders the app keeps its files in                                                                                                                                                     |
| `cmd/acp-smoke`, `cmd/mcp-smoke`       | One prompt through the session to a real agent; the MCP server's answers, for a diff with the TypeScript server                                                                                                                     |
| `cmd/term-demo`, `cmd/term-trace`      | The terminal engine drawing, and a recorder of what a program and its terminal say to each other                                                                                                                                    |

Every TypeScript test file has a Go counterpart that checks the same cases.

## How the program is put together

`launcher.Main` is the launcher. It starts the app as a child, this program again with
`CLAUDESAURUS_ENTRY` set to `main` (the chat), `pr` (the pull request viewer) or `projects` (the
Projects viewer), and starts it again after `/restart`. Two more entries need no terminal: `mcp`,
the MCP server a chat names to its agent, and `host-check`, which a chat on another machine runs
here before it starts a subagent on this one.

`internal/app` is where the packages meet:

- the chat (`chat.go`) owns the agent session (`agent.Session`), the subagents
  (`subagents.Manager`), the chat socket and its dispatch, the status and resume reports, the
  session store, the settings, the debug capture, the updater, and the page;
- the subagent manager gets the agent package's registry and status names, the chat's agent,
  model, mode and title, and the page's theme; the agent session gets the MCP server entry, the
  permission mode, Rex panes for sign-ins, and `install` for agent binaries;
- the viewer (`wiring.go`) gets the page, the resume reporter, the chat socket to hand tasks
  over, Rex's panes and the worktree pool;
- the launcher's check of the terminal is `internal/term`'s.

The TypeScript main process runs on one thread. The chat keeps that: one lock stands for the
thread, the pieces written for one thread get a clock that takes it, and what arrives from other
goroutines waits its turn in a queue.

### Starting Claude

Claude's ACP adapter runs under Node. The Go client tries `CLAUDESAURUS_CLAUDE_ADAPTER` first,
then the adapter in the checkout's or installation's `node_modules`. If neither exists, it runs
`npx --yes @agentclientprotocol/claude-agent-acp@<version>`. A test keeps
`app.ClaudeAdapterVersion` in step with `package.json`. Set `CLAUDESAURUS_NODE` to choose Node.

Whichever it is, that version is the bundled release of Claude's connector, as the adapter in
`node_modules` is the TypeScript app's (`agent.Connectors`, the port of `connectors.ts`): a later
version installed from the chat's connector updates is fetched with npx and replaces it, in the
files both apps share under `<cache>/connectors`.

## The page, and driving the main process without one

`page.Page` is what a renderer has to provide: post values to the page on its channels, hand over
what the page sends and asks on them, name the pane, set the clipboard, pick how frames are
drawn, tell the terminal's theme, and report focus, size, theme changes, reloads and Ctrl+Q. A
renderer sets `page.Renderer`; it is given the terminal the launcher already opened and probed,
the folder of the built pages, and `page.Themes` for the theme handling that does not depend on
how the page is drawn. `internal/page/README.md` has all of it.

With `CLAUDESAURUS_PAGE=jsonl` nothing is drawn and no terminal is needed. The page's messages
travel as JSON lines, a `UiMessage` a line in and a `MainMessage` a line out, each byte for byte
what `src/shared/protocol.ts` and `JSON.stringify` make of it. The streams are a Unix socket the
program connects to (`CLAUDESAURUS_PAGE_SOCKET=/path`), descriptors (`CLAUDESAURUS_PAGE_FD=3`, or
`3,4` to read and write; only when the app is started directly, since the launcher passes on
standard input and output alone), or standard input and output. What a page does besides its
messages are lines whose `type` starts with `page:`, `pr:` or `projects:`; `internal/page/jsonl.go`
lists them.

    cd go && go build -o /tmp/claudesaurus ./cmd/claudesaurus
    CLAUDESAURUS_PAGE=jsonl /tmp/claudesaurus
    {"type":"ready"}
    {"type":"prompt","text":"Reply with the word pong","images":[]}
    {"type":"quit"}

`cmd/claudesaurus/main_test.go` does this with a stand-in agent: the launcher, the chat, a
prompt, a permission request, the MCP server and the chat socket, a reload, the pull request viewer
handing a task to a chat, the Projects viewer, and a subagent's pane on this machine and on
another.

## Checks

    cd go && go vet ./... && go test ./... && go test -race ./...
    GOOS=darwin GOARCH=arm64 go vet ./... && GOOS=darwin GOARCH=arm64 go build ./...
    diff <(go run ./cmd/claudesaurus --help) <(CLAUDESAURUS_DELEGATED=1 node ../bin/claudesaurus.mjs --help)

`CLAUDESAURUS_DELEGATED=1` keeps the Node launcher from handing over to a newer installed
version, whose help may differ.

Comparing the MCP server with the TypeScript one, after `pnpm build` has made `dist/mcp.cjs`:

    go build -o /tmp/mcp-smoke ./cmd/mcp-smoke
    for m in 0 1; do
      diff <(/tmp/mcp-smoke -subagent $m) <(/tmp/mcp-smoke -subagent $m -- node ../dist/mcp.cjs)
    done
    diff <(/tmp/mcp-smoke -subagent 1 -replay internal/mcp/testdata/requests.jsonl) \
         <(/tmp/mcp-smoke -subagent 1 -replay internal/mcp/testdata/requests.jsonl -- node ../dist/mcp.cjs)

`internal/mcp/testdata` holds the TypeScript server's answers, which `go test` compares the Go
server with byte for byte; regenerate them with the `-- node ../dist/mcp.cjs` side when
`src/main/mcpServer.ts` changes.

On macOS, after building the CEF bundle, also run:

    go vet -tags cef ./... && go test -tags cef ./...

See `internal/page/cef/README.md` for the golden comparison and `internal/updater/PACKAGING.md`
for release builds.
