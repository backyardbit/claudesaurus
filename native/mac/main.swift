import AppKit
import ApplicationServices
import WebKit

func fail(_ reason: String) -> Never {
  FileHandle.standardError.write(Data((reason + "\n").utf8))
  exit(1)
}

#if SWIFT_PACKAGE
let standalone = true
#else
let standalone = false
#endif

final class Client: NSObject, WKScriptMessageHandler {
  let panel = Panel(
    contentRect: .init(x: 0, y: 0, width: 800, height: 600),
    styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
  let resources = Resources()
  let web: WKWebView
  let composer: Composer
  let title: String
  let check: Bool
  var frame = NSRect.zero
  var mounted = false
  var rich = false
  lazy var splitSync = SplitSync.make(self)
  lazy var phone = Phone(self)
  var zoom = ChatZoom()
  lazy var tracker = RexPanelTracker(title: title) { [weak self] in self?.track($0) }
  var supportsViews = false
  private var supportsCursor = false
  private var cursorEnabled = false
  private let cursorCover = NSView()
  private var grid: RexGrid?
  private var caret: CGPoint?
  private func moveCaret() {
    guard cursorEnabled, let caret else { return }
    let size = web.bounds.size
    let scale = panel.backingScaleFactor
    let pixelSize = CGSize(width: size.width * scale, height: size.height * scale)
    var point = caret
    if let grid, let cell = grid.cell(at: caret, in: pixelSize, scale: scale) {
      point = cell.position
      cursorCover.frame = cell.cover
    } else {
      cursorCover.frame = CGRect(x: caret.x * size.width - 20, y: (1 - caret.y) * size.height - 30, width: 40, height: 60)
    }
    write(["kind": "caret", "x": point.x, "y": point.y])
  }
  private func syncCursor() {
    let enabled = supportsCursor && rich && !phone.active && !standalone && !panel.reconnecting
    guard enabled != cursorEnabled else { return }
    cursorEnabled = enabled
    cursorCover.isHidden = !enabled
    caret = nil
    cursorCover.frame = .zero
    web.setValue(!enabled, forKey: "drawsBackground")
    web.underPageBackgroundColor = enabled ? .clear : composer.palette.background
    deliver(["kind": "rexCursor", "enabled": enabled])
  }
  let backup = DraftBackup()
  let control = ProcessInfo.processInfo.environment["CHAT_CONTROL"].flatMap(Int32.init)
  let notice = ReconnectingView()
  var ending = false
  private var announcedVersion = ProcessInfo.processInfo.environment["CHAT_APP_VERSION"] ?? "0.0.0"
  func checkUpdate(_ file: String) {
    guard let version = try? String(contentsOfFile: file, encoding: .utf8),
      version.compare(announcedVersion, options: .numeric) == .orderedDescending,
      version.range(of: #"^\d+\.\d+\.\d+$"#, options: .regularExpression) != nil
    else { return }
    announcedVersion = version
    deliver(["kind": "event", "message": ["type": "updateReady", "version": version]])
  }

  var pendingReload = false
  func reloadWhenIdle() {
    pendingReload = true
    guard !check, !panel.reconnecting, !ending, !composer.sending, composer.state?.running != true,
      composer.state?.review != true
    else { return }
    backup?.flush()
    exit(75)
  }

  let output = DispatchQueue(label: "chat.output")
  var testing: Smoke?
  init(title: String, theme: String, check: Bool) {
    self.title = title
    self.check = check
    let colors = Palette(theme)
    composer = Composer(colors)
    let settings = WKWebViewConfiguration()
    settings.websiteDataStore = .nonPersistent()
    settings.setURLSchemeHandler(resources, forURLScheme: "claudesaurus")
    let initial =
      "window.rexTheme={theme:()=>JSON.parse("
      + String(decoding: try! JSONEncoder().encode(theme), as: UTF8.self) + "),onTheme:()=>()=>{}}"
    settings.userContentController.addUserScript(
      WKUserScript(source: initial, injectionTime: .atDocumentStart, forMainFrameOnly: true))
    if check {
      settings.userContentController.addUserScript(
        WKUserScript(
          source: """
            for (const kind of ['error','unhandledrejection']) addEventListener(kind,e=>window.webkit.messageHandlers.chat.postMessage(JSON.stringify({kind:"testError",error:String(e.message??e.reason)})));
            """, injectionTime: .atDocumentStart, forMainFrameOnly: true))
    }
    web = WKWebView(frame: panel.contentView!.bounds, configuration: settings)
    super.init()
    settings.userContentController.add(self, name: "chat")
    NSWorkspace.shared.notificationCenter.addObserver(
      self, selector: #selector(syncTransparency),
      name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
    web.navigationDelegate = resources
    resources.onFailure = { fail($0) }
    web.underPageBackgroundColor = colors.background
    web.isHidden = true
    panel.isReleasedWhenClosed = false
    panel.isMovable = false
    panel.hasShadow = false
    panel.isOpaque = false
    panel.backgroundColor = .clear
    RexPanelTracker.configure(panel)
    if !standalone && !check && !OffscreenPrototype.enabled {
      NotificationCenter.default.addObserver(self, selector: #selector(restoreStacking),
        name: NSWindow.didResignKeyNotification, object: panel)
    }
    cursorCover.wantsLayer = true
    cursorCover.layer?.backgroundColor = colors.background.cgColor
    cursorCover.isHidden = true
    panel.contentView!.addSubview(cursorCover)
    panel.contentView!.addSubview(web)
    panel.contentView!.addSubview(composer)
    panel.contentView!.addSubview(notice)
    composer.onEdit = { [weak self] text, images in self?.backup?.edit(text, images) }
    panel.isCurrent = { [weak self] in
      guard let self else { return false }
      return standalone || self.check || target(self.title)?.pane.focused == true
    }
    panel.focusPane = { [weak self] in
      guard let self else { return false }
      return self.check || target(self.title)?.pane.focus() == true
    }
    panel.onZoom = { [weak self] key in
      guard let self, self.zoom.adjust(key) else { return false }
      self.applyZoom()
      return true
    }
    applyZoom()
    panel.quit = { [weak self] in self?.quit() }
    composer.onResize = { [weak self] in self?.layout() }
    composer.onOpen = { [weak self] in self?.open() }
    composer.onAction = { [weak self] action in
      if action["kind"] as? String == "quit" { self?.quit() } else { self?.deliver(action) }
    }
    composer.onSend = { [weak self] text, now in
      guard let self else { return }
      self.deliver(["kind": "send", "text": text, "images": self.composer.images, "now": now]) {
        accepted in
        self.composer.sending = false
        self.composer.editor.isEditable = true
        if accepted { self.composer.restore("", []) }
        self.composer.refresh()
        if !self.rich { self.panel.makeFirstResponder(self.composer.editor) }
        if self.composer.state?.review == true { self.open() }
      }
    }
  }
  @objc private func syncTransparency() {
    let reduce = NSWorkspace.shared.accessibilityDisplayShouldReduceTransparency
    web.evaluateJavaScript("document.documentElement.toggleAttribute('data-reduce-transparency', \(reduce))")
  }
  func applyZoom() {
    web.pageZoom = phone.active ? 1 : zoom.factor
    composer.applyZoom(zoom)
    layout()
  }
  func layout() {
    if let size = phone.size {
      web.isHidden = false
      web.frame = NSRect(origin: .zero, size: size)
    }
    guard frame.width > 0 else { return }
    let rect = NSRect(
      origin: frame.origin,
      size: NSSize(
        width: frame.width,
        height: rich
          ? frame.height
          : min(
            max(composer.minimumHeight, frame.height * 0.40),
            composer.desiredHeight(for: frame.width))))
    if panel.frame != rect { panel.setFrame(rect, display: false) }
    notice.frame = NSRect(x: (rect.width - 172) / 2, y: rect.height - 52, width: 172, height: 36)
    syncCursor()
    let opaque = rich && !cursorEnabled
    if panel.isOpaque != opaque {
      panel.isOpaque = opaque
      panel.backgroundColor = opaque ? composer.palette.background : .clear
    }
    composer.isHidden = rich
    web.isHidden = !rich
    if rich {
      if let size = phone.size {
        web.frame = NSRect(
          x: max(0, (rect.width - size.width) / 2), y: rect.height - size.height, width: size.width,
          height: size.height)
      } else {
        web.frame = panel.contentView!.bounds
      }
    } else {
      composer.frame = panel.contentView!.bounds
    }
  }
  @objc private func restoreStacking() {
    guard panel.isVisible, splitSync?.hidden != true,
      let host = target(title)?.host?.coveringWindow(above: panel.windowNumber)
    else { return }
    panel.order(.above, relativeTo: host)
  }

  func track(_ placement: RexPlacement?) {
    splitSync?.track(placement)
    let active = placement?.pane.focused == true
    if panel.paneFocused != active {
      panel.paneFocused = active
      write(["kind": "focus", "focused": active])
      if !active { backup?.save() }
    }
    guard let placement else {
      if panel.isVisible { panel.orderOut(nil) }
      return
    }
    if frame != placement.frame {
      frame = placement.frame
      layout()
    }
    if splitSync?.hidden == true { return }
    let showing = !panel.isVisible
    if !showing, let host = placement.host?.coveringWindow(above: panel.windowNumber) {
      panel.order(.above, relativeTo: host)
    } else if showing || !panel.occlusionState.contains(.visible) {
      panel.orderFrontRegardless()
    }
    if showing { panel.makeFirstResponder(rich ? web : composer.editor) }
    panel.restoreKeyboardFocus(inChat: rich && !phone.active)
  }
  func open() {
    guard mounted, !rich, !composer.sending else { return }
    rich = true
    if supportsViews { write(["kind": "view", "view": "chat"]) }
    layout()
    deliver([
      "kind": "open", "text": composer.editor.string, "images": composer.images,
    ])
    panel.makeFirstResponder(web)
  }
  func quit() { write(["kind": "ui", "message": ["type": "quit"]]) }
  func write(_ object: [String: Any], duringRecovery: Bool = false) {
    guard !panel.reconnecting || duringRecovery else { return }
    if let message = object["message"] as? [String: Any], message["type"] as? String == "quit" {
      ending = true
    }
    guard var data = try? JSONSerialization.data(withJSONObject: object) else { return }
    data.append(10)
    let packet = data
    output.async { try? FileHandle.standardOutput.write(contentsOf: packet) }
  }
  func deliver(_ object: [String: Any], completion: ((Bool) -> Void)? = nil) {
    web.callAsyncJavaScript(
      resources.viewer
        ? "window.nativeViewer(packet);return true" : "return window.nativeChat.receive(packet)",
      arguments: ["packet": object], in: nil, in: .page
    ) { result in
      switch result {
      case .success(let value): completion?(value as? Bool == true)
      case .failure(let error):
        completion?(false)
        fail("Chat bridge failed: " + error.localizedDescription)
      }
    }
  }
  func receive(_ packet: [String: Any]) {
    testing?.received(packet)
    switch packet["kind"] as? String {
    case "event", "pr", "viewer", "viewerReady": deliver(packet)
    case "child":
      if let control, var bytes = try? JSONSerialization.data(withJSONObject: packet) {
        bytes.insert(67, at: 0)
        bytes.append(10)
        try? FileHandle(fileDescriptor: control, closeOnDealloc: false).write(contentsOf: bytes)
      }
    case "phone": phone.configure(packet)
    case "touch": if phone.active { deliver(packet) }
    case "splitPainted": splitSync?.painted(packet["epoch"] as? Int ?? -1)
    case "painted": if let id = packet["epoch"] as? Int { phone.painted(id) }
    case "rexGrid":
      if let width = packet["width"] as? CGFloat, let height = packet["height"] as? CGFloat,
         let columns = packet["columns"] as? CGFloat, let rows = packet["rows"] as? CGFloat {
        grid = RexGrid(width: width, height: height, columns: columns, rows: rows)
        moveCaret()
      }
    case "rexResize": if !standalone { tracker.terminalResized() }
    case "rexFocus":
      guard !standalone, !phone.active, !panel.reconnecting, panel.focusPane?() == true else { return }
      if !check { tracker.refresh() }
    case "views":
      supportsViews = true
      supportsCursor = packet["cursor"] as? Bool == true &&
        (check || UserDefaults(suiteName: "com.superlogical.rex")?.bool(forKey: "Workspace.cursorShadersEnabled") == true)
      layout()
    case "toggle": if !resources.viewer { open() }
    case "copy":
      if let text = packet["text"] as? String, !check, panel.isCurrent?() == true {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
      }
    case "restart":
      backup?.flush()
      exit(77)
    case "shutdown": ending = true
    case "occupied": fail("This chat already has a Mac client.")
    default: break
    }
  }
  func readHost() {
    while true {
      while let line = readLine() {
        guard
          let packet = (try? JSONSerialization.jsonObject(with: Data(line.utf8))) as? [String: Any]
        else { continue }
        DispatchQueue.main.async { self.receive(packet) }
      }
      let retry = DispatchQueue.main.sync { () -> Bool in
        if self.ending || self.control == nil { return false }
        self.backup?.flush()
        self.phone.clear()
        self.panel.reconnecting = true
        self.layout()
        self.notice.isHidden = false
        self.deliver(["kind": "disconnected"])
        return true
      }
      guard retry, let control else { break }
      shutdown(STDIN_FILENO, SHUT_RDWR)
      output.sync {}
      guard reconnectChat(control) == 0 else { break }
      DispatchQueue.main.sync {
        self.write(["kind": "ui", "message": ["type": "ready"]], duringRecovery: true)
      }
    }
    DispatchQueue.main.async {
      if self.check { fail("Host disconnected during the native check") }
      if self.ending {
        self.backup?.queue = []
        self.backup?.edit("", [])
      }
      self.backup?.flush()
      NSApp.terminate(nil)
    }
  }

  func checkViewer() {
    web.callAsyncJavaScript(
      """
      const result=projects ? await window.claudesaurusProjects.start() : await window.claudesaurusPr.target();
      if (!result || (projects ? !("projectId" in result) : !result.reference?.number)) throw Error("Missing viewer target");
      await new Promise(resolve=>{
        if(document.querySelector("#root > *"))return resolve();
        const o=new MutationObserver(()=>{if(document.querySelector("#root > *")){o.disconnect();resolve()}});
        o.observe(document.body,{subtree:true,childList:true});
      });
      return true;
      """, arguments: ["projects": resources.section == "projects"], in: nil, in: .page
    ) { result in
      if case .failure(let error) = result { fail(String(describing: error)) }
      FileHandle.standardError.write(
        Data(("PASS: " + self.resources.section + " native viewer loaded and answered\n").utf8))
      exit(0)
    }
  }

  func userContentController(
    _ manager: WKUserContentController, didReceive message: WKScriptMessage
  ) {
    guard message.frameInfo.isMainFrame, message.webView === web, web.url == resources.home,
      let line = message.body as? String, let data = line.data(using: .utf8),
      let packet = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any]
    else { return }
    switch packet["kind"] as? String {
    case "testError" where check: fail(packet["error"] as? String ?? "Unknown page error")
    case "mounted":
      guard !mounted else { return }
      mounted = true
      syncTransparency()
      if resources.viewer {
        rich = true
        layout()
        if !check { tracker.start() }
      } else if check {
        testing = Smoke(self)
        testing?.start()
      } else {
        if let backup, !backup.isEmpty {
          composer.restore(backup.text, backup.images)
          deliver(["kind": "restore", "queue": backup.queue])
        }
        open()
        if let file = ProcessInfo.processInfo.environment["CHAT_UPDATE_FILE"], !file.isEmpty {
          checkUpdate(file)
          Timer.scheduledTimer(withTimeInterval: 5, repeats: true) { [weak self] _ in
            self?.checkUpdate(file)
          }
        }
        #if SWIFT_PACKAGE
        workspace.show()
        #else
        if !OffscreenPrototype.enabled { tracker.start() }
        #endif
      }
      DispatchQueue.global(qos: .userInitiated).async { self.readHost() }
    case "edit":
      if rich, let text = packet["text"] as? String {
        backup?.edit(text, packet["images"] as? [[String: String]])
      }
    case "queue":
      if let queue = packet["queue"] as? [[String: Any]] {
        backup?.queue = queue
        backup?.schedule()
      }
    case "dirty": phone.invalidate()
    case "recovered":
      phone.invalidate()
      panel.reconnecting = false
      layout()
      notice.isHidden = true
      write(["kind": "focus", "focused": panel.paneFocused])
      if supportsViews { write(["kind": "view", "view": rich ? "chat" : "rex"]) }
      if panel.paneFocused { panel.makeFirstResponder(rich ? web : composer.editor) }
      if check && resources.viewer { checkViewer() }
      testing?.recovered()
    case "caret":
      if cursorEnabled, let x = packet["x"] as? CGFloat, let y = packet["y"] as? CGFloat {
        caret = CGPoint(x: x, y: y)
        moveCaret()
      }
    case "ui", "pr":
      if testing?.outgoing(packet) == true { return }
      write(packet)
    case "state":
      guard let state = try? JSONDecoder().decode(ChatState.self, from: data) else {
        fail("Incompatible chat state")
      }
      if !check && !OffscreenPrototype.enabled && state.phase != composer.state?.phase
        && ProcessInfo.processInfo.environment["CHAT_INLINE"] == nil
      {
        let message = state.phase == "ready" ? "Native chat ready" : "Native chat · " + state.phase
        FileHandle.standardError.write(Data((message + "\n").utf8))
      }
      let review = composer.state?.review ?? false
      composer.state = state
      composer.refresh()
      if !check && state.review && !review { open() }
      testing?.state(state)
      if pendingReload { reloadWhenIdle() }
    case "closed":
      guard let text = packet["text"] as? String,
        let images = packet["images"] as? [[String: String]]
      else { return }
      if standalone {
        deliver(["kind": "open", "text": text, "images": images])
        return
      }
      if supportsViews { write(["kind": "view", "view": "rex"]) }
      rich = false
      composer.restore(text, images)
      layout()
      panel.makeFirstResponder(composer.editor)
      testing?.closed()
    default: break
    }
  }
}

if CommandLine.arguments.dropFirst().first == "--register-links" {
  do { try RexLinks.install() } catch { fail(error.localizedDescription) }
  exit(0)
}
if Bundle.main.bundleIdentifier == RexLinks.identifier {
  let links = RexLinks()
  let handler = NSApplication.shared
  handler.setActivationPolicy(.accessory)
  handler.delegate = links
  withExtendedLifetime(links) { handler.run() }
  exit(0)
}

let check = CommandLine.arguments.contains("--check")
guard standalone || check || OffscreenPrototype.enabled || AXIsProcessTrusted() else {
  fail("The Mac launcher needs Accessibility permission to follow the Rex pane.")
}
if CommandLine.arguments.contains("--preflight") { exit(0) }
signal(SIGPIPE, SIG_IGN)
let app = NSApplication.shared
app.setActivationPolicy(standalone ? .regular : .accessory)
let client = Client(
  title: CommandLine.arguments.last!,
  theme: ProcessInfo.processInfo.environment["CHAT_THEME"] ?? "null", check: check)
#if SWIFT_PACKAGE
let workspace = Workspace(client)
#else
if !check && !OffscreenPrototype.enabled { client.panel.loadShortcuts() }
// Catch equivalents before AppKit dispatches them to menus, WebKit or the compact editor.
let shortcutMonitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .keyUp]) { event in
  let panel = client.panel
  guard panel.isKeyWindow, event.window === panel else { return event }
  if client.splitSync?.handle(event) == true { return nil }
  guard panel.shortcuts.forward(event) else { return event }
  // Rex can start splitting before it posts a focus or terminal size change.
  if event.type == .keyDown && !event.isARepeat { client.tracker.followResize() }
  return nil
}
#endif
client.web.load(URLRequest(url: client.resources.home))
DispatchQueue.main.asyncAfter(deadline: .now() + 25) {
  if !client.mounted || check { fail("Native startup or self-check timed out.") }
}
signal(SIGUSR1, SIG_IGN)
let reloadSource = DispatchSource.makeSignalSource(signal: SIGUSR1, queue: .main)
reloadSource.setEventHandler { client.reloadWhenIdle() }
reloadSource.resume()
app.run()
