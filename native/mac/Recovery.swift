import AppKit
import CryptoKit

final class DraftBackup {
  let file: URL
  private let key: SymmetricKey
  private let disk = DispatchQueue(label: "chat.draft")
  private var changes: DispatchWorkItem?
  var text = ""
  var images = [[String: String]]()
  var queue = [[String: Any]]()
  var isEmpty: Bool { text.isEmpty && images.isEmpty && queue.isEmpty }

  convenience init?() {
    let env = ProcessInfo.processInfo.environment
    guard let path = env["CHAT_RECOVERY"], let secret = env["CHAT_KEY"] else { return nil }
    self.init(file: URL(fileURLWithPath: path), secret: secret)
  }
  init(file: URL, secret: String) {
    self.file = file
    key = SymmetricKey(data: SHA256.hash(data: Data(secret.utf8)))
    guard let encrypted = try? Data(contentsOf: file),
      let box = try? AES.GCM.SealedBox(combined: encrypted),
      let data = try? AES.GCM.open(box, using: key),
      let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
      let saved = object["queue"] as? [[String: Any]],
      let attachments = object["images"] as? [[String: String]],
      let draft = object["text"] as? String
    else { return }
    text = draft
    images = attachments
    queue = saved
  }

  func edit(_ text: String, _ images: [[String: String]]?) {
    self.text = text
    if let images { self.images = images }
    schedule()
  }

  func schedule() {
    changes?.cancel()
    let task = DispatchWorkItem { [weak self] in self?.save() }
    changes = task
    if isEmpty {
      save()
    } else {
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.18, execute: task)
    }
  }

  func save() {
    changes?.cancel()
    changes = nil
    let empty = isEmpty
    let snapshot: [String: Any] = ["text": text, "images": images, "queue": queue]
    disk.async { [file, key] in
      if empty {
        try? FileManager.default.removeItem(at: file)
        return
      }
      do {
        try FileManager.default.createDirectory(
          at: file.deletingLastPathComponent(), withIntermediateDirectories: true,
          attributes: [.posixPermissions: 0o700])
        let data = try JSONSerialization.data(withJSONObject: snapshot)
        guard let bytes = try AES.GCM.seal(data, using: key).combined else { return }
        try bytes.write(to: file, options: .atomic)
      } catch { NSLog("Could not save the encrypted draft") }
    }
  }

  func flush() {
    save()
    disk.sync {}
  }
}

final class ReconnectingView: NSVisualEffectView {
  private let progress = NSProgressIndicator()
  override var isHidden: Bool {
    didSet {
      if isHidden { progress.stopAnimation(nil) } else { progress.startAnimation(nil) }
    }
  }
  init() {
    super.init(frame: .zero)
    material = .hudWindow
    state = .active
    blendingMode = .withinWindow
    wantsLayer = true
    layer?.cornerRadius = 16
    progress.style = .spinning
    progress.controlSize = .small
    let label = NSTextField(labelWithString: "Reconnecting…")
    label.font = .systemFont(ofSize: 14, weight: .medium)
    let stack = NSStackView(views: [progress, label])
    stack.spacing = 9
    stack.translatesAutoresizingMaskIntoConstraints = false
    addSubview(stack)
    NSLayoutConstraint.activate([
      stack.centerXAnchor.constraint(equalTo: centerXAnchor),
      stack.centerYAnchor.constraint(equalTo: centerYAnchor),
    ])
    isHidden = true
  }
  required init?(coder: NSCoder) { nil }
}
