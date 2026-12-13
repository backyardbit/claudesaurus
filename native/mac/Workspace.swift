#if SWIFT_PACKAGE
import AppKit
import SwiftTerm

private struct Session: Decodable {
  struct Tab: Decodable {
    struct Layer: Decodable {
      let kind: String
      let layout: Tile?
    }
    let window_id: String
    let focused_block_id: String?
    let layers: [Layer]
    var root: Tile? { layers.first { $0.kind == "tiled" }?.layout }
    var panes: [Tile] { root?.leaves ?? [] }
  }
  let active_window_id: String?
  let windows: [Tab]
}

private struct Tile: Decodable {
  final class Split: Decodable {
    let before, after: Tile
    let direction: String
    var ratio: CGFloat
    var sideBySide: Bool { direction == "horizontal" }
  }
  let block_id: String?
  let split: Split?
  var leaves: [Tile] {
    if let split { return split.before.leaves + split.after.leaves }
    return block_id != nil ? [self] : []
  }
}

private final class Canvas: NSView {
  struct Divider {
    let split: Tile.Split
    let area: NSRect
    let handle: NSRect
  }

  override var isFlipped: Bool { true }
  var root: Tile?
  var panes: [(Tile, NSView)] = []
  var commit: ((Tile.Split) -> Void)?
  private var dividers: [Divider] = []
  private var drag: Divider?

  override func layout() {
    super.layout()
    dividers.removeAll()
    if let root { arrange(root, in: bounds) }
    window?.invalidateCursorRects(for: self)
  }

  private func arrange(_ tile: Tile, in area: NSRect) {
    guard let split = tile.split else {
      panes.first { $0.0.block_id == tile.block_id }?.1.frame = area
      return
    }
    let across = split.sideBySide
    let edge: CGRectEdge = across ? .minXEdge : .minYEdge
    let extent = across ? area.width : area.height
    let offset = (max(0, extent - 1) * split.ratio).rounded()
    let (first, rest) = area.divided(atDistance: offset, from: edge)
    let (line, last) = rest.divided(atDistance: 1, from: edge)
    let handle = line.insetBy(dx: across ? -3 : 0, dy: across ? 0 : -3)
    dividers.append(Divider(split: split, area: area, handle: handle))
    arrange(split.before, in: first)
    arrange(split.after, in: last)
  }

  override func resetCursorRects() {
    super.resetCursorRects()
    for divider in dividers {
      addCursorRect(divider.handle, cursor: divider.split.sideBySide ? .resizeLeftRight : .resizeUpDown)
    }
  }

  func divider(at point: NSPoint) -> Divider? {
    dividers.first { $0.handle.contains(point) }
  }

  override func hitTest(_ point: NSPoint) -> NSView? {
    if divider(at: convert(point, from: superview)) != nil { return self }
    return super.hitTest(point)
  }

  override func mouseDown(with event: NSEvent) {
    drag = divider(at: convert(event.locationInWindow, from: nil))
  }

  func move(_ divider: Divider, to point: NSPoint) {
    let area = divider.area
    let ratio = divider.split.sideBySide
      ? (point.x - area.minX) / max(1, area.width)
      : (point.y - area.minY) / max(1, area.height)
    divider.split.ratio = min(0.9, max(0.1, ratio))
    needsLayout = true
    layoutSubtreeIfNeeded()
  }

  override func mouseDragged(with event: NSEvent) {
    if let drag { move(drag, to: convert(event.locationInWindow, from: nil)) }
  }

  override func mouseUp(with event: NSEvent) {
    if let drag { commit?(drag.split) }
    drag = nil
  }
}

final class Workspace: NSObject, NSWindowDelegate {
  private let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1160, height: 760),
    styleMask: [.titled, .resizable, .closable, .miniaturizable], backing: .buffered, defer: false)
  private let canvas = Canvas()
  private let tabs = NSStackView()
  private let events = Process()
  private let queue = DispatchQueue(label: "workspace.rex")
  private let session = ProcessInfo.processInfo.environment["CHAT_WORKSPACE_SESSION"]!
  private let chat = ProcessInfo.processInfo.environment["CHAT_WORKSPACE_BLOCK"]!
  private let cwd = ProcessInfo.processInfo.environment["CHAT_WORKSPACE_CWD"]!
  private let client: Client
  private var terminals: [String: LocalProcessTerminalView] = [:]
  private var active = ""
  private var selected = 0
  private var windows: [Session.Tab] = []
  private let checking = ProcessInfo.processInfo.environment["CHAT_WORKSPACE_TEST"] == "1"
    && ProcessInfo.processInfo.environment["CHAT_DEMO"] == "1"
  private var step = 0

  init(_ client: Client) {
    self.client = client
    super.init()
  }

  func show() {
    window.title = "Claudesaurus · Rex workspace"
    NotificationCenter.default.addObserver(forName: NSApplication.willTerminateNotification,
      object: nil, queue: .main) { [weak self] _ in self?.stop() }
    window.delegate = self
    window.isReleasedWhenClosed = false
    window.contentMinSize = NSSize(width: 540, height: 320)
    window.center()
    let root = window.contentView!
    tabs.orientation = .horizontal
    tabs.spacing = 5
    for view in [tabs, canvas] {
      view.translatesAutoresizingMaskIntoConstraints = false
      root.addSubview(view)
    }
    NSLayoutConstraint.activate([
      tabs.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 10),
      tabs.topAnchor.constraint(equalTo: root.topAnchor, constant: 4),
      canvas.topAnchor.constraint(equalTo: root.topAnchor, constant: 34),
      canvas.bottomAnchor.constraint(equalTo: root.bottomAnchor),
      canvas.leadingAnchor.constraint(equalTo: root.leadingAnchor),
      canvas.trailingAnchor.constraint(equalTo: root.trailingAnchor),
    ])
    client.web.removeFromSuperview()
    client.web.isHidden = false
    client.panel.paneFocused = true
    client.web.clipsToBounds = true
    canvas.addSubview(client.web)
    canvas.commit = { [weak self] split in
      guard let self, let before = split.before.leaves.last?.block_id,
        let after = split.after.leaves.first?.block_id else { return }
      let args: [String: Any] = [
        "direction": split.direction, "before_block_id": before,
        "after_block_id": after, "ratio": split.ratio,
      ]
      guard let data = try? JSONSerialization.data(withJSONObject: args) else { return }
      self.command(["api", "call", "-s", self.session, "session.resize_pane",
        String(decoding: data, as: UTF8.self)])
    }
    if checking {
      DispatchQueue.main.asyncAfter(deadline: .now() + 18) { fail("Workspace test timed out") }
    } else {
      window.makeKeyAndOrderFront(nil)
      NSApp.activate()
    }
    NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .leftMouseDown]) { [weak self] event in
      guard let self, event.window === self.window else { return event }
      if event.type == .leftMouseDown {
        let point = self.canvas.convert(event.locationInWindow, from: nil)
        if self.canvas.divider(at: point) != nil { return event }
        if let entry = self.canvas.panes.first(where: { $0.1.frame.contains(point) }),
          let id = entry.0.block_id, id != self.active {
          self.focus(id)
          self.command(["focus", "-s", self.session, id])
        }
      } else if self.shortcut(event) { return nil }
      return event
    }
    observe()
    command([])
  }

  private func shortcut(_ event: NSEvent) -> Bool {
    let flags = event.modifierFlags.intersection([.control, .command, .option, .shift])
    guard flags.contains(.command) else { return false }
    let key = event.charactersIgnoringModifiers?.lowercased() ?? ""
    if flags == [.command, .shift] {
      if key == "d" { split("below"); return true }
      if key == "{" || key == "}" || key == "[" || key == "]", !windows.isEmpty {
        let step = key == "{" || key == "[" ? -1 : 1
        select((selected + step + windows.count) % windows.count)
        return true
      }
    }
    guard flags == .command else { return false }
    switch key {
    case "d": split("right")
    case "t": command(["window", "new", "-s", session, "--cwd", cwd])
    case "w":
      if active == chat { window.performClose(nil) }
      else if !active.isEmpty { command(["block", "close", "-s", session, active]) }
    case "q": window.performClose(nil)
    case "]", "[": command(["focus", "-s", session, key == "]" ? "next" : "prev", "--wrap"])
    case "c", "v", "x", "a", "z":
      let action = ["c": "copy:", "v": "paste:", "x": "cut:", "a": "selectAll:", "z": "undo:"][key]!
      return NSApp.sendAction(NSSelectorFromString(action), to: nil, from: nil)
    default:
      if let n = Int(key), (1...windows.count).contains(n) { select(n - 1) }
      else { return active == chat && client.panel.onZoom?(key) == true }
    }
    return true
  }

  private func split(_ direction: String) {
    guard !active.isEmpty else { return }
    command(["split", "-s", session, "-b", active, "--split", direction, "--cwd", cwd])
  }

  private func select(_ index: Int) {
    command(["focus", "-s", session, windows[index].window_id])
  }

  @objc private func click(_ button: NSButton) {
    switch button.tag {
    case -1: split("right")
    case -2: split("below")
    case -3: command(["window", "new", "-s", session, "--cwd", cwd])
    default: select(button.tag)
    }
  }

  private func focus(_ id: String) {
    active = id
    client.panel.paneFocused = id == chat
    client.write(["kind": "focus", "focused": id == chat])
    if id == chat { window.makeFirstResponder(client.web) }
    else if let terminal = terminals[id] { window.makeFirstResponder(terminal) }
  }

  private func apply(_ state: Session) {
    guard let index = state.windows.firstIndex(where: { $0.window_id == state.active_window_id }) else { return }
    selected = index
    windows = state.windows
    let tab = windows[index]
    let live = Set(windows.flatMap { $0.panes.compactMap(\.block_id) })
    for (id, view) in terminals where !live.contains(id) {
      view.terminate()
      view.removeFromSuperview()
      terminals[id] = nil
    }
    for view in tabs.arrangedSubviews { view.removeFromSuperview() }
    func button(_ title: String, _ tag: Int) {
      let item = NSButton(title: title, target: self, action: #selector(click))
      item.tag = tag
      item.bezelStyle = .rounded
      if tag == index { item.bezelColor = .controlAccentColor }
      tabs.addArrangedSubview(item)
    }
    for (i, entry) in windows.enumerated() {
      let label = entry.panes.contains { $0.block_id == chat } ? "Chat" : "Terminal"
      button("\(i + 1)  \(label)", i)
    }
    button("+ Tab", -3)
    button("Split right", -1)
    button("Split below", -2)
    var start: [(String, LocalProcessTerminalView)] = []
    canvas.root = tab.root
    canvas.panes = tab.panes.map { tile in
      let id = tile.block_id!
      if id == chat { return (tile, client.web) }
      if let terminal = terminals[id] { return (tile, terminal) }
      let terminal = LocalProcessTerminalView(frame: canvas.bounds)
      terminal.font = .monospacedSystemFont(ofSize: 15, weight: .regular)
      terminal.clipsToBounds = true
      canvas.addSubview(terminal)
      terminals[id] = terminal
      start.append((id, terminal))
      return (tile, terminal)
    }
    for view in canvas.subviews {
      view.isHidden = !canvas.panes.contains { $0.1 === view }
    }
    canvas.needsLayout = true
    window.contentView?.layoutSubtreeIfNeeded()
    for (id, terminal) in start {
      let env = ProcessInfo.processInfo.environment
      terminal.startProcess(executable: env["CHAT_WORKSPACE_NODE"]!,
        args: [env["CHAT_WORKSPACE_BRIDGE"]!, env["CHAT_WORKSPACE_REX"]!, session, id])
    }
    if let id = tab.focused_block_id, active != id { focus(id) }
    if checking { verify(index) }
  }

  private func verify(_ index: Int) {
    let views = canvas.panes.map { $0.1 }
    for view in views {
      guard view.window === window, view.frame.width > 0, view.frame.height > 0,
        views.allSatisfy({ $0 === view || !$0.frame.intersects(view.frame) })
      else { fail("Invalid pane bounds") }
    }
    func key(_ value: String, shift: Bool = false) {
      let event = NSEvent.keyEvent(with: .keyDown, location: .zero,
        modifierFlags: shift ? [.command, .shift] : [.command], timestamp: 0,
        windowNumber: window.windowNumber, context: nil, characters: value,
        charactersIgnoringModifiers: value, isARepeat: false, keyCode: 0)!
      guard shortcut(event) else { fail("Unhandled shortcut") }
    }
    switch (step, views.count) {
    case (0, 1):
      step = 1
      key("d")
    case (1, 2):
      guard let term = terminals[active], term.frame.minX >= client.web.frame.maxX else {
        fail("Expected a focused terminal beside WebKit")
      }
      step = 2
      DispatchQueue.main.asyncAfter(deadline: .now() + 1) {
        term.send(source: term, data: Array("printf 'workspace-%d\n' 7284\r".utf8)[...])
        DispatchQueue.main.asyncAfter(deadline: .now() + 1) {
          let screen = String(decoding: term.getBufferAsData(), as: UTF8.self)
          guard screen.contains("workspace-7284") else { fail("No output from Rex terminal") }
          key("d", shift: true)
        }
      }
    case (2, 3):
      step = 3
      window.setContentSize(NSSize(width: 921, height: 633))
      key("t")
    case (3, 1) where index == 1 && client.web.isHidden:
      step = 4
      key("1")
    case (4, 3) where index == 0 && !client.web.isHidden:
      guard let divider = canvas.divider(at: NSPoint(x: client.web.frame.maxX, y: 10))
      else { fail("Missing divider") }
      step = 5
      canvas.move(divider, to: NSPoint(x: canvas.bounds.width * 0.65, y: 10))
      canvas.commit?(divider.split)
    case (5, 3) where abs((canvas.root?.split?.ratio ?? 0) - 0.65) < 0.01:
      step = 6
      FileHandle.standardError.write(Data("PASS: native split bounds, terminal I/O, tabs and resize\n".utf8))
      window.close()
    default: break
    }
  }

  private func prepare(_ process: Process, _ args: [String]) -> Pipe {
    let pipe = Pipe()
    process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
    process.arguments = ["rex"] + args
    process.standardInput = FileHandle.nullDevice
    process.standardOutput = pipe
    return pipe
  }

  private func observe() {
    events.standardError = FileHandle.nullDevice
    let pipe = prepare(events, ["events", "-s", session, "--json"])
    do { try events.run() } catch { fail(error.localizedDescription) }
    Task { @MainActor in
      do {
        for try await line in pipe.fileHandleForReading.bytes.lines {
          if line.contains("\"session_view_changed\"") { command([]) }
        }
      } catch { window.subtitle = "Rex event stream disconnected" }
    }
  }

  private func command(_ args: [String]) {
    queue.async { [self] in
      func run(_ args: [String]) throws -> Data {
        let process = Process()
        let output = prepare(process, args)
        try process.run()
        let data = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        guard process.terminationStatus == 0 else { throw CocoaError(.executableRuntimeMismatch) }
        return data
      }
      do {
        if !args.isEmpty { _ = try run(args) }
        let snapshot = try run(["session", "inspect", session, "--json"])
        let state = try JSONDecoder().decode(Session.self, from: snapshot)
        DispatchQueue.main.async { self.apply(state) }
      } catch {
        DispatchQueue.main.async { self.window.subtitle = "Rex failed · \(error.localizedDescription)" }
      }
    }
  }

  func windowWillClose(_ notification: Notification) {
    stop()
    client.quit()
  }

  func stop() {
    if events.isRunning { events.terminate() }
    for view in terminals.values { view.terminate() }
    terminals.removeAll()
  }
}
#endif
