import AppKit

// Each terminal row owns one Kitty image. Reuse an old placement only once,
// and only when all of its pixels match the new row.
enum OffscreenPrototype {
  static let enabled = ProcessInfo.processInfo.environment["CHAT_OFFSCREEN"] == "1"

  static func encode(_ image: CGImage, previous: CGImage?, rows: Int) -> [Any]? {
    guard rows > 0, image.height % rows == 0, let pixels = image.dataProvider?.data,
      let base = CFDataGetBytePtr(pixels)
    else { return nil }
    let height = image.height / rows
    let stride = image.bytesPerRow * height
    guard CFDataGetLength(pixels) >= stride * rows else { return nil }
    let old = previous.flatMap {
      $0.width == image.width && $0.height == image.height && $0.bytesPerRow == image.bytesPerRow
        ? $0.dataProvider?.data : nil
    }
    var used = Set<Int>()
    var bands = [Any]()
    for y in 0..<rows {
      if let old, CFDataGetLength(old) >= stride * rows, let source = CFDataGetBytePtr(old),
        let match = [y, y + 3, y - 3, y + 6, y - 6, y + 1, y - 1].first(where: { i in
          (0..<rows).contains(i) && !used.contains(i)
            && memcmp(source + i * stride, base + y * stride, stride) == 0
        })
      {
        used.insert(match)
        bands.append(match)
      } else {
        guard let png = autoreleasepool(invoking: { () -> String? in
          guard let band = image.cropping(to: CGRect(x: 0, y: y * height, width: image.width, height: height))
          else { return nil }
          return NSBitmapImageRep(cgImage: band).representation(using: .png, properties: [:])?
            .base64EncodedString()
        }) else { return nil }
        bands.append(png)
      }
    }
    return bands
  }
}
