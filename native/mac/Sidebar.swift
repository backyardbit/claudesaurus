import AppKit

struct SidebarSwipe {
  private var distance: CGFloat = 0
  private var vertical: CGFloat = 0
  private var horizontal = false
  private var ignored = false
  private var fired = false

  enum Result { case scroll, consume, toggle }

  mutating func handle(
    dx: CGFloat, dy: CGFloat, phase: NSEvent.Phase, momentum: NSEvent.Phase, enabled: Bool
  ) -> Result {
    if !momentum.isEmpty { return horizontal ? .consume : .scroll }
    if phase.contains(.began) || phase.contains(.mayBegin) { self = SidebarSwipe() }
    guard enabled, !phase.isEmpty, !phase.contains(.cancelled), !ignored else { return .scroll }
    if fired { return .consume }
    distance += dx
    vertical += abs(dy)
    if !horizontal {
      if vertical >= 5 && vertical >= abs(distance) {
        ignored = true
        return .scroll
      }
      guard abs(distance) >= 6 && abs(distance) > 1.5 * vertical else { return .scroll }
      horizontal = true
    }
    if abs(distance) >= 48 {
      fired = true
      return .toggle
    }
    return .consume
  }
}

enum RexSidebar {
  static let willToggle = Notification.Name("RexSidebar.willToggle")

  private struct Listing: Decodable {
    struct Client: Decodable {
      struct Principal: Decodable { let pid: Int32? }
      struct Info: Decodable {
        let kind: String?
        let platform: String?
      }
      let client_id: String
      let principal: Principal?
      let info: Info?
    }
    let clients: [Client]
  }

  static func toggle(_ pid: pid_t, isCurrent: @escaping () -> Bool) {
    DispatchQueue.global(qos: .userInitiated).async {
      func command(_ args: [String]) -> Process {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        p.arguments = ["rex", "--timeout", "2s"] + args
        var env = ProcessInfo.processInfo.environment
        for key in ["REX_SERVER", "REX_CLIENT", "REX_BLOCK"] { env.removeValue(forKey: key) }
        p.environment = env
        p.standardInput = FileHandle.nullDevice
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        return p
      }
      let list = command(["client", "ls", "--json"])
      let pipe = Pipe()
      list.standardOutput = pipe
      do {
        try list.run()
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        list.waitUntilExit()
        guard list.terminationStatus == 0,
          let client = try JSONDecoder().decode(Listing.self, from: data).clients.first(where: {
            $0.principal?.pid == pid && $0.info?.kind == "app" && $0.info?.platform == "macos"
          }),
          DispatchQueue.main.sync(execute: {
            guard isCurrent() else { return false }
            NotificationCenter.default.post(name: willToggle, object: nil)
            return true
          })
        else { return }
        let action = command(["-C", client.client_id, "do", "client.sidebar.toggle"])
        try action.run()
        action.waitUntilExit()
      } catch { return }
    }
  }
}
