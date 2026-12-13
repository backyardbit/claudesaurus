import AppKit
import WebKit

final class SplitSync {
  enum Mode: String { case baseline, clip, kitty }
  static func make(_ client: Client) -> SplitSync? {
    let env = ProcessInfo.processInfo.environment
    guard !standalone, !client.check, !client.resources.viewer, !OffscreenPrototype.enabled
    else { return nil }
    let demo = env["CHAT_DEMO"] == "1"
    let mode = demo ? Mode(rawValue: env["CHAT_SPLIT_SYNC"] ?? "") ?? .clip : .clip
    return SplitSync(client, mode, demo: demo)
  }

  private unowned let client: Client
  private let mode: Mode
  private let demo: Bool
  private var generation = 0
  private var original: NSRect?
  private var pending: (() -> Void)?
  private var release: CGEvent?
  private var recipient: pid_t?
  private var started = 0.0
  private var below = false
  private(set) var hidden = false

  private init(_ client: Client, _ mode: Mode, demo: Bool) {
    self.demo = demo
    self.client = client
    self.mode = mode
    if demo, ProcessInfo.processInfo.environment["CHAT_SPLIT_MARKER"] == "1" {
      client.web.evaluateJavaScript("""
        for (const horizontal of [true, false]) {
          const marker = document.createElement("div")
          marker.style.cssText = "position:fixed;background:#08fac3;z-index:2147483647;pointer-events:none;" +
            (horizontal ? "left:0;top:12%;width:100%;height:16px" : "left:12%;top:0;width:16px;height:100%")
          document.body.append(marker)
        }
        """)
    }
  }

  func handle(_ event: NSEvent) -> Bool {
    guard event.keyCode == 2, let key = event.cgEvent else { return false }
    if event.type == .keyUp, let pid = recipient {
      recipient = nil
      if pending != nil { release = key.copy() }
      else { key.postToPid(pid) }
      return true
    }
    let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
    guard event.type == .keyDown, !event.isARepeat, flags == .command || flags == [.command, .shift],
      event.charactersIgnoringModifiers?.lowercased() == "d",
      client.panel.shortcuts.defaultSplit(below: flags.contains(.shift)),
      client.rich, !client.phone.active, !client.panel.reconnecting, original == nil,
      let app = NSWorkspace.shared.frontmostApplication, app.bundleIdentifier == "com.superlogical.rex",
      let placement = target(client.title), placement.pane.focused else { return false }
    let pid = app.processIdentifier
    if demo { recipient = pid }
    below = flags.contains(.shift)
    started = CACurrentMediaTime()
    generation += 1
    let id = generation
    original = client.frame
    trace("start")
    let send = {
      key.postToPid(pid)
      self.release?.postToPid(pid)
      self.release = nil
      self.client.tracker.followResize()
      self.trace("sent")
    }
    if mode == .kitty {
      pending = send
      capture(id)
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) { [weak self] in
        guard let self, id == self.generation, let fallback = self.pending else { return }
        if target(self.client.title)?.pane.focused == true { fallback() }
        self.finish()
      }
    } else {
      if mode == .clip {
        let outer = element(placement.pane.terminal, kAXParentAttribute).flatMap(rect)
        Self.clip(client, outer: outer ?? client.frame, below: below)
      }
      if demo { send() }
    }
    DispatchQueue.main.asyncAfter(deadline: .now() + 0.8) { [weak self] in
      guard let self, id == self.generation else { return }
      self.finish()
      self.client.tracker.refresh()
    }
    // Live chats keep the standard key-down and key-up routing in RexShortcuts.
    return demo
  }

  static func clip(_ client: Client, outer: NSRect, below: Bool) {
    var frame = client.frame
    if below {
      let chrome = max(0, outer.height - frame.height)
      frame.size.height = max(1, floor((frame.height - chrome) / 2))
      frame.origin.y = client.frame.maxY - frame.height
    } else {
      let chrome = max(0, outer.width - frame.width)
      frame.size.width = max(1, floor((frame.width - chrome) / 2))
    }
    client.panel.setFrame(frame, display: false)
    client.web.frame = client.panel.contentView!.bounds
  }

  private func capture(_ id: Int) {
    let config = WKSnapshotConfiguration()
    config.snapshotWidth = NSNumber(value: Double(client.web.bounds.width / 2))
    client.web.takeSnapshot(with: config) { [weak self] image, _ in
      guard let self, self.generation == id, self.pending != nil,
        let cg = image?.cgImage(forProposedRect: nil, context: nil, hints: nil) else { return }
      DispatchQueue.global(qos: .userInitiated).async {
        let png = NSBitmapImageRep(cgImage: cg).representation(using: .png, properties: [:])
        DispatchQueue.main.async {
          guard self.generation == id, self.pending != nil, let png else { return }
          self.trace("encoded")
          self.client.write(["kind": "splitFrame", "epoch": id, "png": png.base64EncodedString()])
        }
      }
    }
  }

  func painted(_ id: Int) {
    guard id == generation, let send = pending else { return }
    pending = nil
    guard target(client.title)?.pane.focused == true else { finish(); return }
    trace("written")
    hidden = true
    client.panel.orderOut(nil)
    send()
  }

  func track(_ placement: RexPlacement?) {
    guard let original else { return }
    guard let placement else { finish(); return }
    let delta = below ? original.height - placement.frame.height : original.width - placement.frame.width
    if delta > (below ? original.height : original.width) * 0.4 { finish(resized: true) }
  }

  private func finish(resized: Bool = false) {
    guard original != nil else { return }
    trace("restore")
    original = nil
    generation += 1
    hidden = false
    pending = nil
    release = nil
    if mode == .kitty { client.write(["kind": "splitFrame", "epoch": generation, "png": ""]) }
    if mode == .clip && !resized { client.layout() }
  }

  private func trace(_ stage: String) {
    guard demo else { return }
    let time = CACurrentMediaTime()
    let line = "sync \(mode.rawValue) \(stage) \(time) \((time - started) * 1000)\n"
    FileHandle.standardError.write(Data(line.utf8))
  }
}
