// Draws the app's placeholder icon, three layers on a rounded square, as a
// 1024 pixel PNG: swift icon.swift out.png
import AppKit

let size = 1024
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size, bitsPerSample: 8,
                           samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
                           bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
let s = CGFloat(size)
NSColor(calibratedRed: 0.98, green: 0.95, blue: 0.88, alpha: 1).setFill()
NSBezierPath(roundedRect: NSRect(x: s * 0.1, y: s * 0.1, width: s * 0.8, height: s * 0.8), xRadius: s * 0.18, yRadius: s * 0.18).fill()
let layers: [NSColor] = [
    NSColor(calibratedRed: 0.86, green: 0.62, blue: 0.24, alpha: 1),
    NSColor(calibratedRed: 0.80, green: 0.22, blue: 0.16, alpha: 1),
    NSColor(calibratedRed: 0.95, green: 0.84, blue: 0.48, alpha: 1),
]
for (i, c) in layers.enumerated() {
    c.setFill()
    let y = s * (0.28 + CGFloat(i) * 0.15)
    NSBezierPath(roundedRect: NSRect(x: s * 0.22, y: y, width: s * 0.56, height: s * 0.11), xRadius: s * 0.04, yRadius: s * 0.04).fill()
}
NSGraphicsContext.restoreGraphicsState()
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
