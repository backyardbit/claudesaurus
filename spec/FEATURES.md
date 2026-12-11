# Claudesaurus feature inventory

The behaviour a rewrite must reproduce, feature for feature, read off the TypeScript at
`go-rewrite` (`a778fc1`, app version 0.12.1). Wire formats, files, environment variables and the
commands Claudesaurus runs are in [`PROTOCOL.md`](PROTOCOL.md); pixel references are in
[`golden/INDEX.md`](golden/INDEX.md).

Each feature has an id, what the user sees and does, where it lives (`path:line`), the edge cases
the code or its tests pin down, the tests that cover it, and an **Engine** tag:

- **HTML**: drawn from HTML/CSS/SVG/canvas by Chromium today; a Go build needs its own renderer or
  an embedded engine to match it pixel for pixel.
- **Logic**: pure state, parsing or process work; reproducible without a browser.
- **Term**: terminal I/O that PixelGUI (`@zenbu-labs/pixel` 0.3.3 plus
  `patches/@zenbu-labs__pixel@0.3.3.patch`) does for the app: Kitty graphics, key and mouse
  decoding, OSC queries. A Go build reimplements these against the terminal.

Where README.md and the code disagree, the code wins and the feature says so.

## Contents

| Area                                                                                                                                        | Ids | Count   |
| ------------------------------------------------------------------------------------------------------------------------------------------- | --- | ------- |
| [1. Launcher, CLI, setup, auto-update](#1-launcher-cli-setup-and-auto-update)                                                               | L   | 16      |
| [2. Rex integration](#2-rex-integration)                                                                                                    | R   | 13      |
| [3. Terminal I/O](#3-terminal-io)                                                                                                           | T   | 14      |
| [4. Chat timeline](#4-chat-timeline)                                                                                                        | C   | 39      |
| [5. Composer, commands, menus, chips](#5-composer-slash-commands-menus-and-chips)                                                           | K   | 30      |
| [6. Sessions and persistence](#6-sessions-and-persistence)                                                                                  | S   | 11      |
| [7. Agents](#7-agents-registry-launch-sign-in-modes)                                                                                        | G   | 16      |
| [8. The claudesaurus MCP server, subagents, worktrees, background work](#8-the-claudesaurus-mcp-server-subagents-worktrees-background-work) | M   | 27      |
| [9. System prompt note](#9-system-prompt-note)                                                                                              | P   | 3       |
| [10. Pull request viewer](#10-pull-request-viewer)                                                                                          | V   | 26      |
| [11. Side panel](#11-side-panel)                                                                                                            | D   | 11      |
| [12. Celebration and the dinosaur](#12-celebration-and-the-dinosaur)                                                                        | X   | 5       |
| [13. Everything else](#13-everything-else)                                                                                                  | O   | 11      |
| **Total**                                                                                                                                   |     | **222** |

---

## 1. Launcher, CLI, setup and auto-update

**L1. `claudesaurus` usage and help.** `--help`/`-h` prints the usage text, `--version` the
package version, both exit 0. The usage lists `--agent`, `--model`, `--effort`, `--mode`,
`--continue`, `--resume`, `--setup`, `--remove-rex-actions`, `--version`, `--help` and
`claudesaurus pr [PR]`. Source: `bin/claudesaurus.mjs:19-51`, `:85-92`. Edge: help is checked
after delegation to a newer install (L4), so a newer version's help wins. Tests: none. Engine: Logic.

**L2. Chat flags.** `--model NAME`, `--effort LEVEL`, `--mode MODE` are applied to the first
session by matching the agent's config options (by option id, then category `model` /
`thought_level` / `mode`; value by exact value, then case-insensitive value, then case-insensitive
display name). An option the agent lacks is skipped with the non-fatal error "`<Agent>` has no
setting for --model, --effort." Hidden flags used between processes: `--draft-file`,
`--prompt-file`, `--result-file`, `--parent-block`, `--mode-ceiling`, `--resume-file` (see
PROTOCOL.md §5). Unknown flags are ignored (`parseArgs strict:false`). Source:
`src/main/main.ts:71-107`, `:509-513`, `src/main/capabilities.ts:21-57`,
`src/main/agent.ts:290-303`. Tests: `src/main/capabilities.test.ts`. Engine: Logic.

**L3. `--continue` / `--resume ID`.** `--resume` opens that session (any id, including one made
by the `claude` CLI); `--continue` opens the newest from `session/list` for the folder. An agent
without resume support gets "`<Agent>` cannot reopen past sessions, so this is a new one." and a
new session. With `--resume`, the agent defaults to the one recorded for that session in
`sessions.json` (S3) unless `--agent` is given. Source: `src/main/main.ts:454-458`, `:514-519`,
`src/main/agent.ts:369-387`. Tests: `src/main/sessionStore.test.ts`. Engine: Logic.

**L4. Delegation to a newer installed runtime.** A packaged launcher (not a source checkout, or
`CLAUDESAURUS_PACKAGED=1`) that finds a newer ready version under the runtime home runs that
version's `bin/claudesaurus.mjs` with the same args and `CLAUDESAURUS_DELEGATED=1`, and exits with
its status. Skipped for `--setup`, `--remove-rex-actions`, and when already delegated. Source:
`bin/claudesaurus.mjs:56-83`. Engine: Logic.

**L5. First-run setup (`--setup`).** A packaged install copies `package.json`,
`pnpm-lock.yaml`, `patches`, `bin`, `dist`, `rex` into `<runtime home>/<version>.setup-<pid>`,
runs `npx --yes pnpm@9.15.4 install --prod --frozen-lockfile --config.side-effects-cache=false`
there (TMPDIR inside it, the Node folder first on PATH, the resume token stripped), checks
Electron's framework symlink, and renames it to `<runtime home>/<version>`. Messages: "Setting up
Claudesaurus X for first use. This downloads its runtime into H and takes about a minute." or
"...has a damaged copy of Electron. Setting it up again..."; failure prints "claudesaurus: setup
failed (...). Check the network and run it again." and exits 1. A damaged runtime is renamed to
`<version>.damaged-<pid>`. `--setup` prints "Claudesaurus X is ready in DIR". Source:
`bin/runtime.mjs:169-229`, `bin/claudesaurus.mjs:114-122`. Edge: on non-macOS Electron is
always "intact"; the macOS check is that `Electron Framework` inside the framework bundle is a
symlink (Homebrew re-signing breaks it). Tests: none direct. Engine: Logic.

**L6. Runtime home and pruning.** `$XDG_DATA_HOME/claudesaurus` or
`~/.local/share/claudesaurus`; one folder per semver version. After an install, all but the
running version and the newest two are removed; unfinished `.setup-*`/`.lock` entries younger
than an hour are kept. Source: `bin/runtime.mjs:14-17`, `:81-96`. Tests:
`src/main/updater.test.ts`. Engine: Logic.

**L7. Source checkout run.** A checkout with `node_modules` runs its own `dist/` directly;
`dist/main.cjs` missing prints "claudesaurus: not built yet. Run `pnpm build` in the claudesaurus
folder." and exits 1. Source: `bin/claudesaurus.mjs:59-61`, `:128-134`. Engine: Logic.

**L8. Process tree.** The launcher spawns `node <pixel>/dist/bin.js <entry> -- <args>`, entry
`dist/main.cjs` (chat) or `dist/pr.cjs` (`pr`), with `CLAUDESAURUS_*` variables (PROTOCOL.md §6).
It exits with the child's status unless a restart file was written. Source:
`bin/claudesaurus.mjs:128-161`. Engine: Logic.

**L9. `/restart` loop.** The app writes `{sessionId, agentId, root, version}` to
`CLAUDESAURUS_RESTART_FILE` and quits without clearing its resume record; the launcher then
relaunches with `restartArgs`: drops `--continue`, `--resume`, `--agent` (and `--model`,
`--effort`, `--mode` when resuming a session), appends `--agent <id>` and `--resume <session>`.
It switches to `root`/`version` from a downloaded update when that runtime is ready, else to the
newest installed one (packaged only), and refreshes the Rex actions from it. The session id is
sent only if the agent can resume and the chat has a conversation. Without a restart file the
page shows "Restart is only available when started with the claudesaurus command." Source:
`bin/claudesaurus.mjs:142-185`, `bin/runtime.mjs:98-119`, `src/main/main.ts:559-579`. Tests:
`src/main/updater.test.ts` ("restartArgs ..."). Engine: Logic.

**L10. Auto-update check.** Packaged installs (or `CLAUDESAURUS_UPDATE_URL`), unless
`CLAUDESAURUS_NO_AUTO_UPDATE=1` or replaying, poll GitHub's latest release after 3 s, then every
60 s; the HTTP check itself is cached for 10 minutes in `~/.cache/claudesaurus/update-check.json`
with ETag/304. Drafts, prereleases, non-semver tags and releases without
`claudesaurus-<version>.tar.gz` are ignored. Only a semver current version polls. Source:
`src/main/updater.ts:23-28`, `:60-124`, `:271-357`, `src/main/main.ts:526-544`. Tests:
`src/main/updater.test.ts`. Engine: Logic.

**L11. Update download and install.** Downloads the tarball, checks the asset's `sha256:` digest
when given, extracts with `tar -xzf --strip-components=1`, checks `package.json` version and
`dist/main.cjs`, runs the same pnpm install, verifies, renames into place, prunes. A
`<version>.lock` file holds the PID; a lock older than 15 minutes or whose PID is dead is taken
over. Another pane that already installed it is noticed and reported without downloading.
Source: `src/main/updater.ts:136-269`. Tests: `src/main/updater.test.ts`. Engine: Logic.

**L12. Update ready toast.** When an update is installed, the page shows a top-right toast
"vX ready" with a `/restart` chip and a dismiss ×; `/restart`'s menu entry moves first and reads
"Apply update vX and resume this chat". Dismissal is remembered for that version only; a newer
version re-opens it; it survives new sessions and agent switches. Source:
`src/ui/App.tsx:244-271`, `src/ui/store.ts:485-488`, `src/ui/components/Composer.tsx:79-86`.
Tests: `src/ui/store.test.ts` ("updateReady outlasts..."), `src/ui/components/Composer.test.ts`.
Golden: `update-toast`. Engine: HTML.

**L13. Homebrew packaging.** `packaging/claudesaurus.rb` and `scripts/package.mjs` build
`release/claudesaurus-VERSION.tar.gz`; Homebrew installs only the built app, the runtime comes
from L5. Source: `packaging/claudesaurus.rb`, `scripts/package.mjs`. Engine: Logic.

**L14. Owner PID.** `CLAUDESAURUS_OWNER_PID` (the first launcher's PID, kept across delegation and
restarts) signs resume reports (R10). Source: `bin/claudesaurus.mjs:56`,
`src/main/resume.ts:86-90`. Tests: `src/main/resume.test.ts`. Engine: Logic.

**L15. `--remove-rex-actions`.** See R2. Engine: Logic.

**L16. `claudesaurus pr [PR]`.** See V1. Engine: Logic.

## 2. Rex integration

**R1. Command palette actions.** Two Rex actions, "Claudesaurus: Open in Horizontal Split"
(`claudesaurus_split_horizontal`, new pane to the right) and "Claudesaurus: Open in Vertical
Split" (`claudesaurus_split_vertical`, below), category "Claudesaurus", with search keywords.
Both start the recorded command in the focused pane's folder: the foreground process's cwd from
`process` block call, else the shell's `pwd` (a `file://` URL, percent-decoded). With no focused
block they open a new window. The pane is labelled "Claudesaurus". Errors raise
"claudesaurus: couldn't open a pane: ...". Source: `rex/claudesaurus.lua:11-78`. Engine: Logic.

**R2. Installing and removing the actions.** Every launch (and `--setup`) copies
`rex/claudesaurus.lua` to `<rex config dir>/plugins/claudesaurus/init.lua` and keeps a marked
block in `init.lua` (`$REX_CONFIG`, else `$XDG_CONFIG_HOME/rex/init.lua`, else
`~/.config/rex/init.lua`) that `dofile`s it with the launcher command, then runs
`rex --autostart=false config reload` if anything changed. Nothing happens when the config folder
does not exist, or when the marked block has no `dofile(` (the user removed the actions).
`--remove-rex-actions` deletes the plugin folder, writes an empty marked block with a comment,
reloads, prints "Removed the Claudesaurus actions from Rex's command palette." Errors print
"claudesaurus: could not add the Rex palette actions: ...". Source: `bin/rex-actions.mjs:1-81`,
`bin/claudesaurus.mjs:94-112`. Engine: Logic.

**R3. Resume trust rule.** The Lua plugin registers `resume.trust.claudesaurus` with the launcher
command plus `--resume-file <path under the resume dir>` when Rex supports `rex.set` and
`rex.match.under`; the resume dir is `$XDG_STATE_HOME/claudesaurus/resume` when absolute, else
`~/.local/state/claudesaurus/resume`. Source: `rex/claudesaurus.lua:79-91`. Engine: Logic.

**R4. Program status (OSC 7501).** Reports `working` (with the latest tool title, at most every
2 s, or the session title), `blocked` (`kind=permission`, the permission title or question),
`done` (turn ended out of focus, message = chat title or "`<Agent>` finished"), `idle`, `error`
("The turn failed", or a fatal error's first line), under the agent's app name (`claude-code`,
`codex`, `grok-build`, `agy`, `gemini`, `cursor-agent`, `opencode`, else the agent id if it
matches `^[A-Za-z0-9_.+-]{1,32}$`, else `claude-code`). Messages are one line, control characters
removed, clipped to 200, base64. Duplicate sequences are not resent. Focusing a `done` pane
reports `idle`. A waited background command holds `working` "Waiting on ..." after the turn
(M21). Quitting sends `state=clear`. Source: `src/main/status.ts:1-191`. Tests:
`src/main/status.test.ts`, `src/main/invariants.test.ts` (Status), `formal/Invariants/Status.lean`.
Engine: Term.

**R5. Desktop notifications (OSC 777).** When the pane is unfocused: "`<Agent>` finished", "The
turn failed", "Needs permission: ...", "Asks: ...", "`<Agent>` stopped"; title is the chat title
or "Claudesaurus". Semicolons in fields become commas. Source: `src/main/status.ts:49-52`,
`:76-78`. Tests: `src/main/status.test.ts`. Engine: Term.

**R6. Pane title.** `root.setTitle`: "Claudesaurus", then "Claudesaurus · <session title>" when
the agent sends `session_info_update`; the PR viewer's title is `owner/repo#N`. Source:
`src/main/main.ts:373`, `:390-391`, `src/main/prViewer.ts:72`. Engine: Term.

**R7. Opening a Rex pane for terminal sign-in.** `rex split -b <block> --split=below --ratio=40
--label=<Agent> sign-in --cwd=<cwd> --wait -- env K=V... <command> <args>`; success when rex
exits 0. Source: `src/main/launch.ts:85-111`. Tests: `src/main/terminalAuth.test.ts`.
Engine: Logic.

**R8. Opening links in the Rex client.** A URL elicitation the user accepts runs `rex open <url>`;
on failure (or outside Rex) the URL is copied with toast "Link copied: open it in your browser".
Source: `src/main/main.ts:581-609`. Engine: Logic.

**R9. Focusing a pane.** `rex focus -s B B`, then `rex block inspect -s B B --json` and
`rex do session.select session_id=... window_id=...`. Used by subagent cards and PR handoff.
Source: `src/main/rexPanes.ts:84-98`. Engine: Logic.

**R10. Program resume (OSC 7577).** With `OSC7577_TOKEN` set (and not replaying), the token is
removed from the environment of every child, the pane's state `{version:1, kind:"chat", agentId,
sessionId, model?, effort?, mode?}` or `{version:1, kind:"pr", target}` is written atomically
(0600 in a 0700 dir) to `<state>/resume/<uuid>.json`, and a signed report
`ESC]7577;pid=..:time=..:argv=<b64,...>:cwd=<b64>:mac=<sha256>ESC\` names
`<command> --resume-file <file>`. Reported again on `SIGCONT`; `clear=1` on Ctrl+Q and `/quit`;
kept on SIGHUP/SIGTERM. Files older than 30 days are pruned once per process. The resume state
keeps `--model/--effort/--mode` only while there is no session to resume and the agent is the
first one. Reports over 2048 bytes, more than 64 argv entries, control characters, a relative
cwd or a bad argv[0] are not sent (the record is cleared instead). Source:
`src/main/resume.ts:1-205`, `src/main/main.ts:257-265`, `:334-348`, `bin/runtime.mjs:128-167`.
Tests: `src/main/resume.test.ts` (includes the official spec test vectors),
`formal/Invariants/Resume.lean`. Engine: Term.

**R11. `--resume-file`.** The launcher reads the file (touching its mtime), and expands
`kind:"pr"` to `pr <target>`, `kind:"chat"` to `--agent <id>` plus `--resume <sessionId>` or the
stored model/effort/mode; an unreadable or wrong-version file is dropped silently. Source:
`bin/runtime.mjs:128-167`. Tests: `src/main/resume.test.ts`. Engine: Logic.

**R12. Theme hand-off to new panes.** Panes Claudesaurus opens (subagents, chat-from-PR) get
`--env CLAUDESAURUS_THEME=<json>` and a `rex block call ... set_theme` with hex colours, palette
entries and `scheme`, so they start in the parent's colours; a theme change re-themes live
subagent panes. Source: `src/main/rexPanes.ts:20-36`, `src/main/theme.ts:83-90`,
`src/main/subagents.ts:848-852`. Tests: `src/main/theme.test.ts`. Engine: Logic.

**R13. Rex events watcher.** Subagent tracking runs `rex events --all --json` and restarts it 2 s
after it exits (re-checking live subagents). Source: `src/main/subagents.ts:547-562`. Engine: Logic.

## 3. Terminal I/O

All of this is PixelGUI's work today; the app configures it in `src/main/page.ts`.

**T1. Kitty graphics drawing.** The page is rendered by off-screen Chromium and its frames are
drawn into the pane with the Kitty graphics protocol. In Rex the clear colour is transparent and
the page has a 10 px (× display scale) corner radius. Source: `src/main/page.ts:55-76`.
Engine: Term + HTML.

**T2. Drawing mode `/tiles` vs `/patches`.** `tiles: "auto"` (default) resends a 256 px tile
around each change; `tiles: "off"` sends only the changed area. Saved in settings (S6);
`CLAUDESAURUS_RENDER` JSON overrides render options. Toasts "Drawing in tiles" / "Drawing changed
areas only". Source: `src/main/main.ts:289-295`, `:678-682`, `src/ui/store.ts:704-707`.
Engine: Term.

**T3. Page zoom from the terminal font.** On load, zoom = `basePx / displayScale / 13`, so 13 px
of page text matches the terminal's base cell font. Source: `src/main/page.ts:80-82`. Engine: Term.

**T4. Ctrl+= / Ctrl++ / Ctrl+- / Ctrl+0 zoom.** Handled before the page sees the key. Source:
`src/main/page.ts:14-19`, `:41-52`. Engine: Term.

**T5. Ctrl+Q quits.** Handled before the page; also `Ctrl+Q` inside the PR viewer page. Source:
`src/main/page.ts:43-46`, `src/pr/main.tsx:31-35`. Engine: Term.

**T6. Keyboard input.** All other keys reach the page as DOM key events (Enter, Shift+Enter,
Ctrl+Enter, Esc, Tab, arrows, Ctrl+C, Ctrl+D, digits, printable text, IME composition). A key the
composer consumed also drops the `beforeinput` that follows within 100 ms (some terminals
deliver both). Source: `src/ui/components/Composer.tsx:27-28`, `:290-313`. Engine: Term.

**T7. Mouse.** Clicks, hover, drag (side panel resizer, PR line selection), wheel scrolling of
the timeline and side panel. Patched: a precise wheel stream pinned to the pane's edge (Rex
leaking a neighbour's trackpad) is ignored. Source: `patches/@zenbu-labs__pixel@0.3.3.patch`.
Engine: Term.

**T8. Scrolling.** The `.scroller` is opaque so Chromium scrolls it on its own layer and only
the new strip is redrawn. Source: `src/ui/styles.css` (`.scroller`), `src/repo.test.ts:35`.
Engine: HTML + Term.

**T9. Resize.** The page takes a new pane size at once, then at most every 100 ms during a drag,
the last size always landing; the frame box keeps the shown frame's size until a new frame
arrives (no squashing). Source: patch (`RESIZE_INTERVAL_MS`, `announceFrameSize`). Engine: Term.

**T10. Focus reporting.** Focus in/out drives status (`done`→`idle` on focus), notifications
(only when unfocused) and subagent auto-close (leaving resets "looking"). Source:
`src/main/main.ts:274-278`. Engine: Term.

**T11. Terminal theme colours.** Background, foreground and the 16-colour palette come from the
terminal (`onColors`); the page maps them to `--bg`, `--fg`, `--red` (ansi 1), `--green` (2),
`--yellow` (3), `--blue` (4) and picks `data-scheme` dark/light by relative luminance < 0.5.
Before the engine answers, the initial theme is: engine colours, else `CLAUDESAURUS_THEME`, else
(in Rex) Rex's plist (`Workspace.appearance`, `darkThemeID`/`lightThemeID`/`themeID`,
`Workspace.customThemes`) or a Ghostty-style theme file under `~/.config/rex/themes/`, else the
cached theme for that scheme in `<state>/theme.json`, else the dark fallback (25,23,36 on
224,222,244) when the system is dark, else the CSS light defaults. The theme is passed to the
page as `?theme=<json>` and to the window background. Source: `src/main/theme.ts`,
`src/main/page.ts:34-79`, `src/ui/theme.ts`, `src/ui/index.html:7-43`. Tests:
`src/main/theme.test.ts`. Goldens: every `*-dark` state. Engine: Term + HTML.

**T12. Clipboard.** Copy actions call `root.setClipboard(text)` (the terminal's clipboard).
Ctrl+C copies the page selection (or the textarea selection). Pasting text is native; pasting
images attaches them (K16). Source: `src/main/main.ts:683-689`. Engine: Term.

**T13. Popups denied.** `window.open` and target=_blank are denied (`onOpenWindow: "deny"`);
links are handled by the app (C33). Source: `src/main/page.ts:69`. Engine: Term.

**T14. Paint de-duplication.** Patched: when Chromium paints a frame both as shared memory and as
a whole-surface bitmap, the bitmap is held 150 ms and dropped if a shared frame follows. Source:
patch. Engine: Term.

## 4. Chat timeline

**C1. Welcome screen.** With no items: the standing dinosaur, "Claudesaurus", the session folder
(short path), the account label, the connecting detail while connecting, and the key hints
"/ commands · enter send · shift+enter new line · esc stop · ctrl+q quit". Source:
`src/ui/App.tsx:190-204`. Goldens: `welcome-light`, `welcome-dark`, `connecting`. Engine: HTML.

**C2. Short paths.** `/home/<u>` or `/Users/<u>` becomes `~`; more than three parts become
`…/<last two>`. Source: `src/ui/format.ts:27-31`. Engine: Logic.

**C3. User bubble.** Right-aligned bubble (`--mine` tint) with attached images above the text;
streamed user chunks with the same message id join; a chunk with only whitespace and no image is
dropped; leading whitespace trimmed. Source: `src/ui/components/Timeline.tsx:86-104`,
`src/ui/store.ts:208-235`. Golden: `notices-top`. Engine: HTML.

**C4. Assistant Markdown.** Agent chunks join while the message id stays the same; a new id
starts a new message. Rendered with react-markdown + GFM + math (C10-C17). Source:
`src/ui/store.ts:184-206`, `src/ui/components/Markdown.tsx:163-186`. Tests:
`src/ui/store.test.ts`. Golden: `markdown-*`. Engine: HTML.

**C5. Thoughts.** "Thinking…" while open, "Thought for 2.3s" when closed (or "Thought" when
replayed, untimed), chevron toggles the body (Markdown, quote style). A thought closes when any
other item arrives or the turn ends. Source: `src/ui/components/Timeline.tsx:41-61`,
`src/ui/store.ts:177-182`. Tests: `src/ui/invariants.test.ts` (Items). Golden: `notices-top`.
Engine: HTML.

**C6. Turn folding.** A finished turn (not the running one) folds everything except its prompt,
last assistant message, errors, notices, compactions, subagent cards, background commands,
written html/svg pages, and calls holding a prompt behind a "Worked for 6.4s" /
"You stopped after 3.6s" / "You stopped this response" / "Worked" row with a chevron; opening it
shows the rest. Under it a "N files changed +a −r" row sums all diffs in the turn (including
nested). Source: `src/ui/components/Timeline.tsx:239-369`. Tests:
`src/ui/components/Timeline.test.ts`, `src/ui/invariants.test.ts`. Goldens: `conversation`,
`tools-folded`, `notices`. Engine: HTML.

**C7. Tool runs.** Consecutive thoughts and ordinary tool calls form a run showing only the
latest (plus any holding a prompt) behind "+N previous tool calls" / "+N previous steps" (steps
when a thought is in it); "Show fewer tool calls" collapses. Spawn/message calls, background
commands and written pages break runs. Source: `src/ui/toolRuns.ts`,
`src/ui/components/Timeline.tsx:197-237`. Tests: `src/ui/toolRuns.test.ts`. Goldens:
`permission`, `tools-unfolded-top`. Engine: HTML.

**C8. Durations.** `formatDuration`: `<1000` → "Nms", `<60s` → "N.Ns", else "Mm Ss". Compact form
for the side panel: "Ns", "Mm Ss"/"Mm", "Hh Mm"/"Hh". Source: `src/ui/format.ts:3-20`.
Engine: Logic.

**C9. Working indicator.** While a turn runs: a walking dinosaur (12 fps), a dinosaur word
("Stomping…", "Fern-munching…" etc., random start, next word every 12 s), elapsed time, "esc to
stop". With reduced motion it redraws once a second with a still pose. While a turn runs the column
reserves `100cqh - 4rem` of bottom padding, so the sent prompt can sit at the top (C35). Source: `src/ui/components/Working.tsx`, `src/ui/components/Dinosaur.tsx:241`,
`src/ui/App.tsx:189`, `:209`. Golden: `permission`. Engine: HTML.

**C10. Math (KaTeX).** `$…$` inline, `$$…$$` display; `\(…\)` and `\[…\]` are converted; a
one-line `$$x$$` becomes a display block; dollar amounts like `$5` or `$1.2k` are escaped unless
a closing `$` follows that is not followed by a digit; code spans and fences are untouched.
Source: `src/ui/math.ts`, `src/ui/components/Markdown.tsx:154-161`. Tests: `src/ui/math.test.ts`.
Goldens: `conversation`, `markdown-table-math`. Engine: HTML.

**C11. Code blocks.** Header with the language (or "text") and a copy button; highlight.js
classes without auto-detection; tab size 4. Source: `src/ui/components/CodeBlock.tsx:60-117`.
Goldens: `conversation`, `markdown-table-math`. Engine: HTML.

**C12. Live html blocks.** A ` ```html ` block renders in a sandboxed iframe
(`allow-scripts allow-forms`, no same-origin) on a white page (`color-scheme:light`, 12 px margin,
15px/1.5 system-ui), with Rendered/Source tabs. The frame reports its height by `postMessage`;
height is clamped to 48-640 px (scrolls beyond). Scripts run (timers, canvas, CDN libraries).
Source: `src/ui/components/CodeBlock.tsx:6-39`, `:71-105`. Goldens: `conversation`,
`markdown-blocks`, `markdown-html-source`. Engine: HTML (needs a full JS engine).

**C13. svg blocks.** A ` ```svg ` block renders as an `<img>` of a data URL, with
Rendered/Source tabs. Source: `src/ui/components/CodeBlock.tsx:106-113`. Golden:
`markdown-blocks`. Engine: HTML.

**C14. Open-fence placeholder.** While a message streams, a last html/svg block whose fence is
not closed (closer at least as long as the opener, same character) shows "Writing HTML… N lines"
instead of the frame; a finished message renders it even if never closed. Source:
`src/ui/fence.ts`, `src/ui/components/Markdown.tsx:113-124`. Tests: `src/ui/fence.test.ts`.
Golden: `streaming-html`. Engine: HTML.

**C15. GFM.** Tables with alignment, task lists (disabled checkboxes), strikethrough, autolinks,
nested lists, blockquotes, rules, `<kbd>` and other raw HTML that survives `rehype-sanitize`
(default schema plus `language-*`/`math-*` classes, `data-fence`, `file:` image sources). Source:
`src/ui/components/Markdown.tsx:29-37`, `:154-161`. Golden: `markdown-top`. Engine: HTML.

**C16. Video images.** `![t](path.mp4|.m4v|.mov|.webm)` becomes a `<video controls playsInline
preload=metadata>`; absolute paths become `file://` URLs (each segment URI-encoded), relative
ones resolve against the session cwd; `http(s):`/`file:` kept; `~` paths and other schemes give
the "Cannot play NAME" card ("Give the full path to the file."). A decode failure says "It is not
a video this player can decode. Convert it to MP4 with H.264 video, or to WebM."; a video with no
video track says "It has sound but no video this player can decode, as with ProRes. ..."; a
missing file says "The file could not be opened. Check that it exists." It pauses when scrolled
out of view and never autoplays. Source: `src/ui/video.ts`, `src/ui/components/Markdown.tsx:40-94`,
`:142-152`. Tests: `src/ui/video.test.ts`. Golden: `markdown-blocks` (card only; see INDEX).
Engine: HTML (media decoding).

**C17. Images.** Other Markdown images render as `<img>`. Engine: HTML.

**C18. Tool card row.** Icon, label, optional badge, detail (mono for paths/commands), chevron
when there is a body, and right-aligned meta; the icon animates (`active`) while pending or in
progress or while its background command runs; a failed card is tinted. Labels by tool:
Read/Write/Edit (basename), Bash (description, else first command line), Search “pattern”, Find,
Fetch url, Web search, Agent (description, badge = subagent_type), Todo done/total, Skill, Shell
(non-Claude execute calls), kind-based Read/Edit/Search/Fetch, else the tool name with a wrench.
Source: `src/ui/components/ToolCall.tsx:158-236`, `:400-421`. Goldens: `tools-unfolded-top`,
`tools-unfolded-bottom`. Engine: HTML.

**C19. Bash body.** The command (words in spans) with a copy button, stdout, and stderr in the
error tone; output strips ANSI colour codes and shows 8 lines with "N more lines ⌄". Output comes
from `toolResponse.stdout/stderr`, else raw output, else content text with a code fence stripped;
a failed call's text is stderr. Meta: "Failed", duration when ≥10 ms and timed. Source:
`src/ui/components/ToolCall.tsx:131-141`, `:244-255`, `:344-373`. Tests: `src/ui/store.test.ts`
(terminal metadata). Golden: `tool-bash`. Engine: HTML.

**C20. Diffs.** Edit/Write/MultiEdit/NotebookEdit and any call with a diff show "+a −r" in the
meta and, opened, a line-numbered diff (marker `+`, `−`, space; first 16 rows, then "N more
lines"). Rows come from `toolResponse.structuredPatch` hunks when present, else from a line diff
of the ACP diff content. Source: `src/ui/components/ToolCall.tsx:47-129`, `:315-343`. Golden:
`tool-diff`. Engine: HTML.

**C21. Written page preview.** A Write of `.html/.htm/.svg` stays in view, and gets a
"Preview" / "Show diff" link that renders the written content in the sandboxed frame. Source:
`src/ui/components/ToolCall.tsx:265-268`, `:317-343`. Golden: `tool-write-preview`. Engine: HTML.

**C22. Nested agent calls.** Calls with `_meta.claudeCode.parentToolUseId` nest under their
parent (even if the child arrives first, it is kept under one card); the parent shows "N steps"
and, opened, the nested items (themselves foldable runs). Source:
`src/ui/store.ts:237-244`, `:379-393`, `src/ui/components/ToolCall.tsx:380-382`. Tests:
`src/ui/store.test.ts`, `src/ui/invariants.test.ts`. Golden: `tool-agent`. Engine: HTML.

**C23. Generic tool body.** Pretty-printed JSON input (unless self-describing: Read, Grep, Glob,
WebFetch, WebSearch, TodoWrite, Skill) and output; meta "N files"/"N lines" from the response.
Output is parsed from a string, MCP `{result:{content}}`, `{content}`, `{formatted_output}`,
`{result}` or `{output}`. Source: `src/ui/components/ToolCall.tsx:383-397`,
`src/shared/meta.ts:51-83`. Tests: `src/shared/meta.test.ts`, `src/ui/components/Subagents.test.ts`.
Golden: `tool-mcp`. Engine: HTML.

**C24. Unfinished calls fail at turn end.** When a turn ends, every call not completed/failed (at
any depth) becomes failed, except background commands; open thoughts close. Source:
`src/ui/store.ts:395-405`. Tests: `src/ui/invariants.test.ts`, `formal/Invariants/Items.lean`.
Engine: Logic.

**C25. Permission prompt.** A card under its tool call (or loose at the end if the call is
unknown): shield icon, the call's title (or "`<Agent>` wants to use a tool"), one button per
option with its number key, allow options primary. The pending call auto-expands. Answering
sends the option; the tool's start time resets when the prompt closes. Source:
`src/ui/components/Permission.tsx`, `src/ui/components/Timeline.tsx:124-133`, `:371-406`,
`src/ui/store.ts:537-555`. Tests: `src/ui/components/Timeline.test.ts`, `src/ui/store.test.ts`.
Goldens: `permission`, `permission-dark`. Engine: HTML.

**C26. Plan approval.** A `switch_mode` permission shows the plan's Markdown, and a feedback box
"Or tell `<Agent>` what to change, and press Enter" that rejects with that feedback, which is
sent as the next prompt once the stopped turn ends, ahead of the queue. Source:
`src/ui/components/Permission.tsx:9-48`, `src/ui/store.ts:696-699`, `:663-669`. Tests:
`src/ui/components/Permission.test.ts`, `src/ui/invariants.test.ts`. Golden: `plan-approval`.
Engine: HTML.

**C27. Auto-allowed claudesaurus tools.** Permission requests for `celebrate`, `spawn_subagent`,
`list_subagents`, `cancel_subagent`, `message_subagent`, `wait_for_background`, `ask_parent` are
answered `allow_once` without asking (recognised by Claude's `mcp__claudesaurus__` tool name, an
MCP `_meta.mcp` server/tool, or a title like `claudesaurus: celebrate`, `mcp.claudesaurus.x`,
`claudesaurus_x`); Claude sessions are also started with them in `allowedTools`. Source:
`src/main/agent.ts:174-178`, `:263-265`, `:601-627`. Tests: `src/main/claudesaurusTools.test.ts`.
Engine: Logic.

**C28. Question forms (elicitation).** A form card ("`<Agent>` has a question" or the message):
per field a label, then single choice (radio icons, title + description), multiple choice
(checkbox icons), text (password for Codex secrets), number/integer, or boolean (toggle);
defaults pre-filled; an option's `_claude/askUserQuestionOption.preview` Markdown shows under
the choices when picked; Submit is disabled while a required field is empty; Enter in a text
field submits; Skip declines. Answers leave blanks out. Source:
`src/ui/components/Question.tsx`. Tests: `src/ui/components/Question.test.ts`. Goldens:
`question-form`, `question-preview`. Engine: HTML.

**C29. Link questions.** A URL elicitation (http/https only; others are cancelled): the message,
the URL, "Open in browser" (accept: opens via R8, card stays with "Finish in your browser. This
closes once `<Agent>` sees you're done." and a Dismiss) and "Not now" (decline). The card closes
on the agent's `elicitation/complete`. Source: `src/ui/components/Question.tsx:250-296`,
`src/main/agent.ts:195-227`, `:542-561`. Golden: `question-link`. Engine: HTML.

**C30. Grok and Cursor questions.** `_x.ai/ask_user_question` and `cursor/ask_question` requests
are shown as forms (C28): one choice (multi if `multiSelect`/`allowMultiple`) per question, plus
an "Other" text box for Grok; replies are mapped back to each agent's format (PROTOCOL.md §3.4).
Source: `src/main/agentQuestions.ts`. Tests: `src/main/agentQuestions.test.ts`. Engine: Logic.

**C31. Notices.** ACP `notice` updates render as info/warning/error rows with an icon, bold
title and description. Source: `src/ui/components/Timeline.tsx:135-150`. Golden: `notices`.
Engine: HTML.

**C32. Errors.** Non-fatal errors are red rows in the timeline (and leave "switching"); a fatal
error replaces the bottom with "`<Agent>` stopped", the message in a `<pre>`, and "Type /agent to
switch to another agent, or press ctrl+q to quit and start claudesaurus again." Source:
`src/ui/App.tsx:211-222`, `src/ui/store.ts:581-598`. Golden: `failed`. Engine: HTML.

**C33. Links.** Clicking a link copies it (toast "Link copied"); a GitHub pull request URL instead
opens it in the side panel's PR tab (D6). Hover title "URL (click to copy)". Source:
`src/ui/components/Markdown.tsx:126-140`, `src/ui/store.ts:726-740`, `src/main/main.ts:686-689`.
README says the PR opens in a Rex split; the code opens it in the side panel. Golden:
`side-panel-pr`. Engine: HTML.

**C34. Compaction.** A compaction mark (one per id, later updates fill it): "Compacting the
conversation…", "Conversation compacted", "Compaction failed" (red), "Compaction cancelled",
with the error and a "Summary" `<details>`; streamed summary chunks append, a full summary
replaces them. Source: `src/ui/components/Timeline.tsx:35-39`, `:151-167`,
`src/ui/store.ts:314-373`. Tests: `src/ui/store.test.ts`. Goldens: `notices`, `notices-top`.
Engine: HTML.

**C35. Auto-follow and "Latest".** The view follows new content while within 24 px of the end;
scrolling up stops following and shows a "↓ Latest" chip above the composer that jumps back.
Sending a prompt scrolls that bubble to 16 px from the top. Follows on resize too. Source:
`src/ui/App.tsx:26-27`, `:138-183`, `:227-239`. Goldens: `conversation-jump-latest`,
`subagents-timeline`. Engine: HTML.

**C36. Toasts.** A centred toast for 1.8 s ("Copied", "Command copied", "Link copied", drawing
mode, "`<Agent>` takes it after this turn", main's toasts). Source: `src/ui/store.ts:632-636`,
`src/ui/App.tsx:243`. Golden: `conversation-copied-toast`. Engine: HTML.

**C37. Plan pill.** While a plan has unfinished entries: a chip above the composer with the
current entry's status icon, text and "done/total"; it opens a "Todo" popover listing entries
(completed, in progress, pending). `plan`, `plan_update` (items) and `plan_removed` update it.
Source: `src/ui/App.tsx:66-109`, `src/ui/store.ts:409-414`. Goldens: `permission`,
`plan-popover`. Engine: HTML.

**C38. Sign-in card.** See G9. Golden: `auth`. Engine: HTML.

**C39. Replayed history.** Messages arriving while a session loads history are untimed (no
durations, "Thought" without time) and start no turn; status reports nothing. Source:
`src/ui/store.ts:435`, `:481`, `src/main/background.ts:260`. Tests: `src/ui/store.test.ts`,
`src/main/status.test.ts`, `src/main/background.test.ts`. Engine: Logic.

## 5. Composer, slash commands, menus and chips

**K1. Textarea.** One auto-growing textarea (height fits content, scrolls past its CSS max),
autofocused; printable keys typed anywhere focus it. Placeholder: "Starting `<Agent>`…",
"Sign in to `<Agent>` above, or /agent to switch", "`<suggestion>` (Tab to use)", "Ask
`<Agent>` anything". Source: `src/ui/components/Composer.tsx:145-150`, `:341`, `:564-590`.
Goldens: `welcome-light`, `suggestion`. Engine: HTML.

**K2. Enter sends; Shift+Enter new line.** Enter sends (trimmed) text and images; ignored while
composing (IME). Sending works only when the phase is ready. Source:
`src/ui/components/Composer.tsx:363-384`, `:428-439`. Engine: Logic.

**K3. Queue.** While a turn runs (or the chat is switching), Enter queues the draft; queued drafts
list under the composer ("Queued", text or "Image", send-now ↵ and remove ×) and are sent one by
one as turns end (not after a cancelled turn). Source: `src/ui/store.ts:644-683`,
`src/ui/components/Composer.tsx:471-497`. Tests: `src/ui/invariants.test.ts` (Session). Golden:
`queue`. Engine: HTML + Logic.

**K4. Ctrl+Enter steers.** Sends now into the running turn (ACP `_session/steering`) when the
agent can steer; otherwise the draft goes first in the queue with toast "`<Agent>` takes it after
this turn". With an empty composer, Ctrl+Enter sends the first queued draft now. Source:
`src/ui/store.ts:644-656`, `src/ui/components/Composer.tsx:429-433`, `src/main/agent.ts:515-527`.
Engine: Logic.

**K5. Esc stops.** Esc cancels the turn (and every subagent spawned in it, and a self-started
background turn); with a menu open it closes the menu first; with a popover open it closes the
popover. Source: `src/ui/components/Composer.tsx:328-333`, `:423-443`,
`src/main/main.ts:636-640`. Engine: Logic.

**K6. Ctrl+C.** Copies the textarea or page selection; else stops a running turn; else clears
the input. Outside the textarea: copy selection, else stop. Source:
`src/ui/components/Composer.tsx:334-340`, `:444-454`. Engine: Logic.

**K7. Ctrl+D on an empty composer quits.** Source: `src/ui/components/Composer.tsx:455-458`.
Engine: Logic.

**K8. Number keys answer prompts.** With an empty composer, 1-9 picks that sign-in method or the
first pending permission's option. Source: `src/ui/components/Composer.tsx:387-399`.
Engine: Logic.

**K9. Tab takes the suggestion.** With an empty composer and an agent suggestion (from
`prompt_suggestions_update`, cleared when a turn starts), Tab fills it in. Source:
`src/ui/components/Composer.tsx:400-403`, `src/ui/store.ts:428-431`. Tests:
`src/ui/store.test.ts`. Golden: `suggestion`. Engine: Logic.

**K10. Send/stop button.** An up-arrow send button (disabled when empty), a filled-square stop
button while running with nothing typed; title "Queue message (ctrl+enter sends now)" while
running. Source: `src/ui/components/Composer.tsx:591-605`. Goldens: `welcome-light`,
`permission`. Engine: HTML.

**K11. Slash command menu.** Typing `/word` lists commands that start with it, then ones that
contain it, at most 10: local commands `new`, `clear`, `resume` (only if the agent can resume),
`restart`, `agent`, `model` (only if the agent has a model option), `patches`, `tiles`, `quit`,
then the agent's `available_commands_update` commands not shadowing a local one. Arrows move,
Enter runs the selection (only if the typed text is its prefix or the selection moved), Tab fills
it in (`/name `), Esc dismisses; clicking runs it. Commands with input fill instead of run.
Source: `src/ui/components/Composer.tsx:34-94`, `:404-427`. Tests:
`src/ui/components/Composer.test.ts`. Goldens: `slash-menu`, `slash-menu-filtered`. Engine: HTML.

**K12. Local commands.** `/new`, `/clear` new chat; `/quit`, `/exit` close; `/restart` (L9);
`/patches`, `/tiles` (T2); `/resume`, `/agent`, `/model` open their pickers; anything else is
sent to the agent as text. Source: `src/ui/components/Composer.tsx:363-384`. Engine: Logic.

**K13. `/resume` picker.** `/resume ` requests `session/list` for the cwd (paged, up to 20
pages), shows "Listing chats…", then up to 10 chats other than the open one, newest first,
titled (our stored title, else the agent's, else "Untitled chat") with "Nh ago" ages (largest
whole unit: y, mo, d, h, m, else "just now"); typing filters by all words in title or id; Enter
on a full session UUID resumes it directly. Empty states "No chats match", "No other chats in
this folder". Source: `src/ui/components/Composer.tsx:96-102`, `:242-272`,
`src/main/agent.ts:334-353`, `src/main/main.ts:311-323`, `src/ui/format.ts:33-48`. Tests:
`src/ui/components/Composer.test.ts`. Golden: `resume-menu`. Engine: HTML.

**K14. `/agent` picker.** `/agent ` (also the agent chip) requests the agent list and shows
"Listing agents…", then a 3-column grid of tiles (logo, name, "Current" on the active one) with
title "Switch agent: a new chat starts on the one you pick"; arrows move by row and column
(left/right wrap); typing filters by name and id first, then description; Enter or click
switches (K-switch = G6). "No agents match". Source: `src/ui/components/Composer.tsx:116-131`,
`:221-230`, `:273-278`, `:501-523`. Tests: `src/ui/components/Composer.test.ts`. Goldens:
`agent-menu-loading`, `agent-menu`, `agent-menu-filtered`. Engine: HTML.

**K15. `/model` picker.** `/model ` lists the model option's choices (name, description,
"Current"), filtered like agents; Enter or click sets it. "Choose a model", "No models match".
Source: `src/ui/components/Composer.tsx:231-241`, `:279-283`. Tests:
`src/ui/components/Composer.test.ts`. Golden: `model-menu`. Engine: HTML.

**K16. Image paste.** Pasting image files adds base64 attachments shown as thumbnails with ×;
they go with the next message as ACP image blocks before the text. Source:
`src/ui/components/Composer.tsx:133-143`, `:461-467`, `:547-563`, `src/main/agent.ts:389-405`.
Golden: `attachment`. Engine: HTML.

**K17. Drafts from outside.** A `draft` message (PR viewer handoff, `--draft-file`) is appended
to the composer (after two newlines if text is there) and focused; one arriving before the page
is ready waits. Source: `src/ui/components/Composer.tsx:181-187`, `src/main/main.ts:109`,
`:135-138`, `:617-620`. Engine: Logic.

**K18. Status bar.** Under the composer: the agent mark (button opening `/agent`), model chip
(bold), effort chip, mode chip, other options in a settings popover, the cwd (short path,
hidden under 30rem width), and the context ring. Source:
`src/ui/components/Composer.tsx:608-631`. Goldens: `welcome-light`, `other-agent`. Engine: HTML.

**K19. Model chip.** Shows the current choice's name; popover titled with the option name, rows
with a check on the current one, name and description; choosing sets it and closes. Any option
of category `model`. Source: `src/ui/components/ConfigChips.tsx:41-90`. Golden: `chip-model`.
Engine: HTML.

**K20. Effort chip.** Shows the level's name in a colour that runs from blue (lowest) to red
(highest) in OKLCH (`oklch(0.66 0.17 h)`, h = 235 − 210·fraction), "default" uncoloured; the
popover is a slider with dots per level; a change commits 250 ms after the last move and shows
the dragged value for up to 3 s until the agent answers. Source:
`src/ui/components/EffortChip.tsx`. Tests: `src/ui/components/EffortChip.test.ts`. Golden:
`chip-effort`. Engine: HTML.

**K21. Mode chip.** The `mode` category option as a select chip. Source:
`src/ui/components/ConfigChips.tsx:32-39`, `:138-152`. Golden: `chip-mode`. Engine: HTML.

**K22. More settings.** Remaining options in a popover of segmented controls; boolean options as
Off/On; select options with exactly `off`/`on` values shown Off then On. Source:
`src/ui/components/ConfigChips.tsx:22-27`, `:92-136`. Tests:
`src/ui/components/ConfigChips.test.ts`. Golden: `chip-settings`. Engine: HTML.

**K23. Context ring.** A ring filled to used/size (min 2% when non-zero) with the percentage;
muted under 75%, yellow from 75%, red from 90%; popover "Context window", "N% full", a meter,
"Xk used" and "Yk left of Zk", or "Shows after `<agent>`'s next reply". Token format: `1.2M`,
`71.0k`, plain under 1000. Restored from `sessions.json` when a session loads (S3). Source:
`src/ui/components/ConfigChips.tsx:154-214`, `src/ui/format.ts:22-25`, `src/main/main.ts:432-441`.
Golden: `chip-context`. Engine: HTML.

**K24. Popovers.** Open above their chip, left- or right-aligned; close on outside pointer down or
Esc (captured before other handlers). Source: `src/ui/components/Popover.tsx`. Engine: HTML.

**K25. Menu row scrolling.** The selected menu row scrolls into view. Source:
`src/ui/components/Composer.tsx:530`. Engine: HTML.

**K26. Config changes.** Choosing a value sends `session/set_config_option` (boolean values with
`type:"boolean"`); the answer's options replace the chips; a failure is "Could not change
`<id>`: ...". `config_option_update` and `current_mode_update` updates apply too. Source:
`src/main/agent.ts:432-447`, `src/ui/store.ts:415-427`. Engine: Logic.

**K27. Looked-at signal.** Pointer down/move, wheel or keydown sends `looked` at most every 5 s
(used by auto-close, M15). Source: `src/ui/main.tsx:26-34`. Engine: Logic.

**K28. Disabled sending.** Nothing is sent outside the ready phase; `/agent`, `/restart`, `/quit`
work in any phase. Source: `src/ui/components/Composer.tsx:363-370`. Engine: Logic.

**K29. Switching guard.** `/new`, `/resume`, `/agent` cancel a running turn, mark the chat
switching, and queue (not send) drafts until the new session arrives. Source:
`src/ui/store.ts:638-642`. Tests: `src/ui/invariants.test.ts`. Engine: Logic.

**K30. Agent switch keeps the queue.** Queued drafts survive `connecting` and new sessions.
Source: `src/ui/store.ts:450-482`. Tests: `src/ui/invariants.test.ts`. Engine: Logic.

## 6. Sessions and persistence

**S1. New session.** `session/new` with cwd, the claudesaurus MCP server, Claude's
`allowedTools` meta, and the system prompt when the agent takes one. Source:
`src/main/agent.ts:259-332`. Engine: Logic.

**S2. Loading a session.** `session/load` with the same; the page is told first
(`loadingHistory: true`), then gets the replayed updates, `historyLoaded`, the config options and
the stored usage. Source: `src/main/agent.ts:312-324`, `src/main/main.ts:432-441`. Engine: Logic.

**S3. `sessions.json`.** Per session: agent id, title (the agent's `session_info_update` title,
else the first message collapsed to one line and clipped to 80), last usage (`used`, `size`) and
`updatedAt`; written atomically 1 s after a change, merged with other running copies' entries,
newest 500 kept. Used for `/resume` titles and ages, `--resume`'s agent, the subagent session
name and the usage ring. Source: `src/main/sessionStore.ts`, `src/main/main.ts:325-332`,
`:390-397`. Tests: `src/main/sessionStore.test.ts`. Engine: Logic.

**S4. Replay of earlier messages to a reloaded page.** Main keeps every non-transient message
since the last session and resends it when the page says `ready`, then the subagent and
background lists. Source: `src/main/main.ts:59-68`, `:400`, `:614-624`. Engine: Logic.

**S5. Prompts wait their turn.** Prompts are serialised; one queued for a session that has since
changed is dropped with "A message waiting for the last turn was not sent, since the chat
changed." Source: `src/main/agent.ts:67`, `:407-430`. Engine: Logic.

**S6. Settings file.** `~/.config/claudesaurus/settings.json`: `drawing` (`tiles`|`patches`),
`agent` (last picked), `mode` (`default`|`auto`); invalid values fall back per field. Source:
`src/main/settings.ts`. Tests: `src/main/settings.test.ts`. Engine: Logic.

**S7. Default auto mode.** With `settings.mode: "auto"` and no `--mode`, a new session switches to
the agent's rank-3 mode (auto/agent), else rank 4, within any ceiling. Source:
`src/main/agent.ts:295-298`, `src/main/modes.ts:30-42`. Tests: `src/main/modes.test.ts`.
Engine: Logic.

**S8. Cancel.** `session/cancel` notification; pending permissions resolve `cancelled` and
questions `cancel`. Source: `src/main/agent.ts:119-133`, `:528-532`. Engine: Logic.

**S9. Self-started turns.** Agent output with no prompt running (and not replaying) is shown as a
turn (`turnStarted`), which ends on a Claude `usage_update` with a cost, Grok's
`turn_completed` (prompt id `task-completed-*`), or 120 s of quiet. Source:
`src/main/background.ts:290-309`. Tests: `src/main/background.test.ts`. Engine: Logic.

**S10. Account label.** `auth/status_update` notifications give the active account's label (e.g.
"Claude Max"), shown on the welcome screen. Source: `src/main/agent.ts:234-246`. Engine: Logic.

**S11. Debug capture and replay.** See O1, O2.

## 7. Agents: registry, launch, sign-in, modes

**G1. Supported agents.** Exactly: Claude (`claude-acp`, alias `claude`), Codex (`codex-acp`,
`codex`), Grok (`grok-build`, `grok`), Cursor (`cursor`), Antigravity (`antigravity-acp`,
`antigravity`), OpenCode (`opencode`), Kiro (`kiro`), Muse Code (`muse-code`, `muse`), Pi
(`pi-acp`, `pi`). Names resolve case-insensitively to ids; others are refused: "Claudesaurus does
not run X. Use one of claude, codex, ...". Source: `src/main/registry.ts:9-37`, `:120-123`.
Tests: `src/main/registry.test.ts`, `formal/Invariants/Registry.lean`. Engine: Logic.

**G2. Claude built in.** Claude runs `node <claude-agent-acp>/dist/index.js` from the app's own
dependency, no network. Source: `src/main/launch.ts:23-28`, `src/main/main.ts:448-452`.
Engine: Logic.

**G3. ACP registry.** Fetches `https://cdn.agentclientprotocol.com/registry/v1/latest/registry.json`
(8 s timeout), keeps it in `~/.cache/claudesaurus/registry.json` for offline use; entries with
unsafe id/version (`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`) or duplicates are dropped. Errors:
"Could not fetch the ACP registry (...), and none is cached.", "The ACP registry no longer lists
X.", "X publishes no build for this computer." Source: `src/main/registry.ts:39-152`,
`src/main/launch.ts:29-35`. Tests: `src/main/registry.test.ts`. Engine: Logic.

**G4. Distributions.** Binary for the platform (`darwin|linux|windows`-`aarch64|x86_64`, `-musl`
on musl Linux) first, then npx (`npx --yes <package> <args>`, npx beside node), then uvx. Source:
`src/main/registry.ts:83-118`, `src/main/launch.ts:36-59`. Tests: `src/main/registry.test.ts`.
Engine: Logic.

**G5. Binary install.** Downloaded once to `~/.cache/claudesaurus/agents/<id>/<version>/`,
progress "Downloading X V… 45%" every 5%, "Checking X…" (SHA-256), "Unpacking X…" (`unzip -q -o`
or `tar -xzf`/`-xjf`, keeping symlinks; a raw binary is made executable), marked with
`.claudesaurus-installed`. The command must stay inside the folder. Source:
`src/main/install.ts`. Tests: `src/main/install.test.ts`. Engine: Logic.

**G6. Switching agents.** `/agent` picks dispose the current agent process, start the new one
with a fresh session, and save it as the default agent for later runs. `--agent` is for one run.
Source: `src/main/main.ts:664-671`. Tests: `src/ui/store.test.ts`. Engine: Logic.

**G7. Connecting screen.** "connecting" with progress details ("Reading the ACP registry…",
"Starting X, which npx may first download…", "Starting X…", download progress). Source:
`src/main/agent.ts:460-486`, `src/main/launch.ts:30`, `:48`. Golden: `connecting`. Engine: HTML.

**G8. Agent features.** resume = `loadSession` and `sessionCapabilities.list`; steer =
`_meta.steering.supported`; systemPrompt = `sessionCapabilities.systemPrompt`; embeddedContext =
`promptCapabilities.embeddedContext`. Source: `src/main/capabilities.ts:10-19`. Tests:
`src/main/capabilities.test.ts`. Engine: Logic.

**G9. Sign-in.** On a `-32000` auth error with auth methods, the page shows "Sign in to X" with
"X needs you to sign in before it can start. Pick how:" (or a status), numbered method buttons,
"Try again", and a copyable command. Agent methods call `authenticate` ("Signing in with M.
Finish in the browser window that opens."); terminal methods open a Rex pane below (R7, "Sign in
in the pane that opened below this one. This carries on when it closes.") or, outside Rex, show
the shell command ("Run this in a terminal to sign in, then choose Try again."). Failures:
"Still not signed in: ...", "The sign-in pane closed without signing in.", "Could not sign in:
...". Source: `src/main/agent.ts:355-387`, `:449-512`, `src/ui/App.tsx:29-64`. Tests:
`src/main/terminalAuth.test.ts`, `src/ui/store.test.ts`. Golden: `auth`. Engine: HTML + Logic.

**G10. Shell quoting of sign-in commands.** Words outside `[\w@%+=:,./-]` are single-quoted;
env vars as `K=V` prefixes, or `env 'K=V'` when a name is not an identifier; a program name with
`=` is quoted. Source: `src/main/agent.ts:661-673`. Tests: `src/main/invariants.test.ts`
(Shell), `formal/Invariants/Shell.lean`. Engine: Logic.

**G11. Agent exit.** "X exited (code N)." plus the last 6 lines of stderr (last 4000 bytes kept);
"Could not start X: ..."; "Could not start a X session: ...". Fatal. Source:
`src/main/agent.ts:148-168`, `:480-485`. Golden: `failed`. Engine: Logic.

**G12. Mode ladder.** Ranks: plan, read-only 0; default 1 (unknown modes count as 1);
acceptEdits, auto_edit, autoEdit, workspace-write 2; auto, agent 3; bypassPermissions,
agent-full-access, full-access, yolo 4. Source: `src/main/modes.ts:4-20`. Tests:
`src/main/modes.test.ts`. Engine: Logic.

**G13. Mode ceiling.** A subagent started with `--mode-ceiling N` lowers its mode, before its
first prompt, to the broadest choice at or under N (or the narrowest if none is). Source:
`src/main/modes.ts:44-52`, `src/main/agent.ts:299-300`. Tests: `src/main/modes.test.ts`.
Engine: Logic.

**G14. Environment hygiene.** Agent processes get the environment minus `OSC7577_TOKEN`,
`CLAUDESAURUS_THEME` and `ELECTRON_*`, `PIXEL_*`, `CHROME_*`. Source: `src/main/main.ts:58`,
`:467-476`. Engine: Logic.

**G15. Agent logos.** LobeHub icons per agent (`src/ui/agents/*.svg`, id with `-acp`, `-build`,
`-code` removed); grok, cursor, opencode and pi are drawn as masks in the foreground colour; an
unknown agent gets its initial. Source: `src/ui/components/Subagents.tsx:93-119`. Goldens:
`agent-menu`, `subagents-timeline`. Engine: HTML.

**G16. Note for agents without a system prompt.** See P2.

## 8. The claudesaurus MCP server, subagents, worktrees, background work

**M1. MCP server.** Every session gets an stdio MCP server `claudesaurus` (`node dist/mcp.cjs`,
JSON-RPC lines) with `CLAUDESAURUS_CHAT_SOCKET` and `CLAUDESAURUS_SUBAGENT`. It answers
`initialize`, `ping`, `tools/list`, `tools/call`; other methods get `-32601`. Each call is
forwarded to the chat socket; answers come back as text content (`isError` on refusal). Source:
`src/main/mcpServer.ts`, `src/main/main.ts:488-498`. Engine: Logic.

**M2. `celebrate`.** Plays the party (X2). Returns "The chat is celebrating." Source:
`src/main/mcpServer.ts:43-50`, `:198-206`. Golden: `celebration-*`. Engine: Logic.

**M3. `spawn_subagent`.** Starts another Claudesaurus with the given or same agent (and the
parent's model when no agent is named) in a Rex pane, with the task as its first prompt, the
`--result-file`, `--parent-block` and `--mode-ceiling`. Returns "Started subagent block:…: X is
working on "T" in its own Rex pane. … When it finishes, the chat sends you its reply in a
<subagent-update> message. Do not wait for it, sleep or poll list_subagents…". Needs Rex
("Subagents need Claudesaurus running in Rex.") and a supported agent. Source:
`src/main/subagents.ts:737-781`. Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M4. Subagents' Rex session.** The first subagent opens a new Rex session "Subagents · <chat
title or folder, 40 chars>" with one window per subagent named after its title; later ones are
`rex run` into it unfocused; it is renamed with the chat; once no subagent is live, nothing is
opening and its windows are gone, it is killed. A restored chat finds its session again from a
live subagent pane. Source: `src/main/subagents.ts:416-417`, `:593-667`, `:845-847`,
`:862-881`. Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M5. Status from Rex.** `program_status_changed` events (and `program_status` block calls every
5 s while any is live, preferring the record of the agent's app, newest `updated_at`) map to
statuses: working/blocked live; done or idle-after-work → done (or asking if it asked);
error → failed with the message; pane closed → closed (if live). A cancelled subagent ignores
status until its turn is over. Source: `src/main/subagents.ts:70-104`, `:155-167`, `:523-584`.
Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M6. `<subagent-update>` wake-ups.** 1.5 s after a subagent finishes, is blocked or asks, the
parent gets one message with each one's outcome and last reply (file contents, clipped to 6000)
or question; delivered as a prompt when idle, steered when running and steerable, else after the
turn (not after a cancelled turn). Source: `src/main/subagents.ts:195-227`, `:484-497`,
`src/main/main.ts:170-187`. Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M7. Subagent cards.** A spawn call renders as a card: logo, title, agent name, branch chip
(without `claudesaurus/`), activity (or first reply line, 120 chars), status dot and label
(Starting, Working, Needs you, Asking, Done · 3m 8s, Failed, Stopped, Closed) and "Open ↗" when
reachable; clicking focuses the pane, reopening it if gone. A spawn that failed shows its error.
Source: `src/ui/components/Subagents.tsx:76-169`. Tests: `src/ui/components/Subagents.test.ts`.
Golden: `subagents-timeline`. Engine: HTML.

**M8. Update rows.** `<subagent-update>` user messages render as rows "Reply from T", "Needs
you: T", "Question from T" (with the question), "Result of T", with icon and status colour,
clickable to the pane. Source: `src/ui/components/Subagents.tsx:171-242`. Tests:
`src/ui/components/Subagents.test.ts`. Golden: `subagents-updates`. Engine: HTML.

**M9. `message_subagent`.** Sends text to a subagent's chat socket (steered into its turn, or a
new turn); if its pane is gone it reopens it with `--resume <its session> --prompt-file` (the
text wrapped in `<parent-message>`). Closed subagents refuse. Renders as "Message to T" /
"Could not message T" with the text. Source: `src/main/subagents.ts:799-820`, `:691-719`,
`src/ui/components/Subagents.tsx:289-312`. Golden: `subagents-timeline`. Engine: Logic + HTML.

**M10. `cancel_subagent` and Esc.** Sends Esc to the pane (`rex send-key ... escape`) and marks it
cancelled; Esc in the parent stops every subagent started in the stopped turn. Source:
`src/main/subagents.ts:721-734`, `:821-833`. Engine: Logic.

**M11. `list_subagents`.** "- T (Agent, status) id", the question, and the last reply indented.
"This chat has started no subagents." Source: `src/main/subagents.ts:834-844`. Engine: Logic.

**M12. `ask_parent` (subagents only).** Sends the question to the parent's socket (found by the
parent block in the sockets dir); the parent marks the subagent asking and wakes with "Subagent
"T" (A, id) asks: …". Errors: "You were not started as a subagent.", "The agent that started you
is not running any more.", "The agent that started you no longer lists you as its subagent."
Source: `src/main/main.ts:142-150`, `src/main/subagents.ts:782-798`. Tests:
`src/main/chatSocket.test.ts`. Engine: Logic.

**M13. Parent messages.** A `<parent-message>` arrives in the subagent as a turn and renders as
a "From parent" card with Markdown. Source: `src/main/main.ts:131-134`,
`src/ui/components/Subagents.tsx:274-287`. Golden: `subagents-updates`. Engine: HTML.

**M14. Subagent reply recording.** A subagent's last message of each turn (text after its last
tool call) is written to the result file, and its session id to `<file>.session`. Source:
`src/main/main.ts:231-255`. Engine: Logic.

**M15. Auto-close.** A subagent pane quits 4 s after its turn ends, unless: the user looked at it
in the last minute (pointer, wheel, key; focus alone does not count; leaving resets it), wrote
in it, the turn failed, it awaits a parent answer, it has live subagents, pending updates or a
waited background command, or the agent cannot resume. Reopened panes get a minute. Source:
`src/main/autoClose.ts`, `src/main/main.ts:198-207`. Tests: `src/main/autoClose.test.ts`.
Engine: Logic.

**M16. Subagent persistence.** The list is saved per session to
`<state>/subagents/<session>.json` and restored with the session; old `watch_command` entries
are dropped. Source: `src/main/subagents.ts:419-442`. Tests: `src/main/subagents.test.ts`.
Engine: Logic.

**M17. Worktree isolation.** `isolation: "worktree"` takes a git worktree from the pool
`<state>/worktrees/` (realpath) under a lock dir, on a new branch `claudesaurus/<slug>-<4 random>`
made from HEAD (`--no-track`), reusing a free pool worktree (no occupant pane alive, claim older
than 10 min or released, on a branch or a commit some ref contains, no uncommitted changes) or
adding `<repo>-<name>`; extra free ones beyond two spares are removed; vanished folders are
pruned; merged `claudesaurus/*` branches are deleted. The subagent works in the same relative
folder. Non-git folders refuse: "isolation: worktree needs the chat's folder to be in a git
repository." Source: `src/main/subagents.ts:229-385`. Tests: `src/main/subagents.test.ts`.
Engine: Logic.

**M18. Worktree reclaim.** A reopened worktree subagent gets its worktree back on its branch
(re-adding it with `-f` if deleted), unless another holds it or it is dirty: "T cannot be
reopened now: another subagent is using its git worktree W, or left uncommitted changes there.
...". Source: `src/main/subagents.ts:387-412`. Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M19. Background commands.** Commands that outlive their tool call are tracked: Claude Bash calls
that complete with their terminal open (task id from `toolResponse.backgroundTaskId`), Codex
commands still running when the turn ends, Grok's `_x.ai/task_backgrounded`. Their cards stay
out of runs and folds, with meta "In the background" / "Waiting on it" / "Ran in the background ·
1.2s". Output keeps the last 8000 characters. Source: `src/main/background.ts:1-396`,
`src/ui/components/ToolCall.tsx:257-263`. Tests: `src/main/background.test.ts`. Golden:
`subagents-timeline`. Engine: Logic + HTML.

**M20. `wait_for_background`.** Marks commands by id, task id, an id printed in their output, or
the exact command line; answers "Waiting on X. You will be woken when each exits; do not sleep
or poll.", "Already finished: X. Read their output now.", or lists candidates ("No running
command matches ..."). `waiting:false` unmarks. Source: `src/main/background.ts:224-247`,
`:363-385`. Tests: `src/main/background.test.ts`. Engine: Logic.

**M21. `<background-update>` wake-ups.** When a waited command exits, an agent that does not wake
itself gets "Command "L" (id) exited with code N. The end of its output:\n\n<last 40 lines>"
(or "finished", "It printed nothing."); one that does is woken by its agent and the chat sends
the update only if no turn started within 10 s. Renders as "Finished: L exit N" rows. Held status
"Waiting on L". Source: `src/main/background.ts:128-136`, `:207-222`, `:388-393`,
`src/ui/components/Subagents.tsx:244-272`. Tests: `src/main/background.test.ts`. Golden:
`subagents-updates`. Engine: Logic + HTML.

**M22. Chat socket and discovery.** Each chat listens on a Unix socket in a temp dir and records
it in `<state>/sockets/<block>`; parents and subagents find each other through it, even across
restarts; a record is removed only if it is still its own. Source: `src/main/chatSocket.ts`.
Tests: `src/main/chatSocket.test.ts`. Engine: Logic.

**M23. Subagent focus/reopen.** Clicking a card or panel row: if the pane exists (`rex block
inspect` not failing with code 3 "not found") focus it, else reopen it (M9) and focus. Source:
`src/main/subagents.ts:240-247`, `:853-861`. Tests: `src/main/subagents.test.ts`. Engine: Logic.

**M24. Subagent prompt and reply files.** Tasks are written to
`$TMPDIR/claudesaurus-subagent-*/prompt-*/prompt.md` and read (then deleted) by the subagent;
replies to `reply.md` beside it. Source: `src/main/subagents.ts:189-193`, `:740-748`,
`src/main/rexPanes.ts:117-126`. Engine: Logic.

**M25. Subagent system prompt.** See P3.

**M26. PR checkout worktrees.** See V17.

**M27. treehouse slots.** A `treehouse` slot inside the pool folder is never reused or removed
(only `claudesaurus`-made worktrees directly in the pool are considered). Source:
`src/main/subagents.ts:343-349`. Tests: `src/main/subagents.test.ts` ("a treehouse slot...").
Engine: Logic.

## 9. System prompt note

**P1. Display guide.** Every session appends `SYSTEM_PROMPT_APPEND` (what the chat renders,
answer "show me" with an html block, no browser, video, html rules, Preview link, `celebrate`,
the subagent rules, waiting on background commands). Source: `src/main/systemPrompt.ts:1-46`.
Engine: Logic.

**P2. First-message fallback.** An agent without system prompt support gets the note with its
first message: as an embedded resource `claudesaurus://display-guide` (text/markdown) when it
supports embedded context, else as text followed by `\n\n---\n\n`. Source:
`src/main/agent.ts:389-405`. Engine: Logic.

**P3. Subagent note.** Subagents (`--result-file`) also get `SUBAGENT_PROMPT_APPEND`. Source:
`src/main/systemPrompt.ts:48-52`, `src/main/main.ts:485-487`. Engine: Logic.

## 10. Pull request viewer

The viewer is a port of T3 Code's (`src/pr`, MIT). It runs standalone (`claudesaurus pr`) or
framed in the chat's side panel (D6).

**V1. `claudesaurus pr [PR]`.** PR is `15`, `#15`, `owner/repo#15` or a github.com pull URL
(anything after the number allowed); without one, `gh pr view --json url --jq .url` on the
branch. A bare number resolves the repository with `gh repo view --json nameWithOwner`. Errors
print "claudesaurus pr: ..." and exit 1 ("This branch has no pull request. Name one: ...",
""X" is not a pull request. ...", "Could not tell which GitHub repository DIR is (...)...").
Source: `src/main/prViewer.ts:21-60`, `src/main/pr/target.ts`. Tests:
`src/main/pr/target.test.ts`. Engine: Logic.

**V2. gh transport.** All GitHub access is `gh` (REST via `gh api`, GraphQL via `gh api graphql
--input -`, `gh pr ...`) with prompts, update notices, spinner and colour off, 60 s timeout, 32 MB
cap. Failures read as advice: not signed in, rate limit, gh missing, timeout, else "GitHub:
<stderr>" (300 chars). Source: `src/main/pr/gh.ts`. Tests: `src/main/pr/target.test.ts`.
Engine: Logic.

**V3. Header.** Repository and coloured #number (copies the link), state tone, title (click to
edit, Enter saves via GraphQL, Esc cancels; "The title could not be saved"), author and
"updated 3h ago", base ← head branches (head copyable, "Branch name copied"), base freshness
warning (V5), diff stat (files, +, −). It condenses into one line as the body scrolls. Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:249-960`. Goldens: `pr-summary`,
`pr-summary-dark`. Engine: HTML.

**V4. Primary action.** Merge (with confirmation "Merge pull request?"), "Ready for review" on a
draft, "Resolve" handoff when conflicting; hidden when not open or not permitted. Success and
failure toasts per action (`ACTION_COPY`). Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:96-139`, `:440-480`, `:1170`.
Engine: HTML + Logic.

**V5. Base freshness.** When the head is behind the base: a warning with "Update branch" /
"Update with rebase" (`gh pr update-branch [--rebase]`). Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:186-247`,
`pullRequestDetail.logic.ts:341`. Golden: `pr-summary` (warning icon). Engine: HTML.

**V6. Actions menu.** "…" menu: Ready for review / Convert to draft, auto-merge on/off
(confirmation "Enable auto-merge?"), merge method (merge/squash/rebase, only those the repository
allows), close / reopen (confirmation "Close pull request?"). Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:620-760`. Golden: `pr-actions-menu`.
Engine: HTML.

**V7. Check out.** "Check out" menu: "In a separate worktree" (pool worktree, V17) or "In this
repository" (`gh pr checkout` here), then a chat opens there; toasts "Preparing the pull request
checkout...", "Checked out" (On `branch`, with a chat open in DIR), "Checked out, but not on the
latest commits", "Could not check out the pull request". Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:360-430`, `:780-830`,
`src/main/prIpc.ts:23-85`. Engine: HTML + Logic.

**V8. Ask / Explain.** "Ask a question" and "Explain this PR" hand a prompt to a chat: the chat
that framed the viewer (added to its composer after any text, focus moves there; toast "Added to
the composer") or a new chat in a split beside the viewer. Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:640-670`,
`pullRequestDetail.logic.ts:303-331`, `src/main/prIpc.ts:125-150`, `src/main/prViewer.ts:81-91`.
Engine: Logic.

**V9. Tabs.** Summary, Timeline, Code in a bottom bar; each tab mounts on first visit and keeps
its scroll; the bar shows checks state ("1 of 3 running") on Summary. Source:
`src/pr/components/pullRequest/PullRequestDetailPanel.tsx:141-150`, `:1000-1160`. Goldens:
`pr-summary`, `pr-timeline`, `pr-code`. Engine: HTML.

**V10. Summary tab.** Reviewers (avatars; request more with the picker, V15), labels (coloured
dots), comment count, the description (Markdown, editable by those who may, "Describe this pull
request"), reactions, checks (grouped, newest run of each, named by workflow; popover with
status, description and link; "No checks reported."), the conversation (comments, reviews with
"Approved"/"Changes requested" etc., outdated or resolved threads, editing your own comments) and
a comment box "Leave a comment". Source: `src/pr/components/pullRequest/PullRequestSummaryTab.tsx`,
`pullRequestPresentation.tsx`. Tests: `src/main/pr/mapping.test.ts`. Golden: `pr-summary`.
Engine: HTML.

**V11. Timeline tab.** Opened, commits (with stats and authors; a commit opens its diff in Code),
reviews and comments in order, newest or oldest first, "Open activity on host". Source:
`src/pr/components/pullRequest/PullRequestTimelineTab.tsx`, `pullRequestDetail.logic.ts:61-182`.
Tests: `src/pr/invariants.test.ts`, `formal/Invariants/PullRequest.lean`. Golden:
`pr-timeline`. Engine: HTML.

**V12. Code tab.** The diff via `@pierre/diffs` with Shiki highlighting in a worker: file list
ordered by tier (`pullRequestFileOrder.logic.ts`), each file collapsible with +/− stats, stacked
or split view, line wrapping, expand/collapse all, expandable context (loads both file versions
with `gh api .../contents`, 1 MB cap, binary refused), a scope menu "All commits" or one commit,
paging of large diffs ("Loading more files...", omitted files listed), withheld parts noted.
Source: `src/pr/components/pullRequest/PullRequestCodeTab.tsx`, `src/pr/lib/diffRendering.ts`,
`src/main/pr/github.ts:128-191`, `:254-285`. Tests: `src/pr/invariants.test.ts`,
`src/main/pr/mapping.test.ts`. Goldens: `pr-code`, `pr-code-diff`, `pr-code-split`.
Engine: HTML.

**V13. Line comments and review.** Click a line number or drag over several to write a comment;
comments gather into a pending review; "Review" submits it as Comment, Approve or Request changes
(the author may not approve their own), with a summary. Only on "All commits". Source:
`src/pr/components/pullRequest/PullRequestCodeTab.tsx:590-760`, `PullRequestReview.tsx`,
`src/pr/reviewCommentContext.ts`. Tests: `src/main/pr/mapping.test.ts`. Engine: HTML.

**V14. Review threads.** Threads under their lines; reply, resolve/unresolve; threads not on the
current diff are listed apart. Source: `PullRequestCodeTab.tsx:850-870`, `PullRequestReview.tsx:250-340`.
Engine: HTML.

**V15. Reviewer picker.** Search people and teams with access, already-requested marked, the
author never offered; needs write access. Source: `PullRequestReviewerPicker.tsx`,
`src/main/pr/github.ts:346-371`. Tests: `src/main/pr/mapping.test.ts`. Engine: HTML.

**V16. Reactions.** Eight GitHub reactions on the PR and comments; toggling; the viewer is left
out of "who reacted". Source: `PullRequestReactions.tsx`, `src/main/pr/github.ts:337-345`.
Tests: `src/main/pr/mapping.test.ts`. Engine: HTML.

**V17. Checkout worktrees.** "In a separate worktree" claims a detached pool worktree named
`pr-<n>-<rand>`, runs `gh pr checkout N -R repo` there; if the branch is already checked out in
another pool worktree it uses that one. The worktree is held by every chat opened in it (pane
file) and freed when they close. It verifies the folder is a checkout of that repository and
reports whether HEAD equals the PR head. Source: `src/main/prIpc.ts:23-85`, `:125-136`. Tests:
`src/main/subagents.test.ts` ("a pull request checkout is detached in the pool...").
Engine: Logic.

**V18. Fix handoffs.** Failing checks and review findings offer "Fix in a chat"/"Fix in this
chat", "Fix findings ...", "Resolve conflicts ..." handoffs with prompts built from the detail.
Source: `pullRequestDetail.logic.ts:32-38`, `:184-301`. Engine: Logic.

**V19. Ask on selected lines.** "Ask" on selected diff lines hands a question with the lines as a
fenced diff. Source: `PullRequestDetailPanel.tsx:470-476`, `src/pr/reviewCommentContext.ts`.
Engine: Logic.

**V20. Refresh.** Queries refresh on window focus and after actions; "update-branch" refreshes
everything. Source: `src/pr/lib/prApi.ts:155-185`. Engine: Logic.

**V21. Loading and failure states.** Ghost skeletons per tab; "Could not load ..." states.
Source: `pullRequestPresentation.tsx:265-409`. Engine: HTML.

**V22. Toasts.** Loading/success/warning/error toasts (bottom). Source: `src/pr/components/ui/index.tsx`.
Engine: HTML.

**V23. Keyboard.** Ctrl+Q quits; framed: Cmd/Ctrl+. toggles the side panel, Esc (outside an
editable field) asks the chat to close a narrow overlay. Source: `src/pr/main.tsx:27-55`.
Engine: Logic.

**V24. Theme.** Same terminal theme as the chat, via `?theme` and, when framed, `postMessage`
theme events. Tailwind styles map to the shared surface variables. Source: `src/pr/styles.css`,
`src/ui/theme.ts:76-93`. Golden: `pr-summary-dark`. Engine: HTML.

**V25. Resume.** The standalone viewer reports `{kind:"pr", target:"owner/repo#N"}` (R10).
Source: `src/main/prViewer.ts:47-60`. Engine: Logic.

**V26. PR state to tab icon.** Framed, the viewer reports open/draft/merged/closed so the side
panel tab shows the matching icon. Source: `PullRequestDetailPanel.tsx:318-330`,
`src/ui/components/SidePanel.tsx:186-207`. Golden: `side-panel-pr`. Engine: HTML.

## 11. Side panel

**D1. Toggle.** When there are subagents, live background commands or open PRs and the panel is
closed, a top-right control: an urgent chip ("N needs you" / "N asking") with a status dot, or an
icon button with a dot while anything is active. Tooltip "Open side panel · <detail> (⌘. /
Ctrl+.)". Below 58rem of width the column gets 2.85rem more top padding so the control does not cover it (`src/ui/styles.css:207-211`). Source: `src/ui/components/SidePanel.tsx:123-184`,
`:476-532`, `src/ui/App.tsx:128-135`. Tests: `src/ui/components/SidePanel.test.ts`. Golden:
`side-panel-toggle`. Engine: HTML.

**D2. Cmd+. / Ctrl+.** Toggles the panel (also from inside the PR frame). Source:
`src/ui/components/SidePanel.tsx:569-596`. Engine: Logic.

**D3. Activity tab.** Sections "Needs attention" (blocked/asking cards with activity and branch),
"Running" (subagents with elapsed time ticking each second, activity or "Starting…"/"Working…",
branch; live background commands with description, command or "Waiting on it"/"Running in
background", clicking scrolls to the card), "Finished" (duration, ✓ done, × failed, "Stopped",
"Closed"), each with a count. Source: `src/ui/components/SidePanel.tsx:209-360`, `:770-830`.
Golden: `side-panel-activity`, `side-panel-activity-dark`. Engine: HTML.

**D4. Tabs header.** "Activity" (with status dot, and an active-count badge when PR tabs exist),
one tab per open PR ("#N", or "repo#N" when numbers clash) with state icon and ×, and a collapse
button. Source: `src/ui/components/SidePanel.tsx:690-762`. Golden: `side-panel-pr`. Engine: HTML.

**D5. Resizing.** Drag the left edge; arrow keys ±24 px (Shift ±64); double-click resets (288 px
activity, 52% of the window clamped 360-760 for PRs); widths clamp (activity 220-480, PR ≥ 360
and leaving 280 px of chat) and persist in `localStorage`
(`claudesaurus:side-panel:activity-width`, `...:pr-width`). Source:
`src/ui/components/SidePanel.tsx:61-110`, `:606-650`. Engine: HTML + Logic.

**D6. PR tab.** Clicking a GitHub PR link opens (or selects) its tab and frames
`../pr/index.html?theme=…` with a skeleton until the frame asks for its target; the frame's
requests go to the main process through the parent page (PROTOCOL.md §2.3). Closing the active
tab selects its neighbour, or the activity tab, or closes the panel. Source:
`src/ui/components/SidePanel.tsx:362-474`, `src/ui/store.ts:726-809`. Tests:
`src/ui/components/SidePanel.test.ts`. Golden: `side-panel-pr`. Engine: HTML.

**D7. Narrow overlays.** At ≤ 560 px wide the activity panel floats over the chat with a scrim;
at ≤ 720 px the PR panel covers the chat; Esc closes either. Source:
`src/ui/styles.css:1986-2025`, `src/ui/components/SidePanel.tsx:104-108`, `:584-595`.
Engine: HTML.

**D8. Auto-close when empty.** The panel closes when nothing is left to show. Source:
`src/ui/store.ts:493-514`, `:791-809`. Engine: Logic.

**D9. Hidden by default.** The panel never opens by itself except for a PR link. Tests:
`src/ui/components/SidePanel.test.ts`. Engine: Logic.

**D10. Rail removed.** README's "rail on the right edge" is now this panel. Engine: —.

**D11. Jump to a background command.** Clicking a running command scrolls its card to the centre
(the root card when nested) and closes a narrow overlay. Source:
`src/ui/components/SidePanel.tsx:652-657`. Engine: HTML.

## 12. Celebration and the dinosaur

**X1. The dinosaur.** An SVG T. rex (`Rex`), standing on the welcome screen, walking in the
Working row (pose computed per frame from time: legs, torso bob, tail, jaw, arm, blink every
2.9 s, dust puffs), all drawn from numbers rounded to 2 decimals. Source:
`src/ui/components/Dinosaur.tsx`. Goldens: `welcome-*`, `permission`. Engine: HTML.

**X2. Party.** On `celebrate`, a 4.4 s scene: the dinosaur in a striped party hat runs in along
the top of the composer from the left (ease-out over 1.5 s), crouches and hops twice at 1.7 s,
roars with a speech bubble "PR #N merged! 🎉" (or "Merged! 🎉") from 1.75 s to 3.2 s, then runs off
to the right; confetti cannons fire from the composer's two corners at 1.7 s (55 per side) and
2.3 s (40 per side) in the theme's accent, blue, green, yellow, red and purple, as rectangles
and dots with gravity, drag and flip, at 30 fps on a canvas; it ends when all confetti has
fallen. Source: `src/ui/components/Celebration.tsx`. Goldens: `celebration-enter`,
`celebration-roar`. Engine: HTML (canvas, SVG).

**X3. Reduced motion.** With `prefers-reduced-motion`, a still roaring pose with the bubble for
3 s and no confetti; the Working dinosaur updates once a second. Source:
`src/ui/components/Celebration.tsx:20`, `:188-192`, `src/ui/components/Working.tsx:11`.
Engine: HTML.

**X4. No replay.** A reopened session does not replay the party (`celebrate` is transient).
Source: `src/main/main.ts:59-68`. Engine: Logic.

**X5. No CSS animation.** The page has no CSS `@keyframes`/`animation`: every animation is a
timer that redraws, since every frame is redrawn in the terminal. Tests: `src/repo.test.ts:40`.
Engine: HTML.

## 13. Everything else

**O1. Debug capture.** `CLAUDESAURUS_DEBUG_DIR` writes every MainMessage to `messages.jsonl`,
`page.png` every 2 s, `notes.jsonl` (resize, focus, stats every second, update, info), the engine
log, and toggles a profile on `SIGUSR2`. Source: `src/main/debug.ts`, `src/main/main.ts:284-287`.
Engine: Logic.

**O2. Replay agent.** `CLAUDESAURUS_REPLAY=<messages.jsonl>` replays a capture instead of
starting an agent; a prompt streams a canned paragraph (240 words at 30 ms, "wait" streams
nothing). Source: `src/main/replay.ts`. Engine: Logic.

**O3. Dev mock.** `pnpm dev:ui` with no preload uses `src/ui/mock.ts`: query params `empty`,
`static`, `update`, `dark`; prompts containing merge / ask / sign in / plan / compact trigger the
celebration, a question, a link, plan approval, a compaction. Source: `src/ui/mock.ts`.
Engine: Logic.

**O4. `pnpm pane` / `pnpm dogfood`.** Build and run this checkout in a Rex split with a debug dir;
restart the user's own pane on it. Source: `scripts/pane.mjs`, `scripts/dogfood-restart.mjs`.
Engine: Logic.

**O5. Fonts.** Inter Variable (sans) and JetBrains Mono Variable (mono), bundled with the page;
base 15 px; KaTeX's own fonts. Source: `src/ui/main.tsx:1-4`, `src/ui/styles.css:3-18`.
Engine: HTML.

**O6. Theme surfaces.** Every text, background and border colour derives from `--bg`, `--fg`,
the four ANSI colours and the Claude orange `#d97757` via `color-mix(in oklab, ...)`
(`--line`, `--hover`, `--well`, `--mine`, `--muted`, `--faint`); dark scheme deepens wells and
tints user bubbles. Source: `src/ui/surfaces.css`, `src/ui/styles.css:3-21`. Tests:
`src/repo.test.ts` ("text, backgrounds and borders take their colors from the theme variables").
Engine: HTML.

**O7. Store batching.** Page state changes notify React at most every 80 ms. Source:
`src/ui/store.ts:607-629`. Engine: Logic.

**O8. Message ordering guards.** Turn messages for another session are ignored; a fresh
`connecting` for the same agent keeps state; another agent's resets it. Source:
`src/ui/store.ts:448-463`, `:562-580`. Tests: `src/ui/invariants.test.ts`,
`formal/Invariants/Session.lean`. Engine: Logic.

**O9. Lean model.** `formal/` holds Lean 4 models (Items, Session, Status, Resume, Registry,
Shell, Version, ToolIds, PullRequest) whose theorems the `invariants.test.ts` files check on
random traces. Source: `formal/Invariants/*.lean`. Engine: Logic.

**O10. Benchmark corpus.** `bench/` defines the HTML rendering benchmark a Go engine is chosen
by. Source: `bench/README.md`. Engine: HTML.

**O11. Not built.** `@` file mentions; opening links and files on the user's own computer.
Source: README.md "Not built yet". Engine: —.

---

## Browser engine dependence, summarised

HTML-rendered (needs a layout/paint engine to match pixels): everything in §4 that draws (C1,
C3-C7, C9-C23, C25, C26, C28, C29, C31-C38), the composer and its menus and chips (K1, K10, K11,
K13-K16, K18-K25), sign-in and connecting screens (G7, G9, G15), subagent cards and rows (M7-M9,
M13, M19, M21), the whole PR viewer UI (V3-V6, V9-V16, V21, V22, V24, V26), the side panel (D1,
D3-D7, D11), the dinosaur and party (X1-X3, X5), fonts and theme surfaces (O5, O6). Of these,
C12 (live html blocks with scripts), C16 (video), C10 (KaTeX layout) and V12 (Shiki-highlighted
diffs in a worker) need a real web engine, not just a layout engine.

Pure logic: §1, §2 (except R4-R6, R10 escape sequences, which are Term), §6, §7 (except G7, G9,
G15), §8 (except the rendered cards), §9, the PR data layer (V1, V2, V7, V8, V17-V20, V23, V25).

Terminal I/O (PixelGUI today): §3, R4-R6, R10.
