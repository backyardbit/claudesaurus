import AppKit

struct ChatZoom {
  static let base: CGFloat = 15
  static let range: ClosedRange<CGFloat> = 12...26
  let initial: CGFloat
  private(set) var points: CGFloat
  var factor: CGFloat { points / Self.base }

  static var rexSize: CGFloat? {
    let preferences = UserDefaults(suiteName: "com.superlogical.rex")
    return (preferences?.object(forKey: "Workspace.terminalFontPointSize") as? NSNumber)
      .map { CGFloat($0.doubleValue) }
  }

  init(rexSize: CGFloat? = Self.rexSize) {
    let preferred = rexSize.flatMap { $0.isFinite && $0 > 0 ? $0 : nil } ?? 18
    initial = min(Self.range.upperBound, max(Self.range.lowerBound, preferred))
    points = initial
  }

  mutating func adjust(_ key: String) -> Bool {
    switch key {
    case "+", "=": points = min(Self.range.upperBound, points + 1)
    case "-", "_": points = max(Self.range.lowerBound, points - 1)
    case "0": points = initial
    default: return false
    }
    return true
  }
}
