import AppKit
import CoreServices

// Launch Services delivers URLs even when the user has no other chats open.
// Only the installed local launcher is executable. The URL is one opaque argument.
final class RexLinks: NSObject, NSApplicationDelegate {
  static let identifier = "com.backyardbit.claudesaurus.rex"
  static let scheme = "claudesaurus-rex"
  private var children = 0

  static func install() throws {
    let files = FileManager.default
    let parent = try files.url(for: .applicationSupportDirectory, in: .userDomainMask,
      appropriateFor: nil, create: true).appendingPathComponent("Claudesaurus")
    let app = parent.appendingPathComponent("Claudesaurus Rex.app")
    let contents = app.appendingPathComponent("Contents")
    let mac = contents.appendingPathComponent("MacOS")
    let binary = mac.appendingPathComponent("Claudesaurus")
    let info = contents.appendingPathComponent("Info.plist")
    let plist: [String: Any] = [
      "CFBundleIdentifier": identifier, "CFBundleExecutable": "Claudesaurus",
      "CFBundleName": "Claudesaurus Rex", "CFBundlePackageType": "APPL",
      "CFBundleVersion": "2", "LSUIElement": true,
      "CFBundleURLTypes": [["CFBundleURLName": identifier, "CFBundleURLSchemes": [scheme]]],
    ]
    let data = try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
    try files.createDirectory(at: mac, withIntermediateDirectories: true)
    // Preserve the registered app's identity as the CLI and panel are upgraded.
    // Bump the bundle version when the URL protocol changes.
    let current = Bundle(url: app)?.object(forInfoDictionaryKey: "CFBundleVersion") as? String
    if current != plist["CFBundleVersion"] as? String || !files.isExecutableFile(atPath: binary.path) {
      let source = Bundle.main.executableURL!
      try Data(contentsOf: source).write(to: binary, options: .atomic)
      try files.setAttributes([.posixPermissions: 0o755], ofItemAtPath: binary.path)
      try data.write(to: info, options: .atomic)
      let sign = Process()
      sign.executableURL = URL(fileURLWithPath: "/usr/bin/codesign")
      sign.arguments = ["--force", "--sign", "-", app.path]
      try sign.run()
      sign.waitUntilExit()
      guard sign.terminationStatus == 0 else { fail("Cannot sign Rex links app") }
    }
    let config = parent.appendingPathComponent("rex-launcher.json")
    let settings = try JSONSerialization.data(withJSONObject: Array(CommandLine.arguments.dropFirst(2)))
    if (try? Data(contentsOf: config)) != settings { try settings.write(to: config, options: .atomic) }
    guard LSRegisterURL(app as CFURL, true) == noErr else { fail("Cannot register Rex links") }
  }

  func application(_ application: NSApplication, open urls: [URL]) {
    let config = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("rex-launcher.json")
    guard let data = try? Data(contentsOf: config),
      let args = try? JSONDecoder().decode([String].self, from: data), args.count >= 2
    else { fail("Run claudesaurus --setup to register Rex links") }
    for url in urls where url.scheme == Self.scheme && url.host == "open" && url.absoluteString.count < 512 {
      let child = Process()
      child.executableURL = URL(fileURLWithPath: args[1])
      child.arguments = Array(args.dropFirst(2)) + ["--from-rex", url.absoluteString]
      child.environment = ProcessInfo.processInfo.environment.merging(["PATH": args[0]]) { _, new in new }
      child.terminationHandler = { [weak self] _ in
        DispatchQueue.main.async {
          guard let self else { return }
          self.children -= 1
          if self.children == 0 { NSApp.terminate(nil) }
        }
      }
      do {
        try child.run()
        children += 1
      } catch { NSLog("Claudesaurus failed to start: %@", error.localizedDescription) }
    }
    if children == 0 { application.terminate(nil) }
  }
}
