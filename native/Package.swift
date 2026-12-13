// swift-tools-version: 5.10
import PackageDescription

let package = Package(
  name: "RexWorkspace",
  platforms: [.macOS(.v14)],
  dependencies: [.package(url: "https://github.com/migueldeicaza/SwiftTerm.git", exact: "1.99.6")],
  targets: [.executableTarget(
    name: "RexWorkspace", dependencies: ["SwiftTerm"], path: "mac",
    exclude: ["Transport.h"],
    swiftSettings: [.unsafeFlags(["-import-objc-header", "native/mac/Transport.h"])])]
)
