# Test data from the TypeScript app

The Go tests in this package compare the port with what the TypeScript gives. These files hold the
TypeScript side, one JSON case to a line, and each was written by running the TypeScript itself.
Write them again from the repository's root, with Node 24 (which reads `.ts` files as they are)
and after `pnpm install`:

    node go/internal/pr/testdata/queries.mjs > go/internal/pr/testdata/queries.jsonl
    node go/internal/pr/testdata/golden.mjs  > go/internal/pr/testdata/golden.jsonl
    node go/internal/pr/testdata/ghcalls.mjs > go/internal/pr/testdata/ghcalls.jsonl

| File            | What it records                                                                                                                                                                                                                   | Checked by                                              |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| `queries.jsonl` | Every GraphQL query and mutation `src/main/pr/queries.ts` exports, as it evaluates.                                                                                                                                               | `TestTheQueriesAreTheTypeScriptOnes`                    |
| `golden.jsonl`  | What `src/main/pr/mapping.ts` and `ghFailureMessage` return for a set of inputs.                                                                                                                                                  | `TestTheMappingGivesWhatTheTypeScriptMappingGives`      |
| `ghcalls.jsonl` | For each of a set of calls from the page: every `gh` command `src/main/pr/github.ts` ran (arguments, stdin, folder, the four `GH_*`/`NO_COLOR` variables), what the stand-in `gh` answered, and the result or error the page got. | `TestTheClientRunsTheGhCommandsTheTypeScriptClientRuns` |

`fake-gh.mjs` is the stand-in `gh` that `ghcalls.mjs` puts first on `PATH`. It answers by its
arguments alone and never reaches the network. `ghcalls.mjs` bundles the client with esbuild
first, because the client imports its neighbours without file extensions, and works in a folder
under `.tmp/` that it removes when it is done.

A call that fails early can leave a `gh` it started still running, so `ghcalls.mjs` waits a
moment after a failed call before it reads what ran.

The Go tests need none of this at run time: no Node, no `gh`.
