import AppKit
import ApplicationServices

private let rexID = "com.superlogical.rex"

// The panel never activates its own app, so hidesOnDeactivate cannot track
// Rex. Hide synchronously on a workspace switch, even during menu tracking.
// Only sample pane geometry while Rex is frontmost.
final class RexPanelTracker: NSObject {
  private let title: String
  private let update: (NSRect?) -> Void
  private var timer: Timer?
  private var observer: AXObserver?

  init(title: String, update: @escaping (NSRect?) -> Void) {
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
        { _, _, _, context in
          guard let context else { return }
          let tracker = Unmanaged<RexPanelTracker>.fromOpaque(context).takeUnretainedValue()
          tracker.refresh()
        }, &created) == .success, let created
    else { return }
    let app = AXUIElementCreateApplication(pid)
    for name in [
      kAXTitleChangedNotification, kAXFocusedWindowChangedNotification,
      kAXFocusedUIElementChangedNotification,
    ] {
      AXObserverAddNotification(
        created, app, name as CFString, Unmanaged.passUnretained(self).toOpaque())
    }
    observer = created
    CFRunLoopAddSource(CFRunLoopGetMain(), AXObserverGetRunLoopSource(created), .commonModes)
  }

  private func stopTracking() {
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

  private func refresh() {
    guard let app = NSWorkspace.shared.frontmostApplication, app.bundleIdentifier == rexID else {
      hide()
      return
    }
    if timer == nil {
      watchTabs(app.processIdentifier)
      let tick = Timer(timeInterval: 0.15, repeats: true) { [weak self] _ in self?.refresh() }
      RunLoop.main.add(tick, forMode: .common)
      timer = tick
    }
    update(target(title))
  }

  deinit { stopTracking() }
}

// Only attach to a focused Rex terminal with this instance's random title.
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
  guard let pos = attr(item, kAXPositionAttribute), let size = attr(item, kAXSizeAttribute),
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

func target(_ title: String) -> NSRect? {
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
    let terminal = terminals.first(where: { CFEqual($0, field) })
      ?? (terminals.count == 1 && panes.count == 1 ? terminals.first : nil),
    let frame = rect(terminal), outer.contains(frame), frame.width >= 340, frame.height >= 250,
    NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier
  else { return nil }
  return frame.insetBy(dx: 3, dy: 3)
}
