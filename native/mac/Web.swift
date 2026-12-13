import AppKit
import UniformTypeIdentifiers
import WebKit

final class Resources: NSObject, WKURLSchemeHandler, WKNavigationDelegate {
  let directory = URL(fileURLWithPath: CommandLine.arguments[0]).deletingLastPathComponent()
    .resolvingSymlinksInPath()
  let section = ProcessInfo.processInfo.environment["CHAT_VIEW"] ?? "ui"
  var viewer: Bool { section == "projects" || section == "pr" }
  var home: URL { URL(string: "claudesaurus://app/" + (viewer ? section : "ui") + "/index.html")! }
  var onFailure: ((String) -> Void)?
  func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
    guard let url = task.request.url, url.host == "app",
      ["ui", "pr", "projects"].contains(url.pathComponents.dropFirst().first ?? "")
    else {
      task.didFailWithError(URLError(.badURL))
      return
    }
    let file = directory.appendingPathComponent(url.path).standardizedFileURL
      .resolvingSymlinksInPath()
    guard
      ["ui", "pr", "projects"].contains(where: {
        file.path.hasPrefix(directory.appendingPathComponent($0).path + "/")
      }),
      let data = try? Data(contentsOf: file)
    else {
      task.didFailWithError(URLError(.fileDoesNotExist))
      return
    }
    let types = [
      "js": "text/javascript", "css": "text/css", "html": "text/html", "woff2": "font/woff2",
    ]
    let mime =
      types[file.pathExtension] ?? UTType(filenameExtension: file.pathExtension)?.preferredMIMEType
      ?? "application/octet-stream"
    let headers = [
      "Content-Type": mime, "Access-Control-Allow-Origin": "*",
      "Content-Length": String(data.count),
    ]
    task.didReceive(
      HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: headers)!)
    task.didReceive(data)
    task.didFinish()
  }
  func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {}
  func webView(
    _ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
    decisionHandler: @escaping (WKNavigationActionPolicy) -> Void
  ) {
    guard let frame = action.targetFrame, let url = action.request.url else {
      decisionHandler(.cancel)
      return
    }
    let allowed =
      frame.isMainFrame
      ? url == home && action.navigationType == .other
      : (url.scheme == "about"
        || (url.scheme == home.scheme && url.host == "app" && url.path == "/pr/index.html")
        || url.scheme == "https" || url.scheme == "data" || url.scheme == "blob")
    decisionHandler(allowed ? .allow : .cancel)
  }
  func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
    onFailure?(error.localizedDescription)
  }
  func webView(
    _ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!,
    withError error: Error
  ) { onFailure?(error.localizedDescription) }
  func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
    onFailure?("WebKit stopped. Reattach to resume the chat.")
  }
}

class Panel: NSPanel {
  override var canBecomeKey: Bool { true }
  override var canBecomeMain: Bool { false }
  var paneFocused = false
  var focusPane: (() -> Bool)?
  var isCurrent: (() -> Bool)?
  var reconnecting = false
  var quit: (() -> Void)?
  var onZoom: ((String) -> Bool)?
  var shortcuts = RexShortcuts()
  private var swipe = SidebarSwipe()

  override func resignKey() {
    shortcuts.reset()
    super.resignKey()
  }

  // Rex can take the keyboard without changing the focused AX terminal, for
  // example when clicking its header. A first responder alone can't receive
  // events until this nonactivating panel becomes key again.
  func restoreKeyboardFocus(inChat: Bool) {
    guard inChat, paneFocused, !isKeyWindow, !reconnecting, isCurrent?() == true else { return }
    makeKey()
  }

  override func sendEvent(_ event: NSEvent) {
    if event.type == .scrollWheel, event.hasPreciseScrollingDeltas,
      !event.phase.isEmpty || !event.momentumPhase.isEmpty
    {
      let enabled = event.modifierFlags.intersection([.option, .control, .command, .shift]).isEmpty
      switch swipe.handle(
        dx: event.scrollingDeltaX, dy: event.scrollingDeltaY, phase: event.phase,
        momentum: event.momentumPhase, enabled: enabled)
      {
      case .toggle:
        if let app = NSWorkspace.shared.frontmostApplication,
          app.bundleIdentifier == "com.superlogical.rex", let isCurrent, isCurrent()
        {
          RexSidebar.toggle(app.processIdentifier, isCurrent: isCurrent)
        }
        return
      case .consume: return
      case .scroll: break
      }
    }
    if reconnecting && event.type != .scrollWheel { return }
    // The panel covers Rex, so Rex never receives the click that selects a split.
    if event.type == .leftMouseDown && focusPane?() != true { return }
    if event.type == .keyDown {
      // Verify submissions, view changes and cancellation even if the cached
      // focus still refers to the previous split. Ordinary typing stays local.
      if !paneFocused || [36, 76, 48, 53].contains(event.keyCode)
        || event.modifierFlags.contains(.control)
      {
        guard isCurrent?() == true else { return }
      }
    }
    super.sendEvent(event)
  }
  override func performKeyEquivalent(with event: NSEvent) -> Bool {
    if reconnecting { return true }
    let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
    let modifiers = flags.subtracting([.shift, .numericPad])
    if !paneFocused || !modifiers.intersection([.command, .control]).isEmpty {
      guard isCurrent?() == true else { return true }
    }
    if modifiers == .command || modifiers == .control, let key = event.charactersIgnoringModifiers,
      onZoom?(key) == true
    {
      return true
    }
    if flags == .control && event.charactersIgnoringModifiers == "q" {
      quit?()
      return true
    }
    if flags == .command || flags == [.command, .shift] {
      let name = [
        "c": "copy:", "v": "paste:", "x": "cut:", "a": "selectAll:",
        "z": flags.contains(.shift) ? "redo:" : "undo:",
      ][event.charactersIgnoringModifiers?.lowercased() ?? ""]
      if let name, NSApp.sendAction(NSSelectorFromString(name), to: nil, from: self) { return true }
    }
    return super.performKeyEquivalent(with: event)
  }
}
