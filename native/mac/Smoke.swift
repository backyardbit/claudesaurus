import AppKit
import WebKit

// Exercise AppKit focus decisions without ordering a window or taking the user's keyboard.
private final class FocusProbe: Panel {
  var key = false
  var requests = 0
  override var isKeyWindow: Bool { key }
  override func makeKey() {
    requests += 1
    key = true
  }
}

final class Smoke {
  unowned let client: Client
  enum Stage { case loading, rich, reconnecting, draft, reopened, send, working, cancel, finished }
  var stage = Stage.loading
  var rejected = false
  var answered = false
  var prompt = false
  var stream = false
  var receivedText = ""
  var clip = ""
  init(_ client: Client) { self.client = client }
  let pictures = [
    [
      "mimeType": "image/png",
      "data":
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
    ]
  ]
  func start() {
    let visible = client.title.unicodeScalars.filter { !$0.properties.isVariationSelector }
    guard String(visible) == "Claudesaurus", client.title.unicodeScalars.count == visible.count + 8
    else { fail("Rex must show Claudesaurus with a nonprinting pane ID") }
    if let backup = client.backup {
      if !FileManager.default.fileExists(atPath: backup.file.path) {
        client.composer.restore("Keep this draft", pictures)
        backup.queue = [["text": "Saved queue", "images": pictures]]
        backup.flush()
        exit(76)
      }
      guard backup.text == "Keep this draft", backup.images == pictures,
        backup.queue.first?["text"] as? String == "Saved queue",
        DraftBackup(file: backup.file, secret: "other").isEmpty
      else { fail("Encrypted draft restore failed") }
      client.deliver(["kind": "restore", "queue": backup.queue])
    }
    let grid = RexGrid(width: 24, height: 53, columns: 50, rows: 33)
    let pixels = CGSize(width: 1244, height: 1780)
    let insertion = CGPoint(x: 0.0853, y: 0.9063)
    guard let landing = grid.cell(at: insertion, in: pixels, scale: 2),
      Int(landing.y * grid.rows) == 30,
      Int(landing.x * grid.columns) == 3,
      grid.cell(at: insertion, in: CGSize(width: 2488, height: 1780), scale: 2) == nil
    else { fail("Rex grid padding displaced the shader from the insertion line") }
    var swipe = SidebarSwipe()
    func gesture(
      _ x: CGFloat, _ y: CGFloat, _ phase: NSEvent.Phase, _ enabled: Bool = true,
      _ momentum: NSEvent.Phase = []
    ) -> SidebarSwipe.Result {
      swipe.handle(dx: x, dy: y, phase: phase, momentum: momentum, enabled: enabled)
    }
    guard gesture(1, 12, .began) == .scroll, gesture(75, 2, .changed) == .scroll,
      gesture(53, 1, .began, false) == .scroll,
      gesture(10, 1, .began) == .consume, gesture(42, 1, .changed) == .toggle,
      gesture(66, 0, .changed) == .consume, gesture(52, 0, [], true, .changed) == .consume,
      gesture(-55, 1, .began) == .toggle, gesture(0, 4, .began) == .scroll
    else { fail("Sidebar gesture routing") }
    let left = AXUIElementCreateApplication(getpid())
    let right = AXUIElementCreateSystemWide()
    for field in [left, right] {
      guard let first = RexPane(matches: [left], field: field),
        let second = RexPane(matches: [right], field: field),
        first.focused == CFEqual(left, field), second.focused == CFEqual(right, field),
        RexPane(matches: [], field: field) == nil
      else { fail("Both splits must stay visible with only one focused") }
    }
    // Rex can focus the new split before publishing the old pane's narrower bounds.
    let split = RexPanelTracker(title: "split") { _ in }
    let originalFrame = NSRect(x: 0, y: 0, width: 920, height: 720)
    guard let active = RexPane(matches: [left], field: left),
      let sibling = RexPane(matches: [left], field: right)
    else { fail("Missing split") }
    split.track(RexPlacement(frame: originalFrame, pane: active))
    split.track(RexPlacement(frame: originalFrame, pane: sibling))
    guard let interval = split.geometryInterval, interval <= 1.0 / 60 else {
      fail("Split focus left the old panel on the idle timer: \(split.geometryInterval ?? 0)s")
    }
    split.track(nil)
    guard split.geometryInterval == nil else { fail("Hidden split kept sampling") }
    client.frame = NSRect(x: 10, y: 20, width: 1258, height: 890)
    let outer = client.frame.insetBy(dx: -7, dy: -25)
    for below in [false, true] {
      SplitSync.clip(client, outer: outer, below: below)
      let expected = below ? NSRect(x: 10, y: 490, width: 1258, height: 420)
        : NSRect(x: 10, y: 20, width: 622, height: 890)
      guard client.panel.frame == expected, client.web.frame == NSRect(origin: .zero, size: expected.size)
      else { fail("Predicted split did not reflow WebKit into the top-left pane") }
    }
    let host = RexWindow(pid: 42, bounds: CGRect(x: 20, y: 34, width: 1280, height: 900))
    func entry(_ id: Int, pid: Int32 = 42, layer: Int = 0, width: CGFloat = 1280) -> [String: Any] {
      [kCGWindowNumber as String: id, kCGWindowOwnerPID as String: pid,
       kCGWindowLayer as String: layer, kCGWindowBounds as String:
        ["X": 20, "Y": 34, "Width": width, "Height": 900] as [String: CGFloat]]
    }
    let unrelated = [entry(1, pid: 43), entry(2, layer: 5), entry(3, width: 160)]
    guard host.number(in: unrelated) == nil,
      host.number(in: unrelated + [entry(4), entry(5)]) == 4
    else { fail("Only the frontmost matching Rex window can cover the chat") }
    checkKeyboardFocus()
    checkShortcuts()
    let center = NotificationCenter()
    var hidden = false
    let tracker = RexPanelTracker(title: "test") { hidden = $0 == nil }
    tracker.observe(center)
    center.post(
      name: NSWorkspace.didActivateApplicationNotification, object: nil,
      userInfo: [NSWorkspace.applicationUserInfoKey: NSRunningApplication.current])
    guard hidden, client.panel.level == .normal, client.panel.animationBehavior == .none,
      !client.panel.collectionBehavior.contains(.canJoinAllSpaces)
    else { fail("Panel must hide immediately when another app activates") }
    let original = client.zoom
    guard ChatZoom(rexSize: nil).points == 18, ChatZoom(rexSize: 20).points == 20 else {
      fail("Rex zoom baseline")
    }
    client.zoom = ChatZoom(rexSize: 20)
    client.frame = NSRect(x: 0, y: 0, width: 340, height: 250)
    client.applyZoom()
    let composer = client.composer
    composer.restore("Keep my selection", [])
    let selection = NSRange(location: 5, length: 2)
    composer.editor.setSelectedRange(selection)
    func shortcut(_ key: String, _ modifiers: NSEvent.ModifierFlags, _ expected: CGFloat) {
      guard
        let event = NSEvent.keyEvent(
          with: .keyDown, location: .zero, modifierFlags: modifiers, timestamp: 0,
          windowNumber: client.panel.windowNumber, context: nil, characters: key,
          charactersIgnoringModifiers: key, isARepeat: false, keyCode: 0),
        client.panel.performKeyEquivalent(with: event),
        composer.editor.font?.pointSize == expected,
        abs(client.web.pageZoom - expected / 15) < 0.001,
        composer.editor.selectedRange() == selection,
        composer.editor.string == "Keep my selection"
      else { fail("Zoom shortcut failed for " + key) }
      composer.layoutSubtreeIfNeeded()
      guard !client.panel.isOpaque, client.panel.backgroundColor.alphaComponent == 0,
        composer.box.bounds.contains(composer.field.frame),
        composer.box.bounds.contains(composer.send.frame),
        composer.field.frame.maxX <= composer.send.frame.minX,
        composer.status.frame.maxX <= composer.bounds.width
      else { fail("Zoomed controls overlap") }
    }
    shortcut("=", .command, 21)
    shortcut("-", .control, 20)
    shortcut("+", [.command, .shift], 21)
    shortcut("0", .command, 20)
    client.zoom = original
    client.applyZoom()
    composer.restore("", [])
    client.frame = NSRect(x: 0, y: 0, width: 920, height: 720)
    client.layout()
  }
  private func checkShortcuts() {
    var router = RexShortcuts()
    func key(_ text: String, _ code: UInt16, _ flags: NSEvent.ModifierFlags = [],
      up: Bool = false) -> Bool {
      guard let event = NSEvent.keyEvent(
        with: up ? .keyUp : .keyDown, location: .zero, modifierFlags: flags, timestamp: 0,
        windowNumber: 0, context: nil, characters: text, charactersIgnoringModifiers: text,
        isARepeat: false, keyCode: code)
      else { fail("Could not create shortcut") }
      return router.routes(event)
    }
    guard key("t", 17, .command), key("t", 17, up: true), !key("t", 17),
      key("P", 35, [.command, .shift]), key("l", 37, [.command, .option]),
      key("h", 4, [.control, .option]), key("\t", 48, .control),
      !key("v", 9, .command), !key("q", 12, .control), !key("=", 24, .command),
      !key("\r", 36, .control), !key("\t", 48), !key("e", 14, .option)
    else { fail("Rex shortcuts conflicted with editing") }
    guard router.defaultSplit(below: false), router.defaultSplit(below: true) else {
      fail("Default split shortcuts disabled")
    }
    router.bindings = [
      .init(keys: ["cmd+d"], action: "custom", mode: nil, args: nil),
      .init(keys: ["alt+cmd+p"], action: "client.mode.enter", mode: nil,
        args: .init(name: "pane", once: false)),
      .init(keys: ["h"], action: "pane.focus.left", mode: "pane", args: nil),
      .init(keys: ["q"], action: "client.mode.exit", mode: "pane", args: nil),
      .init(keys: ["ctrl+b", "t"], action: "client.tab.new", mode: nil, args: nil),
    ]
    guard !router.defaultSplit(below: false), router.defaultSplit(below: true),
      !key("h", 4), key("p", 35, [.command, .option]), !router.defaultSplit(below: true),
      key("h", 4), key("q", 12),
      !key("h", 4), key("b", 11, .control), key("t", 17), !key("t", 17)
    else { fail("Rex mode or key sequence lost") }
    _ = key("b", 11, .control)
    router.reset()
    guard !key("t", 17) else { fail("Stale Rex prefix swallowed typing after a focus change") }
  }

  private func checkKeyboardFocus() {
    let originalFocus = client.panel.focusPane
    defer { client.panel.focusPane = originalFocus }
    var transfers = 0
    client.panel.focusPane = {
      transfers += 1
      return true
    }
    client.panel.reconnecting = true
    client.receive(["kind": "rexFocus"])
    client.panel.reconnecting = false
    guard transfers == 0 else { fail("Reconnecting pane handled a focus request") }
    client.receive(["kind": "rexFocus"])
    guard transfers == 1 else { fail("Rex focus did not reach the pane") }

    let probe = FocusProbe(
      contentRect: .zero, styleMask: .nonactivatingPanel, backing: .buffered, defer: true)
    var current = true
    probe.isCurrent = { current }
    for _ in 0..<20 {
      probe.key = false
      probe.paneFocused = false
      probe.restoreKeyboardFocus(inChat: true)
      probe.paneFocused = true
      probe.restoreKeyboardFocus(inChat: false)
      probe.reconnecting = true
      probe.restoreKeyboardFocus(inChat: true)
      probe.reconnecting = false
      current = false
      probe.restoreKeyboardFocus(inChat: true)
      guard !probe.key else { fail("Inactive or stale pane took the keyboard") }
      current = true
      probe.restoreKeyboardFocus(inChat: true)
      probe.restoreKeyboardFocus(inChat: true)
      guard probe.key else { fail("Returning to Chat lost keyboard focus") }
      probe.key = false
      probe.restoreKeyboardFocus(inChat: true)
      guard probe.key else { fail("Clicking the active header lost keyboard focus") }
    }
    guard probe.requests == 40 else { fail("Repeated geometry updates reclaimed the keyboard") }
    guard let quit = NSEvent.keyEvent(
      with: .keyDown, location: .zero, modifierFlags: .control, timestamp: 0,
      windowNumber: 0, context: nil, characters: "q", charactersIgnoringModifiers: "q",
      isARepeat: false, keyCode: 12)
    else { fail("Could not create a local shortcut") }
    var quits = 0
    probe.quit = { quits += 1 }
    current = false
    _ = probe.performKeyEquivalent(with: quit)
    guard quits == 0 else { fail("Stale panel handled quit after a split switch") }
    current = true
    _ = probe.performKeyEquivalent(with: quit)
    guard quits == 1 else { fail("Current panel lost its shortcut") }
  }

  func outgoing(_ packet: [String: Any]) -> Bool {
    guard let message = packet["message"] as? [String: Any] else { return false }
    if message["type"] as? String == "prompt" {
      if stage == .finished && message["text"] as? String == "Mobile check" { return false }
      guard message["text"] as? String == "Native check" && stage == .send else {
        fail("Unexpected prompt in replay")
      }
      prompt = true
    }
    if message["type"] as? String == "permission" {
      rejected =
        message["requestId"] as? String == "test-permission"
        && message["optionId"] as? String == "deny"
    }
    if message["type"] as? String == "answer" {
      let answer = message["answer"] as? [String: Any]
      answered =
        message["requestId"] as? String == "test-question"
        && answer?["action"] as? String == "accept"
    }
    if message["type"] as? String == "probe" { fail("A child frame reached the bridge") }
    return false
  }
  func received(_ packet: [String: Any]) {
    if stage == .finished, let message = packet["message"] as? [String: Any],
      message["type"] as? String == "userMessage", message["text"] as? String == "Mobile check"
    {
      client.phone.clear()
      client.web.evaluateJavaScript(
        "document.querySelector('.composer textarea').dispatchEvent(new KeyboardEvent('keydown',{key:'Tab',bubbles:true,cancelable:true}))"
      )
    }
    if let url = packet["clip"] as? String { clip = url }
    if stage == .working || stage == .send, let message = packet["message"] as? [String: Any],
      let update = message["update"] as? [String: Any],
      update["sessionUpdate"] as? String == "agent_message_chunk"
    {
      if let content = update["content"] as? [String: Any], let text = content["text"] as? String {
        receivedText += text
      }
      guard receivedText.contains("replayed text") else { return }
      stream = true
      stage = .cancel
      client.deliver(["kind": "cancel"])
    }
  }
  func state(_ state: ChatState) {
    switch stage {
    case .loading where state.usage == 21:
      guard state.options.count == 3, client.panel.frame.height == client.composer.minimumHeight
      else {
        fail("Missing native controls")
      }
      client.composer.restore("one\ntwo\nthree", [])
      guard client.panel.frame.height > client.composer.minimumHeight else {
        fail("Multiline composer did not grow")
      }
      let composer = client.composer
      composer.restore(String(repeating: "Long draft\n", count: 60), [])
      composer.layoutSubtreeIfNeeded()
      composer.editor.scrollRangeToVisible(composer.editor.selectedRange())
      guard composer.box.bounds.contains(composer.field.frame),
        !composer.field.hasVerticalScroller, !composer.field.hasHorizontalScroller,
        composer.field.documentVisibleRect.minY > 0
      else { fail("Native draft must scroll without scrollbars") }
      guard abs(client.web.pageZoom - client.zoom.factor) < 0.001 else {
        fail("WebKit reset zoom on load")
      }
      let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
      defer { try? FileManager.default.removeItem(at: file) }
      try! "9.8.7".write(to: file, atomically: true, encoding: .utf8)
      client.checkUpdate(file.path)
      try! "9.8.6".write(to: file, atomically: true, encoding: .utf8)
      client.checkUpdate(file.path)
      stage = .rich
      client.deliver([
        "kind": "event",
        "message": [
          "type": "permissionRequest", "requestId": "test-permission",
          "toolCall": ["toolCallId": "t1", "title": "Test request"],
          "options": [["kind": "reject_once", "optionId": "deny", "name": "Reject"]],
        ],
      ])
      client.deliver([
        "kind": "event",
        "message": [
          "type": "question",
          "question": [
            "requestId": "test-question", "message": "Pick one", "kind": "form",
            "toolCallId": NSNull(),
            "form": [
              "type": "object",
              "properties": ["topic": ["type": "string", "enum": ["A", "B"], "default": "A"]],
            ],
          ],
        ],
      ])
      client.composer.restore("Keep this draft", pictures)
      client.open()
      client.web.callAsyncJavaScript(
        """
        await new Promise(resolve=>{
          const ready=()=>document.querySelector('.html-frame') && document.querySelector('.katex') && document.querySelector('.question') && document.querySelector('.permission:not(.question)');
          if(ready()) return resolve();
          const observer=new MutationObserver(()=>{if(ready()){observer.disconnect();resolve()}});
          observer.observe(document.body,{subtree:true,childList:true});
        });
        const input=document.querySelector('.composer textarea');
        if (document.querySelector('[title^="Return to Rex"]') || [...document.querySelectorAll('button')].some(b=>b.textContent.trim()==='Rex scroll')) throw Error('Unexpected Rex scroll button');
        const banner=document.querySelector('.update-toast');
        if (!banner?.textContent.includes('v9.8.7') || !banner.querySelector('.update-toast-action')?.textContent.includes('/restart')) throw Error('Missing native update notice');
        banner.querySelector('[aria-label="Dismiss update notification"]').click();
        const preview=document.querySelector('.html-frame');
        if (!input || input.value!=='Keep this draft' || !document.querySelector('.user') || !document.querySelector('.attachment img')) throw Error('Missing draft or thread');
        const root=document.documentElement;
        for (let layer=document.querySelector('.scroller');layer;layer=layer.parentElement) {
          if (layer!==document.body && getComputedStyle(layer).backgroundColor!=='rgba(0, 0, 0, 0)')
            throw Error('Rex shader obscured by '+layer.tagName+'.'+layer.className);
        }
        if (!root.hasAttribute('data-rex-cursor')) throw Error('Rex cursor not enabled');
        const scroller=document.querySelector('.scroller');
        const dock=input.closest('.dock');
        const background=getComputedStyle(scroller).backgroundImage;
        if (!background.startsWith('linear-gradient') || parseFloat(scroller.style.getPropertyValue('--dock-height'))!==dock.offsetHeight)
          throw Error('Missing Rex cursor cover under dock');
        const handler=window.webkit.messageHandlers.chat;
        const post=handler.postMessage;
        let point=[];
        handler.postMessage=function(payload){
          const packet=JSON.parse(payload);
          if(packet.kind==='caret') point=[packet.x*innerWidth,packet.y*innerHeight];
          return post.call(this,payload);
        };
        const setCaret=i=>{
          input.setSelectionRange(i,i);
          document.dispatchEvent(new Event('selectionchange'));
          return point;
        };
        setCaret(input.value.length); // Force a change even when the draft opens at zero.
        const [startX,startY]=setCaret(0);
        const [endX,endY]=setCaret(input.value.length);
        if (getComputedStyle(input).caretColor==='rgba(0, 0, 0, 0)')
          throw Error('Missing WebKit insertion line');
        const box=input.getBoundingClientRect();
        if (!(startX>=box.left-1 && endX>startX && endX<=box.right && startY>box.top && endY<box.bottom)) throw Error('Rex caret missed composer '+[startX,startY,endX,endY]);
        const saved=input.value, height=input.style.height;
        input.style.height='5em';
        input.value='W'.repeat(Math.ceil(box.width/6));
        const first=setCaret(0);
        const wrapped=setCaret(input.value.length);
        if (!(wrapped[1]>first[1])) throw Error('Rex cursor stayed on the first line');
        input.value=saved;
        input.style.height=height;
        setCaret(saved.length);
        handler.postMessage=post;
        if (getComputedStyle(scroller).backgroundImage!==background ||
            [scroller,dock,input.closest('.composer')].some(el=>getComputedStyle(el,'::before').maskImage.includes('radial-gradient')))
          throw Error('Moving cutout around WebKit caret');
        if (restore) {
          if(document.querySelector('.queued .dim')?.textContent!=='Restored' || document.querySelector('.queued-text')?.textContent!=='Saved queue') throw Error('Queue lost');
          document.querySelector('.queued button[title=Remove]').click();
        }
        const style=getComputedStyle(input.closest('.composer'));
        const blurred=(style.backdropFilter || style.webkitBackdropFilter)?.includes('blur(');
        if (blurred === \(NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency))
          throw Error('Default Chat glass must follow Reduce Transparency');
        {
          const bottom=scroller.getBoundingClientRect().bottom;
          if (Math.abs(bottom-dock.getBoundingClientRect().bottom)>1 ||
              parseFloat(getComputedStyle(scroller).scrollPaddingBottom)<dock.offsetHeight-1 ||
              parseFloat(getComputedStyle(scroller).paddingBottom)<dock.offsetHeight)
            throw Error('Chat must scroll behind the dock with clearance for the last message');
        }
        const draft=input.cloneNode(false);
        draft.value='Long draft\\n'.repeat(60);
        draft.style.overflowY='auto';
        input.after(draft);
        draft.scrollTop=40;
        if (!draft.scrollTop || (getComputedStyle(draft).scrollbarWidth!=='none' && getComputedStyle(draft,'::-webkit-scrollbar').display!=='none')) throw Error('Rich draft must scroll without scrollbars');
        draft.remove();
        if (preview.sandbox.contains('allow-same-origin') || !preview.sandbox.contains('allow-scripts')) throw Error('Unsafe preview');
        const tool=document.querySelector('[data-tool="t1"] .tool-row');
        if (!tool || tool.disabled) throw Error('Missing expandable tool');
        tool.click();
        document.querySelector('.permission:not(.question) .permission-options button').click();
        document.querySelector('.question .permission-options .primary').click();
        const probe=document.createElement('iframe');
        probe.sandbox='allow-scripts';
        probe.srcdoc='<script>window.webkit?.messageHandlers.chat.postMessage(JSON.stringify({kind:"ui",message:{type:"probe"}}));parent.postMessage("tested","*")</script>';
        await new Promise(resolve=>{
          window.addEventListener('message',function done(e){
            if(e.source===probe.contentWindow && e.data==='tested'){window.removeEventListener('message',done);resolve()}
          });
          document.body.appendChild(probe);
        });
        probe.remove();
        const data=await window.loadVideo(clip,new AbortController().signal,()=>{});
        const video=document.createElement("video");
        const media=URL.createObjectURL(data);
        try {
          await new Promise((resolve,reject)=>{
            video.muted=true;
            video.playsInline=true;
            video.onloadedmetadata=resolve;
            video.onerror=()=>reject(Error("Video metadata could not be decoded"));
            video.src=media;
            video.load();
          });
          if(video.videoWidth!==32 || video.videoHeight!==32)throw Error("Incorrect video dimensions");
        }finally{URL.revokeObjectURL(media)}

        return true;
        """, arguments: ["restore": client.backup != nil, "clip": clip], in: nil, in: .page
      ) { result in
        if case .failure(let error) = result { fail(String(describing: error)) }
        if self.client.control != nil {
          self.stage = .reconnecting
          shutdown(STDIN_FILENO, SHUT_RDWR)
        } else {
          for (kind, id) in [
            ("permissionClosed", "test-permission"), ("questionClosed", "test-question"),
          ] {
            self.client.deliver(["kind": "event", "message": ["type": kind, "requestId": id]])
          }
          self.testPhone()
        }
      }
    case .send where state.running:
      stage = .working
    case .cancel where !state.running:
      guard stream, prompt, rejected, answered, client.composer.editor.string.isEmpty else {
        fail("Replay incomplete")
      }
      stage = .finished
      FileHandle.standardError.write(
        Data(
          "PASS: app switch, text zoom, draft selection, scrollbar-free drafts, native controls, history, tools, rejection, question, math, HTML, host video metadata, frame isolation, persistent preview, image and draft handoff, send, stream, cancel\n"
            .utf8))
      client.receive(["kind": "phone", "epoch": 902, "width": 390, "height": 650])
    default: break
    }
  }
  func recovered() {
    if stage == .loading || stage == .rich {
      FileHandle.standardError.write(
        Data("PASS: helper restart, encrypted text, image and queued draft recovery\n".utf8))
      return
    }
    guard stage == .reconnecting, !client.panel.reconnecting else { fail("Unexpected reconnect") }
    client.web.evaluateJavaScript(
      """
        document.querySelector('.composer textarea')?.value==='Keep this draft' &&
        !!document.querySelector('.attachment img') && !!document.querySelector('.html-frame')
      """
    ) { value, _ in
      guard value as? Bool == true else { fail("Draft or preview lost on reconnect") }
      FileHandle.standardError.write(Data("PASS: same-window reconnect and draft recovery\n".utf8))
      self.testPhone()
    }
  }

  var probing = false
  func testPhone() {
    probing = true
    client.receive(["kind": "phone", "epoch": 900, "width": 390, "height": 496])
  }
  func snapshot(_ png: String, _ id: Int) -> Bool {
    if id == 902 && stage == .finished {
      client.deliver(["kind": "touch", "input": ["text": "Mobile check"]]) { accepted in
        guard accepted else { fail("Phone typing was rejected") }
        self.tapSend()
      }
      return true
    }
    return testDraft(png, id)
  }
  func tapSend() {
    client.web.callAsyncJavaScript(
      """
      const button=document.querySelector(".composer button.send");
      const field=document.querySelector(".composer textarea");
      if(!field || field.value!=="Mobile check")throw Error("Phone input did not reach the composer");
      if(!button || button.disabled)throw Error("Phone send unavailable after typing");
      const r=button.getBoundingClientRect();
      const x=Math.floor((r.left+r.width/2)/innerWidth*44);
      const y=Math.floor((r.top+r.height/2)/innerHeight*36);
      window.nativeChat.receive({kind:"touch",input:{x:(x+.5)/44,y:(y+.5)/36}});
      return true;
      """, arguments: [:], in: nil, in: .page
    ) { result in
      if case .failure(let error) = result { fail(String(describing: error)) }
    }
  }
  func testDraft(_ png: String, _ id: Int) -> Bool {
    guard probing, id == 900 else { return false }
    probing = false
    guard let bytes = Data(base64Encoded: png), bytes.count > 10000,
      let image = NSBitmapImageRep(data: bytes), image.pixelsWide >= 390
    else { fail("Empty mobile frame") }
    client.web.callAsyncJavaScript(
      """
      const input=document.querySelector('.composer textarea'), list=document.querySelector('.scroller');
      if(innerWidth!==390||!list||!input||input.value!=='Keep this draft')throw Error('Phone viewport or draft missing '+innerWidth);
      const send=input=>window.nativeChat.receive({kind:"touch",input});
      list.scrollTop=0;
      const r=list.getBoundingClientRect();
      send({x:.5,y:(r.top+r.height*.5)/innerHeight,scroll:3});
      if(!list.scrollTop)throw Error("Phone scroll failed "+[list.scrollHeight,list.clientHeight]);
      input.blur();
      const box=input.getBoundingClientRect();
      send({x:(box.left+15)/innerWidth,y:(box.top+10)/innerHeight});
      if(document.activeElement!==input)throw Error("Phone tap failed");
      input.setSelectionRange(input.value.length,input.value.length);
      send({text:" 🦕"});
      if(input.value!=='Keep this draft 🦕')throw Error('Phone text failed');
      send({key:'Backspace'});send({key:'Backspace'});
      if(input.value!=='Keep this draft')throw Error('Phone deletion failed');
      return true;
      """, arguments: [:], in: nil, in: .page
    ) { result in
      if case .failure(let error) = result { fail(String(describing: error)) }
      FileHandle.standardError.write(
        Data(
          ("PASS: hidden WebKit phone frame " + String(bytes.count)
            + " bytes, tap, scroll, typing, Unicode deletion and draft handoff\n").utf8))
      self.client.phone.clear()
      self.returnToRex()
    }
    return true
  }
  func returnToRex() {
    stage = .draft
    client.web.callAsyncJavaScript(
      """
      await new Promise(resolve=>{
        const ready=()=>!document.querySelector('.question, .permission');
        if(ready()) return resolve();
        const observer=new MutationObserver(()=>{if(ready()){observer.disconnect();resolve()}});
        observer.observe(document.body,{subtree:true,childList:true});
      });
      window.savedPreview=document.querySelector('.html-frame');
      document.querySelector('.composer textarea').dispatchEvent(new KeyboardEvent('keydown',{key:'Tab',bubbles:true,cancelable:true}));
      return true;
      """, arguments: [:], in: nil, in: .page
    ) { result in
      if case .failure(let error) = result { fail(String(describing: error)) }
    }
  }

  func closed() {
    if stage == .finished {
      client.output.sync {}
      FileHandle.standardError.write(
        Data("PASS: phone Send tap acknowledged by replay host\n".utf8))
      exit(0)
    }
    if stage == .reopened {
      guard client.composer.editor.string == "From Rex", client.composer.images == pictures else {
        fail("Lost edited Rex draft")
      }
      stage = .send
      client.composer.restore("Native check", [])
      client.composer.submitText(false)
      return
    }
    guard stage == .draft, client.composer.editor.string == "Keep this draft",
      client.composer.images.count == 1,
      client.panel.frame.height == client.composer.minimumHeight
    else { fail("Draft lost") }
    stage = .reopened
    client.composer.restore("From Rex", pictures)
    client.open()
    client.web.callAsyncJavaScript(
      """
      await new Promise(resolve=>{
        const ready=()=>document.querySelector('.composer textarea')?.value==='From Rex';
        if(ready()) return resolve();
        const observer=new MutationObserver(()=>{if(ready()){observer.disconnect();resolve()}});
        observer.observe(document.body,{subtree:true,childList:true});
      });
      if (!window.savedPreview || document.querySelector('.html-frame')!==window.savedPreview) throw Error('Preview reset');
      document.querySelector('.composer textarea').dispatchEvent(new KeyboardEvent('keydown',{key:'Tab',bubbles:true,cancelable:true}));
      return true;
      """, arguments: [:], in: nil, in: .page
    ) { result in
      if case .failure(let error) = result { fail(String(describing: error)) }
    }
  }
}
