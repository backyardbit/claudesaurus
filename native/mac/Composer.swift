import AppKit

struct Choice: Decodable {
  let name, value: String
  let description: String?
}
struct Setting: Decodable {
  let id, name, current: String
  let choices: [Choice]
}
struct ChatState: Decodable {
  let phase, agent, cwd: String
  let running, review: Bool
  let queued: Int
  let suggestion: String?
  let usage: Int?
  let options: [Setting]
}

struct Palette {
  let background, foreground: NSColor
  let accent = NSColor(srgbRed: 0.85, green: 0.467, blue: 0.34, alpha: 1)
  var muted: NSColor { foreground.withAlphaComponent(0.68) }
  var well: NSColor {
    background.blended(
      withFraction: background.brightnessComponent < 0.5 ? 0.32 : 0.05,
      of: background.brightnessComponent < 0.5 ? .black : foreground) ?? background
  }
  init(_ value: String) {
    let theme = (try? JSONSerialization.jsonObject(with: Data(value.utf8))) as? [String: Any]
    func color(_ name: String, _ fallback: [CGFloat]) -> NSColor {
      let raw = theme?[name] as? [CGFloat]
      let rgb = raw?.count == 3 ? raw! : fallback
      return NSColor(srgbRed: rgb[0] / 255, green: rgb[1] / 255, blue: rgb[2] / 255, alpha: 1)
    }
    background = color("background", [250, 250, 250])
    foreground = color("foreground", [31, 35, 40])
  }
}

final class Input: NSTextView {
  var onKey: ((NSEvent) -> Bool)?
  var onImage: ((Data) -> Void)?
  override func keyDown(with event: NSEvent) {
    if !hasMarkedText(), onKey?(event) == true { return }
    super.keyDown(with: event)
  }
  override func paste(_ sender: Any?) {
    if let image = NSImage(pasteboard: .general), let bytes = image.tiffRepresentation,
      let png = NSBitmapImageRep(data: bytes)?.representation(using: .png, properties: [:])
    {
      onImage?(png)
    } else {
      super.pasteAsPlainText(sender)
    }
  }
  override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
}

final class Composer: NSView, NSTextViewDelegate {
  let box = NSView()
  let field = NSScrollView()
  let editor = Input()
  let hint = NSTextField(labelWithString: "Connecting…")
  let status = NSTextField(labelWithString: "")
  let send = NSButton()
  let chat = NSButton()
  let agent = NSButton()
  let controls = [NSButton(), NSButton(), NSButton()]
  let palette: Palette
  var state: ChatState?
  var images = [[String: String]]()
  var onOpen: (() -> Void)?
  var onResize: (() -> Void)?
  var onEdit: ((String, [[String: String]]) -> Void)?
  private var scale: CGFloat = 1
  var minimumHeight: CGFloat { ceil(98 * scale) }
  private func margin(_ width: CGFloat) -> CGFloat {
    max(14, (width - 765 * scale) / 2)
  }

  func applyZoom(_ zoom: ChatZoom) {
    scale = zoom.factor
    hint.font = .systemFont(ofSize: zoom.points)
    editor.font = hint.font
    editor.textContainerInset = NSSize(width: 0, height: 5 * scale)
    status.font = .monospacedSystemFont(ofSize: 11 * scale, weight: .regular)
    for button in [chat, send] + controls {
      button.font = .systemFont(ofSize: 12 * scale, weight: .medium)
    }
    agent.font = .systemFont(ofSize: 19 * scale, weight: .bold)
    box.layer?.cornerRadius = 22 * scale
    send.layer?.cornerRadius = 15 * scale
    send.symbolConfiguration = .init(pointSize: 14 * scale, weight: .semibold)
    needsLayout = true
  }

  func desiredHeight(for width: CGFloat) -> CGFloat {
    guard !editor.string.isEmpty, let font = editor.font else { return minimumHeight }
    let area = NSSize(
      width: max(1, width - 2 * margin(width) - 64 * scale), height: CGFloat.greatestFiniteMagnitude
    )
    let text = (editor.string + "\u{200B}") as NSString
    let h = text.boundingRect(
      with: area, options: [.usesLineFragmentOrigin, .usesFontLeading], attributes: [.font: font]
    ).height
    return max(minimumHeight, min(240 * scale, ceil(h + 80 * scale)))
  }
  var onAction: (([String: Any]) -> Void)?
  var onSend: ((String, Bool) -> Void)?
  var sending = false
  var draft: String { editor.string.trimmingCharacters(in: .whitespacesAndNewlines) }

  init(_ palette: Palette) {
    self.palette = palette
    super.init(frame: .zero)
    wantsLayer = true
    layer?.backgroundColor = palette.background.cgColor
    box.wantsLayer = true
    box.layer?.backgroundColor = palette.well.cgColor
    box.layer?.borderWidth = 1
    box.layer?.borderColor = palette.foreground.withAlphaComponent(0.17).cgColor
    [box, status, chat, agent].forEach { addSubview($0) }
    [hint, field, send].forEach { box.addSubview($0) }
    hint.textColor = palette.foreground.withAlphaComponent(0.45)
    status.textColor = palette.muted
    status.alignment = .right
    for label in [hint, status] { label.lineBreakMode = .byTruncatingMiddle }
    field.drawsBackground = false
    field.hasVerticalScroller = false
    field.hasHorizontalScroller = false
    editor.drawsBackground = false
    editor.isRichText = false
    editor.isAutomaticQuoteSubstitutionEnabled = false
    editor.isAutomaticDashSubstitutionEnabled = false
    editor.isAutomaticTextReplacementEnabled = false
    editor.allowsUndo = true
    editor.isVerticallyResizable = true
    editor.isHorizontallyResizable = false
    editor.autoresizingMask = [.width]
    editor.maxSize = NSSize(
      width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
    editor.textContainer?.widthTracksTextView = true
    editor.textContainer?.lineFragmentPadding = 0
    editor.textColor = palette.foreground
    editor.insertionPointColor = palette.accent
    field.documentView = editor
    editor.delegate = self
    editor.onKey = { [weak self] event in self?.key(event) ?? false }
    editor.onImage = { [weak self] data in
      self?.images.append(["mimeType": "image/png", "data": data.base64EncodedString()])
      self?.onOpen?()
    }
    for b in [send, chat, agent] + controls {
      if b.superview == nil { addSubview(b) }
      b.isBordered = false
      b.contentTintColor = palette.muted
      b.target = self
      b.setButtonType(.momentaryChange)
    }
    agent.title = "✳"
    agent.contentTintColor = palette.accent
    agent.action = #selector(agents)
    chat.action = #selector(open)
    chat.toolTip = "Open the rich chat, controls, tools and previews (Tab)"
    for (index, b) in controls.enumerated() {
      b.tag = index
      b.action = #selector(choose(_:))
    }
    send.imagePosition = .imageOnly
    send.wantsLayer = true
    send.action = #selector(submit)
    refresh()
  }
  required init?(coder: NSCoder) { nil }
  func refresh() {
    let stop = state?.running == true && draft.isEmpty && images.isEmpty
    send.isEnabled =
      !sending && (stop || (state?.phase == "ready" && (!draft.isEmpty || !images.isEmpty)))
    send.toolTip =
      stop
      ? "Stop (Esc)"
      : state?.running == true ? "Queue message (Ctrl+Return to steer)" : "Send (Return)"
    send.image = NSImage(
      systemSymbolName: stop ? "stop.fill" : "arrow.up", accessibilityDescription: send.toolTip)
    send.contentTintColor = stop ? palette.background : .white
    send.layer?.backgroundColor =
      (stop ? palette.foreground : palette.accent.withAlphaComponent(send.isEnabled ? 1 : 0.35))
      .cgColor
    hint.isHidden = !editor.string.isEmpty
    needsLayout = true
    guard let s = state else { return }
    hint.stringValue =
      s.phase == "connecting"
      ? "Starting \(s.agent)…"
      : s.suggestion.map { "\($0)   (Tab to use)" } ?? "Ask \(s.agent) anything"
    agent.toolTip = "\(s.agent) · Switch agent"
    chat.title =
      s.review
      ? "Review ↗"
      : !images.isEmpty
        ? "\(images.count) attached ↗" : s.queued > 0 ? "\(s.queued) queued ↗" : "Chat ↗"
    status.stringValue =
      (s.running ? "Working…  " : "") + s.cwd + (s.usage.map { "  \($0)%" } ?? "")
    for (i, b) in controls.enumerated() where i < s.options.count {
      let o = s.options[i]
      b.title = (o.choices.first { $0.value == o.current }?.name ?? o.current) + " ﹀"
      b.toolTip = o.name
    }
  }
  override func layout() {
    super.layout()
    let s = scale
    let left = margin(bounds.width)
    let w = bounds.width - 2 * left
    let extra = max(0, bounds.height - minimumHeight)
    box.frame = NSRect(x: left, y: 40 * s, width: w, height: 46 * s + extra)
    send.frame = NSRect(x: w - 38 * s, y: 8 * s, width: 30 * s, height: 30 * s)
    field.frame = NSRect(x: 17 * s, y: 8 * s, width: w - 64 * s, height: 30 * s + extra)
    editor.minSize = field.contentSize
    editor.setFrameSize(
      NSSize(
        width: field.contentSize.width, height: max(editor.frame.height, field.contentSize.height)))
    hint.frame = NSRect(x: 17 * s, y: 13 * s, width: w - 68 * s, height: 21 * s)
    agent.frame = NSRect(x: left + 5 * s, y: 9 * s, width: 25 * s, height: 26 * s)
    let chatWidth = min(w - 30 * s, max(64 * s, chat.intrinsicContentSize.width + 12 * s))
    chat.frame = NSRect(x: left + w - chatWidth, y: 9 * s, width: chatWidth, height: 26 * s)
    var x = agent.frame.maxX
    for (i, b) in controls.enumerated() {
      let width = min(178 * s, b.intrinsicContentSize.width + 14 * s)
      b.isHidden = i >= (state?.options.count ?? 0) || x + width > chat.frame.minX
      if !b.isHidden {
        b.frame = NSRect(x: x, y: 9 * s, width: width, height: 26 * s)
        x += width
      }
    }
    status.frame = NSRect(
      x: x, y: 14 * s, width: max(0, chat.frame.minX - x - 5 * s), height: 16 * s)
  }
  func restore(_ text: String, _ pictures: [[String: String]]) {
    editor.string = text
    editor.setSelectedRange(NSRange(location: text.utf16.count, length: 0))
    editor.undoManager?.removeAllActions()
    images = pictures
    onEdit?(text, images)
    refresh()
    onResize?()
  }
  func textDidChange(_ notification: Notification) {
    onEdit?(editor.string, images)
    refresh()
    onResize?()
    if editor.string.hasPrefix("/") && !editor.hasMarkedText() { open() }
  }
  @objc func open() { if !sending { onOpen?() } }
  @objc func agents() {
    if draft.isEmpty { restore("/agent ", images) }
    open()
  }
  @objc func submit() {
    if draft.isEmpty && images.isEmpty && state?.running == true {
      onAction?(["kind": "cancel"])
    } else {
      submitText(false)
    }
  }
  func submitText(_ now: Bool) {
    guard !sending, state?.phase == "ready", !draft.isEmpty || !images.isEmpty else { return }
    if draft.hasPrefix("/") {
      open()
      return
    }
    sending = true
    editor.isEditable = false
    refresh()
    onSend?(draft, now)
  }
  func key(_ event: NSEvent) -> Bool {
    let ctrl = event.modifierFlags.contains(.control)
    switch event.keyCode {
    case 36, 76:
      if event.modifierFlags.contains(.shift) {
        editor.insertNewline(nil)
      } else {
        if ctrl && draft.isEmpty && images.isEmpty && (state?.queued ?? 0) > 0 {
          onAction?(["kind": "dequeue"])
        } else {
          submitText(ctrl)
        }
      }
    case 48:
      if draft.isEmpty, let suggestion = state?.suggestion {
        restore(suggestion, images)
      } else {
        open()
      }
    case 53: onAction?(["kind": "cancel"])
    case 8 where ctrl:
      if editor.selectedRange().length > 0 {
        editor.copy(nil)
      } else if state?.running == true {
        onAction?(["kind": "cancel"])
      } else {
        restore("", [])
      }
    case 2 where ctrl && draft.isEmpty: onAction?(["kind": "quit"])
    default: return false
    }
    return true
  }
  @objc func choose(_ button: NSButton) {
    guard let s = state, s.options.indices.contains(button.tag) else { return }
    let setting = s.options[button.tag]
    let menu = NSMenu(title: setting.name)
    for choice in setting.choices {
      let item = menu.addItem(
        withTitle: choice.name, action: #selector(selectChoice(_:)), keyEquivalent: "")
      item.representedObject = ["kind": "config", "id": setting.id, "value": choice.value]
      item.toolTip = choice.description
      item.target = self
      item.state = choice.value == setting.current ? .on : .off
    }
    menu.popUp(positioning: nil, at: NSPoint(x: 0, y: button.bounds.height), in: button)
  }
  @objc func selectChoice(_ item: NSMenuItem) {
    if let message = item.representedObject as? [String: String] { onAction?(message) }
  }
}
