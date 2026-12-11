# Launcher port: handoff notes (WIP)

No Go code is written yet. This is the survey of the TypeScript sources, so the next agent can start
writing straight away. Delete this file once the port is done.

## Sources and where each goes

| TS source | Go target | Notes |
|---|---|---|
| `bin/claudesaurus.mjs` | `cmd/claudesaurus`, `internal/launcher` | USAGE is a template literal containing `` \` `` escapes, so the bytes are plain backticks. `--help`/`-h` and `--version` are checked with `args.includes`, anywhere in argv. Version comes from `package.json` (0.12.1): embed it with `-ldflags -X` and default to the same string. |
| `bin/runtime.mjs` | `internal/install` (runtimeHome, isSemver, compareVersions, isInsideDir, latestInstalledVersion, pruneOldVersions, prepareRuntime) and `internal/launcher` (restartArgs, resolveResumeFileArgs, envWithoutResumeToken) | `compareVersions` compares numerals by length first, then as strings. KEEP_VERSIONS=2, STALE_SETUP_MS=1h. |
| `bin/rex-actions.mjs` | `internal/install` | See "Rex actions" below. |
| `src/main/install.ts` | `internal/install` | sha256Of, verifySha256 (case-insensitive), archiveKind (by URL path, ignores the query string), extractArchive (shells out to `unzip -q -o` and `tar -xzf`/`-xjf`, which keeps symlinks), commandPath, installBinary (`agents/<id>/<version>`, `.claudesaurus-installed` marker, `.setup-<pid>` staging, progress steps of 5%). Status strings: `Downloading X v…`, `… N%`, `Checking X…`, `Unpacking X…`. |
| `src/main/updater.ts` | `internal/updater` | See "Updater" below. |
| `src/main/main.ts` (flags only) | `internal/launcher` | parseArgs with strict:false. String flags: model effort mode resume agent draft-file prompt-file result-file parent-block mode-ceiling. Boolean: continue. `mode-ceiling` is coerced to an int, and dropped if it isn't one. |
| `src/main/prViewer.ts` | `internal/pr` | Flags `--chat-socket`, `--chat-block`, plus one positional. Without a positional it runs `gh pr view --json url --jq .url`, and on failure says: `This branch has no pull request. Name one: claudesaurus pr 15, claudesaurus pr owner/repo#15, or its URL.` Errors print `claudesaurus pr: <msg>` and exit 1. |
| `src/main/prIpc.ts` | `internal/pr` | checkOutPullRequest plus the IPC ops `target`, `call`, `handoff`, `copy`, `quit`. It needs claimWorktree, release, occupy, worktreePool and blockExists from subagents, and openChatPane from rexPanes: define interfaces for these (orchestration owns them). |
| `src/main/pr/{gh,github,mapping,queries,schemas,target}.ts` | `internal/pr` | Copy the GraphQL query strings byte for byte. gh env: `GH_PROMPT_DISABLED=1 GH_NO_UPDATE_NOTIFIER=1 GH_SPINNER_DISABLED=1 NO_COLOR=1`. Limits: maxBytes 32 MiB by default (diff 8 MiB, file 1 MiB), 60 s timeout, stderr capped at 64 KiB, messages at 300 chars. |
| `src/shared/pr.ts` | `internal/pr` (types) | Messages to the page: JSON field names and the optional and nullable fields must match exactly (e.g. `behindBy` is omitted, not null; so are `omittedFileStats`, `updateMethods`, `viewer`, commit `additions`/`deletions`). |

## Rex actions (byte-identical output required)

- Config file: `$REX_CONFIG`, else `${XDG_CONFIG_HOME:-~/.config}/rex/init.lua`. Install does nothing if the config dir is missing, or if an existing marked block has no `dofile(` in it (that is the removed block).
- The plugin is copied to `<configDir>/plugins/claudesaurus/init.lua` (from `rex/claudesaurus.lua`; embed it with `go:embed`, or read it from the app root).
- The setup line is ``dofile(<JSON string of the plugin path>).setup({ command = { <JSON strings joined by ", "> } })``. Use JSON escaping as `JSON.stringify` does it (no HTML escaping: use `json.Encoder` with `SetEscapeHTML(false)`).
- The block is BEGIN `-- >>> claudesaurus >>>`, the comment line ``-- Added by Claudesaurus, which keeps it up to date; `claudesaurus --remove-rex-actions` removes it.``, the setup line, then END `-- <<< claudesaurus <<<`.
- withBlock: replace the existing block (first match only); for an empty or whitespace-only config, write `block\n`; otherwise strip trailing newlines, then add `\n` + `\n` + block + `\n`.
- Remove: rm -rf the plugins/claudesaurus dir (even when the config dir is missing), then write the block with the lines ``-- Removed by `claudesaurus --remove-rex-actions`. Delete these lines to have Claudesaurus add`` and `-- its command palette actions again.` Then print `Removed the Claudesaurus actions from Rex's command palette.`
- Reload: `rex --autostart=false config reload`, fire and forget, with `OSC7577_TOKEN` removed from the env. Make it an injectable func so tests never run it.
- The command passed in is `[$CLAUDESAURUS_LAUNCHER]` if that is set, else `[node, bin/claudesaurus.mjs]`. For Go it becomes `[os.Executable()]`, unless `CLAUDESAURUS_LAUNCHER` is set.

## Launcher flow (claudesaurus.mjs)

1. ownerPid = `CLAUDESAURUS_OWNER_PID` or our own pid. packaged = not running from source, or `CLAUDESAURUS_PACKAGED=1`.
2. If packaged, and `CLAUDESAURUS_DELEGATED` is not set, and the args contain neither --setup nor --remove-rex-actions: delegate to a newer installed version, passing env OWNER_PID, PACKAGED=1 and DELEGATED=1.
3. Handle --help/-h, then --version, then --remove-rex-actions.
4. updateRexActions(appRoot): errors print `claudesaurus: could not add the Rex palette actions: <msg>`.
5. prepareRuntime unless running from source or from an already-ready runtime home. --setup prints `Claudesaurus <v> is ready in <root>`.
6. Loop: resolveResumeFileArgs once; `pr` as the first arg picks the pr entry. The child gets env CLAUDESAURUS_NODE, OWNER_PID, COMMAND (JSON), VERSION, PACKAGED (`1` or `0`) and RESTART_FILE (`$TMPDIR/claudesaurus-restart-<pid>.json`). After the child exits: if there is no restart file, exit with its status. Otherwise read `{sessionId, agentId, root, version}`; switch root if it is ready, or, when packaged, pick the latest installed version. Then args = restartArgs(...) and loop again.
7. Leave a seam (an interface) for "run the app": the UI renderer is not chosen yet.

Env vars to carry over: CLAUDESAURUS_{OWNER_PID, DELEGATED, PACKAGED, LAUNCHER, COMMAND, VERSION, NODE, RESTART_FILE, NO_AUTO_UPDATE, UPDATE_URL, REPLAY, DEBUG_DIR, RENDER}, OSC7577_TOKEN, REX_CONFIG, XDG_{CONFIG,DATA,CACHE,STATE}_HOME.

Terminal check: PixelGUI's `bin.js` fails with `pixel: tty required` when stdin or stdout is not a TTY. It then switches the renderer to `cells` if Kitty graphics are unsupported (`checkTerminal(detect())`). The graphics probe belongs to `internal/term`, so only define an interface for it.

## Updater (updater.ts)

- URL `https://api.github.com/repos/backyardbit/claudesaurus/releases/latest`. Timings: initial delay 3 s, poll every 60 s, check interval 10 min, check timeout 8 s, lock considered stale after 15 min. Under `CLAUDESAURUS_UPDATE_URL` they become 500 ms, 2 s and 0.
- The cache file is `${XDG_CACHE_HOME:-~/.cache}/claudesaurus/update-check.json`, holding `{checkedAt, etag, release}`, written atomically as `JSON.stringify(x, null, 2)` plus `\n` (2-space indent).
- Headers: `Accept: application/vnd.github+json`, `User-Agent: claudesaurus/<v>`, and `If-None-Match` when there is an etag. A 304 with a cache refreshes checkedAt. A response that is not ok, or an error, returns the cached release.
- The asset is `claudesaurus-<v>.tar.gz`, and its digest is read from a `sha256:` prefix. Drafts and prereleases are ignored, and a leading `v` is stripped from the tag.
- installUpdate: lock file `<home>/<v>.lock` (created O_EXCL, holding the pid; stale if older than 15 min or its pid is dead, where EPERM counts as alive). Download to `<v>.setup-<pid>.tar.gz`, verify the sha, `tar -xzf --strip-components=1`, check that package.json's version matches and that `dist/main.cjs` exists, install dependencies (`npx --yes pnpm@9.15.4 install --prod --frozen-lockfile --config.side-effects-cache=false`), check isRuntimeReady, rename into place, then pruneOldVersions.
- Started only if (PACKAGED=1 or UPDATE_URL is set), REPLAY is not set, and NO_AUTO_UPDATE is not `1`. onUpdateReady goes to the page as `{type:"updateReady", version}`; `/restart` writes the restart file with root/version.
- For Go releases, write PACKAGING.md: one binary per platform, `claudesaurus-<v>-<os>-<arch>.tar.gz`; the Homebrew formula drops `depends_on "node"` and the wrapper script; Electron, pnpm and the runtime `npm install` are no longer needed. Claude Code and the ACP adapters are still fetched (`agents/<id>/<version>` via installBinary). Keep the `~/.local/share/claudesaurus/<version>/` layout, and keep isRuntimeReady compatible with the old Node runtime folders (which have package.json and dist/main.cjs).

## Tests to port (name each Go test after the TS test)

- `src/main/install.test.ts`: 6 tests.
- `src/main/updater.test.ts`: 8 tests. The last one, "restartArgs replaces session flags…", goes to the launcher.
- `src/main/resume.test.ts`: only "resolveResumeFileArgs expands chat, empty chat, PR and missing resume files" (the rest belongs to agent/core).
- `src/main/pr/target.test.ts`: 6 tests (one covers `ghFailureMessage`).
- `src/main/pr/mapping.test.ts`: 10 tests.
- There are no tests for the `bin/` helpers beyond those above. `src/repo.test.ts` only imports `PNPM`.

## Done / in progress / next steps

Done:
- Merged `go-rewrite` (fast-forward).
- Read every source above.
- Ran `pnpm install --frozen-lockfile`; the lockfile is unchanged.

In progress: nothing. No Go files exist yet.

Next steps:
1. `internal/install` (runtime helpers, Rex actions, installBinary) with tests.
2. `internal/launcher` and `cmd/claudesaurus` (usage, flags, resume-file, restart args, the restart loop behind a seam).
3. `internal/updater` with tests, plus PACKAGING.md.
4. `internal/pr` (target, gh, mapping, github, ipc) with tests.
5. `go vet ./... && go test ./...`.

Must be verified with Node available (any OS; macOS for the Electron bits):
- `diff <(go run ./cmd/claudesaurus --help) <(node bin/claudesaurus.mjs --help)`, and the same for `--version`. On a packaged install, delegation can intercept these, so run them from a source checkout that has `node_modules`.
- The Rex action install and remove, in a temp HOME (`HOME=$t XDG_CONFIG_HOME=$t/.config`, with `$t/.config/rex` created first). Diff `init.lua` and `plugins/claudesaurus/init.lua` against the TS output for an empty config, an existing config, and a config that already has the block. Put a fake `rex` on PATH so the reload is harmless.
- `electronIntact` is macOS-only, and is only relevant while the Node runtime still exists.
