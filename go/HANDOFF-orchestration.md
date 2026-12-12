# Orchestration packages of the Go port: state

Owner of `internal/mcp`, `internal/subagents`, `internal/worktree`, `internal/rex`,
`internal/chatsocket` and `cmd/mcp-smoke` (see `go/README.md`). All five are ported, with their
tests. This note says what is where and what whoever wires them into the app needs to know.

## What is where

| Go                          | Ports                                                                                                                                                                                                                                                                                                                                                                                                                          |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `internal/rex`              | `src/main/rexPanes.ts`, the rex calls of `src/main/subagents.ts`, `rexPaneArgs` and `openRexPane` of `src/main/launch.ts`. `rex.Client` has one method per call; `rex.Runner` is the seam, `rex.Exec` the real one.                                                                                                                                                                                                            |
| `internal/rex/rextest`      | A fake `rex.Runner` for tests: records command lines, answers from a script, feeds `rex events`.                                                                                                                                                                                                                                                                                                                               |
| `internal/chatsocket`       | `src/main/chatSocket.ts`: `New`/`Path`/`Close`, `Send`, `Publish`/`SocketOf`/`Unpublish`, `Message` with `Encode` and `Parse`. `QuestionParent` is `askParent` of `src/main/main.ts`.                                                                                                                                                                                                                                          |
| `internal/chatsocket/jsfmt` | Helpers that format and read text as JavaScript and zod do (`JSON.stringify` of a string and of a number, `trim`, `\s`, UTF-16 lengths, strict JSON reading). Used by all five packages.                                                                                                                                                                                                                                       |
| `internal/worktree`         | The pool in `src/main/subagents.ts` (`Claim`, `Take`, `Reclaim`, `Occupy`, `Release`, `Pool`, `PaneFile`, `StatePath`) and the pool half of `checkOutPullRequest` in `src/main/prIpc.ts` (`CheckOut`).                                                                                                                                                                                                                         |
| `internal/subagents`        | `src/main/subagents.ts` and `src/shared/subagents.ts`: `Manager` (`New`, `Spawn`, `Message`, `Cancel`, `ReceiveQuestion`, `Describe`, `Retitle`, `Retheme`, `Focus`, `Restore`, `TurnStarted`, `StopThisTurn`, `Dispose`), `Load`/`Save`, `InfoOf`, `ApplyPaneStatus`, `ApplyPaneClosed`, `PickStatusRecord`, `UpdateMessage`, `SessionName`, `ParentMessage`. `Manager.Handler` is the socket dispatch of `src/main/main.ts`. |
| `internal/mcp`              | `src/main/mcpServer.ts` (`Server`, `FromEnv`, `Main`, `Tools`, `ToolsJSON`, `Config`) and `isAutoAllowed` of `src/main/agent.ts` (`IsAutoAllowed`).                                                                                                                                                                                                                                                                            |
| `cmd/mcp-smoke`             | Starts an MCP server as a chat does and prints its `tools/list`; `-replay` gives it a file of requests one at a time. `mcp-smoke serve` is the Go server itself.                                                                                                                                                                                                                                                               |

## What the core and the launcher provide

Nothing here imports `internal/protocol`, `internal/acp` or `internal/agent`. The seams:

- `subagents.Options`: `Registry` (`ResolveAgentID`, `IsSupported`, `UnsupportedAgent`,
  `AgentName`), `StatusApp` (`statusApp` of `status.ts`), `DefaultAgent`, `CurrentModel`,
  `ModeCeiling`, `ChatTitle`, `Theme`, `OnChange`, `OnFinished`.
- `rex.Theme`: `JSON()` is `JSON.stringify(theme)`, `SetThemeArgs()` is
  `JSON.stringify(rexSetThemeArgs(theme))`.
- `subagents.Chat` for `Manager.Handler`: `Celebrate`, `WaitForBackground`
  (`background.waitFor`), `ParentBlock`, `Asked` (`autoClose.asked`), `ParentMessage`
  (`autoClose.answered` and `queueUpdate`), `Draft`.
- `mcp.Config(command, args, socket, subagent)` is the stdio server to put in the session's
  `mcpServers`; the command must end up in `mcp.Main()`.
- `mcp.IsAutoAllowed(title, meta)` takes the tool call's title and its raw `_meta`.
- `worktree.CheckOut` takes the `gh pr checkout` step as a function, for `internal/pr`.
- `rex.Launch` is the `LaunchCommand` of `agent.ts`, with its variables as an ordered list.

## Comparing with the TypeScript server

    pnpm install --frozen-lockfile --ignore-scripts && pnpm build     # makes dist/mcp.cjs
    cd go && go build -o /tmp/mcp-smoke ./cmd/mcp-smoke
    for m in 0 1; do
      diff <(/tmp/mcp-smoke -subagent $m) <(/tmp/mcp-smoke -subagent $m -- node ../dist/mcp.cjs)
    done
    diff <(/tmp/mcp-smoke -subagent 1 -replay internal/mcp/testdata/requests.jsonl) \
         <(/tmp/mcp-smoke -subagent 1 -replay internal/mcp/testdata/requests.jsonl -- node ../dist/mcp.cjs)

`internal/mcp/testdata` holds the TypeScript server's answers (`tools-list-0.jsonl`,
`tools-list-1.jsonl`, `answers.jsonl`), which `go test` compares the Go server with byte for byte.
Regenerate them with the commands above (the `-- node ../dist/mcp.cjs` side) when
`src/main/mcpServer.ts` changes.

## Not done here

- Nothing was run against a real Rex, on Linux or macOS: every rex call is checked against the
  TypeScript's arguments through the fake runner only.
- The Go toolchain on the build machine is 1.27; `go vet` checks that no API newer than the
  `go 1.24.5` of `go.mod` is used, but the tests have not run under Go 1.24.
