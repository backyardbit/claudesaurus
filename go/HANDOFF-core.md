# Handoff: Go port of the core packages (protocol, acp, agent)

## Status

**I wrote no Go code.** I spent the session reading the TypeScript sources, their tests and the ACP SDKs, and settling the design below. I stopped before creating any `.go` files. This note is the only change on the branch.

- Branch: `claudesaurus/go-port-core-agent-session-anek`, fast-forwarded to `go-rewrite` at `cac7ab1`. Its only commit of its own is the one that adds this file.
- On the new machine:
  - Check out this branch, or start from `go-rewrite`.
  - Run `pnpm install --frozen-lockfile`. It installs `node_modules/@agentclientprotocol/claude-agent-acp` 0.110.0 and `@agentclientprotocol/sdk` 2.9.1, which are the reference and the smoke test's agent.
  - Never commit a changed `pnpm-lock.yaml`.
- Nothing is left running.

## Source files in scope and what I learned from each

Everything below has been read in full. Nothing has been ported yet.

| TS file | Go destination | Notes |
|---|---|---|
| `src/shared/protocol.ts` | `internal/protocol` | `UiMessage` (21 variants) and `MainMessage` (28 variants), with `type` as the discriminator. Plus `Ask`/`Question` (`kind`: `form` or `link`), `QuestionAnswer`, `AuthRequest`, `SessionInfo`, `SubagentInfo`, `BackgroundCommand`, and the others. |
| `src/shared/meta.ts` | `internal/protocol` | Forgiving zod parsers: `ToolInputSchema` (`command` falls back to `CommandLine`, then `command_line`), `ToolOutputSchema`, `TerminalMetaSchema`, `ClaudeCodeMetaSchema`. A malformed field becomes absent, and is never an error. |
| `src/shared/subagents.ts` | `internal/protocol` | `UPDATE_TAG`, `PARENT_TAG`, `BACKGROUND_TAG`, `parentMessage`, `isLive`. |
| `src/shared/prFrame.ts` `TerminalThemeSchema` | `agent/theme.go` as `TerminalTheme` | `pr.ts`/`prFrame.ts` belong to the launcher/pr owner. Define only the theme type locally. |
| `src/main/agent.ts` | `agent/agent.go` | The session itself. See "Agent semantics" below. |
| `launch.ts` | `agent/launch.go` | `prepareLaunch`, `agentChoices`, `openRexPane`, `rexPaneArgs`. It depends on `install.ts` (`installBinary`, `commandPath`), which the launcher owns, so put it behind an interface. |
| `registry.ts` | `agent/registry.go` | Fetches `https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json` with an 8 s timeout and caches it in `cacheHome()/registry.json`. Ids and versions must match `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`. Duplicate ids are dropped. |
| `modes.ts`, `capabilities.ts` | `agent/modes.go`, `agent/capabilities.go` | Pure functions. |
| `settings.ts` | `agent/settings.go` | See "On-disk formats". |
| `sessionStore.ts` | `agent/sessionstore.go` | See "On-disk formats". |
| `resume.ts` | `agent/resume.go` | OSC 7577: the mac is the sha256 of `body:token`, and the whole sequence must be ≤ 2048 bytes. |
| `replay.ts` | `agent/replay.go` | Reads a `messages.jsonl` file and replays it. Every 30 ms it streams 240 words of the paragraph; prompt `"wait"` streams nothing. |
| `status.ts` | `agent/status.go` | OSC 7501 status reports and OSC 777 notifications. |
| `background.ts` | `agent/background.go` | Background command tracking and self-started turns. Needs an injectable clock and timers. |
| `agentQuestions.ts` | `agent/questions.go` | Grok and Cursor question forms and their replies. |
| `autoClose.ts` | `agent/autoclose.go` | Needs an injectable clock and timers. |
| `systemPrompt.ts` | `agent/systemprompt.go` | Two constants. The text must be byte-identical; the TS escapes its backticks. |
| `theme.ts` | `agent/theme.go` | Reads the plist through `plutil` (macOS only). |
| `util.ts` | `agent/util.go` | `errorMessage`, `statePath`, `cacheHome`, `writeAtomic`, `clip`, `besideNode`, `writeToTerminal`. |
| `debug.ts` | `agent/debug.go` | Port only `record` (appends to `messages.jsonl`) and `note` (`notes.jsonl`). Page capture and profiling belong to the renderer, behind an interface. |

## Decisions

### 1. ACP SDK: write our own client in `internal/acp`

The only maintained Go SDK is `github.com/coder/acp-go-sdk` (latest v0.20.0). `github.com/agentclientprotocol/go-sdk` doesn't exist. The coder SDK doesn't fit, for three reasons:

- **Extension methods:** it only routes methods that start with `_`. The TS code handles `cursor/ask_question` and `auth/status_update`, and catches every other notification with a `"*"` handler (Grok's `_x.ai/*` task notifications).
- **Unknown variants:** it decodes `SessionUpdate` into typed unions, so variants it doesn't know about are lost. We relay updates to the page unchanged.
- **No catch-all handler.**

The client to write is small: JSON-RPC 2.0 over the child's stdin and stdout, one message per line.

- `Request(ctx, method, params) (json.RawMessage, error)`.
  - Errors come back as `*RPCError{Code int, Message string, Data json.RawMessage}`.
  - `Error()` returns exactly `Message`, to match the TS `RequestError.message` that `ErrorMessageSchema` reads.
- `Notify(method, params) error`.
- Handlers:
  - one request handler per method, plus a `"*"` fallback that also receives the method name;
  - the same for notifications;
  - a request handler returns `(any, error)`, and an `*RPCError` is sent as is;
  - any other error becomes `-32603 "Internal error"`.
- Unknown request method: reply `-32601` with the message `"Method not found": <method>` and data `{method}`, the TS SDK's exact text.
- Cancellation:
  - an incoming `$/cancel_request {requestId}` cancels that handler's context;
  - closing the connection cancels all of them;
  - a cancelled handler replies `-32800 "Request cancelled"`.
- Ordering: the TS dispatches one message per event-loop task. So that a `session/update` is emitted before the `session/prompt` response that follows it:
  - run notification handlers synchronously on the reader goroutine, before delivering the next response;
  - run each incoming request handler in its own goroutine, because they block waiting for the user.
- Writes are serialized through a mutex.
- Ids: outgoing ids are numbers counting up from 0, as in the TS SDK. Incoming ids may be strings, numbers or null, and the reply echoes the raw id.
- Batches (JSON arrays): reply `-32600 "Invalid request: JSON-RPC batches are not supported"` with `id: null`.
- When the child's stdout reaches EOF, close the connection and fail every pending request.
- Typed helpers, with request and response structs:
  - `initialize`, `authenticate`
  - `session/new`, `session/load`, `session/list` (with `cwd` and `cursor`, paged by `nextCursor`)
  - `session/prompt`, `session/cancel` (a notification)
  - `session/set_config_option`: params `{sessionId, configId, value}`, or `{sessionId, configId, type:"boolean", value}` for a boolean
  - `_session/steering`
- The TS uses no set_mode, set_model, fs or terminal client methods. It advertises `fs:{readTextFile:false, writeTextFile:false}` and `terminal:false`.

### 2. Pass ACP objects through raw

These types keep the raw JSON they came in as, plus a typed view of the fields the Go code reads:

- `SessionUpdate`: `sessionUpdate`, `toolCallId`, `title`, `kind`, `status`, `content` (the text of `{type:"content", content:{type:"text", text}}` entries), `rawInput`, `rawOutput`, `_meta`, `cost.amount`, `used`, `size`, and `content.text` for chunks.
- `ToolCallUpdate`: `toolCallId`, `title`, `_meta`.
- `PermissionOption`: `optionId`, `name`, `kind`.
- `SessionConfigOption`:
  - common fields: `id`, `name`, `description?`, `category?`, `type` (`select` or `boolean`), `currentValue`, `_meta?`;
  - `options` is a list of choices `{value, name, description?, _meta?}` or groups `{group, name, options[], _meta?}`;
  - a group is recognised by its `options` key.
- The elicitation `requestedSchema` (`QuestionForm`).

`MarshalJSON` returns the raw bytes when they're present. Otherwise it marshals the view in ACP schema field order, for objects that tests or our own code build.

**Known difference from the TS:** the TS SDK runs incoming params through zod. Zod drops unknown keys from known variants, reorders fields to schema order, and turns malformed optional fields into defaults. Go would keep the agent's bytes as they are. The page ignores unknown fields, so this is harmless, but list it in the final report.

On malformed input: when a known `session/update` variant fails validation, the TS drops the notification and logs it. In Go, at least drop updates whose `sessionUpdate` is not a string.

### 3. How `protocol` encodes messages

- **Variants:** `UiMessage` and `MainMessage` are Go interfaces with one struct per variant, named `Ui<Type>` (`UiPrompt`, `UiSetConfig`, …) and `Main<Type>` (`MainConnecting`, `MainSession`, `MainUpdate`, `MainTurnEnded`, …).
- **Field order:** each variant's `MarshalJSON` puts `"type"` first, followed by fields in the TS object-literal order; a helper splices `"type":"x",` after the `{`. Decode with `DecodeUiMessage([]byte)` and `DecodeMainMessage([]byte)`, which read `type` and switch on it.
- **Nullable and optional fields:**
  - `T | null` fields are pointers with no `omitempty`, so they encode as `null`;
  - the few `?` fields use `omitempty`.
- **`UiSetConfig.value`** is `string | boolean`, so use a small union type.
- **`Question` order:** the JSON is `{requestId, kind, toolCallId, message, form}` for a form, or `{requestId, kind:"link", toolCallId, message, url, elicitationId}` for a link. That is `{ requestId, ...asked }`, where `asked` lists `kind` first. Give it a custom `MarshalJSON` that switches on `kind`.
- **`QuestionAnswer`:** `{action:"accept", content?}`, `{action:"decline"}` or `{action:"cancel"}`. Keep `content` as `json.RawMessage` so its key order survives the relay, with a helper to read a key as a string or a `[]string`.
- **Built forms:** the question forms that `grokAsk` and `cursorAsk` build must keep property order (`question_0`, `question_0_custom`, …, `question_10`). The UI renders properties in that order, so use structs or a small ordered-object type, never Go maps.
  - Each pick entry is ordered `{title, description, type, oneOf}` or `{title, description, type, items:{anyOf}}`.
  - Each choice is `{const, title, description, _meta}`.
  - The "Other" box is `{type, title, description}`.
- **`StopReason`** is a string type; the agent also uses `"error"`.

### 4. Owned elsewhere, behind interfaces in `agent`

- `Installer` with `InstallBinary(home, agent{ID, Name, Version}, target, report) (folder string, err error)` and `CommandPath(folder, cmd) (string, error)`, for `install.ts`.
- `OpenTerminal(cmd LaunchCommand, label string) (finished <-chan bool, ok bool)`. `ok=false` stands for the TS `null` ("no Rex"). `openRexPane` itself is in `launch.ts`, so port it: it runs `rex split … --wait`.
- `OpenInBrowser(url string)`.
- The page: `Emit func(protocol.MainMessage)`.
- `McpServers []McpServerStdio{Name, Command, Args, Env []EnvVariable{Name, Value}}`.
- `LaunchCommand{Command string; Args []string; Env}`. **The env order matters:** `terminalLogin` and `shellCommand` keep insertion order, and a later key overwrites in place. Use an ordered slice of pairs with a "set" that replaces an existing key where it stands, not a Go map.

### 5. Concurrency in the agent

- **One mutex for state:** a single mutex guards all session state. Messages are emitted while holding it, so they keep their order.
- **No re-entry from `Emit`:** document that `Emit` must not call back into the agent synchronously. Tests should answer questions from a goroutine, as the TS test does with `queueMicrotask`.
- **Blocking RPCs** run without the lock.
- **Disposal:** a `disposed` flag suppresses every emit after `Dispose`.
- **Turns run one at a time, in call order.** `Prompt` reserves its slot at call time, under the lock:
  - it takes the previous turn as `prev`, makes a new `done` channel, and stores `done` as the latest turn;
  - it builds the prompt blocks at that moment, which consumes `contextPending` exactly as the TS does;
  - it then waits on `prev` and checks `id == sessionId`, otherwise it emits the `NOT_SENT` error;
  - it emits `turnStarted`, makes the request, and emits `turnEnded`, with stop reason `"error"` and an error message if the request fails;
  - it closes `done`.
- **Who waits:** `Prompt` blocks until its turn ends. `finishSession` starts it with `go`, as the TS does with `void prompt(...)`.

### 6. Test conventions

- Name each Go test after the TS test it mirrors, for example `TestReadsTheAgentsOfAnIndexAndLeavesOutEntriesItCannotRead`, or use a table with the TS title as the subtest name.
- **The invariant tests' LCG** reproduces exactly with float64 math:
  `state = math.Mod(state*1103515245+12345, 2147483648)`, then `pick(below) = floor(state/2147483648*below)`.
  JS numbers are float64 and `%` is fmod, so the sequences match the JS exactly.
- Fake timers (vitest `useFakeTimers` in `autoClose` and `background`):
  - give those types a `Clock` interface with `Now()` and `AfterFunc(d, f) Timer`;
  - write a manual fake clock for the tests with `Advance(d)` and `RunAll()`;
  - `background.ts` also uses `Date.now()` for timestamps, so route those through the same clock.
- `status` takes `now func() int64`; `resume` takes `now`.

## Agent semantics to keep (from `agent.ts`)

### Constants

- `STDERR_TAIL_BYTES = 4000`
- `CONTEXT_URI = "claudesaurus://display-guide"`
- `MAX_SESSION_PAGES = 20`
- `NOT_SENT = "A message waiting for the last turn was not sent, since the chat changed."`
- `STEER_METHOD = "_session/steering"`; steer params are `{sessionId, prompt, _meta:{steering:{idleBehavior:"promptRequired"}}}`. If the outcome is `"promptRequired"`, send a normal prompt.

### Initialize

- Request params:
  - `protocolVersion: 1`
  - `clientInfo: {name:"claudesaurus", title:"Claudesaurus", version:"0.1.0"}`
  - `clientCapabilities: {fs:{readTextFile:false, writeTextFile:false}, terminal:false, auth:{terminal:true}, elicitation:{form:{}, url:{}}, session:{notices:{}, compaction:{}, promptSuggestions:{}}, _meta:{terminal_output:true}}`
- From the response:
  - `agentVersion = agentInfo.version ?? ""`
  - `features = agentFeatures(...)`
  - `authMethods`

### Opening a session

- **Session `_meta`:** `{claudeCode:{options:{allowedTools:[ "mcp__claudesaurus__" + each of celebrate, spawn_subagent, list_subagents, cancel_subagent, message_subagent, wait_for_background, ask_parent ]}}}`, in that Set order.
- **System prompt:** sent as `systemPrompt: {mode:"append", content:[{type:"text", text}]}`, only when `features.systemPrompt` is set.
- **Prepending the guide:** otherwise the first prompt block carries the guide:
  - as `{type:"resource", resource:{uri, mimeType:"text/markdown", text}}` when `embeddedContext` is set;
  - otherwise as text `guide + "\n\n---\n\n"`.
- **`announce`** sets `contextPending = !features.systemPrompt`.
- **Load path:** announce first with empty options and `loadingHistory=true`, then `session/load`, then `historyLoaded`, then `configOptions`, then `finishSession`.
- **New path:** `session/new`, then announce, then `finishSession`.
- **`finishSession`:**
  - applies `pickStartupConfig`;
  - when `defaultMode == "auto"` and no `mode` was requested, applies `autoMode`;
  - then `modeWithin(ceiling)`;
  - reports skipped names as ``${name} has no setting for --a, --b.``;
  - finally sends `firstPrompt`, emitting `userMessage` first.
- **`setConfig`** emits `configOptions` with the response. On failure it reports ``Could not change ${configId}: ${msg}`` and returns null.

### Resume and auth

- **Resume:**
  - when `!features.resume`, report ``${name} cannot reopen past sessions, so this is a new one.``;
  - `latest` means the first of `pastSessions`, which are sorted by `updatedAt` descending as strings.
- **Auth:** error code `-32000` with at least one auth method shows the auth panel. On a retry the status reads ``Still not signed in: …``.
  - `kind` is `"terminal"` when the method has `type:"terminal"`.
  - **Terminal sign-in:**
    - the command is `terminalLogin(launch, method)`;
    - if `openTerminal` returns null, show ``Run this in a terminal to sign in, then choose Try again.`` with `shellCommand(login)`;
    - otherwise show ``Sign in in the pane that opened below this one. This carries on when it closes.`` and retry when the pane closes. If it closed without signing in, show ``The sign-in pane closed without signing in.``.
  - **Agent sign-in:** show ``Signing in with ${name}. Finish in the browser window that opens.``, then `authenticate`, then `openFirst`. On failure show ``Could not sign in: …``.

### Requests from the agent

- **Permission:** `isAutoAllowed`, then pick the `allow_once` option at once. Otherwise:
  - emit `permissionRequest` with a random UUID;
  - when the context is cancelled, answer `{outcome:{outcome:"cancelled"}}` and emit `permissionClosed`.
- **Elicitation:**
  - a form (`mode:"form"` with `requestedSchema`) is asked as is;
  - a URL (`mode:"url"` with `url` and `elicitationId`) is asked only for http or https;
  - anything else gets `{action:"cancel"}` at once;
  - `toolCallId` is the param's value when it is truthy, otherwise null;
  - session ids are **not** filtered: the fixture sends `sessionId:"thread-of-a-subagent"` and expects it to be asked.
- **Accepted link:** `openInBrowser(url)`, remember `elicitationId` → `requestId`, and resolve with the answer but **without** emitting `questionClosed`. `elicitation/complete` with that id emits `questionClosed` later.
- **`answerQuestion` for an unknown request id:** if a remembered link matches, emit `questionClosed` for it.
- **Questions:**
  - `_x.ai/ask_user_question` is answered with `grokReply(grokAsk(...))`;
  - `cursor/ask_question` is answered with `cursorReply(cursorAsk(...))`.

### Notifications from the agent

- **`session/update`:** emitted only when `params.sessionId == sessionId`.
- **The `"*"` notification handler:**
  - `grokMessage(GrokNotificationSchema)`: the method has a leading `_` stripped and must be one of `x.ai/task_backgrounded`, `x.ai/task_completed` or `x.ai/session_notification`;
  - for `auth/status_update`, emit `account` for the active account, or the first one, with the label falling back to the agent's name.

### Child process and lifecycle

- Run it with `cwd`, its env being `options.env` plus `launch.env`.
- Keep the last 4000 characters of stderr.
- On exit:
  - cancel every pending prompt;
  - report a fatal error: ``${name} exited (code N|signal S).`` followed by the last 6 stderr lines, when there are any;
  - if spawning fails: ``Could not start ${name}: ${err}``, fatal.
- **`start`:**
  - emit `connecting` (detail null);
  - `prepare(report)`, where each report emits `connecting` with that detail;
  - emit `connecting` with ``Starting ${name}…``;
  - on failure: ``Could not start a ${name} session: …``, fatal.
- **`cancelPendingPrompts`:**
  - resolves every pending permission as cancelled and emits `permissionClosed` for each;
  - resolves every pending question with `{action:"cancel"}` and emits `questionClosed` for each;
  - emits `questionClosed` for every opened link.

  It runs on cancel, new session, resume, dispose, and child exit.
- **Error messages for the other calls:**
  - ``Could not start a new session: …``
  - ``Could not list sessions: …``, which also emits `sessions []`
  - ``Could not open session ${id}: …``

### Helpers

- **`isAutoAllowed`:** the tool name comes from the first of these that matches:
  - `_meta.claudeCode.toolName` with the `mcp__claudesaurus__` prefix (a toolName without the prefix means not allowed);
  - `_meta.mcp{server:"claudesaurus", tool}`;
  - `title` matching `^(?:mcp\.)?claudesaurus(?:: |_|\.)(\w+)$`.
- **`shellCommand`:**
  - A word is left bare when it matches `^[\w@%+=:,./-]+$`. Otherwise it is wrapped in `'…'`, with each `'` written as `'\''`.
  - A program name containing `=` is always quoted.
  - When every env name is an identifier, the command is `K=V … words`. Otherwise it is `env 'K=V' … words`.

## On-disk formats (must match the TS)

- **`settings.json`** lives at `$XDG_CONFIG_HOME` (default `~/.config`) + `/claudesaurus/settings.json`.
  - Format: `JSON.stringify(s, null, 2) + "\n"`, keys in the order `drawing`, `agent`, `mode`.
  - Each field falls back on its own: `drawing` to `tiles`, `agent` to `claude`, `mode` to `default`.
  - If the file is unreadable, or not an object, the defaults are used.
- **`sessions.json`** lives at `$XDG_STATE_HOME` (default `~/.local/state`, and an empty value also means the default) + `/claudesaurus/sessions.json`.
  - Format: compact JSON, `{id: {agent?, title?, used?, size?, updatedAt}}`, where `updatedAt` is in ms.
  - `update` merges the stored entry with the change and sets `updatedAt = now`.
  - Saving happens 1 s after the first update, through a single timer. It re-reads the file, overlays its own entries, keeps the 500 newest by `updatedAt`, and writes atomically.
  - `flush` saves at once.
  - A malformed file reads as `{}`.
- **Resume state:** `$XDG_STATE_HOME/claudesaurus/resume/<uuid>.json`.
  - Content: `JSON.stringify(state) + "\n"`, file mode 0600, directory mode 0700 (chmod enforced).
  - JSON key order: `version`, `kind`, `agentId`, `sessionId`, `model`, `effort`, `mode`, with the last three omitted when unset. For a PR it is `version`, `kind`, `target`.
  - `.json` files in that directory older than 30 days are deleted on the first update.
- **`theme.json`:** `$XDG_STATE_HOME/claudesaurus/theme.json`, containing `{last, dark, light}` + `"\n"`, and written only when it changes.
- **Registry cache:** `$XDG_CACHE_HOME` (default `~/.cache`) + `/claudesaurus/registry.json`, the raw fetched text.
- **`writeAtomic`:**
  - creates the directory, with mode 0700 when a file mode is given, and chmods it;
  - writes `<file>.<pid>.tmp`, then renames it over the file.
- **Debug capture:** `messages.jsonl` holds one `MainMessage` per line. Replay reads that file and, in it:
  - `session` gets the default `agent` `{id:"claude-acp", name:"Claude"}` and all-true `features` when they are missing;
  - `turnEnded` gets the current `sessionId` when it is missing.

## TS tests to port (about 95 cases, none ported yet)

| File | Cases | Owner / notes |
|---|---|---|
| `src/shared/meta.test.ts` | 4 | protocol |
| `agentQuestions.test.ts` | 6 + 1 integration | The integration test runs `test/fixtures/questionAgent.mjs` with `node`. It expects 4 questions, in this order: `[null,"Which color?"]`, `["g",…]`, `["c",…]`, `[null,"Sign in to Linear"]`. The `javascript:` URL is cancelled without being asked. It expects 4 `questionClosed`, the last one coming from `elicitation/complete`. The replies come back as the JSON text of an `agent_message_chunk`. |
| `autoClose.test.ts` | 6 | fake clock |
| `background.test.ts` | 11 | fake clock |
| `capabilities.test.ts` | 7 | |
| `modes.test.ts` | 5 | |
| `registry.test.ts` | 11 | |
| `settings.test.ts` | 2 | |
| `sessionStore.test.ts` | 3 | |
| `resume.test.ts` | 7 of 8 | Skip `resolveResumeFileArgs`, which tests `bin/runtime.mjs` (launcher). Use the OSC 7577 spec vectors there exactly. |
| `status.test.ts` | 13 | |
| `theme.test.ts` | 7 | |
| `terminalAuth.test.ts` | 3 | `terminalLogin`, `shellCommand`, `rexPaneArgs` |
| `invariants.test.ts` | 10 of 12 | Status ×2, Shell ×4 (run `/bin/sh`, fine on Linux), Registry ×3, Resume ×1. The 2 Version cases test `updater` (launcher). |

## Exact next steps

1. **`go/internal/protocol`:**
   - write the types, codecs and meta parsers above;
   - write round-trip tests built from real message shapes (`test/fixtures/hello.jsonl` has recorded messages);
   - port `meta.test.ts`;
   - commit.
2. **`go/internal/acp`:**
   - write the client from decision 1;
   - test it over `io.Pipe` pairs: ordering of notifications before responses, `-32601`, `$/cancel_request`, EOF failing pending requests, string and numeric ids;
   - commit.
3. **`go/internal/agent`.** Port in this order, each file with its tests, committing as you go:
   1. the pure pieces: `util`, `settings`, `sessionstore`, `registry`, `capabilities`, `modes`, `systemprompt`, `status`, `resume`, `theme`;
   2. `autoclose` and `background`, with the clock;
   3. `questions`, `replay`, `debug`;
   4. `launch`;
   5. `agent.go` (`NewAgent`, `IsAutoAllowed`, `TerminalLogin`, `ShellCommand`, client capabilities);
   6. `terminalAuth` and the invariants;
   7. the `questionAgent` integration test.
4. **`go/cmd/acp-smoke`:**
   - start `node <repo>/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js` (find the repo root from the working directory or a flag) through `agent.NewAgent`, with an empty system-prompt append or the real one;
   - open a session in a `os.MkdirTemp` directory and send "Reply with the word pong";
   - print each `MainMessage` as one JSON line, and exit on `turnEnded`;
   - run it **once** only. It uses the user's Claude Code login.
5. Run `cd go && go vet ./... && go test ./...` until it passes, then commit.
6. Final reply: the branch, what was ported file by file, the TS test count with the cases not yet ported, the acp-smoke output, and the differences from the TypeScript. Include decision 2's raw passthrough, versus the zod normalisation the TS does.
