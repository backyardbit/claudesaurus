# Handoff: orchestration packages of the Go port

Owner of `internal/mcp`, `internal/subagents`, `internal/worktree`, `internal/rex`,
`internal/chatsocket`, and `cmd/mcp-smoke` (see `go/README.md`).

## State

- Branch `claudesaurus/go-port-mcp-subagents-la47`, fast-forwarded to `go-rewrite` (`cac7ab1`).
  This note is its only commit on top. Not pushed.
- **No Go code is written yet.** All the TypeScript to port has been read; the findings and
  decisions below are the work so far.
- Nothing was left running. `pnpm install --frozen-lockfile` was run once in the old worktree;
  run it again on the new machine if you need the TypeScript tests or server.

## Where everything lives in the TypeScript

- `src/main/mcpServer.ts`: the whole MCP server (tool definitions, argument checks, JSON-RPC
  loop). There is no `claudesaurusTools.ts`: `src/main/claudesaurusTools.test.ts` tests
  `isAutoAllowed`, which is in `src/main/agent.ts` (around lines 600-630): the `AUTO_ALLOWED`
  set (`celebrate`, `spawn_subagent`, `list_subagents`, `cancel_subagent`, `message_subagent`,
  `wait_for_background`, `ask_parent`), the prefix `mcp__claudesaurus__` read from
  `_meta.claudeCode.toolName`, else `_meta.mcp.{server,tool}` (server must be `claudesaurus`),
  else the title pattern `^(?:mcp\.)?claudesaurus(?:: |_|\.)(\w+)$`.
- How the MCP server is handed to the agent: `src/main/main.ts:488`. A stdio MCP server
  `{ name: "claudesaurus", command: <node>, args: [dist/mcp.cjs], env: [
  CLAUDESAURUS_CHAT_SOCKET=<this chat's socket path>, CLAUDESAURUS_SUBAGENT="1" if started with
  --parent-block else "0" ] }`. `ask_parent` is listed only when `CLAUDESAURUS_SUBAGENT=1`
  (read once at startup).
- Chat socket dispatch: `src/main/main.ts:112-150`. `celebrate` -> emit to page;
  `spawnSubagent` -> `subagents.spawn`; `listSubagents` -> `describe`; `waitForBackground` ->
  `background.waitFor` (core); `cancelSubagent` -> `cancel`; `askParent` -> sends
  `{type:"subagentQuestion", from: REX_BLOCK, question}` to the parent's socket found with
  `socketOf(--parent-block)` (errors: "You were not started as a subagent.", "The agent that
  started you is not running any more."; answer fallback "Your question went to the agent that
  started you."); `subagentQuestion` -> `receiveQuestion`; `messageSubagent` -> `message`;
  `parentMessage` -> queue `parentMessage(text)` and answer "Delivered."; `draft` -> page.
  `publishSocket(REX_BLOCK, path)` at start, `unpublishSocket` at quit.
- `src/main/chatSocket.ts` (+ test, 2 cases).
- `src/main/subagents.ts` (+ test, 20 cases): the subagent manager AND the worktree pool
  (lines 229-412: `locked`, `occupants`, `occupy`, `release`, `isFree`, `dropMerged`, `discard`,
  `repository`, `worktreePool`, `claimWorktree`, `takeWorktree`, `reclaimWorktree`, `paneFile`).
- Freeing a worktree on a failed checkout: `src/main/prIpc.ts:46-61` (`checkOutPullRequest`):
  claim with `claimWorktree(root, "pr-<n>-<4 base36>", null, blockExists)`, run `gh pr checkout`;
  if stderr matches `already (?:used by worktree|checked out) at '([^']+)'` and that holder is in
  the pool folder, `release(where)` and retry in the holder; if the checkout still failed and
  `git branch --show-current` is empty, `release(where)` (if not root) and throw the stderr.
- `src/shared/subagents.ts`: `UPDATE_TAG = "<subagent-update>"`, `PARENT_TAG`,
  `parentMessage(text) = "<parent-message>\n" + text + "\n</parent-message>"`, live statuses
  `starting, working, blocked, asking`.
- Every `rex` CLI call the main process makes:
  - `src/main/rexPanes.ts`: `split -b <REX_BLOCK> --cwd <cwd> --label <label> [--env
    CLAUDESAURUS_THEME=<json>] --json -- <CLAUDESAURUS_COMMAND...> <args>` (reads `block_ids[0]`);
    `block call -s <b> -b <b> set_theme <json>`; `open <url>`; `focus -s <b> <b>` then
    `block inspect -s <b> <b> --json` (`session_id`, `block.window_id`) then
    `do session.select session_id=<s> window_id=<w>`; `openChatPane` writes the draft to
    `tmp/claudesaurus-draft-XXXX/draft.md` and passes `--draft-file`; `takeDraftFile` reads and
    removes it; `claudesaurusCommand()` parses `CLAUDESAURUS_COMMAND` as a JSON string array,
    error "Claudesaurus does not know how to start itself here."
  - `src/main/subagents.ts`: `events --all --json` (long-running, restarted 2 s after exit);
    `block call -s <p> -b <p> program_status` (`{records:[...]}`); `block inspect -s <id> <id>`
    (blockExists); `block inspect -s <b> <b> --json` (`session_id`); `session inspect <s> --json`
    (`windows` length); `run -s <session> --focus=false --json --label <title> --cwd <cwd>
    [--env ...] -- <args>` (`window_id?`, `block_ids`); `window rename -s <s> <window> <title>`;
    `session new <label> --window <title> --cwd <cwd> [--env ...] --json -- <args>`
    (`session_id`, `initial_windows[0].block_ids[0]`); `session kill <s>`;
    `session rename <s> <label>`; `send-key -s <p> -b <p> escape`.
  - `src/main/launch.ts` (`rexPaneArgs`, used by `openRexPane`): `split -b <block>
    --split=below --ratio=40 --label=<label> --cwd=<cwd> --wait -- env K=V... <command> <args>`,
    resolves true on exit code 0.
  - `bin/rex-actions.mjs`: `rex --autostart=false config reload` belongs to the launcher.

## Decisions

1. **No Go MCP SDK.** The TS server is a hand-rolled, line-based JSON-RPC loop, and byte-identical
   output needs things the SDK doesn't do. Port it by hand:
   - Key order. Tool: `name, title, description, inputSchema, annotations, _meta?`.
     inputSchema: `type, properties, additionalProperties(false), required?` (omitted when
     empty). annotations: `readOnlyHint, openWorldHint(false), destructiveHint?` (only
     `false`, on cancel_subagent, message_subagent, ask_parent). Property:
     `type, enum?, items?, description` (this order fits every property). `_meta` only on
     wait_for_background: `{"anthropic/alwaysLoad": true}`. Properties are an ordered list
     with a custom `MarshalJSON`; `list_subagents` has `"properties":{}`.
   - Every JSON encoder with `SetEscapeHTML(false)`: descriptions contain `<subagent-update>`.
   - Tool order: celebrate, spawn_subagent, list_subagents, cancel_subagent, message_subagent,
     wait_for_background, then ask_parent if subagent. Copy each title/description verbatim.
   - Requests: `initialize` (params optional object, `protocolVersion` optional string) ->
     `{protocolVersion: <client's or "2025-06-18">, capabilities:{tools:{}},
     serverInfo:{name:"claudesaurus", version:"1.0.0"}}`; `ping` -> `{}`; `tools/list` ->
     `{tools}`; `tools/call` (params `{name: string, arguments?}`) -> result. Anything else with
     an id (string or number), including a known method with malformed params, ->
     `error {code:-32601, message:"No method <method>."}`. Lines without an id or not JSON are
     ignored. Reply line: `{"jsonrpc":"2.0","id":...,"result"|"error":...}\n`. Each line is
     handled concurrently (replies may come out of order); serialise writes.
   - Call result: `{content:[{type:"text",text}], isError}`.
2. **Tool argument checks follow zod exactly** (`optional()` means key absent; `null` fails;
   unknown keys ignored):
   - celebrate: `{pr?: integer}`, anything invalid (or no arguments) -> `pr: null`.
   - spawn_subagent: `agent?` non-empty, `title`, `task` non-empty, `model?` string (empty ok),
     `isolation?` in shared|worktree; else refusal "spawn_subagent needs a title and a task.".
     Message: `{type:"spawnSubagent", agent|null, title, task, model|null, isolation||"shared"}`.
   - message_subagent: `id`, `text` non-empty; "message_subagent needs the subagent's id and a text."
   - ask_parent: `question` non-empty; "ask_parent needs a question."
   - cancel_subagent: `id` non-empty; "cancel_subagent needs the subagent's id."
   - wait_for_background: `ids` non-empty array of non-empty strings, `waiting?` bool (default
     true); "wait_for_background needs the commands' ids."
   - list_subagents: no checks. Unknown tool: "No tool named <name>.".
   - Refusal -> isError. No `CLAUDESAURUS_CHAT_SOCKET` -> "No chat is listening." (isError).
     Socket answer null -> "The chat is celebrating."; send error -> its message, else "The chat
     has closed." (isError).
3. **Chat socket wire format** (TS and Go must interoperate):
   - Socket at `os.TempDir()/claudesaurus-chat-XXXXXX/chat.sock`, created lazily by `path()`;
     `close()` removes the folder.
   - Client connects, writes one JSON line, reads to EOF, trims. `ok` -> nil; `ok <json string>`
     -> answer; `refused <json string>` -> error with that text; anything else -> error "The chat
     refused the message.".
   - Server reads to the first `\n`; unparseable or invalid message -> `refused\n`; handler
     answer nil -> `ok\n`, string -> `ok <json>\n`, error -> `refused <json of error message>\n`;
     then closes.
   - Message types (zod, all keys required, nullable ones must be present as `null`):
     `draft{text}`, `celebrate{pr: int|null}`, `spawnSubagent{agent|null, title, task,
     model|null, isolation}`, `listSubagents`, `waitForBackground{ids, waiting}`,
     `cancelSubagent{id}`, `askParent{question}`, `subagentQuestion{from, question}`,
     `messageSubagent{id, text}`, `parentMessage{text}`.
   - Published record: `<XDG_STATE_HOME or ~/.local/state>/claudesaurus/sockets/<block with
     [^\w-] replaced by _>`, content = socket path. `socketOf` trims, empty -> none.
     `unpublish` removes only if the record still holds this path. Publish errors are swallowed.
   - Node's dial errors read `connect ENOENT <path>` / `connect ECONNREFUSED <path>`; reproduce
     those texts in Go for parity (they reach the agent as tool results).
4. **Interfaces for core-owned code** (define in our packages; core is writing
   `internal/protocol`, `internal/acp`, `internal/agent` in parallel):
   - Registry: `ResolveAgentID(name) string`, `IsSupported(id) bool`,
     `UnsupportedAgent(id) string`, `AgentName(id) string`.
   - `StatusApp(agentID) string` (from `status.ts`), used by `pickStatusRecord`.
   - Theme: `JSON() string` (value of `CLAUDESAURUS_THEME`) and `SetThemeArgs() string` (JSON
     argument of `set_theme`); nil = no theme.
   - Subagents options: `Cwd`, `DefaultAgent() string`, `CurrentModel() *string`,
     `ModeCeiling() *int`, `ChatTitle() *string`, `Theme() rex.Theme`,
     `OnChange([]Subagent)`, `OnFinished(message string)`.
   - `rex.Runner`: `Run(ctx, args) ([]byte, error)` returning `*rex.ExitError{Code, Stderr}` on
     failure, and `Stream(ctx, args) (io.ReadCloser, error)` for `rex events`. Real one execs
     `rex`; tests use fakes, never the user's Rex.
5. **Placement**:
   - `IsAutoAllowed(toolCall)` in `internal/mcp` (input: title + raw `_meta`), for core to call.
   - `BlockExists(id)` in `internal/rex`: false only when exit code 3 and stderr contains
     "not found".
   - `worktree.StatePath(parts...)` exported, used by `subagents`; `chatsocket` has a private copy.
   - `worktree.CheckOut(root, name, inPool, paneExists, checkOut func(dir) (msg string, failed bool))`
     holds the prIpc freeing logic, for the launcher's `internal/pr` to call.
   - `subagents.Info` (= TS `SubagentInfo`: id, agentId, agentName, title, status, activity,
     startedAt, endedAt, branch).
   - `mcp.Config(exe, args, socket, subagent) ServerConfig` returns the stdio spec;
     `mcp.Serve(ctx, in, out, env)` and `mcp.Main()` (stdin/stdout/os env) for the launcher's
     hidden subcommand.
   - `clip` and the reply cut (6000) and summary cut (120) count UTF-16 units like JS.
6. **Subagents manager concurrency**: one mutex, never held across I/O. `OnChange` is called under
   the lock (TS calls it synchronously; main's handler doesn't call back in); `OnFinished` outside
   it. Timers via `time.AfterFunc`/ticker. Constants: wake 1500 ms, reconcile interval 5 s (only
   while any subagent is live), events restart 2 s, tidy 1 s after a pane closes, lock wait 30 s
   polling 50 ms, claim fresh for 600 s, 2 spare worktrees, reply cut 6000, summary 120.
7. **Stored subagents** (`<state>/subagents/<session id with [^\w-] -> _>.json`): JSON keys in
   order id, agentId, agentName, title, status, activity, startedAt, endedAt, resultFile,
   seenWork, worktree{path,branch}, question, pane, cwd. Load drops entries with
   `kind:"command"`; worktree/question/pane/cwd default null; any invalid entry -> empty list.
   Save skips when the list is empty and no file exists.

## Behaviour details to port (subagents.ts)

- `applyPaneStatus`, `applyPaneClosed`, `pickStatusRecord` (prefer records whose
  `effective_app ?? app == StatusApp(agentId)`, else all; latest `updated_at`, ties to the later
  one, unparseable dates skipped), `updateMessage`/`updatePart`/`outcome` texts verbatim,
  `sessionName` = `"Subagents · " + clip(title with whitespace collapsed and trimmed || basename(cwd), 40)`.
- `spawn`: agent from request (resolved) or default; unsupported -> error; folder
  `tmp/claudesaurus-subagent-XXXX`, `resultFile = folder/reply.md`, prompt in
  `folder/prompt-XXXX/prompt.md`; model = request.model, else the parent's current model only when
  no agent was named. Command: `CLAUDESAURUS_COMMAND... --agent <id> --result-file <file>
  [--parent-block REX_BLOCK] [--mode-ceiling N] --prompt-file <file> [--model M]`. Worktree
  isolation via `takeWorktree`; open the pane in the chat's subagents session (`run`) or a new one
  (`session new`); `occupy` the worktree; return text verbatim from the TS.
- `message`, `cancel`, `receiveQuestion`, `describe`, `retitle`, `retheme`, `focus` (reopen if
  the pane is gone), `restore`, `turnStarted`, `stopThisTurn`, `dispose`, `reopen` (needs
  `<resultFile>.session`; `--resume <session> [--prompt-file]`; `reclaimWorktree`),
  `tidy` (kill the session once no subagent is live, nothing is opening and it has 0 windows).
- Worktree pool: pool folder `<state>/claudesaurus/worktrees` (realpath for comparisons); only
  direct children of the pool are considered (a `.treehouse/...` slot inside is never touched);
  `<worktree>.pane` lists occupant panes; `release` sets its mtime to epoch; a worktree is free
  when its pane file exists, is not a fresh empty claim, no listed pane exists, it has a branch
  (or HEAD is contained in some ref) and `git status --porcelain -unormal` is empty. Reuse the
  first free one with `checkout -q --no-track -b <branch> <HEAD>` (or `--detach`), drop the old
  `claudesaurus/` branch if merged into HEAD, else `worktree add`; discard free ones beyond 2
  spares; missing folders are pruned. Name: slug of title (lowercase, non `[a-z0-9]` runs -> `-`,
  trim one leading/trailing `-`, first 32 chars, or `task`) + `-` + 4 base36 chars; branch
  `claudesaurus/<name>`; folder `<repo basename>-<name>`. Error texts verbatim (e.g.
  "isolation: worktree needs the chat's folder to be in a git repository.", the reclaim refusal).

## Next steps

1. On the new machine: check out this branch (or branch from `go-rewrite` and copy this file),
   `pnpm install --frozen-lockfile`, read the TS files listed above.
2. Write `go/internal/rex`, then `chatsocket`, `worktree`, `subagents`, `mcp`.
3. Port the tests case for case, named after the TS tests:
   - `chatSocket.test.ts`: 2 cases -> `internal/chatsocket`.
   - `claudesaurusTools.test.ts`: 4 cases (`IsAutoAllowed`) -> `internal/mcp`.
   - `subagents.test.ts`: 20 cases. The 12 pure-function ones -> `internal/subagents`; the
     worktree ones (reuse, not reused while open/uncommitted/unclaimed, two at once, deleted
     folder/detached HEAD/same-name repo, two spares, reopened, gone only when not found, PR
     checkout detached, detached not reused, treehouse slot) -> `internal/worktree`, using temp
     git repos, `t.Setenv("XDG_STATE_HOME", ...)`, fake pane checks, and an
     `sh -c 'echo … >&2; exit N'` runner for BlockExists.
   - Optionally add manager tests with a fake `rex.Runner` that check spawn's exact rex args.
4. `go/cmd/mcp-smoke`: with arg `serve` run `mcp.Main`; otherwise start itself as `serve` over
   pipes (also once with `CLAUDESAURUS_SUBAGENT=1`), send `initialize` and `tools/list`, print the
   raw `tools/list` response line.
5. Diff against the TS server: send the same lines to `npx tsx src/main/mcpServer.ts` (or the
   built `dist/mcp.cjs`) with the same env, and `diff` the raw response lines in both modes.
6. `cd go && go vet ./... && go test ./...`; commit as you go; never commit a changed
   `pnpm-lock.yaml`.
7. Final report: branch, what is ported file by file, TS test cases with/without Go
   counterparts, the diff result, and behaviour differences (expected: Go can't hold a lone
   UTF-16 surrogate when cutting text; dial error texts beyond ENOENT/ECONNREFUSED; JSON number
   ids are re-encoded).
