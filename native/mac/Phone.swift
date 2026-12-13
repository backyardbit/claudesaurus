import AppKit
import WebKit

final class Phone {
  unowned let client: Client
  var size: NSSize?
  private var pixels: CGRect?
  private var rows = 0
  private var previous: CGImage?
  private var epoch = 0
  private var pending = false
  private var dirty = false
  var active: Bool { size != nil }
  init(_ client: Client) { self.client = client }

  func configure(_ packet: [String: Any]) {
    let prototype = OffscreenPrototype.enabled
    guard let id = packet["epoch"] as? Int, let width = packet["width"] as? Int,
      let height = packet["height"] as? Int, (0...(prototype ? 4800 : 900)).contains(width),
      (0...(prototype ? 3200 : 1400)).contains(height)
    else { return }
    previous = nil
    rows = prototype ? packet["rows"] as? Int ?? 0 : 0
    epoch = id
    pending = false
    dirty = false
    size = width > 0 && height > 0 ? NSSize(width: width, height: height) : nil
    pixels = nil
    if rows > 0, let target = size {
      let scale = client.panel.backingScaleFactor
      pixels = CGRect(origin: .zero, size: target)
      size = NSSize(width: ceil(target.width / scale), height: ceil(target.height / scale))
    }
    if active { client.open() }
    client.applyZoom()
    var display = packet
    if rows > 0 {
      display["rowHeight"] = CGFloat(height) / CGFloat(rows) / client.panel.backingScaleFactor
      display["fontSize"] = client.zoom.points
    }
    client.deliver(display)
    invalidate()
  }
  func clear() {
    if active { configure(["kind": "phone", "epoch": epoch + 1, "width": 0, "height": 0]) }
  }
  func painted(_ id: Int) {
    guard id == epoch, active else { return }
    pending = false
    if dirty { invalidate() }
  }
  func invalidate() {
    guard active else { return }
    dirty = true
    if pending { return }
    pending = true
    let id = epoch
    DispatchQueue.main.asyncAfter(deadline: .now() + (rows > 0 ? 0 : 0.055)) { [weak self] in
      guard let self, self.active, self.epoch == id else { return }
      if self.client.panel.reconnecting {
        self.pending = false
        return
      }
      self.dirty = false
      let config = WKSnapshotConfiguration()
      config.snapshotWidth = NSNumber(value: Double(self.client.web.bounds.width))
      let pixels = self.pixels
      let rows = self.rows
      let previous = self.previous
      self.client.web.takeSnapshot(with: config) { image, _ in
        guard self.active, self.epoch == id else { return }
        guard let snapshot = image?.cgImage(forProposedRect: nil, context: nil, hints: nil) else {
          self.pending = false
          DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) { self.invalidate() }
          return
        }
        DispatchQueue.global(qos: .userInitiated).async {
          let cg = pixels.flatMap { snapshot.cropping(to: $0) } ?? snapshot
          if rows > 0 {
            let bands = OffscreenPrototype.encode(cg, previous: previous, rows: rows)
            DispatchQueue.main.async {
              guard self.active, self.epoch == id else { return }
              guard let bands else { fail("Could not encode offscreen rows") }
              if ProcessInfo.processInfo.environment["CHAT_OFFSCREEN_TRACE"] == "1" {
                let moved = bands.enumerated().filter { pair in (pair.element as? Int).map { $0 != pair.offset } == true }
                let sent = bands.compactMap { $0 as? String }
                let bytes = sent.reduce(0) { $0 + $1.utf8.count }
                let trace = "frame \(id) \(cg.width)x\(cg.height) rows \(rows) moved \(moved.count) sent \(sent.count) bytes \(bytes)\n"
                FileHandle.standardError.write(Data(trace.utf8))
              }
              self.previous = cg
              self.client.write(["kind": "bands", "epoch": id, "bands": bands])
            }
            return
          }
          let encoded = NSBitmapImageRep(cgImage: cg).representation(using: .png, properties: [:])?
            .base64EncodedString()
          DispatchQueue.main.async {
            guard self.active, self.epoch == id else { return }
            guard let encoded, encoded.count <= 12_000_000 else {
              self.pending = false
              return
            }
            if self.client.testing?.snapshot(encoded, id) == true { return }
            self.client.write(["kind": "frame", "epoch": id, "png": encoded])
          }
        }
      }
    }
  }
}
