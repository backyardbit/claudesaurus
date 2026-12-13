import AppKit
import ApplicationServices

struct RexPane {
  let terminal: AXUIElement
  let focused: Bool

  // A split can contain multiple visible chats. Only use focus to disambiguate
  // duplicate titles, never to discard a uniquely identified sibling.
  init?(matches: [AXUIElement], field: AXUIElement) {
    if let active = matches.first(where: { CFEqual($0, field) }) {
      terminal = active
      focused = true
    } else if matches.count == 1 {
      terminal = matches[0]
      focused = false
    } else {
      return nil
    }
  }

  func focus() -> Bool {
    focused || AXUIElementSetAttributeValue(terminal, kAXFocusedAttribute as CFString, kCFBooleanTrue) == .success
  }
}

struct RexPlacement {
  var frame: NSRect
  let pane: RexPane
  var host: RexWindow?
}

struct RexWindow {
  let pid: pid_t
  let bounds: CGRect

  // A panel can still report .visible when Rex has raised its own window.
  // Match the focused host by process and bounds so small popovers don't count.
  func coveringWindow(above panel: Int) -> Int? {
    guard panel > 0, NSWorkspace.shared.frontmostApplication?.processIdentifier == pid,
      let windows = CGWindowListCopyWindowInfo(
        .optionOnScreenAboveWindow, CGWindowID(panel)) as? [[String: Any]]
    else { return nil }
    return number(in: windows)
  }

  func number(in windows: [[String: Any]]) -> Int? {
    for entry in windows {
      guard entry[kCGWindowOwnerPID as String] as? Int32 == pid,
        entry[kCGWindowLayer as String] as? Int == 0,
        let box = entry[kCGWindowBounds as String] as? [String: CGFloat],
        let x = box["X"], let y = box["Y"], let w = box["Width"], let h = box["Height"],
        abs(x - bounds.minX) < 1, abs(y - bounds.minY) < 1,
        abs(w - bounds.width) < 1, abs(h - bounds.height) < 1,
        let number = entry[kCGWindowNumber as String] as? Int
      else { continue }
      return number
    }
    return nil
  }
}

private let rexID = "com.superlogical.rex"

// The panel never activates its own app, so hidesOnDeactivate cannot track
// Rex. Hide synchronously on a workspace switch, even during menu tracking.
// Only sample pane geometry while Rex is frontmost.
final class RexPanelTracker: NSObject {
  private let title: String
  private let update: (RexPlacement?) -> Void
  private var timer: Timer?
  private var geometryTimer: Timer?
  var geometryInterval: TimeInterval? { geometryTimer?.timeInterval }
  private var placement: RexPlacement?
  private var windowBounds = NSRect.zero
  private var resizeUntil: TimeInterval = 0
  private var observer: AXObserver?

  init(title: String, update: @escaping (RexPlacement?) -> Void) {
    self.title = title
    self.update = update
    super.init()
  }

  static func configure(_ panel: NSPanel) {
    panel.animationBehavior = .none
    panel.level = .normal
    panel.hidesOnDeactivate = false
    panel.collectionBehavior = [
      .moveToActiveSpace, .fullScreenAuxiliary, .ignoresCycle, .transient,
    ]
    panel.isExcludedFromWindowsMenu = true
  }

  func start() {
    NotificationCenter.default.addObserver(
      self, selector: #selector(sidebarWillToggle), name: RexSidebar.willToggle, object: nil)
    observe(NSWorkspace.shared.notificationCenter)
    refresh()
  }

  func observe(_ center: NotificationCenter) {
    center.addObserver(
      self, selector: #selector(activated), name: NSWorkspace.didActivateApplicationNotification,
      object: nil)
    for name in [
      NSWorkspace.didDeactivateApplicationNotification, NSWorkspace.didHideApplicationNotification,
      NSWorkspace.didTerminateApplicationNotification,
    ] {
      center.addObserver(self, selector: #selector(deactivated), name: name, object: nil)
    }
    center.addObserver(
      self, selector: #selector(spaceChanged), name: NSWorkspace.activeSpaceDidChangeNotification,
      object: nil)
  }

  @objc private func activated(_ note: Notification) {
    let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
    if app?.bundleIdentifier == rexID { refresh() } else { hide() }
  }

  @objc private func deactivated(_ note: Notification) {
    let app = note.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication
    if app?.bundleIdentifier == rexID { hide() }
  }

  @objc private func spaceChanged(_ note: Notification) {
    hide()
    refresh()
  }

  // A Rex tab switch can change the window title without changing the
  // focused accessibility element. Keep the timer for geometry and missed events.
  private func watchTabs(_ pid: pid_t) {
    var created: AXObserver?
    guard
      AXObserverCreate(
        pid,
        { _, _, name, context in
          guard let context else { return }
          let tracker = Unmanaged<RexPanelTracker>.fromOpaque(context).takeUnretainedValue()
          if name as String == kAXResizedNotification || name as String == kAXMovedNotification {
            tracker.followResize()
          } else {
            tracker.refresh()
          }
        }, &created) == .success, let created
    else { return }
    let app = AXUIElementCreateApplication(pid)
    for name in [
      kAXTitleChangedNotification, kAXFocusedWindowChangedNotification,
      kAXFocusedUIElementChangedNotification, kAXResizedNotification, kAXMovedNotification,
    ] {
      AXObserverAddNotification(
        created, app, name as CFString, Unmanaged.passUnretained(self).toOpaque())
    }
    observer = created
    CFRunLoopAddSource(CFRunLoopGetMain(), AXObserverGetRunLoopSource(created), .commonModes)
  }

  // Follow a layout change at display cadence only until the geometry settles.
  @objc private func sidebarWillToggle(_ note: Notification) { followResize() }

  func followResize() {
    guard placement != nil else { return }
    if resizeUntil == 0 { setCadence(fast: true) }
    resizeUntil = ProcessInfo.processInfo.systemUptime + 0.45
  }

  // External toggles need a cheap early signal too. Between full focus
  // checks, read only the last verified terminal's bounds in one AX call.
  private func setCadence(fast: Bool) {
    geometryTimer?.invalidate()
    if !fast { resizeUntil = 0 }
    let fps = fast ? min(120, max(60, NSScreen.main?.maximumFramesPerSecond ?? 60)) : 24
    let tick = Timer(timeInterval: 1 / Double(fps), repeats: true) { [weak self] _ in
      guard let self else { return }
      if fast && ProcessInfo.processInfo.systemUptime >= self.resizeUntil {
        self.setCadence(fast: false)
      }
      self.sampleGeometry()
    }
    RunLoop.main.add(tick, forMode: .common)
    geometryTimer = tick
  }

  // The PTY can resize without a window resize or focus change. Sample now,
  // then follow the animation even if AX still reports the previous frame.
  func terminalResized() {
    guard placement != nil else { return }
    followResize()
    sampleGeometry()
  }

  private func sampleGeometry() {
    guard NSWorkspace.shared.frontmostApplication?.bundleIdentifier == rexID,
      var placement = self.placement, let bounds = rect(placement.pane.terminal),
      windowBounds.contains(bounds), bounds.width >= 340, bounds.height >= 250
    else {
      refresh()
      return
    }
    let frame = bounds.insetBy(dx: 3, dy: 3)
    guard frame != placement.frame else { return }
    followResize()
    placement.frame = frame
    self.placement = placement
    // A geometry-only tick can run at 120 Hz. Check stacking on full refreshes.
    placement.host = nil
    update(placement)
  }

  private func endResize() {
    geometryTimer?.invalidate()
    geometryTimer = nil
    resizeUntil = 0
    placement = nil
  }

  private func stopTracking() {
    endResize()
    if let observer {
      CFRunLoopRemoveSource(CFRunLoopGetMain(), AXObserverGetRunLoopSource(observer), .commonModes)
      self.observer = nil
    }
    timer?.invalidate()
    timer = nil
  }

  private func hide() {
    stopTracking()
    update(nil)
  }

  func refresh() {
    guard let app = NSWorkspace.shared.frontmostApplication, app.bundleIdentifier == rexID else {
      hide()
      return
    }
    if timer == nil {
      watchTabs(app.processIdentifier)
      let tick = Timer(timeInterval: 0.15, repeats: true) { [weak self] _ in
        self?.refresh()
      }
      RunLoop.main.add(tick, forMode: .common)
      timer = tick
    }
    track(target(title) { self.windowBounds = $0 })
  }

  func track(_ next: RexPlacement?) {
    if let next {
      let previous = placement
      placement = next
      if geometryTimer == nil { setCadence(fast: false) }
      // A new split can take focus before the first frame of its animation.
      if let previous, previous.pane.focused != next.pane.focused || previous.frame != next.frame {
        followResize()
      }
    } else {
      endResize()
    }
    update(next)
  }

  deinit { stopTracking() }
}

// Only attach to a visible Rex terminal with this instance's random title.
// Never ask for Accessibility on startup or inspect terminal content.
func attr(_ item: AXUIElement, _ name: String) -> CFTypeRef? {
  var result: CFTypeRef?
  guard AXUIElementCopyAttributeValue(item, name as CFString, &result) == .success else {
    return nil
  }
  return result
}

func element(_ item: AXUIElement, _ key: String) -> AXUIElement? {
  guard let v = attr(item, key), CFGetTypeID(v) == AXUIElementGetTypeID() else { return nil }
  return (v as! AXUIElement)
}

func rect(_ item: AXUIElement) -> NSRect? {
  let attributes = [kAXPositionAttribute, kAXSizeAttribute] as CFArray
  var values: CFArray?
  guard AXUIElementCopyMultipleAttributeValues(item, attributes, [], &values) == .success,
    let pair = values as? [CFTypeRef], pair.count == 2
  else { return nil }
  let pos = pair[0]
  let size = pair[1]
  guard
    CFGetTypeID(pos) == AXValueGetTypeID(), CFGetTypeID(size) == AXValueGetTypeID()
  else { return nil }
  var p = CGPoint.zero
  var s = CGSize.zero
  guard AXValueGetValue(pos as! AXValue, .cgPoint, &p),
    AXValueGetValue(size as! AXValue, .cgSize, &s)
  else { return nil }
  return NSRect(
    x: p.x, y: (NSScreen.screens.first?.frame.height ?? 0) - p.y - s.height, width: s.width,
    height: s.height)
}

func target(_ title: String, matched: ((NSRect) -> Void)? = nil) -> RexPlacement? {
  guard let app = NSWorkspace.shared.frontmostApplication,
    app.bundleIdentifier == rexID
  else { return nil }
  let rex = AXUIElementCreateApplication(app.processIdentifier)
  AXUIElementSetMessagingTimeout(rex, 0.09)
  guard let window = element(rex, kAXFocusedWindowAttribute),
    let field = element(rex, kAXFocusedUIElementAttribute),
    let role = attr(field, kAXRoleAttribute) as? String,
    role == "AXTextArea" || role == "AXWindow",
    let roots = attr(window, kAXChildrenAttribute) as? [AXUIElement],
    let split = roots.first(where: { attr($0, kAXRoleAttribute) as? String == "AXSplitGroup" }),
    let panes = attr(split, kAXChildrenAttribute) as? [AXUIElement],
    let outer = rect(window)
  else { return nil }
  let terminals = panes.filter { attr($0, kAXDescriptionAttribute) as? String == title }.flatMap {
    attr($0, kAXChildrenAttribute) as? [AXUIElement] ?? []
  }
  .filter {
    attr($0, kAXRoleAttribute) as? String == "AXTextArea"
      && attr($0, kAXDescriptionAttribute) as? String == "Terminal"
  }
  guard
    let pane = RexPane(matches: terminals, field: field),
    let frame = rect(pane.terminal), outer.contains(frame), frame.width >= 340, frame.height >= 250,
    NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier
  else { return nil }
  matched?(outer)
  var bounds = outer
  bounds.origin.y = (NSScreen.screens.first?.frame.height ?? 0) - outer.maxY
  return RexPlacement(frame: frame.insetBy(dx: 3, dy: 3), pane: pane,
    host: RexWindow(pid: app.processIdentifier, bounds: bounds))
}

// Rex's grid starts inside the terminal padding. The panel already insets
// the AX terminal by three points. Keep the unused partial row at the bottom.
struct RexGrid {
  let width, height, columns, rows: CGFloat

  func cell(at point: CGPoint, in pixels: CGSize, scale: CGFloat) -> (position: CGPoint, cover: CGRect)? {
    guard width > 0, height > 0, rows > 0, columns > 0, scale > 0,
      abs(pixels.width / width - columns) < 3, abs(pixels.height / height - rows) < 3
    else { return nil }
    let left = 7 * scale
    let top = -scale
    let col = min(columns - 1, max(0, floor((point.x * pixels.width - left) / width)))
    let row = min(rows - 1, max(0, floor((point.y * pixels.height - top) / height)))
    let cover = CGRect(x: (left + col * width) / scale,
      y: (pixels.height - top - (row + 1) * height) / scale,
      width: width / scale, height: height / scale).insetBy(dx: -2, dy: -2)
    return (CGPoint(x: (col + 0.5) / columns, y: (row + 0.5) / rows), cover)
  }
}
