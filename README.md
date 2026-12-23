# Claudesaurus

A graphical Claude Code chat that runs inside a [Rex](https://www.superlogical.com/rex) pane.

Type `claudesaurus` in a Rex terminal and the pane becomes a chat with Claude Code: message
bubbles, tool cards, diffs, permission prompts, and a composer with model, effort and permission
mode chips. Markdown, LaTeX and HTML (scripts included) render for real, because the chat is a web
page drawn into the terminal.

Claude is the default. Click the model name or type `/model` to search across signed-in
providers and choose the model for your first message (see [Other agents](#other-agents)).

## Moving from 0.17

Upgrade with `brew upgrade backyardbit/tap/claudesaurus` on each machine. Open a Rex pane
on the machine where you want the agent to run, change to your project, and type
`claudesaurus`. PixelGUI draws directly in that pane, including on headless Linux.
You can close the old Mac helper. No Accessibility or System & App Protection Override
permission is needed for Claudesaurus. The 0.17 Mac host launcher and attachment flags
are retired. Existing chats on 0.17 can finish before you open a new pane.

Press Tab in the composer to switch between formatted chat and a plain transcript.
Suggestions and command menus get Tab first. Both views share the draft and approval
controls. Rex handles pane focus, splits and the sidebar. The composer reports its
insertion point to Rex for cursor shaders.

Start a message with `!` to switch to Bash. Enter runs the command in a fresh, non-interactive
Bash process in the chat directory. Esc leaves Bash mode or stops a running command. The command,
exit status and last 16,000 characters of combined output go into the next regular message in
this session. Running a command alone never asks the agent to respond.

The chat takes all its colours from the terminal's theme and changes with it: the background and
text, the accent (the palette's blue), code colours from the rest of the palette, and in Rex the
theme's selection colour.

## How it works

```
Rex pane  <-- Kitty graphics --  PixelGUI (Chromium, off screen)  -- chat page (React)
                                        |
                                 main process  -- ACP over stdio --  claude-agent-acp -- Claude Code
```

- **[PixelGUI](https://github.com/zenbu-labs/terminal-browser/tree/main/pixel)** (`@zenbu-labs/pixel`),
  the library under terminal-browser, runs Chromium off screen, draws its frames into the pane with
  the Kitty graphics protocol, and feeds the terminal's keyboard and mouse back to the page.
- **`src/ui`** is the chat page. It renders Markdown with `react-markdown`, math with KaTeX, and
  `html` blocks directly in the reply. Each sandboxed frame follows the chat theme and fits its
  content. Hover or tab to the top-right controls to see the source or expand the frame.
  On touch screens and narrow high-density panes, HTML previews run animation callbacks at
  up to about 12 fps. They pause those callbacks and CSS animations during chat scrolling
  and while offscreen so the terminal can prioritize the gesture.
- **`src/pr`** is the pull request viewer's page, and `src/main/prViewer.ts` its main process,
  which reads GitHub with `gh` (`src/main/pr`).
- **`src/main`** is the main process. It starts
  [`claude-agent-acp`](https://github.com/agentclientprotocol/claude-agent-acp), the adapter T3 Code
  and Zed use, speaks the [Agent Client Protocol](https://agentclientprotocol.com) to it with the
  official SDK, and relays messages to the page (`src/shared/protocol.ts`).

Claude Code runs with your normal setup: login, settings, `CLAUDE.md`, hooks, MCP servers, skills.
Other agents are started the same way, from the ACP registry (`src/main/registry.ts`,
`src/main/launch.ts`).

## Install

Needs a Claude Code login (`claude` then `/login`).

With Homebrew, on macOS or Linux:

```sh
brew tap backyardbit/tap
brew install backyardbit/tap/claudesaurus
```

Homebrew installs only the built app. The first run downloads the app's runtime, PixelGUI's
Electron and Claude Code, into `~/.local/share/claudesaurus`, which takes about a minute;
`claudesaurus --setup` does it ahead of time. They are signed programs that Homebrew would rewrite
and re-sign, which breaks Electron on macOS. If macOS still calls Electron damaged, the next run
sees it and sets the runtime up again. When a newer release is published on GitHub, packaged
installs download and prepare it in the background into the same folder. Click **Update all** in
the top left when the chat is idle. Claudesaurus installs pending connector and CLI updates,
then restarts once to apply the app release and resume the chat. A staged release also applies on
`/restart` or the next launch. Set `CLAUDESAURUS_NO_AUTO_UPDATE=1` to disable app updates. Uninstalling leaves that folder behind.

From source, with Node 22 or newer and pnpm:

```sh
pnpm install
pnpm build
ln -s "$PWD/bin/claudesaurus.mjs" ~/.local/bin/claudesaurus
```

If `pnpm install` fails in PixelGUI's postinstall with `EXDEV: cross-device link not permitted`,
your temp directory is on another filesystem. Point it at this one and install again:

```sh
mkdir -p .tmp && TMPDIR=$PWD/.tmp pnpm install
```

## Use

```sh
claudesaurus                                  # chat in the current directory
claudesaurus --model opus --effort high       # start with these settings
claudesaurus --mode plan                      # default, acceptEdits, plan, auto, bypassPermissions
claudesaurus --continue                       # reopen the latest session in this directory
claudesaurus --resume SESSION_ID              # reopen a session, including one from the claude CLI
claudesaurus --agent codex                    # chat with another agent for this run
claudesaurus --remove-rex-actions             # take the Claudesaurus actions out of Rex's palette
```

In Rex, press Cmd+K and choose **Claudesaurus: New Thread in Project…**. Filter by name
or pick a folder from the list, with recently used projects first. Each choice opens a fresh
chat in a new tab. Rex creates a session named after the project on its machine, using
the imported T3 title or the folder name. Later threads reuse the session with that exact
name on that machine. The list includes all saved projects, even from a remote pane.
Each name shows **Local** or **Remote · host**. Type a host name to filter the list.

- **Use current folder** adds the focused pane’s folder.
- **Add project…** browses folders on this machine or a Rex host. Choose **..** to go up or **Use this folder** to open one.
- **New project…** lets you choose this machine or a Rex host. Enter an absolute path,
  a path starting with `~/`, or a name relative to the current folder (the host’s home
  when starting from another machine).
  Confirm to create missing directories. Existing folders work too.
- When browsing another machine, **Add project…** starts in its home folder.
  Choose **New folder or enter path…** to type a path or create a folder there. Install
  `claudesaurus` on that host and make sure its login shell can find it. From a remote
  pane, **Use current folder**, **Add project…** and **New project…** work on that machine.
- **Import from T3 Code…** lets you choose this machine or a Rex host. From a remote
  pane, import and creation use that host directly. New projects are preselected.
  Deselect any you want to skip, then press Cmd+Return. The picker uses `sqlite3`
  locally or `python3` with SQLite on the remote host to read project
  names and paths from `~/.t3/userdata/statev2.sqlite` (or the older `state.sqlite`),
  respecting `T3CODE_HOME`. Deleted projects and the scratch folder are skipped. Unavailable
  paths stay on disk as bookmarks until you restore the folder or forget the project.
  Importing leaves T3 Code and its chats untouched.
- **Forget project…** removes a folder from the list and leaves its files alone.

The picker uses Rex’s Lua UI on the host running the action. It saves folder paths in
`$XDG_STATE_HOME/claudesaurus/projects` (by default `~/.local/state/claudesaurus/projects`).
It is independent of the Claude Code Projects viewer.

**Claudesaurus: Open in Horizontal Split** opens a pane to the right and **Claudesaurus:
Open in Vertical Split** opens one below, both in the focused pane’s folder.

Claudesaurus adds the actions on its first run or with `--setup`, and
keeps them up to date: it copies `rex/claudesaurus.lua` to `~/.config/rex/plugins/claudesaurus/`
and loads it from a marked block in `~/.config/rex/init.lua` (or `$REX_CONFIG`). The actions
start whichever install ran last, a Homebrew one or a source checkout.
`--remove-rex-actions` leaves an empty marked block behind, so later runs keep them out.

Every session adds a note to Claude's system prompt (`src/main/systemPrompt.ts`) saying what the
chat can draw, so Claude answers "show me" with an inline `html` block instead of writing a file.
An agent that takes no system prompt gets the note with the session's first message instead.

Every session also gets a small MCP server, `claudesaurus` (`src/main/mcpServer.ts`). Its first
tool is `celebrate`. The note asks the agent to call it once a pull request from the
conversation is merged. The tool tells the chat through its socket, and the dinosaur runs in
along the composer in a party hat and roars while confetti cannons fire from the composer's
corners. A chat cannot tell from outside when the work in a thread is done; the agent can. The
tool needs no permission, and a reopened session does not play the party again.

In Rex, a main chat closes after **three days of inactivity**. When the agent reports a
merge through `celebrate`, that drops to **one minute** after the turn finishes successfully.
A new prompt or local shell command resets the three-day timer. Focused chats stay open
and the quiet period starts again when you leave. Active work, unsent drafts and conversations
the agent cannot resume also keep the chat open. Use `/resume` in the same directory to
reopen a conversation. Merges outside the chat do not trigger early closure.

The other MCP tools run subagents (`src/main/subagents.ts`), much as T3 Code's orchestrator does.

- `spawn_subagent` starts another Claudesaurus with any supported agent (`--agent codex`, `grok`, …) in a
  Rex pane, with the task as its first prompt. A chat's subagents open in a Rex session of their
  own, named "Subagents · " and the chat's title (or its folder until it has one) and renamed with
  it, one tab per subagent named after its task. The session is removed once every subagent is
  done and its pane has closed. Left without an agent, a subagent runs the parent's agent and model.
- The agent picks `isolation` for each: `shared` works in the chat's folder, and `worktree` runs
  the subagent in a git worktree under `~/.local/state/claudesaurus/worktrees/`, on a new
  `claudesaurus/…` branch made from HEAD, so it can edit code beside the parent or other
  subagents. The branch stays for the user to merge or delete. The worktree is reused, ignored
  files such as `node_modules` included: a later subagent of the same repository takes it on a
  branch of its own once the pane of the subagent that had it has closed and nothing in it is
  uncommitted. A spawn makes a new worktree only when none is free, and removes free ones beyond
  two spares. A subagent that is reopened gets its worktree back on its own branch.
- A subagent never gets a broader permission mode than its parent's: the parent passes
  `--mode-ceiling`, a rank on one ladder for every agent's modes (`src/main/modes.ts`: plan and
  read-only, then Manual, accept edits and workspace write, Auto, Codex's auto review and the
  yolo of agents that have no auto mode, such as Antigravity, then bypass and full access), and the subagent lowers its mode to the broadest one at or under it
  before its first prompt.
- The agent need not wait or poll. When subagents finish, or stop on a permission prompt, the chat
  sends it one `<subagent-update>` message with their last replies (the last message of each
  one's turn) or the question waiting for the user. The message starts a turn if the agent is
  idle and is steered into its turn if it is working (or waits for the turn to end, for an agent
  that cannot be steered). The chat draws it as a "Reply from" or "Needs you" row.
- A subagent closes its own pane four seconds after it finishes (`src/main/autoClose.ts`). It
  stays for a minute after the user's last click, scroll, key or mouse move in it, or until they
  leave it; focus alone does not count, since Rex focuses a pane in a session no one is viewing
  when its neighbour closes. It also stays once they have written in it, after a failed turn, and
  while it waits for an answer, its own subagents, or background commands it waits on. Its
  conversation is kept: clicking its card, or `message_subagent`, reopens it in a new pane where it
  left off.
- `cancel_subagent` stops a subagent's turn by pressing Esc in its pane, which then closes. Esc in
  the parent does the same for every subagent started in the turn it stops.
- `message_subagent` sends a subagent an answer, a correction or follow-up work: it is steered into
  the subagent's turn, or starts a new one if it finished. A subagent gets `ask_parent`, which sends
  the agent that started it a question and returns at once; the question wakes that agent in a
  `<subagent-update>` ("Question from …"), and its answer comes back as a message the subagent's
  chat shows "From parent". So one agent can advise another, such as Fable answering a Gemini 4
  Neon worker's questions, or the main agent relaying between an advisor and a worker. Each
  Claudesaurus records its chat socket under its Rex pane in `~/.local/state/claudesaurus/sockets/`,
  which is how a parent and its subagents find each other, even after either restarts.
- `list_subagents` gives each one's status and last reply on demand.

A subagent gets a note in its system prompt saying that its last message goes back to the agent
that started it, and that it should do the work itself rather than start subagents of its own.
The parent's note tells it to use these tools rather than its own subagent tool, to brief a
subagent fully, when to choose a worktree, and never to sleep or poll.

The chat follows the panes through `rex events`: each pane's Claudesaurus already reports its
status to Rex, and a pane that closes is gone. Where the agent spawned one, the chat shows a card, marked with the agent's logo
(from T3 Code and LobeHub, credited in `src/ui/agents/LICENSE`),
with its title, its branch if it has one, its latest activity or the first line of its reply, and
its status; a rail on the right edge holds one mark for each subagent still working or waiting on
a permission prompt, and drops it once it finishes. Clicking either runs `rex focus` on the
subagent's pane. The list is kept per session in `~/.local/state/claudesaurus/subagents/`, so a
resumed session gets its subagents back.

The agent's own background commands show in the chat too, from what each agent reports over ACP
(`src/main/background.ts`), much as T3 Code does it. The chat declares the `terminal_output`
extension, and reads each agent's way of saying a command outlived its tool call:

| Agent       | A background command is…                                | When it exits                      |
| ----------- | ------------------------------------------------------- | ---------------------------------- |
| Claude      | a Bash call that completes with its terminal still open | Claude Code wakes the agent itself |
| Codex       | a command still running when the turn ends              | the chat wakes it                  |
| Grok        | one Grok announces with `_x.ai/task_backgrounded`       | Grok wakes itself                  |
| Antigravity | none: it holds its prompt open until its commands exit  | —                                  |

Such a command's card stays out of the folded runs of tool calls, its row reads "In the
background", and the rail holds a terminal mark for it that scrolls to the card. The agent marks
the ones it will act on with the MCP tool `wait_for_background`, by the id its shell gave each (or
the command line, which is all Codex sees): the row and rail then read "Waiting on it", the pane's
Rex status stays "Waiting on …" after the turn, and a subagent's pane stays open. When a waited
command exits, an agent that does not wake itself gets a `<background-update>` with the exit code
and the last 40 lines of output, drawn as a "Finished:" row; one that does is woken by its agent,
and the chat sends the update only if no turn has started 10 seconds later. A turn the agent
starts on its own counts as a turn: the chat shows it working, queues what you send, and records a
subagent's reply when it ends (Claude's ends with a `usage_update` that carries a cost, Grok's
with its `turn_completed`). Commands the agent leaves running unmarked, such as dev servers, wake
no one. The note tells the agent to wait this way, never to sleep or poll, and to run a command in
the foreground only when its shell cannot run it in the background.

A Markdown image of a video file, `![demo](/abs/path/demo.mp4)`, is shown as a player, so Claude
can show you a recording it made. It plays MP4 and MOV (H.264, HEVC, AV1) and WebM (VP8, VP9,
AV1), never starts by itself, and pauses when scrolled out of view, since every frame it plays is
drawn again in the terminal.

| Key                      | Does                                                       |
| ------------------------ | ---------------------------------------------------------- |
| Enter                    | Send. While the agent works, the message is queued         |
| Ctrl+Enter               | Send now, into the agent's running turn; or the first      |
|                          | queued. An agent that cannot take it mid-turn gets it next |
| Shift+Enter              | New line                                                   |
| Esc                      | Stop Claude                                                |
| `/`                      | Slash commands. `/new` or `/clear` starts a new chat,      |
|                          | `/quit` closes. Enter runs the picked one, Tab fills it in |
| `/resume`                | Pick a past chat from this directory; type to filter       |
| `/restart`               | Restart Claudesaurus, apply any downloaded update, and     |
|                          | reopen the current chat                                    |
| `/model`                 | Search models by name or provider. Star favorites in the   |
|                          | model picker below the composer                            |
| `/usage`                 | Show local token usage, estimated costs, and limits        |
| `/fork`                  | Continue this chat with another agent, in a new pane       |
|                          | beside it (see Forking a chat)                             |
| `/project`               | With Claude only: pick one of your Claude Code Projects    |
|                          | and open it in a pane beside the chat. Experimental: it    |
|                          | uses an undocumented API of Claude's servers               |
| `/patches`, `/tiles`     | Choose how frames are drawn (see Drawing)                  |
| 1–9                      | Answer a permission prompt (with an empty input)           |
| Ctrl+C                   | Copy the selection, else stop Claude, else clear the input |
| Ctrl+= / Ctrl+- / Ctrl+0 | Zoom                                                       |
| Ctrl+Shift+↑ / ↓         | Jump to the previous or next prompt                        |
| Ctrl+Shift+F             | Search your messages in the current conversation           |
| Ctrl+Q                   | Quit                                                       |

After three prompts, a minimap appears in the left margin. Hover a mark to preview the
prompt and reply, or click to jump. The arrows step through individual messages even when
several share a mark. Open the list above the marks to search your prompts. Use ↑ and ↓ to
select a match, Enter to jump, or Escape to return to your draft.

Clicking a link copies its address, since the page cannot open a browser on your computer. A
GitHub pull request link instead opens the pull request viewer in a split beside the chat (in Rex);
the next one replaces it.

## Pull requests

```sh
claudesaurus pr                               # the pull request of the branch checked out here
claudesaurus pr 15                            # pull request 15 of this folder's repository
claudesaurus pr owner/repo#15                 # or name the repository
claudesaurus pr https://github.com/owner/repo/pull/15
```

The viewer is T3 Code's pull request view, ported (`src/pr`, MIT, see `src/pr/T3CODE-LICENSE`),
reading and writing GitHub through the `gh` CLI and its login:

- **Summary**: reviewers (and requesting more), labels, the description, checks, and the
  conversation, with reactions, editing your own comments, and a box to comment.
- **Timeline**: commits, reviews and comments in order; a commit opens its diff in Code.
- **Code**: the diff, stacked or split, with syntax highlighting, expandable context and a scope
  menu for one commit. Click a line number, or drag across several, to comment: comments gather
  into a pending review that **Review** submits as a comment, an approval or a change request.
  Review threads sit under their lines, where you can reply and resolve them.
- The header holds the merge button and a menu with ready/draft, auto-merge, the merge method,
  close and reopen, and the title is editable.
- **Ask a question**, **Explain this PR**, **Fix** and **Ask** on selected lines leave the task
  in a chat's composer, for you to read over and send. When a chat opened the viewer from a link,
  the task goes to that chat, after anything already typed, and the focus moves there; otherwise
  a new chat opens beside the viewer.
- **Check out** puts the branch in a worktree from the same pool as worktree subagents, under
  `~/.local/state/claudesaurus/worktrees/`, or checks it out here, and opens a chat there. Checking
  out the same pull request again opens the chat in the worktree that already has its branch. The
  worktree goes back to the pool once every chat opened in it has closed and nothing in it is
  uncommitted; the pull request's branch keeps any commits.

### Thread names

For each new chat, Claudesaurus uses a signed-in Codex CLI (`CODEX_PATH` or `codex` on
PATH) to send up to 2,000 characters of the first text prompt to OpenAI's GPT-6 Luna,
even when another agent handles the chat. The generated name appears in the resume list
and on the containing Rex tab. In a split, the panes share that tab label. This leaves
Rex session naming settings alone. If generation fails, the usual agent or prompt title
remains. Resuming a chat reuses its saved name without another request.

## Other agents

Click the model name below the composer to see models from signed-in connectors. Search across
providers or choose a provider icon on the left. Click a star to save a favorite on this machine.
The picker opens on Favorites when saved models are available. Press Ctrl+1 through Ctrl+9
in the Favorites search field to choose by position. The grid shows all models. The same
model on two providers has separate stars. The picker checks bundled and previously connected
adapters using temporary ACP sessions without sending prompts. For connectors without ACP login
status, a successful session with a model list is the sign-in check.

In a new chat, change your selection as often as you like. The first send starts the selected
provider if needed, sets the model and sends your message. The provider becomes the default for
later runs. After that first message, you can change models within the provider or use `/fork`
to continue with another provider in a new pane.

To connect a new provider, run `claudesaurus --agent NAME` and sign in. Supported names are
`claude`, `codex`, `grok`, `cursor`, `antigravity`, `opencode`, `kiro`, `muse` and `pi`.

Claude starts with the adapter that ships with Claudesaurus. For other agents, the first
connection uses the ACP registry. Claudesaurus caches its index in `~/.cache/claudesaurus/`
for when the network is down and starts each agent as the registry says:

- An npm or PyPI package runs with `npx` or `uvx`, which download it the first time.
- A binary release is downloaded once into `~/.cache/claudesaurus/agents/ID/VERSION/`, checked
  against the registry's SHA-256, and unpacked with the system's `unzip` or `tar`, which keep
  its symlinks. Antigravity's is about 100 MB to download and 300 MB unpacked.

Claudesaurus checks for updates to connectors you've used on this machine when you connect and
every 30 minutes. Click **Update all** in the top left, or open `/fork` to see versions, check
again, or retry a failed update. Codex's npm adapter and its `@openai/codex` CLI are checked
separately so a cached adapter doesn't hide new models. Setting `CODEX_PATH` opts out of CLI
management and uses that executable.

Claudesaurus starts the new connector and checks that it responds before saving the version
for future panes. It reopens an idle, resumable chat with the same model, effort and mode.
If work starts during installation, click **Update all** again when it finishes. For an agent that can't reopen a
conversation, the update takes effect on the next new chat. Each machine has its own cache.

The pane shows the progress while an agent downloads and starts. Each agent uses its own login
and settings (`~/.codex`, `~/.grok`, `~/.gemini`). An agent that needs a sign-in first shows its
ways to sign in: one the agent does itself, usually in the browser, starts when picked; one done
in a terminal opens a Rex pane below that runs the agent's login, and the chat carries on when it
finishes. Outside Rex the card shows the command to run instead.

What each agent can do differs, and the page follows what the agent says it supports:

| Agent       | `/resume`, `--continue` | Ctrl+Enter mid-turn | Note on what the chat draws | Sign-in                |
| ----------- | ----------------------- | ------------------- | --------------------------- | ---------------------- |
| Claude      | yes                     | yes                 | system prompt               | Claude Code's login    |
| Codex       | yes                     | yes                 | system prompt               | ChatGPT or API key     |
| Grok        | yes                     | queued for next     | first message               | Grok, in the browser   |
| Antigravity | yes                     | queued for next     | first message               | Google, in the browser |

`--model`, `--effort` and `--mode` apply to the agent the app starts with, matched to its own
settings by id or kind; one it has no setting for is skipped with a note.

### Forking a chat

`/fork` shows the same tiles and continues the chat with the agent you pick, as forking a thread
does in T3 Code. A new pane opens beside the chat, running that agent in the same folder. It shows
the conversation so far above a "Forked from" mark, and the chat you forked carries on untouched.
A fork needs Rex, since it opens a pane.

The new agent did not have that conversation, so its first message from you carries a transcript
of it, which the chat does not show (`src/ui/fork.ts`): what you and the agent said, the commands
it ran with the end of their output, and the names of its other tool calls. Reasoning and
attachments are left out. The transcript is capped at 64,000 characters. Over that, whole entries
are dropped, tool calls first and then the oldest messages, keeping your first request and the
latest exchange. A first message that is a slash command goes alone, and the transcript waits for
the next one.

Picking the agent you are already talking to makes a copy of the chat the same way, with the same
model, effort and mode. Another agent starts with its own defaults. A fork can be forked again.
The conversation a fork inherited is kept in `~/.local/state/claudesaurus/forks/`, for its last
hundred forks, so `/restart` and `/resume` show it again.

## Status and notifications

Claudesaurus reports what the agent is doing to the terminal with the
[Program Status Protocol](https://www.superlogical.com/rex/docs/build/program-status) (OSC 7501),
which Rex shows on tabs and in its session picker (`src/main/status.ts`). It reports under the
agent's own program name, so Rex shows its icon: `claude-code` for Claude, `codex`, `grok-build`,
`agy` for Antigravity, and the registry id for an agent Rex does not know.

| State     | When                                                             |
| --------- | ---------------------------------------------------------------- |
| `working` | A turn is running. The message names the tool the agent is using |
| `blocked` | A permission prompt is waiting (`kind=permission`)               |
| `done`    | A turn finished while the pane was not focused                   |
| `idle`    | Waiting for you, or you stopped the turn                         |
| `error`   | The turn or the agent failed                                     |

When a turn finishes, fails or needs permission while the pane is not focused, it also sends a
desktop notification (OSC 777). `rex block call -b BLOCK program_status` shows the current record.

Claudesaurus also reports how to bring a chat or pull request pane back after a terminal or Rex
server restart using the
[Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume) (OSC 7577,
`src/main/resume.ts`). When the terminal sets `OSC7577_TOKEN`, Claudesaurus strips the token from
child processes, keeps the pane's current agent and session (or pull request target) in a
user-only state file under `~/.local/state/claudesaurus/resume/`, and reports `--resume-file`
with that path. `rex/claudesaurus.lua` automatically registers a `resume.trust.claudesaurus` rule
in Rex when the server supports resume rules; override or disable it in `~/.config/rex/init.lua`
after the Claudesaurus block. Intentional quits (`Ctrl+Q`, `/quit`) remove the state file and
send `clear=1`; terminal shutdowns (`SIGHUP`/`SIGTERM`) keep it so the pane resumes.

## Drawing

How frames are drawn is a setting, saved in `~/.config/claudesaurus/settings.json`:

- `/tiles` (the default) is what PixelGUI does in Rex: it resends a 256 px tile around each change.
- `/patches` sends only the area that changed. Measured against a remote Rex app it sent about a
  tenth of the data for typing and streaming.

### Measuring scroll performance

With Rex running locally, run `pnpm build && node scripts/bench-scroll.mjs`. The script opens
a disposable session, loads 100 synthetic turns and simulates an 1800 × 1440 pane. It scrolls
for 5.2 seconds each while idle, while streaming 600 lines of TypeScript and while streaming
150 paragraphs. It closes the test pane when finished.

Run `node scripts/bench-scroll.mjs --highlighted` to scroll through a 6,000-line TypeScript
replay and check for visible syntax colors after the scroll.

Run `node scripts/bench-scroll.mjs --history` for a 500-turn replay. It times opening message
history through synchronous layout, then checks the last result, search and keyboard navigation.

Run `node scripts/bench-scroll.mjs --models` to time keyboard navigation and filtering in a
140-model picker. It checks that matching rows stay mounted and search resets the list position.

Run `node scripts/bench-scroll.mjs --usage --wide` to check dashboard scrolling and hover
behavior. It opens the local usage report, including the usual limits refresh, and prints
image counts and dimensions only. Use `--limits --split` instead of `--usage --wide` to test
brief and sustained hover over limit bars in a narrow pane. The selected report needs at least 90 CSS pixels of overflow.

In Rex, the message rail and Latest arrow sit outside the scrolling image so Pixel can reuse
more image strips. This is the default with a fine pointer above 480 CSS pixels. Narrower
views and views reporting a coarse pointer keep the centered Latest button. The scrollbar
sits beside the text column when gutters are active. To use the centered button at all widths,
run `CLAUDESAURUS_SCROLL_GUTTERS=0 claudesaurus`.

Compare `node scripts/bench-scroll.mjs --highlighted --uploads` with the same command plus
`--no-scroll-gutters`. Add `--split` or `--wide` to both to change the pane width. Each chat pass
moves 90 steps in one direction. Use `--history --uploads` for 120 steps inside the history
popup. The trace counts 32-bit Kitty image uploads and their pixel area at the launcher,
including shared memory uploads. Run without `--uploads` for timing, since tracing adds overhead.

Compare runs on the same machine. The script reports gaps between animation callbacks in
milliseconds, including the time of every gap over 25 ms. This measures the chat page's ability
to produce frames. Network delivery and the Rex client's final display can add delays.

## Usage

Click the chart and dollar amount beside the context ring or enter `/usage`. Escape returns to
the chat. The amount covers today since local midnight across Claude Code, Codex and Grok logs on
this machine, including other apps. The dashboard can filter by scope (all local or current folder)
and by provider, switch between cost and token views, inspect daily or hourly trend charts, and
open per-model details. The 24-hour view rolls by hour. Longer ranges include today and use local
calendar days. Parsed session records and recent summaries are cached in `~/.cache/claudesaurus/`
so reopening or switching periods is immediate.

The estimates use reported costs where available and otherwise bundled base API rates from
[LiteLLM](https://github.com/BerriAI/litellm/blob/main/model_prices_and_context_window.json)
in USD per million input, output, cache read and cache write tokens respectively. Unknown
rates are excluded from costs and flagged. These figures do not measure subscription charges
or remaining plan limits. Usage calculations run locally.

## Release

Set the version in `package.json` and tag it, run `pnpm package`, attach
`release/claudesaurus-VERSION.tar.gz` to a GitHub release, and copy `release/claudesaurus.rb` to
`Formula/` in [backyardbit/homebrew-tap](https://github.com/backyardbit/homebrew-tap).

## Not built yet

- `@` file mentions.
- Opening links and files on the computer you are sitting at.
