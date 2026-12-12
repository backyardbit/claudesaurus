# Claudesaurus in Go

A rewrite of Claudesaurus in Go, held to the same behaviour as the TypeScript app (see `spec/` once
it lands, and `src/` as the reference). The UI renderer is not chosen yet: `bench/` is measuring
HTML engines. Everything here is independent of that choice.

One module, `github.com/backyardbit/claudesaurus/go`. Each package has one owner while the port
runs in parallel; don't edit another owner's package, depend on it through a small interface you
define in your own package instead.

| Package                                                                                          | Ports                                                                                                                                                                                                      | Owner         |
| ------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------- |
| `internal/protocol`                                                                              | `src/shared/protocol.ts`: messages between main process and page                                                                                                                                           | core          |
| `internal/acp`                                                                                   | ACP JSON-RPC client over stdio                                                                                                                                                                             | core          |
| `internal/agent`                                                                                 | `src/main/agent.ts`, `launch`, `registry`, `modes`, `capabilities`, `settings`, `sessionStore`, `resume`, `replay`, `status`, `background`, `agentQuestions`, `autoClose`, `systemPrompt`, `theme`, `util` | core          |
| `internal/mcp`, `internal/subagents`, `internal/rex`, `internal/worktree`, `internal/chatsocket` | `src/main/mcpServer.ts`, `claudesaurusTools`, `subagents.ts`, `rexPanes.ts`, `chatSocket.ts`, worktree handling                                                                                            | orchestration |
| `internal/term`, `cmd/term-demo`, `cmd/term-trace`                                               | what PixelGUI's native engine does: Kitty graphics output, keyboard/mouse/focus/resize input, terminal colours (see `internal/term/NOTES.md`)                                                              | terminal      |
| `cmd/claudesaurus`, `internal/launcher`, `internal/updater`, `internal/install`, `internal/pr`   | `bin/*.mjs`, `src/main/main.ts` flags, `install.ts`, `updater.ts`, `src/main/pr*`                                                                                                                          | launcher      |

Every TypeScript test file has a Go counterpart that checks the same cases.
