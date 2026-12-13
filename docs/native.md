# Native Mac chat with local or remote Rex

Run the agent on your Mac or on a Linux host such as Odyssey. Each chat appears under its own host in the Rex sidebar and uses that host’s tools and credentials. Rex handles scrolling, selection and momentum in the terminal. An AppKit panel follows the pane and supplies the editor. The rich view uses the existing React chat in a local WKWebView.

## Installed command

Run `claudesaurus --setup` on the Mac and each agent host. The unified archive contains the Apple silicon and Intel Mac helper, bundled pages, and host code. It uses an ad hoc signature. The Claude adapter is installed separately. The launcher uses Python 3.10+ and Node 22+. Linux runs the agent host. The Mac draws the chat.

### Start in the current Linux pane

Open the Linux host in Rex on your Mac and run `claudesaurus` from your project directory. You can also pass `--here`, select an agent, resume a conversation, or open a PR. The session, pane and working directory stay on Linux.

- Run `claudesaurus --setup` on your Mac and on Linux after installing the version with remote pane support.
- Ensure the Linux server is in `rex hosts` on the Mac. The Mac matches the host ID or the short hostname against saved labels and endpoints, then verifies the machine ID, pane ID and title.
- Rex needs Remote Control to open the link. On the first launch, choose **Open** for one request or **Always Open** to remember your choice.
- In System Settings → Privacy & Security → Accessibility, allow **Claudesaurus Rex** to follow the pane. Use **+** and ⇧⌘G to locate `~/Library/Application Support/Claudesaurus/Claudesaurus Rex.app`. Retry the command if the first request timed out.
- If the Mac isn’t set up for links, run `claudesaurus odyssey` from the Mac for a separate remote session.

### Launch from the Mac

```sh
claudesaurus --check
claudesaurus local --cwd ~/workspace/claudesaurus
claudesaurus odyssey --cwd workspace/claudesaurus
claudesaurus projects
claudesaurus pr owner/repository#123
```

Use `--view projects` or `--view pr --target owner/repository#123` after a host name for a remote viewer. Running `claudesaurus` in an interactive Mac Rex terminal uses that pane automatically. An explicit `local` opens a separate session. Use `--here` to require inline mode. Run `claudesaurus --version` to identify the active version.

## Launch from source

On the Mac, use a development checkout with Node 22 or newer, pnpm, Python 3.10 or newer, the Swift compiler and Rex. The Mac client uses existing Accessibility access to locate the terminal. It never requests or changes system permissions. Run `pnpm install --frozen-lockfile` in the checkout before the first launch.

| Where the agent runs | Command on your Mac                                | Project directory                                 |
| -------------------- | -------------------------------------------------- | ------------------------------------------------- |
| Mac                  | `pnpm native`                                      | Current directory                                 |
| Mac                  | `pnpm native local --cwd ~/workspace/claudesaurus` | Absolute or relative to the current directory     |
| Odyssey              | `pnpm native odyssey --cwd workspace/claudesaurus` | Absolute or relative to the remote home directory |

Local chats use the checkout’s Claude adapter and work without a remote connection. Remote hosts need Rex, Python 3.10 or newer, Node 22 or newer and a versioned Claudesaurus installation under `~/.local/share/claudesaurus` for the Claude adapter. Without `--cwd`, a remote agent inherits the Rex terminal's working directory. Use `--agent`, `--model`, `--effort`, `--mode`, `--resume ID` or `--continue` as needed.

Keep the launcher running and select **Claudesaurus → Claudesaurus** under the chosen host. The panel follows the unique pane title even if you rename the session. To add a background tab to a session on the same host, pass `--session SESSION_ID`. The launcher prints a private reconnect command. Save it locally. After the first build, `python3 scripts/native.py` accepts the same arguments without rebuilding. A client can reattach to a running host with `--attach SESSION_ID TOKEN`. Only one Mac client can connect at a time.

## Use

- New and resumed conversations open in **Chat**. Sending a message keeps you in Chat. In desktop mode the Rex pane behind it stays blank, including while switching tabs.
- In a split tab, each visible Claudesaurus pane keeps its own panel. Click a panel to focus its Rex terminal. Selecting a visible split with `rex block focus` also moves keyboard focus to its chat while Rex is frontmost. Leave the pane title automatic so the panel can find it.
- Rex shortcuts such as Command+T work in both editors. The Mac helper reads Rex’s configured bindings at launch, including key sequences and modes. Explicit bindings take priority over local editing, zoom and chat shortcuts. Switching away from the panel clears unfinished sequences.
- A deliberate horizontal trackpad swipe toggles the frontmost Rex client’s sidebar. Hold Option for horizontal scrolling inside Chat.
- The Mac editor and rich chat start at the Rex terminal font size, between 12 and 26 points. If Rex has no saved size they start at 18 points. With focus in the editor or rich chat, use Command+Plus, Command+Minus and Command+0 to enlarge, shrink or reset this window. Control also works. Rex still controls its own terminal text.
- Click the editor to type. Return sends or queues, Shift+Return inserts a new line, Ctrl+Return steers when supported, and Escape stops. Click the model, effort or mode to change it. Use the agent button with an empty draft to switch agents.
- The full timeline supports expandable tools, diffs, Markdown, math, sandboxed HTML, attachments and the side panel. Typing a slash or pasting an image opens this view. Authentication, questions and tool decisions open it automatically.
- Press Tab in the composer for the compact Mac editor and Rex’s native scrollback, selection and copy. Press Tab in the terminal to return to the full timeline. In the editor, Tab switches views when a menu or suggestion does not consume it. The message and images transfer between editors. The two views have independent scroll positions. Switching views keeps the timeline mounted, including expanded tools and sandboxed previews. Returning to Chat catches up with incoming messages.
- Ctrl+Q ends the host chat. Keep the launcher running for automatic recovery. If the connection drops, the Mac panel blocks input while reconnecting to the same host and pane. If the helper crashes, the launcher can restart it twice. After a prolonged outage use the private reconnect command. A stopped host requires a new session or `--resume` for a compatible agent.
- The Mac caches drafts, attachments and queued messages encrypted under `~/Library/Caches/Claudesaurus/Drafts`. Keep the attach token private. It also protects this backup. The cache updates after a short typing pause, so a sudden crash can lose the last edits. Emptying the draft and queue or quitting the host through the UI clears the backup. Recovery requires the same token and a running host.
- Restored messages wait for you to choose **Send now** or **Remove**. If you see **Check delivery**, look for the message in the conversation first. The host may have received it just before the connection dropped.

## Standalone Mac workspace (experimental)

Run `pnpm workspace --demo` to try recorded chat with **real local shells**. Run `pnpm workspace` for live chat, optionally with `--cwd /path/to/project`. The first build resolves SwiftTerm through Swift Package Manager. Use a Mac with Xcode 26 or newer, Node 22+, and a local Rex server on its default socket. The regular launcher and released app still use the panel.

Each launch creates a fresh Rex session. WebKit and SwiftTerm share an AppKit window. Drag a divider to resize both panes and release it to save the ratio to Rex. Other clients see the chat's backing terminal, not this window's WebKit view.

| Shortcut                   | Action                                                                |
| -------------------------- | --------------------------------------------------------------------- |
| Cmd+D or Cmd+Shift+D       | Split right or below                                                  |
| Cmd+T                      | New terminal tab                                                      |
| Cmd+1 through Cmd+9        | Select tab                                                            |
| Cmd+Shift+[ or Cmd+Shift+] | Previous or next tab                                                  |
| Cmd+[ or Cmd+]             | Previous or next pane                                                 |
| Cmd+W                      | Close the focused terminal, or quit the workspace when chat has focus |
| Cmd+Q                      | Quit chat and detach from remaining shells                            |

Shells left open when the window closes stay in Rex. Close them with `exit` or through Rex. This client currently supports tiled panes in its own local session. It doesn't implement Rex's full keymap, session browser, floating panes, remote hosts, or terminal graphics. The terminal bridge uses a one-time VT capture for initial contents and then streams live bytes. Output during the handoff can repeat, and an already running full-screen terminal program may need a redraw.

Run `CHAT_WORKSPACE_TEST=1 pnpm workspace --demo` for a hidden integration check. It creates a disposable session, checks splits, terminal input and output, tab switching, and a divider resize, then removes that session.

## Rex mobile

Keep the Mac awake with the launcher connected. Open the same Chat tab in Rex on your phone through your usual host connection. For example, select Odyssey for a Linux chat. When the phone controls the pane, you can scroll the graphical timeline, tap controls and type in the shared draft. Tap **Send** or press Return. Switch focus back to Rex on the Mac to resume the desktop layout. Ctrl+G in the terminal toggles the feed manually if device detection fails. Toggle it off when done if you enabled it manually.

The Mac renders the chat page at the phone's aspect ratio. It sends updated PNG frames through the private connection to the host, which puts them in the existing Rex pane using Kitty graphics. Anyone with access to the pane can see the conversation and draft, and can interact with the session. Rex sends taps and scrolling as terminal mouse events. The Mac helper maps those events to controls on the page. The helper captures only the chat view. It stops capturing when the desktop reclaims the pane. No separate web server or Tailscale configuration is needed.

The mobile view covers Chat. Use the Mac for standalone Projects and PR viewers, interacting inside embedded previews, video playback, and file or clipboard operations. Frame rate and response time on the phone depend on both connections. The host and the Mac must both be reachable.

## What runs where

[The launcher](../scripts/native.py) starts a small [bootstrap](../native/boot.py) in the Rex block. The Mac client connects directly to a private Unix socket for local sessions. For remote sessions, Rex forwards the socket. Both paths send a gzip bundle checked against the launch digest. The bootstrap runs the Node host from a temporary directory and removes the temporary files on normal exit.

[The native build](../scripts/build.mjs) supplies a [terminal and socket implementation](../src/native/host.ts) of the [chat page interface](../src/main/chatPage.ts). Session management, agent connections, MCP, background work, tool permissions and history run through [the same main process](../src/main/main.ts) for both platforms. The host keeps Rex on a blank alternate screen during desktop Chat. Pressing Tab to switch to terminal scrollback shows the primary screen. It renders missed history on demand and streams new messages directly into Rex. Leaving that view or disconnecting covers the primary screen again. Agent text is stripped of terminal control characters.

The [Mac client](../native/mac/main.swift) reads structured events into [the existing chat store](../src/ui/native.tsx). The store stays live while timeline updates pause in terminal scrollback. The native editor uses the store for queueing and steering. The WebKit bridge accepts messages only from the main bundled page. HTML previews stay in sandboxed frames.

## Checks and limits

```sh
pnpm check
pnpm native --check
python3 scripts/native.py local --check
python3 scripts/native.py odyssey --check --handoffs
node bin/claudesaurus.mjs projects --check
node bin/claudesaurus.mjs pr backyardbit/claudesaurus#1 --check
```

The first replay runs offscreen without Rex. The other two launch temporary Rex sessions on the indicated hosts, force a helper restart with an encrypted draft, interrupt the socket during a rich preview, reconnect to the same chat, verify that the preview survives switching views, check the streamed terminal output and clean up the sessions if no other panes have been added. The chat checks also take a hidden WebKit snapshot at phone width and test touch scrolling, editing and sending a message to the replay host. None submits a model prompt. The replay exercises native controls, a multiline draft, image handoff, tool expansion, a synthetic rejection and structured answer, math, HTML sandboxing, streaming and cancellation.

- Terminal scrollback uses the terminal’s own font and line layout. Rich blocks appear as text or preview labels. Switching views retains the rich page in memory. A full reconnect can still reset previews or unfinished forms.
- The Mac panel is a separate window at normal window level. It hides without animation when Rex loses focus. While Rex is active, macOS title and focus notifications trigger a pane check. The panel checks focus every 150 ms and follows the terminal bounds at display speed during a sidebar animation. A brief blank background can appear before the new panel draws. Unusual splits, multiple displays and full-screen Spaces need further testing. The launch theme is sampled once. If cursor shaders are enabled in Rex when Chat connects, the Mac panel lets Rex draw its trail through the chat background. Chat mirrors the composer caret to the corresponding terminal cell, including while another split has focus. WebKit keeps drawing the insertion line between characters while Rex draws the selected effect behind it. Opaque content can cover part of the trail.
- Press **Load video** to transfer a host clip to WebKit in chunks. A clip must be a regular MP4, M4V, MOV or WebM file up to 128 MiB. The transfer is cancelled if the component closes. Codec support depends on macOS.
- Projects and pull request handoffs start a native tab on the same host. Their replay tests avoid external writes. Agent activity, viewers and subagent tabs require the Mac launcher.
- The updater prepares the next version on the Mac. Use `/restart` to load the newest installed helper and host bundle in the same pane and resume the conversation. Wait for active work to finish first. The agent must support resuming an existing conversation.

## Offscreen WebKit prototype

From the Mac checkout, run `pnpm prototype --demo` in a fresh Rex pane. The demo uses a recorded chat and simulated replies. Scroll up, press Cmd+D, then close the new split and type a draft. Return starts a simulated reply. Ctrl+C cancels a reply, Ctrl+L repaints the pane and Ctrl+Q quits.

| Command                         | Chat                  |
| ------------------------------- | --------------------- |
| `pnpm prototype --demo`         | Local demo            |
| `pnpm prototype odyssey --demo` | Demo through Odyssey  |
| `pnpm prototype`                | Live local agent      |
| `pnpm prototype odyssey`        | Live agent on Odyssey |

With an explicit host, keep the launcher running and select the new session under that host. The default `pnpm native` renderer remains unchanged.

WebKit runs on the Mac without showing its panel. Rex owns the visible surface and handles shortcuts. The renderer snapshots an opaque chat, compares rows with the previous frame, repositions identical Kitty images and encodes the rest as PNG. A terminal resize starts a new frame generation. The old image stays inside the terminal until the replacement arrives.

This experiment supports basic typing, paste, clicks and scrolling. Input uses terminal cell coordinates. Native text selection, IME composition, smooth video and full browser interaction are outside the prototype. Remote frames pass through the agent host and can lag. For frame sizes and row reuse, run `CHAT_OFFSCREEN_TRACE=1 pnpm prototype local --demo` from a separate terminal.
