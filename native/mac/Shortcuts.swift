import AppKit

struct RexShortcuts {
  struct Keymap: Decodable {
    struct Binding: Decodable {
      struct Args: Decodable {
        let name: String?
        let once: Bool?
      }
      let keys: [String]
      let action: String
      let mode: String?
      let args: Args?
    }
    let bindings: [Binding]
  }

  var bindings: [Keymap.Binding] = []
  private var mode: String?
  private var once = false
  private var prefix: [String] = []
  private var forwarded: Set<UInt16> = []

  mutating func reset() {
    mode = nil
    once = false
    prefix = []
    forwarded.removeAll()
  }

  // Rex resolves actions itself. Its config tells us when a normally local key
  // (such as a letter after a mode prefix) also needs to go to Rex.
  private mutating func configured(_ key: String) -> Bool {
    let sequence = prefix + [key]
    guard let binding = bindings.first(where: {
      $0.mode == mode && $0.keys.starts(with: sequence)
    }) else {
      prefix = []
      mode = nil
      return false
    }
    if binding.keys.count > sequence.count {
      prefix = sequence
    } else {
      prefix = []
      if binding.action == "client.mode.enter" {
        mode = binding.args?.name
        once = binding.args?.once == true
      } else if once || ["client.mode.exit", "client.mode.exit_all"].contains(binding.action) {
        mode = nil
      }
    }
    return true
  }

  private static let names: [UInt16: String] = [
    36: "enter", 76: "enter", 48: "tab", 49: "space", 53: "escape", 51: "backspace",
    123: "left", 124: "right", 125: "down", 126: "up",
  ]

  func defaultSplit(below: Bool) -> Bool {
    let chord = below ? "shift+cmd+d" : "cmd+d"
    return mode == nil && prefix.isEmpty && !bindings.contains {
      $0.mode == nil && $0.keys.first == chord
    }
  }

  mutating func routes(_ event: NSEvent) -> Bool {
    if event.type == .keyUp { return forwarded.remove(event.keyCode) != nil }
    if event.isARepeat { return forwarded.contains(event.keyCode) }
    forwarded.remove(event.keyCode)
    let flags = event.modifierFlags.intersection([.command, .control, .option, .shift])
    let key = event.charactersIgnoringModifiers?.lowercased() ?? ""
    let chord = (flags.contains(.control) ? "ctrl+" : "")
      + (flags.contains(.option) ? "alt+" : "")
      + (flags.contains(.shift) ? "shift+" : "")
      + (flags.contains(.command) ? "cmd+" : "")
      + (Self.names[event.keyCode] ?? key)
    guard configured(chord) || Self.rexShortcut(event, flags, key) else { return false }
    forwarded.insert(event.keyCode)
    return true
  }

  private static func rexShortcut(
    _ event: NSEvent, _ flags: NSEvent.ModifierFlags, _ key: String
  ) -> Bool {
    let base = flags.subtracting(.shift)
    if (base == .command || base == .control) && ["+", "=", "-", "_", "0"].contains(key) {
      return false
    }
    if flags == .command && ["a", "c", "v", "x", "z"].contains(key) { return false }
    if flags == [.command, .shift] && key == "z" { return false }
    if flags.contains(.command) { return true }
    if flags.contains(.control) {
      if flags == .control && ["q", "c", "d"].contains(key) { return false }
      return flags.contains(.option) || ![36, 76].contains(event.keyCode)
    }
    return event.specialKey.map {
      $0.rawValue >= NSEvent.SpecialKey.f1.rawValue && $0.rawValue <= NSEvent.SpecialKey.f35.rawValue
    } == true
  }

  mutating func forward(_ event: NSEvent) -> Bool {
    guard let app = NSWorkspace.shared.frontmostApplication,
      app.bundleIdentifier == "com.superlogical.rex", let key = event.cgEvent, routes(event)
    else { return false }
    key.postToPid(app.processIdentifier)
    return true
  }
}

extension Panel {
  func loadShortcuts() {
    DispatchQueue.global(qos: .userInitiated).async {
      let process = RexClient.command(["--autostart=false", "keymap", "--json"])
      let pipe = Pipe()
      process.standardOutput = pipe
      do {
        try process.run()
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        guard process.terminationStatus == 0 else { return }
        let map = try JSONDecoder().decode(RexShortcuts.Keymap.self, from: data)
        DispatchQueue.main.async { self.shortcuts.bindings = map.bindings }
      } catch { return }
    }
  }
}
