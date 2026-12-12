# Claudesaurus protocols, files and commands

Everything a rewrite must speak, read, write or run to interoperate with existing sessions,
settings, subagents, Rex and agents, as of `go-rewrite` (`a778fc1`, app 0.12.1). Versions of the
wire libraries: `@agentclientprotocol/sdk` 2.9.1 (ACP protocol version 1),
`@agentclientprotocol/claude-agent-acp` 0.110.0, `@zenbu-labs/pixel` 0.3.3 (patched). Behaviour is
in [`FEATURES.md`](FEATURES.md); ids like `R10` point there.

Contents: [1 Processes](#1-processes) · [2 Main ↔ page](#2-main--page) ·
[3 ACP](#3-acp-main--agent) · [4 MCP server](#4-the-claudesaurus-mcp-server) ·
[5 Chat socket](#5-chat-socket) · [6 Command line](#6-command-line) ·
[7 Environment](#7-environment-variables) · [8 Files](#8-files-on-disk) ·
[9 Escape sequences](#9-terminal-escape-sequences) · [10 External commands](#10-external-commands) ·
[11 Network](#11-network)

## 1. Processes

```
claudesaurus (bin/claudesaurus.mjs, node)            launcher: setup, delegation, restart loop
 └─ node <pixel>/dist/bin.js dist/main.cjs -- ARGS    chat main process (Electron via PixelGUI)
     ├─ page: dist/ui/index.html (Chromium, off screen)   ── Electron IPC (§2) ──
     ├─ agent: node claude-agent-acp | npx … | uvx … | binary     ── ACP over stdio (§3) ──
     │    └─ node dist/mcp.cjs (claudesaurus MCP server)  ── MCP over stdio (§4)
     │         └─ Unix socket → the chat main process     ── chat socket (§5)
     ├─ rex events --all --json, rex …, git …, gh …        (§10)
     └─ subagents: rex panes running claudesaurus --result-file … (each its own tree)
 └─ node <pixel>/dist/bin.js dist/pr.cjs -- [PR]      pull request viewer (`claudesaurus pr`)
     └─ page: dist/pr/index.html                          ── Electron IPC claudesaurus:pr (§2.3)
```

The chat page also frames `../pr/index.html` in its side panel; that frame talks to the chat page
by `postMessage` (§2.4), which forwards to the chat main process over `claudesaurus:pr`.

## 2. Main ↔ page

### 2.1 Channels and bridges

The preload (`src/preload/preload.ts`) exposes, in the top frame only:

| Global                  | Shape                                                                      | Transport                                                                                                                                     |
| ----------------------- | -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `window.claudesaurus`   | `{ send(UiMessage), subscribe(cb: (MainMessage) => void) => unsubscribe }` | `ipcRenderer.send("claudesaurus:ui", msg)`; main → page `webContents.send("claudesaurus:main", msg)`                                          |
| `window.claudesaurusPr` | `{ target(), call(method, input), handoff(input), copy(text), quit() }`    | `ipcRenderer.invoke("claudesaurus:pr", "target" \| "call" \| "handoff", ...)`; `ipcRenderer.send("claudesaurus:pr", "copy" \| "quit", text?)` |
| `window.pixel`          | `{ theme(): TerminalTheme \| null, onTheme(cb), quit() }`                  | PixelGUI                                                                                                                                      |

Main ignores IPC from any frame but the main frame. When the page reloads (main-frame
navigation), main treats it as not ready until it sends `ready` again.

`TerminalTheme = { background: number[3], foreground: number[3], ansi: (number[3] | null)[16] }`.

### 2.2 Messages

Types reference `@agentclientprotocol/sdk` 2.9.1 (`SessionUpdate` from its `unstable` export).
Source: `src/shared/protocol.ts`.

**Page → main (`UiMessage`)**

| `type`          | Fields                                                                                        | Main does                                                                                                                                                          |
| --------------- | --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ready`         |                                                                                               | Sends, in order: `updateReady` (if one is installed), `draft` (if pending), every recorded message since the last `connecting` (§2.2.1), `subagents`, `background` |
| `prompt`        | `text`, `images: {data: base64, mimeType}[]`                                                  | Emits `userMessage`, then ACP `session/prompt` (or steers, see below)                                                                                              |
| `steer`         | same                                                                                          | Emits `userMessage`, then `_session/steering` (or `session/prompt` during a self-started turn)                                                                     |
| `cancel`        |                                                                                               | Cancels this turn's subagents, ends a self-started turn, ACP `session/cancel`                                                                                      |
| `permission`    | `requestId`, `optionId: string \| null`                                                       | Resolves the pending request (`null` = cancelled)                                                                                                                  |
| `answer`        | `requestId`, `answer: {action:"accept", content?} \| {action:"decline"} \| {action:"cancel"}` | Resolves the pending elicitation                                                                                                                                   |
| `setConfig`     | `configId`, `value: string \| boolean`                                                        | ACP `session/set_config_option`                                                                                                                                    |
| `newSession`    |                                                                                               | ACP `session/new`                                                                                                                                                  |
| `listSessions`  |                                                                                               | ACP `session/list` (paged) → `sessions`                                                                                                                            |
| `resume`        | `sessionId`                                                                                   | ACP `session/load`                                                                                                                                                 |
| `listAgents`    |                                                                                               | → `agents`                                                                                                                                                         |
| `switchAgent`   | `agentId`                                                                                     | Kills the agent, saves `settings.agent`, starts the new one                                                                                                        |
| `authenticate`  | `methodId`                                                                                    | ACP `authenticate`, or a terminal sign-in pane                                                                                                                     |
| `retryAuth`     |                                                                                               | Retries opening the session                                                                                                                                        |
| `setDrawing`    | `drawing: "tiles" \| "patches"`                                                               | Saves `settings.drawing`, applies it                                                                                                                               |
| `copy`          | `text`                                                                                        | Terminal clipboard                                                                                                                                                 |
| `openLink`      | `url`                                                                                         | Terminal clipboard, then `toast` "Link copied"                                                                                                                     |
| `focusSubagent` | `id`                                                                                          | Focuses (or reopens) the subagent's pane                                                                                                                           |
| `looked`        |                                                                                               | Auto-close bookkeeping (sent at most every 5 s on pointer/wheel/key)                                                                                               |
| `restart`       |                                                                                               | Writes the restart file and quits (L9)                                                                                                                             |
| `quit`          |                                                                                               | Quits, clearing resume state                                                                                                                                       |

**Main → page (`MainMessage`)**

| `type`                | Fields                                                                                                                                                                                                   | Recorded?                            |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------ |
| `connecting`          | `agent: {id, name}`, `detail: string \| null`                                                                                                                                                            | yes (clears the record first)        |
| `auth`                | `auth: {methods: {id, name, description \| null, kind: "agent" \| "terminal"}[], status: string \| null, command: string \| null}`                                                                       | yes                                  |
| `agents`              | `agents: {id, name, version, description \| null}[]`                                                                                                                                                     | no                                   |
| `session`             | `session: {sessionId, cwd, agent: {id, name}, agentVersion, features: {resume, steer, systemPrompt, embeddedContext}, configOptions: SessionConfigOption[], loadingHistory}`                             | yes (keeps only `account` before it) |
| `account`             | `account: {label, email \| null}`                                                                                                                                                                        | yes                                  |
| `historyLoaded`       |                                                                                                                                                                                                          | yes                                  |
| `updateReady`         | `version`                                                                                                                                                                                                | sent on `ready` and when installed   |
| `draft`               | `text`                                                                                                                                                                                                   | consumed once                        |
| `toast`               | `text`                                                                                                                                                                                                   | yes                                  |
| `celebrate`           | `pr: number \| null`                                                                                                                                                                                     | no                                   |
| `subagents`           | `subagents: {id, agentId, agentName, title, status, activity, startedAt, endedAt, branch}[]`                                                                                                             | no (sent on `ready`)                 |
| `background`          | `commands: {id, command, description, startedAt, endedAt, exitCode, awaited}[]`                                                                                                                          | no (sent on `ready`)                 |
| `workflowRun`         | `toolCallId`, `report: {status, name, description, phases: string[], startedAt, endedAt, agents: {label, phase, state, startedAt, endedAt, tokens, toolCalls, activity, attempt}[]}` (0.13.0, see 2.2.2) | yes                                  |
| `backgroundTask`      | `toolCallId`, `taskId`, `command`                                                                                                                                                                        | no (internal; page ignores)          |
| `backgroundTaskEnded` | `taskId`, `exitCode`, `output`                                                                                                                                                                           | no (internal)                        |
| `selfTurnEnded`       |                                                                                                                                                                                                          | no (internal)                        |
| `sessions`            | `sessions: {sessionId, title, updatedAt}[]`                                                                                                                                                              | no                                   |
| `configOptions`       | `configOptions`                                                                                                                                                                                          | yes                                  |
| `userMessage`         | `text`, `images`                                                                                                                                                                                         | yes                                  |
| `update`              | `update: SessionUpdate` (verbatim from the agent)                                                                                                                                                        | yes                                  |
| `permissionRequest`   | `requestId` (uuid), `toolCall: ToolCallUpdate`, `options: PermissionOption[]`                                                                                                                            | yes                                  |
| `permissionClosed`    | `requestId`                                                                                                                                                                                              | yes                                  |
| `question`            | `question: {requestId, toolCallId \| null, message} & ({kind:"form", form: requestedSchema} \| {kind:"link", url, elicitationId})`                                                                       | yes                                  |
| `questionClosed`      | `requestId`                                                                                                                                                                                              | yes                                  |
| `turnStarted`         | `sessionId`                                                                                                                                                                                              | yes                                  |
| `turnEnded`           | `sessionId`, `stopReason: StopReason \| "error"`                                                                                                                                                         | yes                                  |
| `error`               | `message`, `fatal: boolean`                                                                                                                                                                              | yes                                  |

`SubagentStatus` is one of `starting`, `working`, `blocked`, `asking`, `done`, `failed`,
`cancelled`, `closed`; the first four are live. Times are epoch milliseconds.

**2.2.1 Recording.** Main keeps every message except `sessions`, `agents`, `celebrate`,
`subagents`, `background`, `backgroundTask`, `backgroundTaskEnded`, `selfTurnEnded`, starting over
at each `connecting` and, at each `session`, keeping only `account` messages. A reloaded page is
replayed this list. Source: `src/main/main.ts:59-68`, `:350-446`, `:611-624`.

**2.2.2 Since 0.12.1.** The rest of this document describes 0.12.1; these are the main-process
changes of the releases since, up to 0.16.0, which the Go port follows. From 0.13.0:

- `workflowRun` (`src/main/workflowRuns.ts`). When a `tool_call` or `tool_call_update` whose
  `_meta.claudeCode.toolName` is `Workflow` shows `Transcript dir: <session>/subagents/workflows/<run>`
  in its text content or `rawOutput`, main follows the run from two files: `<dir>/journal.jsonl`
  (lines `{type, agentId, label?, phase?}`; `started` is working, `result` done, a type with
  `fail`/`error` failed, with `cancel`/`kill`/`stop` stopped) and
  `<session>/workflows/<run>.json` (`{status, workflowName?, summary?, startTime?, durationMs?,
phases?: {title}[], workflowProgress?: [...]}`, whose `workflow_agent` entries carry `label`,
  `phaseTitle`, `state`, `startedAt`, `durationMs`, `tokens`, `toolCalls`, `attempt`,
  `lastToolName`, `lastToolSummary`). It reads both at once and then every second, and sends
  `workflowRun` when the report changed: the state file's when it can be read, else the
  journal's. `status` is `running`, `completed`, `failed` or `stopped`; an agent's `state` is
  `working`, `done`, `failed` or `stopped`. The watch ends when the state file's status is not
  running, at `connecting` or `session`, or after six hours.
- Mode ranks (`src/main/modes.ts`): `yolo` ranks 3 with `auto` and `agent` (it was 4), and
  `accept-edits` (Antigravity 1.5) ranks 2 with `acceptEdits`.
- Permission requests (`src/main/agent.ts`): while the agent is `antigravity-acp` and its
  current mode is `auto`, every request is answered at once with its `allow_once` option, or
  failing that its `allow_always` one, and never reaches the page.

From 0.14.0, the Projects view (`src/main/projects/*`, `src/shared/projects.ts`):

- `claudesaurus projects [chan_…]` opens a third app, the Projects viewer
  (`src/main/projectsViewer.ts`), on `projects/index.html`. Its page talks on
  `claudesaurus:projects`: it invokes `start` (answer `{projectId, iconFont}`) and `call` with a
  method of `PROJECTS_METHODS` and its input, and sends `watch` (a project id or null), `report`
  (`{state: "idle" | "working" | "blocked", message}`, written to the terminal as a status),
  `open` (an `https:` link), `copy` and `quit`. Main posts each event of the watched project on
  `claudesaurus:projects:event` and the pane's focus on `claudesaurus:projects:focus`.
  `CLAUDESAURUS_PROJECTS_READ_ONLY=1` refuses `send`, `choose`, `press`, `updateThread` and
  `markRead`.
- It reads Claude's servers (`https://api.anthropic.com/v1/code/channels…`) with Claude Code's
  own sign-in: the token from the macOS keychain item `Claude Code-credentials` or
  `$CLAUDE_CONFIG_DIR/.credentials.json`, the organization from `.claude.json`.
- In the chat, `UiMessage` gains `listProjects` and `openProject {projectId}`, both only acted on
  while the agent is `claude-acp`. `listProjects` is answered with the `MainMessage`
  `projects {projects: ProjectChoice[] | null, problem: string | null, iconFont: string | null}`,
  which is not recorded; `openProject` opens `claudesaurus projects <id>` in a pane beside the
  chat.

From 0.15.0, subagents on another of the user's machines (`src/main/hosts.ts`, `links.ts`,
`hostCheck.ts`):

- The MCP tool `spawn_subagent` takes `host`, a label from `rex hosts`; the chat socket's
  `spawnSubagent` carries `host: string | null`, and `SubagentInfo` gains `host`.
- For such a subagent every `rex` call is made with `-S <host>` in front. Its prompt is copied
  to `/tmp/claudesaurus-<link>-…` there, and it is started as `claudesaurus --agent … --parent-socket
~/.local/state/claudesaurus/links/<link>/parent.sock --chat-socket …/chat.sock --folder <the
chat's folder under the home folder>`, with `rex forward` carrying the two sockets.
- The chat's flags gain `--parent-socket`, `--chat-socket` and `--folder`. A chat with a parent
  socket sends it `subagentReply {from, reply, sessionId}` when a turn ends, and
  `subagentFailed {from, reason}` when its folder does not exist; both are new chat socket
  messages.
- Before the first subagent on a host, the chat checks that Rex there speaks API revision 28
  (updating it with `rex server install` over ssh if not) and that Claudesaurus there is at
  least the chat's version and 0.14.1, by running a check in a pane there that updates it. The
  TypeScript app sends `dist/host-check.cjs` and runs it with Node; the Go build sends a shell
  script that asks the `claudesaurus` there to check itself (`go/internal/hosts`). From 0.15.1 a
  host whose Rex is its system package is updated with `--package`, and a server that still
  speaks the old revision afterwards is restarted over ssh.

From 0.16.0, connector updates (`src/main/connectors.ts`):

- A release of a connector is `{entry, cli}`: the agent's entry in the ACP registry, and for
  Codex the version of the Codex CLI run beside it (else null). The release an agent first
  connected with is kept in `<cache>/connectors/<target>/<agent id>.json`, shared by every pane,
  and is what the agent is started from after that. Claude starts from the bundled adapter
  unless a later version was installed.
- Codex (`codex-acp`) is started with `npx --yes --package <adapter> --package
@openai/codex@<cli or latest> -- codex-acp …` and `CODEX_PATH=codex`, unless `CODEX_PATH` is
  set, which leaves the CLI to the user.
- Once an agent sends `session` or `auth`, and every half hour after, main reads the registry
  and, for Codex, npm's latest CLI version. `MainMessage` gains
  `connectors {state: {connectors: Connector[], checking, problem}}`, sent at `ready` and
  whenever the state changes; a `Connector` is `{id, name, version, cli, changes: string[],
status: "current" | "available" | "installing" | "reconnect" | "failed", problem?}`.
- `UiMessage` gains `checkConnectors` and `updateConnector {agentId}`. An update starts the new
  release, waits for its answer to `initialize` (two minutes at most), and only then writes the
  file, under `<file>.lock`. The chat that asked then starts its agent again with the same
  model, effort, mode and session when it is idle and can resume; otherwise it says so in a
  `toast`. A chat whose connector another pane updated starts its agent again at its next
  `newSession` or `resume`.
- At `connecting`, main forgets the model, mode and effort it remembered.

After 0.16.0 (`cfcb915`): a tool call whose id starts with `guardian_assessment:` and whose text
content starts `Status: <In progress|Approved|Denied|Aborted|Timed out>` and then `Action: …` is
reported to the terminal as `<Reviewing or the verdict> <action>` instead of its title
(`src/shared/guardian.ts`).

**2.2.2 Usage restore.** After `historyLoaded`, main emits a synthetic
`update {sessionUpdate:"usage_update", used, size}` from `sessions.json` when it has one.

**2.2.3 `SessionUpdate` kinds the page uses**: `user_message_chunk`, `agent_message_chunk`,
`agent_thought_chunk`, `tool_call`, `tool_call_update`, `plan`, `plan_update` (`plan.type:
"items"`), `plan_removed`, `available_commands_update`, `config_option_update`,
`current_mode_update`, `prompt_suggestions_update`, `usage_update`, `notice`,
`compaction_update`, `compaction_summary_chunk`, `session_info_update` (title; main only).
Text of content blocks: `text`, or `[title](uri)` for `resource_link`; images from `image`.

**2.2.4 `_meta` fields read on tool calls** (`src/shared/meta.ts`):
`_meta.claudeCode.toolName`, `.parentToolUseId`, `.toolResponse.{stdout, stderr, numFiles,
numLines, structuredPatch: {oldStart, newStart, lines}[], backgroundTaskId}`;
`_meta.terminal_info`, `.terminal_output.data`, `.terminal_output_delta.data`,
`.terminal_exit.exit_code`; `_meta.mcp.{server, tool}`. Raw input fields: `file_path`,
`notebook_path`, `content`, `command` (also `CommandLine`, `command_line`), `description`,
`pattern`, `url`, `query`, `subagent_type`, `skill`, `todos[].status`; MCP wrappers
`ServerName`/`serverName`, `ToolName`/`toolName`, `Arguments`/`arguments`. Raw output: a string,
`{result:{content:[{type:"text",text}]}}`, `{content:[...]}`, `{formatted_output}`, `{result}`,
`{output}`, `{exit_code}` / `{exitCode}`.

**2.2.5 Text conventions inside `userMessage`** (rendered specially, `src/shared/subagents.ts`):
a message starting `<subagent-update>` (rows parsed by
`^Subagent "(.*)" \((.+?), (block:[\w-]+)\) (finished|failed|was closed|is waiting|asks:)`),
`<background-update>` (`^Command "(.*)" \((.+?)\) (?:exited with code (-?\d+)|finished)\.`),
`<parent-message>\n…\n</parent-message>`. Spawn results are recognised by
`Started subagent (block:[\w-]+)`. Exact generators: `src/main/subagents.ts:195-227`,
`src/main/background.ts:128-136`, `src/shared/subagents.ts:11-13`.

### 2.3 Pull request IPC (`claudesaurus:pr`)

`invoke(op, ...args)`:

| op        | Args                                                                           | Returns                                                                                                     |
| --------- | ------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| `target`  |                                                                                | `{reference: {repository: "owner/name", number}, openedFromChat: boolean}` (viewer only; the chat has none) |
| `call`    | `method`, `input`                                                              | the method's result (below)                                                                                 |
| `handoff` | `{reference, prompt: string \| null, checkout: "worktree" \| "local" \| null}` | `{chat: "opened-from" \| "new", cwd, branch: string \| null, isOnPullRequestHead}`                          |

`send("copy", text)`, `send("quit")`.

Methods (`PULL_REQUEST_METHODS`, `src/shared/pr.ts:136-232`; every input also has `repository`
and `number`): `detail` → `PullRequestDetail`; `activity` → `PullRequestActivity`; `diff {cursor?,
commit?}` → `{patch, truncated, nextCursor, omittedFileStats?}`; `diffFileContents {commit?,
changeType: "change"|"rename-pure"|"rename-changed"|"new"|"deleted", oldPath, newPath}` →
`{oldContents, newContents}`; `runAction {action: merge|ready|draft|close|reopen|update-branch|
enable-auto-merge|disable-auto-merge, mergeMethod?: merge|squash|rebase, updateMethod?:
merge|rebase}`; `comment {body}`; `update {title?, body?}`; `updateComment {commentId, kind:
issue-comment|review-comment, body}`; `submitReview {verdict: comment|approve|request-changes,
body, comments: {path, oldPath?, position: {kind:"added",newLine}|{kind:"deleted",oldLine}|
{kind:"context",oldLine,newLine,side:left|right}, body}[]}`; `replyToThread {threadId, body}`;
`setThreadResolution {threadId, resolved}`; `setReaction {subjectId?, content:
thumbs-up|thumbs-down|laugh|hooray|confused|heart|rocket|eyes, reacted}`;
`reviewerCandidates` → `{candidates: {id, kind: user|team, isRequested, login, name,
avatarUrl}[], truncated}`; `requestReviewers {reviewers: {id, kind}[], requested}`. Mutations
return `null`. Full shapes: `src/shared/pr.ts:1-134`; an example of each read in
`spec/golden/fixtures/pr.json`.

### 2.4 The framed viewer (`postMessage`)

The PR page framed in the chat (`src/shared/prFrame.ts`) posts to its parent:

```
{channel:"claudesaurus:pr:request", id, op:"target"}
{channel:"claudesaurus:pr:request", id, op:"call", method, input}
{channel:"claudesaurus:pr:request", id, op:"handoff", input:{reference, prompt, checkout}}
{channel:"claudesaurus:pr:request", op:"copy", text}
{channel:"claudesaurus:pr:request", op:"quit"}
{channel:"claudesaurus:pr:request", op:"state", reference, state:"open"|"draft"|"merged"|"closed"}
{channel:"claudesaurus:pr:request", op:"escape"}
{channel:"claudesaurus:pr:request", op:"toggle"}
```

The parent answers `{channel:"claudesaurus:pr:reply", id, ok:true, value}` or `{..., ok:false,
error}`; pushes `{channel:"claudesaurus:pr:event", event:"target", context:{reference,
openedFromChat:true}}` when the selected PR changes, and `{channel:"claudesaurus:theme",
theme}` on load and on theme changes. Messages from any other source are ignored.

### 2.5 Page URL and storage

- `index.html?theme=<JSON TerminalTheme>` sets `--bg`, `--fg`, `--red`/`--green`/`--yellow`/
  `--blue` (ansi 1-4) and `data-scheme` before first paint; `?dark` uses the dark fallback.
- html block frames post `{claudesaurusFrame: <frame id>, height}` to the page.
- `localStorage`: `claudesaurus:side-panel:activity-width`, `claudesaurus:side-panel:pr-width`
  (integers, CSS px).
- Dev only (`src/ui/mock.ts`): `?empty`, `?static`, `?update`.

## 3. ACP (main ↔ agent)

JSON-RPC 2.0, newline-delimited, over the agent's stdin/stdout (`ndJsonStream`). Stderr: last
4000 bytes kept for the exit message.

### 3.1 Requests main sends

```jsonc
// initialize
{"protocolVersion":1,
 "clientInfo":{"name":"claudesaurus","title":"Claudesaurus","version":"0.1.0"},
 "clientCapabilities":{
   "fs":{"readTextFile":false,"writeTextFile":false},
   "terminal":false,
   "auth":{"terminal":true},
   "elicitation":{"form":{},"url":{}},
   "session":{"notices":{},"compaction":{},"promptSuggestions":{}},
   "_meta":{"terminal_output":true}}}

// session/new (and session/load with "sessionId")
{"cwd":"<chat cwd>",
 "mcpServers":[{"name":"claudesaurus","command":"<node>","args":["<app>/dist/mcp.cjs"],
   "env":[{"name":"CLAUDESAURUS_CHAT_SOCKET","value":"<socket path>"},
          {"name":"CLAUDESAURUS_SUBAGENT","value":"0|1"}]}],
 "_meta":{"claudeCode":{"options":{"allowedTools":["mcp__claudesaurus__celebrate",
   "mcp__claudesaurus__spawn_subagent","mcp__claudesaurus__list_subagents",
   "mcp__claudesaurus__cancel_subagent","mcp__claudesaurus__message_subagent",
   "mcp__claudesaurus__wait_for_background","mcp__claudesaurus__ask_parent"]}}},
 "systemPrompt":{"mode":"append","content":[{"type":"text","text":"<SYSTEM_PROMPT_APPEND>"}]}}
 // systemPrompt only when the agent advertises sessionCapabilities.systemPrompt

// session/list   {"cwd", "cursor": null | "<nextCursor>"}   up to 20 pages
// session/prompt {"sessionId", "prompt": ContentBlock[]}     images first, then text
// session/set_config_option {"sessionId","configId","value"} | {...,"type":"boolean","value":true|false}
// authenticate   {"methodId"}
// _session/steering {"sessionId","prompt":ContentBlock[],"_meta":{"steering":{"idleBehavior":"promptRequired"}}}
//    → {"outcome":"injected"|"promptRequired"|"startedNewTurn"}; promptRequired → session/prompt
// session/cancel (notification) {"sessionId"}
```

Without system prompt support, the first prompt is prefixed with the note: as `{"type":"resource",
"resource":{"uri":"claudesaurus://display-guide","mimeType":"text/markdown","text":note}}` when
`promptCapabilities.embeddedContext`, else `{"type":"text","text":note+"\n\n---\n\n"}`.

Startup order: `connecting` → prepare (registry/download) → spawn → `initialize` → resume target
(`session/list` for `--continue`) → `session/new`|`session/load` → apply `--model/--effort/--mode`
→ default auto mode → mode ceiling → first prompt (`--prompt-file`).

An auth failure is error code `-32000`; then the page gets `auth`.

### 3.2 Requests and notifications main handles

| Method                                                                                                 | Handling                                                                                                                                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `session/update`                                                                                       | Forwarded as `update` when `sessionId` is the current one                                                                                                                                                                                                                   |
| `session/request_permission`                                                                           | Auto `allow_once` for claudesaurus tools (C27); else `permissionRequest`, answered `{outcome:{outcome:"selected",optionId}}` or `{outcome:{outcome:"cancelled"}}` (also on cancel/abort/exit)                                                                               |
| `elicitation/create`                                                                                   | `mode:"form"` with `requestedSchema` → `question` kind form; `mode:"url"` with an http(s) `url` and `elicitationId` → kind link; else `{action:"cancel"}`. A link accepted is answered at once and its card stays until `elicitation/complete`                              |
| `elicitation/complete`                                                                                 | Closes an opened link card (`questionClosed`)                                                                                                                                                                                                                               |
| `_x.ai/ask_user_question`                                                                              | §3.4                                                                                                                                                                                                                                                                        |
| `cursor/ask_question`                                                                                  | §3.4                                                                                                                                                                                                                                                                        |
| `auth/status_update` (any notification)                                                                | `{accounts:[{label?,email?,active?}]}` → `account` (active, else first)                                                                                                                                                                                                     |
| `_x.ai/task_backgrounded`, `_x.ai/task_completed`, `_x.ai/session_notification` (leading `_` optional) | Grok background tasks: params `{sessionId, update}` with `sessionUpdate` `task_backgrounded {tool_call_id, task_id, command?}`, `task_completed {task_snapshot:{task_id, exit_code?, output?}}`, `turn_completed {prompt_id}` (`task-completed-*` ends a self-started turn) |

### 3.3 Feature detection

`resume = agentCapabilities.loadSession && agentCapabilities.sessionCapabilities.list`;
`steer = _meta.steering.supported`; `systemPrompt =
agentCapabilities.sessionCapabilities.systemPrompt`; `embeddedContext =
agentCapabilities.promptCapabilities.embeddedContext`.

### 3.4 Agent question formats

Grok `_x.ai/ask_user_question` params `{toolCallId?, questions:[{question, header?,
multiSelect?, options:[{label, description?, preview?}]}]}` and Cursor `cursor/ask_question`
params `{toolCallId?, title?, questions:[{id, prompt, allowMultiple?, options:[{id, label}]}]}`
become one form: per question `question_<i>` (string with `oneOf`, or array with `items.anyOf`;
`const`, `title`, `description`, `_meta["_claude/askUserQuestionOption"].preview`) and, for Grok,
`question_<i>_custom` ("Other"). Replies:

- Grok: cancel → `{outcome:"cancelled"}`; nothing answered → `{outcome:"skip_interview"}`; else
  `{outcome:"accepted", answers:{<question>: "<label>" | "a, b, typed"}, annotations:{<question>:
{notes}}}` (notes = typed text beside a single pick).
- Cursor: cancel → `{outcome:{outcome:"cancelled"}}`; nothing → `{outcome:{outcome:"skipped"}}`;
  else `{outcome:{outcome:"answered", answers:[{questionId, selectedOptionIds}]}}`.

Source: `src/main/agentQuestions.ts`.

### 3.5 Launch commands

| Agent            | Command                                                                         |
| ---------------- | ------------------------------------------------------------------------------- |
| Claude           | `<node> <app>/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js` |
| registry binary  | `<cache>/agents/<id>/<version>/<cmd> <args>` with `<env>`                       |
| registry npx     | `<npx beside node> --yes <package> <args>`                                      |
| registry uvx     | `uvx <package> <args>`                                                          |
| terminal sign-in | the agent's command + method `args`, env + method `env` (§10, `rex split`)      |

cwd is the chat folder; environment is main's minus `OSC7577_TOKEN`, `CLAUDESAURUS_THEME`,
`ELECTRON_*`, `PIXEL_*`, `CHROME_*`.

## 4. The claudesaurus MCP server

`node <app>/dist/mcp.cjs`, MCP over stdio, JSON-RPC lines. `initialize` →
`{protocolVersion: <client's> || "2025-06-18", capabilities:{tools:{}}, serverInfo:{name:
"claudesaurus", version:"1.0.0"}}`; `ping` → `{}`; `tools/list` → the tools; `tools/call`; any
other request → error `-32601` "No method X."; unparsable lines and notifications are ignored.

The exact `tools/list` answer for a subagent (`CLAUDESAURUS_SUBAGENT=1`) is
[`mcp-tools.json`](mcp-tools.json); a top-level chat gets the same without `ask_parent`.

| Tool                          | Input (required*)                                                       | Annotations                                      | Chat message (§5)                                                              |
| ----------------------------- | ----------------------------------------------------------------------- | ------------------------------------------------ | ------------------------------------------------------------------------------ |
| `celebrate`                   | `pr` integer                                                            | readOnly                                         | `{type:"celebrate", pr: int \| null}`                                          |
| `spawn_subagent`              | `agent`, `title`_, `task`_, `model`, `isolation` (`shared`\|`worktree`) | —                                                | `{type:"spawnSubagent", agent \| null, title, task, model \| null, isolation}` |
| `list_subagents`              | —                                                                       | readOnly                                         | `{type:"listSubagents"}`                                                       |
| `cancel_subagent`             | `id`*                                                                   | destructiveHint false                            | `{type:"cancelSubagent", id}`                                                  |
| `message_subagent`            | `id`_, `text`_                                                          | destructiveHint false                            | `{type:"messageSubagent", id, text}`                                           |
| `wait_for_background`         | `ids`* string[] (≥1), `waiting` boolean                                 | readOnly, `_meta {"anthropic/alwaysLoad": true}` | `{type:"waitForBackground", ids, waiting: true default}`                       |
| `ask_parent` (subagents only) | `question`*                                                             | destructiveHint false                            | `{type:"askParent", question}`                                                 |

All schemas have `additionalProperties:false` and `openWorldHint:false`. Results are
`{content:[{type:"text", text}], isError}`: the chat's answer, "The chat is celebrating." when it
answers nothing, refusals ("spawn_subagent needs a title and a task.", "message_subagent needs the
subagent's id and a text.", "ask_parent needs a question.", "cancel_subagent needs the
subagent's id.", "wait_for_background needs the commands' ids.", "No tool named X.", "No chat is
listening.") with `isError:true`, and the chat's refusal reason or "The chat has closed." on
socket errors.

## 5. Chat socket

Each chat main process listens on `<os tmpdir>/claudesaurus-chat-XXXXXX/chat.sock` (directory
removed on quit) and records the path in `<state>/sockets/<REX_BLOCK with [^\w-] → _>` (plain
text, no newline). A record is removed on quit only if it still holds this chat's path.

One connection carries one request: the client writes one JSON line; the server ends the
connection with one line: `ok`, `ok <JSON string>`, `refused`, or `refused <JSON string>`.

| `type`              | Fields                                                 | Sent by                  | Answer       |
| ------------------- | ------------------------------------------------------ | ------------------------ | ------------ |
| `draft`             | `text`                                                 | PR viewer handoff        | none         |
| `celebrate`         | `pr: int \| null`                                      | MCP                      | none         |
| `spawnSubagent`     | `agent \| null, title, task, model \| null, isolation` | MCP                      | text         |
| `listSubagents`     |                                                        | MCP                      | text         |
| `waitForBackground` | `ids: string[], waiting: boolean`                      | MCP                      | text         |
| `cancelSubagent`    | `id`                                                   | MCP                      | text         |
| `askParent`         | `question`                                             | MCP (subagent)           | text         |
| `subagentQuestion`  | `from` (subagent block), `question`                    | subagent's main → parent | text         |
| `messageSubagent`   | `id, text`                                             | MCP                      | text         |
| `parentMessage`     | `text`                                                 | parent's main → subagent | "Delivered." |

Source: `src/main/chatSocket.ts`, `src/main/main.ts:112-140`.

## 6. Command line

Public (`bin/claudesaurus.mjs`): `--agent NAME`, `--model NAME`, `--effort LEVEL`, `--mode MODE`,
`--continue`, `--resume ID`, `--setup`, `--remove-rex-actions`, `--version`, `--help`/`-h`,
`pr [PR]`.

Internal (between Claudesaurus processes; `src/main/main.ts:71-107`):

| Flag                                       | Set by                      | Meaning                                                                                                                       |
| ------------------------------------------ | --------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `--resume-file PATH`                       | Rex resume (R10)            | Read by the launcher, replaced by `--agent/--resume/...` or `pr TARGET`                                                       |
| `--draft-file PATH`                        | PR handoff (`openChatPane`) | Text for the composer; the file's directory is deleted after reading                                                          |
| `--prompt-file PATH`                       | subagent spawn/reopen       | First prompt, sent after the session opens; directory deleted                                                                 |
| `--result-file PATH`                       | subagent spawn              | Marks a subagent; its last reply goes here, its session id to `PATH.session`                                                  |
| `--parent-block BLOCK`                     | subagent spawn              | The parent's Rex block, to find its socket for `ask_parent`                                                                   |
| `--mode-ceiling N`                         | subagent spawn              | Highest mode rank allowed (0-4)                                                                                               |
| `--chat-socket PATH`, `--chat-block BLOCK` | nothing in the app today    | Accepted by `claudesaurus pr`: hand drafts to that chat's socket and focus its block (`src/main/prViewer.ts:22-38`, `:81-91`) |

Parsing is `node:util parseArgs` with `strict:false` (unknown flags ignored, `--flag=value`
accepted). The subagent command line is `<CLAUDESAURUS_COMMAND...> --agent <id> --result-file
<file> [--parent-block <block>] [--mode-ceiling <n>] --prompt-file <file> [--model <m>]`, or
`... --resume <session> [--prompt-file <file>]` to reopen.

## 7. Environment variables

Read:

| Variable                                                               | Used by      | Meaning                                                                         |
| ---------------------------------------------------------------------- | ------------ | ------------------------------------------------------------------------------- |
| `REX_BLOCK`                                                            | main         | This pane's Rex block; enables Rex features                                     |
| `REX_CONFIG`                                                           | launcher     | Rex `init.lua` path                                                             |
| `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME`, `XDG_DATA_HOME` | all          | Base folders (§8)                                                               |
| `OSC7577_TOKEN`                                                        | main, viewer | Resume signing token; removed from children's environment                       |
| `CLAUDESAURUS_THEME`                                                   | main         | Initial theme JSON (set on panes Claudesaurus opens); not passed to agents      |
| `CLAUDESAURUS_NO_AUTO_UPDATE=1`                                        | main         | Disable updates                                                                 |
| `CLAUDESAURUS_UPDATE_URL`                                              | main         | Release API URL override (testing; fast polling)                                |
| `CLAUDESAURUS_DEBUG_DIR`                                               | main, viewer | Debug capture folder                                                            |
| `CLAUDESAURUS_REPLAY`                                                  | main         | Replay a `messages.jsonl` instead of an agent                                   |
| `CLAUDESAURUS_RENDER`                                                  | main         | JSON merged into PixelGUI render options                                        |
| `CLAUDESAURUS_LAUNCHER`                                                | launcher     | Command to record for Rex actions and resume (else `node bin/claudesaurus.mjs`) |
| `CLAUDESAURUS_DELEGATED`, `CLAUDESAURUS_PACKAGED`                      | launcher     | Delegation guard; packaged mode                                                 |
| `CLAUDESAURUS_CHAT_SOCKET`, `CLAUDESAURUS_SUBAGENT`                    | MCP server   | Its chat; whether to offer `ask_parent`                                         |
| `TMPDIR`                                                               | all          | Temp files                                                                      |

Set by the launcher for the app: `CLAUDESAURUS_NODE` (node path), `CLAUDESAURUS_OWNER_PID`,
`CLAUDESAURUS_COMMAND` (JSON array: how to start Claudesaurus again), `CLAUDESAURUS_VERSION`,
`CLAUDESAURUS_PACKAGED` (`1`/`0`), `CLAUDESAURUS_RESTART_FILE`. For `gh`: `GH_PROMPT_DISABLED=1`,
`GH_NO_UPDATE_NOTIFIER=1`, `GH_SPINNER_DISABLED=1`, `NO_COLOR=1`. For installs: `TMPDIR` inside
the staging folder, the node folder prepended to `PATH`.

## 8. Files on disk

`<state>` = `$XDG_STATE_HOME/claudesaurus` or `~/.local/state/claudesaurus`; `<cache>` =
`$XDG_CACHE_HOME/claudesaurus` or `~/.cache/claudesaurus`; `<config>` =
`$XDG_CONFIG_HOME/claudesaurus` or `~/.config/claudesaurus`; `<data>` =
`$XDG_DATA_HOME/claudesaurus` or `~/.local/share/claudesaurus`.

| Path                                                                                     | Format                                                                                                                                                                                                                                                        | Written                                      | Read                         |
| ---------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- | ---------------------------- |
| `<config>/settings.json`                                                                 | `{"drawing":"tiles"\|"patches","agent":"<id or alias>","mode":"default"\|"auto"}`, 2-space JSON + newline; bad fields fall back per field                                                                                                                     | `/agent`, `/tiles`, `/patches`               | start                        |
| `<state>/sessions.json`                                                                  | `{"<sessionId>":{"agent"?,"title"?,"used"?,"size"?,"updatedAt":ms}}`, newest 500, atomic (`.<pid>.tmp` + rename), merged with the file on each save, 1 s debounce                                                                                             | session events                               | `/resume`, `--resume`, usage |
| `<state>/subagents/<sessionId with [^\w-]→_>.json`                                       | array of stored subagents: `{id, agentId, agentName, title, status, activity, startedAt, endedAt, resultFile, seenWork, worktree: {path, branch} \| null, question \| null, pane \| null, cwd \| null}`; entries with `kind:"command"` are legacy and dropped | every change (not created for an empty list) | session open                 |
| `<state>/sockets/<block>`                                                                | the chat socket path                                                                                                                                                                                                                                          | start                                        | parent/subagent lookup       |
| `<state>/resume/<uuid>.json`                                                             | `{"version":1,"kind":"chat","agentId","sessionId":string\|null,"model"?,"effort"?,"mode"?}` or `{"version":1,"kind":"pr","target":"owner/repo#N"}` + newline; dir 0700, file 0600; >30 days pruned                                                            | state changes                                | launcher `--resume-file`     |
| `<state>/theme.json`                                                                     | `{"last":Theme\|null,"dark":Theme\|null,"light":Theme\|null}`                                                                                                                                                                                                 | engine colours                               | initial theme                |
| `<state>/worktrees/`                                                                     | git worktrees `<repo>-<slug>-<rand4>` or `<repo>-pr-<n>-<rand4>`; beside each `<worktree>.pane` (occupant pane ids, one per line; empty = claimed; mtime 0 = released); `<state>/worktrees/.lock/` directory lock (30 s wait)                                 | spawn, PR checkout                           | spawn, reopen                |
| `<cache>/registry.json`                                                                  | the ACP registry index verbatim                                                                                                                                                                                                                               | each successful fetch                        | offline fallback             |
| `<cache>/agents/<id>/<version>/`                                                         | unpacked agent + `.claudesaurus-installed` (archive URL); staging `<version>.setup-<pid>`, `.download`                                                                                                                                                        | first launch of a binary agent               | launch                       |
| `<cache>/update-check.json`                                                              | `{"checkedAt":ms,"etag":string\|null,"release":{"version","url","sha256"\|null}\|null}`, 2-space                                                                                                                                                              | update checks                                | update checks (10 min)       |
| `<data>/<version>/`                                                                      | app runtime (package.json, pnpm-lock.yaml, patches, bin, dist, rex, node_modules); `<version>.setup-<pid>`, `<version>.lock` (PID), `<version>.damaged-<pid>`                                                                                                 | setup, updates                               | launcher                     |
| `<os tmpdir>/claudesaurus-restart-<launcher pid>.json`                                   | `{"sessionId":string\|null,"agentId","root":string\|null,"version":string\|null}`                                                                                                                                                                             | `/restart`                                   | launcher                     |
| `<os tmpdir>/claudesaurus-chat-*/chat.sock`                                              | Unix socket                                                                                                                                                                                                                                                   | start                                        | MCP server, peers            |
| `<os tmpdir>/claudesaurus-subagent-*/reply.md`, `reply.md.session`, `prompt-*/prompt.md` | subagent's last reply; its session id; task text                                                                                                                                                                                                              | spawn / subagent turn end                    | parent                       |
| `<os tmpdir>/claudesaurus-draft-*/draft.md`                                              | composer draft                                                                                                                                                                                                                                                | PR handoff                                   | new chat (deleted)           |
| `<rex config dir>/init.lua`                                                              | block between `-- >>> claudesaurus >>>` and `-- <<< claudesaurus <<<` (§10.1)                                                                                                                                                                                 | every launch                                 | Rex                          |
| `<rex config dir>/plugins/claudesaurus/init.lua`                                         | copy of `rex/claudesaurus.lua`                                                                                                                                                                                                                                | every launch                                 | Rex                          |
| `~/Library/Preferences/com.superlogical.rex.plist` (macOS)                               | read via `plutil -convert xml1 -o - <plist>` (500 ms timeout)                                                                                                                                                                                                 | —                                            | initial theme                |
| `<rex config dir>/themes/<themeID>`                                                      | Ghostty-style `background = #rrggbb`, `foreground = ...`, `palette = N=#rrggbb`                                                                                                                                                                               | —                                            | initial theme                |
| `$CLAUDESAURUS_DEBUG_DIR/`                                                               | `messages.jsonl` (one MainMessage per line), `notes.jsonl`, `page.png`, `engine.log`                                                                                                                                                                          | debug runs                                   | `CLAUDESAURUS_REPLAY`        |

Rex config dir: `dirname($REX_CONFIG)` or `$XDG_CONFIG_HOME/rex` or `~/.config/rex`.

## 9. Terminal escape sequences

All terminated by `ESC \`.

- **Program status** `ESC]7501;state=<s>:app=<app>[:kind=permission][:msg=<base64 utf-8>]` with
  `s` ∈ `idle|working|blocked|done|error`; `ESC]7501;state=clear` on quit. App names: `claude-acp`
  → `claude-code`, `codex-acp` → `codex`, `grok-build` → `grok-build`, `antigravity-acp` → `agy`,
  `gemini` → `gemini`, `cursor` → `cursor-agent`, `opencode` → `opencode`, else the id if it
  matches `^[A-Za-z0-9_.+-]{1,32}$`, else `claude-code`. Message: control characters to spaces,
  whitespace collapsed, trimmed, ≤ 200 characters (`…` at 199). Source: `src/main/status.ts`.
- **Notification** `ESC]777;notify;<title>;<body>` (one-line, ≤ 200, `;` → `,`).
- **Program resume** `ESC]7577;pid=<owner pid>:time=<unix s, never decreasing>:argv=<b64>,<b64>…
:cwd=<b64>:mac=<hex sha256 of "<body>:<token>">` and `ESC]7577;pid=..:time=..:clear=1:mac=..`;
  ≤ 2048 bytes, ≤ 64 argv entries, argv[0] absolute or a bare name. Source:
  `src/main/resume.ts`; test vectors in `src/main/resume.test.ts`.
- Kitty graphics, key/mouse/focus reporting, colour queries and clipboard are PixelGUI's.

## 10. External commands

### 10.1 `rex`

| Invocation                                                                                                                            | When                                                     | Parsed                                                                                                                                                           |
| ------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `rex --autostart=false config reload`                                                                                                 | after changing the Rex config (`OSC7577_TOKEN` stripped) | —                                                                                                                                                                |
| `rex open <url>`                                                                                                                      | accepting a URL elicitation                              | exit status                                                                                                                                                      |
| `rex split -b <block> --split=below --ratio=40 --label=<Agent> sign-in --cwd=<cwd> --wait -- env K=V… <cmd> <args…>`                  | terminal sign-in                                         | exit 0 = signed in                                                                                                                                               |
| `rex split -b <REX_BLOCK> --cwd <cwd> --label Claudesaurus [--env CLAUDESAURUS_THEME=<json>] --json -- <command…> [--draft-file <f>]` | chat from the PR viewer                                  | `{block_ids:[...]}`                                                                                                                                              |
| `rex session new "Subagents · <title>" --window <task title> --cwd <cwd> [--env …] --json -- <cmd…>`                                  | first subagent                                           | `{session_id, initial_windows:[{block_ids}]}`                                                                                                                    |
| `rex run -s <session> --focus=false --json --label <title> --cwd <cwd> [--env …] -- <cmd…>`                                           | later subagents                                          | `{window_id?, block_ids}`                                                                                                                                        |
| `rex window rename -s <session> <window_id> <title>`                                                                                  | after `rex run`                                          | —                                                                                                                                                                |
| `rex session inspect <session> --json`                                                                                                | before reuse, tidy                                       | `{windows:[...]}`                                                                                                                                                |
| `rex session rename <session> "Subagents · <title>"`                                                                                  | chat retitled                                            | —                                                                                                                                                                |
| `rex session kill <session>`                                                                                                          | no subagent left and no windows                          | —                                                                                                                                                                |
| `rex block inspect -s <block> <block> [--json]`                                                                                       | pane exists?, its session/window                         | `{session_id, block:{window_id}}`; exit code 3 with "not found" in stderr = gone                                                                                 |
| `rex block call -s <block> -b <block> program_status`                                                                                 | reconcile every 5 s                                      | `{records:[{state, msg?, app?, effective_app?, updated_at?}]}`                                                                                                   |
| `rex block call -s <block> -b <block> set_theme '<{"background","foreground","palette":["N=#hex"],"scheme"}>'`                        | new panes, theme change                                  | —                                                                                                                                                                |
| `rex send-key -s <block> -b <block> escape`                                                                                           | cancel a subagent                                        | —                                                                                                                                                                |
| `rex focus -s <block> <block>`; `rex do session.select session_id=<s> window_id=<w>`                                                  | focus a pane                                             | —                                                                                                                                                                |
| `rex events --all --json`                                                                                                             | while subagents exist; restarted 2 s after exit          | lines `{payload:{event:{type:"block_event", payload:{block_id, name:"program_status_changed", payload:{record}}} \| {type:"block_closed", payload:{block_id}}}}` |

The Lua plugin calls `rex.block.call(TERMINAL, "process"|"pwd", {block_id})`,
`rex.session.new_window{…}`, `rex.session.new_split{anchor_id, direction, side:"after", focus,
layout}`, `rex.action{…}`, `rex.set("resume.trust.claudesaurus", {command})`,
`rex.match.under(dir)`. The `init.lua` block is:

```lua
-- >>> claudesaurus >>>
-- Added by Claudesaurus, which keeps it up to date; `claudesaurus --remove-rex-actions` removes it.
dofile("<plugin path>").setup({ command = { "<launcher>", ... } })
-- <<< claudesaurus <<<
```

### 10.2 `git` (always `git -C <dir> …` for worktrees)

`rev-parse --show-toplevel`, `rev-parse HEAD`, `worktree list --porcelain`, `worktree add [-b
<branch> | --detach] <path> <head>`, `worktree add -f <path> <branch>`, `worktree remove <path>`,
`checkout -q [--no-track -b <branch> | --detach] <head>`, `checkout -q <branch>`, `branch
--no-track <branch> <head>`, `branch -D <branch>`, `branch --show-current`, `merge-base
--is-ancestor <branch> <head>`, `for-each-ref --count=1 --contains HEAD`, `status --porcelain
-unormal`. PR checkout also runs `git rev-parse --show-toplevel`, `git branch --show-current`,
`git rev-parse HEAD` in the target folder.

### 10.3 `gh`

Viewer start: `gh pr view --json url --jq .url`, `gh repo view --json nameWithOwner`.
Checkout: `gh repo view --json nameWithOwner --jq .nameWithOwner`, `gh pr checkout <n> -R <repo>`,
`gh pr view <n> -R <repo> --json headRefOid --jq .headRefOid`. Data (`src/main/pr/github.ts`):

| Method                                                                               | gh                                                                                                                                                                                                                                                                                                                                       |
| ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| detail                                                                               | `api graphql --input -` with `DETAIL_QUERY`, then `BASE_COMPARISON_QUERY`                                                                                                                                                                                                                                                                |
| activity                                                                             | `pr view <n> --repo <r> --json comments,reviews` + `ACTIVITY_QUERY` pages (≤ 10)                                                                                                                                                                                                                                                         |
| diff                                                                                 | `pr diff <n> --repo <r> --color never` (8 MB); fallback/paging `api repos/<o>/<n>/pulls/<n>/files?per_page=100&page=<p>`; a commit: `api repos/<o>/<n>/commits/<sha>?per_page=100&page=<p> --jq '.files // []'`                                                                                                                          |
| diffFileContents                                                                     | `api repos/<o>/<n>/pulls/<n> --jq '{base: .base.sha, head: .head.sha}'`, `api repos/<o>/<n>/compare/<base>...<head>?per_page=1 --jq '{base: .merge_base_commit.sha}'` (or `commits/<sha> --jq '{base: .parents[0].sha, head: .sha}'`), `api -H 'Accept: application/vnd.github.raw+json' repos/<o>/<n>/contents/<path>?ref=<rev>` (1 MB) |
| runAction                                                                            | `pr merge <n> --repo <r> --merge\|--squash\|--rebase`, `pr merge … --auto --<method>`, `pr merge … --disable-auto`, `pr update-branch [--rebase]`, `pr ready`, `pr ready --undo`, `pr close`, `pr reopen`                                                                                                                                |
| comment                                                                              | `pr comment <n> --repo <r> --body-file -`                                                                                                                                                                                                                                                                                                |
| update, updateComment, submitReview, replyToThread, setThreadResolution, setReaction | `api graphql --input -` with `UPDATE_PULL_REQUEST`, `UPDATE_ISSUE_COMMENT`/`UPDATE_REVIEW_COMMENT`, `ADD_REVIEW`, `REPLY_TO_THREAD`, `RESOLVE_THREAD`/`UNRESOLVE_THREAD`, `ADD_REACTION`/`REMOVE_REACTION` (after `PULL_REQUEST_ID_QUERY` / `SUBJECT_SCOPE_QUERY`)                                                                       |
| reviewerCandidates                                                                   | `REVIEWER_CANDIDATES_QUERY`                                                                                                                                                                                                                                                                                                              |
| requestReviewers                                                                     | `api --method POST\|DELETE repos/<o>/<n>/pulls/<n>/requested_reviewers --input -`                                                                                                                                                                                                                                                        |

The GraphQL documents are `src/main/pr/queries.ts` verbatim; response shapes
`src/main/pr/schemas.ts`; mapping `src/main/pr/mapping.ts`. Inputs are validated before use:
repository `^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?/[A-Za-z0-9._-]+$`, positive safe integer
numbers, commit `^[0-9a-f]{7,64}$`, cursor `^[1-9][0-9]{0,6}$`, file paths without empty, `.` or
`..` segments (each segment URI-encoded).

### 10.4 Others

| Command                                                                                    | When                      |
| ------------------------------------------------------------------------------------------ | ------------------------- |
| `npx --yes pnpm@9.15.4 install --prod --frozen-lockfile --config.side-effects-cache=false` | runtime setup and updates |
| `tar -xzf <archive> --strip-components=1 -C <staging>`                                     | update install            |
| `unzip -q -o <archive> -d <dest>`, `tar -xzf/-xjf <archive> -C <dest>`                     | agent binaries            |
| `plutil -convert xml1 -o - <plist>`                                                        | Rex theme (macOS)         |
| `npx --yes <pkg>`, `uvx <pkg>`                                                             | registry agents           |
| `node <pixel>/dist/bin.js <entry> -- <args>`                                               | launcher                  |

`treehouse` is not run by the app; it is the developers' worktree pool. Claudesaurus only leaves
its slots alone (M27). `codesign` is run only by the dev script `scripts/lib/app.mjs`.

## 11. Network

| URL                                                                     | Use                                                                                                           |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json`  | agent registry (8 s timeout)                                                                                  |
| registry `distribution.binary[<target>].archive`                        | agent binaries (SHA-256 checked when given)                                                                   |
| `https://api.github.com/repos/backyardbit/claudesaurus/releases/latest` | updates; headers `Accept: application/vnd.github+json`, `User-Agent: claudesaurus/<version>`, `If-None-Match` |
| the release's `claudesaurus-<version>.tar.gz` `browser_download_url`    | update archive (`digest: "sha256:…"` checked)                                                                 |
| npm / PyPI via npx / uvx, GitHub via gh                                 | as above                                                                                                      |
