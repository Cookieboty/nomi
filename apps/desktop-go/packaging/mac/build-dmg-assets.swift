#!/usr/bin/env swift
// 渲染 macOS DMG 窗口双倍分辨率引导背景图（1x: 600x400, 2x: 1200x800）。
// 仅依赖 macOS 原生 AppKit / CoreGraphics，无第三方依赖、无头 CI 直接运行。
// 坐标对齐 write-dsstore.py 中的图标位置：Nomi.app=(170, 195), Applications=(430, 195)。
// 用法：swift build-dmg-assets.swift <version> <out_1x.png> <out_2x.png>
import AppKit
import CoreGraphics
import Foundation

guard CommandLine.arguments.count >= 4 else {
  fputs("usage: build-dmg-assets.swift <version> <out_1x.png> <out_2x.png>\n", stderr)
  exit(2)
}

let version = CommandLine.arguments[1]
let out1x = URL(fileURLWithPath: CommandLine.arguments[2])
let out2x = URL(fileURLWithPath: CommandLine.arguments[3])

let logicalW: CGFloat = 600
let logicalH: CGFloat = 400

func srgb(_ hex: UInt32, alpha: CGFloat = 1.0) -> NSColor {
  let r = CGFloat((hex >> 16) & 0xFF) / 255.0
  let g = CGFloat((hex >> 8) & 0xFF) / 255.0
  let b = CGFloat(hex & 0xFF) / 255.0
  return NSColor(srgbRed: r, green: g, blue: b, alpha: alpha)
}

func drawSparkle(in ctx: CGContext, cx: CGFloat, cy: CGFloat, r: CGFloat, color: NSColor) {
  let w = r * 0.17
  let path = CGMutablePath()
  path.move(to: CGPoint(x: cx, y: cy + r))
  path.addQuadCurve(to: CGPoint(x: cx + r, y: cy), control: CGPoint(x: cx + w, y: cy + w))
  path.addQuadCurve(to: CGPoint(x: cx, y: cy - r), control: CGPoint(x: cx + w, y: cy - w))
  path.addQuadCurve(to: CGPoint(x: cx - r, y: cy), control: CGPoint(x: cx - w, y: cy - w))
  path.addQuadCurve(to: CGPoint(x: cx, y: cy + r), control: CGPoint(x: cx - w, y: cy + w))
  path.closeSubpath()
  ctx.saveGState()
  ctx.setFillColor(color.cgColor)
  ctx.addPath(path)
  ctx.fillPath()
  ctx.restoreGState()
}

func drawBrandMark(in ctx: CGContext, origin: CGPoint, size: CGFloat) {
  let r = size * 0.24
  let rect = CGRect(origin: origin, size: CGSize(width: size, height: size))
  let tile = CGPath(roundedRect: rect, cornerWidth: r, cornerHeight: r, transform: nil)

  ctx.saveGState()
  ctx.setShadow(
    offset: CGSize(width: 0, height: -2),
    blur: 6,
    color: srgb(0x1F1813, alpha: 0.16).cgColor
  )
  ctx.addPath(tile)
  ctx.setFillColor(srgb(0x2B221B).cgColor)
  ctx.fillPath()
  ctx.restoreGState()

  ctx.saveGState()
  ctx.addPath(tile)
  ctx.clip()
  let grad = CGGradient(
    colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
    colors: [srgb(0x43362B).cgColor, srgb(0x1F1813).cgColor] as CFArray,
    locations: [0, 1]
  )!
  ctx.drawLinearGradient(
    grad,
    start: CGPoint(x: origin.x, y: origin.y + size),
    end: CGPoint(x: origin.x, y: origin.y),
    options: []
  )

  // 同源品牌 N 曲线（AppKit 为左下角原点，Y 向上；将 256 方框 Y 翻转映射）
  let k = size / 896.0
  let sc = 2.5 * k
  let tx = origin.x + 128.0 * k
  let ty = origin.y + size - 112.0 * k
  func pt(_ x: CGFloat, _ y: CGFloat) -> CGPoint {
    CGPoint(x: tx + x * sc, y: ty - y * sc)
  }

  let sec = CGMutablePath()
  sec.move(to: pt(84, 104))
  sec.addCurve(to: pt(120, 128), control1: pt(96, 96), control2: pt(112, 104))
  sec.addCurve(to: pt(156, 196), control1: pt(128, 154), control2: pt(138, 188))
  ctx.setStrokeColor(srgb(0xF7A67C).cgColor)
  ctx.setLineWidth(30.0 * sc)
  ctx.setLineCap(.round)
  ctx.addPath(sec)
  ctx.strokePath()

  let pri = CGMutablePath()
  pri.move(to: pt(48, 200))
  pri.addCurve(to: pt(100, 70), control1: pt(48, 120), control2: pt(64, 70))
  pri.addCurve(to: pt(180, 196), control1: pt(140, 70), control2: pt(142, 196))
  pri.addCurve(to: pt(214, 150), control1: pt(204, 196), control2: pt(214, 176))
  ctx.setStrokeColor(srgb(0xFFF6EC).cgColor)
  ctx.setLineWidth(40.0 * sc)
  ctx.setLineCap(.round)
  ctx.setLineJoin(.round)
  ctx.addPath(pri)
  ctx.strokePath()

  let star = pt(200, 60)
  drawSparkle(in: ctx, cx: star.x, cy: star.y, r: 30.0 * sc, color: srgb(0xFB9466))
  ctx.restoreGState()
}

func drawCenteredText(
  _ text: String,
  centerX: CGFloat,
  baselineY: CGFloat,
  font: NSFont,
  color: NSColor
) {
  let attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: color]
  let str = NSAttributedString(string: text, attributes: attrs)
  let sz = str.size()
  str.draw(at: NSPoint(x: centerX - sz.width / 2.0, y: baselineY))
}

func render(scale: CGFloat, to url: URL) throws {
  let pxW = Int(logicalW * scale)
  let pxH = Int(logicalH * scale)
  guard
    let rep = NSBitmapImageRep(
      bitmapDataPlanes: nil,
      pixelsWide: pxW,
      pixelsHigh: pxH,
      bitsPerSample: 8,
      samplesPerPixel: 4,
      hasAlpha: true,
      isPlanar: false,
      colorSpaceName: .deviceRGB,
      bytesPerRow: 0,
      bitsPerPixel: 0
    )
  else {
    throw NSError(domain: "dmg", code: 1)
  }
  rep.size = NSSize(width: logicalW, height: logicalH)

  NSGraphicsContext.saveGraphicsState()
  guard let gctx = NSGraphicsContext(bitmapImageRep: rep) else {
    throw NSError(domain: "dmg", code: 2)
  }
  NSGraphicsContext.current = gctx
  let ctx = gctx.cgContext
  ctx.setAllowsAntialiasing(true)
  ctx.setShouldAntialias(true)

  // 1. 暖奶油渐变画布（#FFFDF9 -> #F3E8DC）
  let bgGrad = CGGradient(
    colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
    colors: [srgb(0xFFFDF9).cgColor, srgb(0xF3E8DC).cgColor] as CFArray,
    locations: [0, 1]
  )!
  ctx.drawLinearGradient(
    bgGrad,
    start: CGPoint(x: 0, y: logicalH),
    end: CGPoint(x: 0, y: 0),
    options: []
  )

  // 顶部柔和日落橙暖辉光
  let glowGrad = CGGradient(
    colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
    colors: [srgb(0xFB9466, alpha: 0.14).cgColor, srgb(0xFB9466, alpha: 0.0).cgColor] as CFArray,
    locations: [0, 1]
  )!
  ctx.drawRadialGradient(
    glowGrad,
    startCenter: CGPoint(x: logicalW * 0.5, y: logicalH * 0.92),
    startRadius: 10,
    endCenter: CGPoint(x: logicalW * 0.5, y: logicalH * 0.92),
    endRadius: 340,
    options: []
  )

  // 2. 顶部品牌徽标与标题
  let titleText = "Nomi \(version)"
  let titleFont = NSFont.systemFont(ofSize: 20, weight: .semibold)
  let titleAttrs: [NSAttributedString.Key: Any] = [
    .font: titleFont,
    .foregroundColor: srgb(0x211D19),
  ]
  let titleStr = NSAttributedString(string: titleText, attributes: titleAttrs)
  let titleSz = titleStr.size()
  let markSize: CGFloat = 28
  let headerGap: CGFloat = 10
  let totalHeaderW = markSize + headerGap + titleSz.width
  let headerLeft = (logicalW - totalHeaderW) / 2.0
  drawBrandMark(in: ctx, origin: CGPoint(x: headerLeft, y: logicalH - 54), size: markSize)
  titleStr.draw(at: NSPoint(x: headerLeft + markSize + headerGap, y: logicalH - 52))

  let subFont = NSFont.systemFont(ofSize: 12.5, weight: .regular)
  drawCenteredText(
    "Drag Nomi to Applications to install · 拖动到 Applications 完成安装",
    centerX: logicalW / 2.0,
    baselineY: logicalH - 82,
    font: subFont,
    color: srgb(0x625951)
  )

  // 3. 左右两个半透明圆角落点底座卡片（中心对应 Finder 坐标 x=170, 430; y=195 -> AppKit y=205）
  let cardCentersX: [CGFloat] = [170, 430]
  let cardCenterY: CGFloat = logicalH - 195
  let cardW: CGFloat = 158
  let cardH: CGFloat = 178
  for cx in cardCentersX {
    let rect = CGRect(x: cx - cardW / 2, y: cardCenterY - cardH / 2, width: cardW, height: cardH)
    let path = CGPath(roundedRect: rect, cornerWidth: 22, cornerHeight: 22, transform: nil)
    ctx.saveGState()
    ctx.setShadow(
      offset: CGSize(width: 0, height: -3),
      blur: 14,
      color: srgb(0x33291F, alpha: 0.06).cgColor
    )
    ctx.addPath(path)
    ctx.setFillColor(srgb(0xFFFFFF, alpha: 0.78).cgColor)
    ctx.fillPath()
    ctx.restoreGState()

    ctx.saveGState()
    ctx.addPath(path)
    ctx.setStrokeColor(srgb(0xE2D7CB).cgColor)
    ctx.setLineWidth(1.25)
    ctx.strokePath()
    ctx.restoreGState()
  }

  // 4. 中央日落橙胶囊 + 引导箭头 (300, 205)
  let pillW: CGFloat = 54
  let pillH: CGFloat = 34
  let pillRect = CGRect(
    x: logicalW / 2.0 - pillW / 2.0,
    y: cardCenterY - pillH / 2.0,
    width: pillW,
    height: pillH
  )
  let pillPath = CGPath(roundedRect: pillRect, cornerWidth: pillH / 2, cornerHeight: pillH / 2, transform: nil)

  // 两侧引导圆点
  for dx in [-44.0, -34.0, 34.0, 44.0] as [CGFloat] {
    let dotR: CGFloat = abs(dx) < 38 ? 2.6 : 1.8
    let dotRect = CGRect(x: logicalW / 2.0 + dx - dotR, y: cardCenterY - dotR, width: dotR * 2, height: dotR * 2)
    ctx.setFillColor(srgb(0xD95F38, alpha: abs(dx) < 38 ? 0.55 : 0.30).cgColor)
    ctx.fillEllipse(in: dotRect)
  }

  ctx.saveGState()
  ctx.setShadow(
    offset: CGSize(width: 0, height: -3),
    blur: 10,
    color: srgb(0xD95F38, alpha: 0.28).cgColor
  )
  ctx.addPath(pillPath)
  ctx.setFillColor(srgb(0xE26D44).cgColor)
  ctx.fillPath()
  ctx.restoreGState()

  ctx.saveGState()
  ctx.addPath(pillPath)
  ctx.clip()
  let pillGrad = CGGradient(
    colorsSpace: CGColorSpace(name: CGColorSpace.sRGB),
    colors: [srgb(0xFB9466).cgColor, srgb(0xD95F38).cgColor] as CFArray,
    locations: [0, 1]
  )!
  ctx.drawLinearGradient(
    pillGrad,
    start: CGPoint(x: pillRect.minX, y: pillRect.maxY),
    end: CGPoint(x: pillRect.maxX, y: pillRect.minY),
    options: []
  )
  ctx.restoreGState()

  // 胶囊内白色右向箭头
  ctx.saveGState()
  ctx.setStrokeColor(srgb(0xFFFDF9).cgColor)
  ctx.setLineWidth(2.6)
  ctx.setLineCap(.round)
  ctx.setLineJoin(.round)
  let arrow = CGMutablePath()
  arrow.move(to: CGPoint(x: logicalW / 2.0 - 9, y: cardCenterY))
  arrow.addLine(to: CGPoint(x: logicalW / 2.0 + 9, y: cardCenterY))
  arrow.move(to: CGPoint(x: logicalW / 2.0 + 2.5, y: cardCenterY + 6.5))
  arrow.addLine(to: CGPoint(x: logicalW / 2.0 + 9.5, y: cardCenterY))
  arrow.addLine(to: CGPoint(x: logicalW / 2.0 + 2.5, y: cardCenterY - 6.5))
  ctx.addPath(arrow)
  ctx.strokePath()
  ctx.restoreGState()

  // 两侧装饰微光星点
  drawSparkle(in: ctx, cx: 74, cy: logicalH - 96, r: 7, color: srgb(0xFB9466, alpha: 0.55))
  drawSparkle(in: ctx, cx: 526, cy: logicalH - 98, r: 6, color: srgb(0xFB9466, alpha: 0.45))

  // 5. 底部温馨提示条
  let tipFont = NSFont.systemFont(ofSize: 11.5, weight: .medium)
  let tipText = "Launch from Applications after copying · 复制完成后请从「应用程序」启动"
  let tipAttrs: [NSAttributedString.Key: Any] = [.font: tipFont, .foregroundColor: srgb(0x625951)]
  let tipStr = NSAttributedString(string: tipText, attributes: tipAttrs)
  let tipSz = tipStr.size()
  let tipPillW = tipSz.width + 28
  let tipPillH: CGFloat = 26
  let tipRect = CGRect(
    x: (logicalW - tipPillW) / 2.0,
    y: 28,
    width: tipPillW,
    height: tipPillH
  )
  let tipPath = CGPath(
    roundedRect: tipRect,
    cornerWidth: tipPillH / 2,
    cornerHeight: tipPillH / 2,
    transform: nil
  )
  ctx.saveGState()
  ctx.addPath(tipPath)
  ctx.setFillColor(srgb(0xEADFD3, alpha: 0.72).cgColor)
  ctx.fillPath()
  ctx.addPath(tipPath)
  ctx.setStrokeColor(srgb(0xDFD1C2).cgColor)
  ctx.setLineWidth(1)
  ctx.strokePath()
  ctx.restoreGState()
  tipStr.draw(at: NSPoint(x: (logicalW - tipSz.width) / 2.0, y: 34))

  NSGraphicsContext.restoreGraphicsState()

  guard let data = rep.representation(using: .png, properties: [:]) else {
    throw NSError(domain: "dmg", code: 3)
  }
  try FileManager.default.createDirectory(
    at: url.deletingLastPathComponent(),
    withIntermediateDirectories: true
  )
  try data.write(to: url)
}

do {
  try render(scale: 1.0, to: out1x)
  try render(scale: 2.0, to: out2x)
  print("wrote DMG background \(out1x.lastPathComponent) & \(out2x.lastPathComponent)")
} catch {
  fputs("failed to render DMG background: \(error)\n", stderr)
  exit(1)
}
