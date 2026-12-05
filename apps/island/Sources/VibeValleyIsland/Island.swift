// The window at the notch and what is in it. The panel never becomes key or active, so the app in front stays in front;
// it is on every Space but not over full-screen apps (no fullScreenAuxiliary). Closed it shows Papertrails avatars and
// real-time activity in the notch wings; hovering opens the 44pt rich row list, or one idle line when nothing is in flight.

import AppKit
import CoreText
import IslandCore
import SwiftUI
import os

private let islandLog = Logger(subsystem: "dev.vibevalley.island", category: "island")

@MainActor
final class IslandModel: ObservableObject {
  @Published var glance = Glance.empty
  @Published var open = false
  /** The notch's width (0 without one): the middle of the strip the camera covers. */
  @Published var notchWidth: CGFloat = 0
  @Published var stripHeight: CGFloat = 24
}

@MainActor
private final class AvatarImageCache {
  static let shared = AvatarImageCache()
  private let cache = NSCache<NSString, NSImage>()

  func image(at path: String?) -> NSImage? {
    guard let path, !path.isEmpty else { return nil }
    let key = path as NSString
    if let hit = cache.object(forKey: key) {
      return hit
    }
    guard let loaded = NSImage(contentsOfFile: path) else { return nil }
    cache.setObject(loaded, forKey: key)
    return loaded
  }
}

/** Over the menu bar, not focusable. */
final class IslandPanel: NSPanel {
  init() {
    super.init(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    isFloatingPanel = true
    level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.mainMenuWindow)) + 3)
    collectionBehavior = [.canJoinAllSpaces, .stationary, .ignoresCycle]
    isOpaque = false
    backgroundColor = .clear
    hasShadow = false
    isMovable = false
    hidesOnDeactivate = false
    ignoresMouseEvents = false
    acceptsMouseMovedEvents = true
  }

  override var canBecomeKey: Bool { false }
  override var canBecomeMain: Bool { false }
}

/**
 * Takes the first click (the panel is never key) and says when the pointer comes and goes, active app or not.
 * SwiftUI's own tracking areas (the rows' onHover) are also owned by this view, so only the pointer area is replaced
 * here and every other enter or exit goes on to super.
 */
final class IslandHostingView<Content: View>: NSHostingView<Content> {
  var hovered: (Bool) -> Void = { _ in }
  private var pointerArea: NSTrackingArea?

  override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

  override func updateTrackingAreas() {
    super.updateTrackingAreas()
    if let pointerArea { removeTrackingArea(pointerArea) }
    let area = NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .mouseMoved, .activeAlways, .inVisibleRect], owner: self)
    addTrackingArea(area)
    pointerArea = area
  }

  override func mouseEntered(with event: NSEvent) {
    guard event.trackingArea === pointerArea else { return super.mouseEntered(with: event) }
    hovered(true)
  }

  override func mouseMoved(with event: NSEvent) {
    hovered(true)
    super.mouseMoved(with: event)
  }

  override func mouseExited(with event: NSEvent) {
    guard event.trackingArea === pointerArea else { return super.mouseExited(with: event) }
    hovered(false)
  }
}

@MainActor
final class IslandController {
  private let model = IslandModel()
  private let panel = IslandPanel()
  private var closing: DispatchWorkItem?
  private var pointerInside = false
  private var globalMouseMonitor: Any?
  private var localMouseMonitor: Any?

  private let font: String?

  init(fontPath: String?) {
    let font = fontPath.flatMap(registerFont)
    self.font = font
    let host = IslandHostingView(rootView: IslandView(model: model, font: font, onOpen: { [weak self] in self?.openIssue($0) }))
    host.hovered = { [weak self] _ in self?.syncPointerHover() }
    panel.contentView = host
    // Accessory panels over the menu bar / notch often miss NSTrackingArea enter/exit while another
    // app is frontmost; track global + local pointer moves against the panel's screen hit rect too.
    globalMouseMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.mouseMoved, .leftMouseDragged, .rightMouseDragged]) { [weak self] _ in
      DispatchQueue.main.async {
        MainActor.assumeIsolated { self?.syncPointerHover() }
      }
    }
    localMouseMonitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved, .mouseEntered, .mouseExited]) { [weak self] event in
      MainActor.assumeIsolated { self?.syncPointerHover() }
      return event
    }
    NotificationCenter.default.addObserver(forName: NSApplication.didChangeScreenParametersNotification, object: nil, queue: .main) { [weak self] _ in
      MainActor.assumeIsolated { self?.place(animated: false) }
    }
  }

  func show(_ g: Glance) {
    if model.glance != g {
      model.glance = g
    }
    let shouldShow = !g.rows.isEmpty || g.triggerMode == .always
    guard shouldShow else {
      closing?.cancel()
      pointerInside = false
      if model.open { model.open = false }
      if panel.isVisible { panel.orderOut(nil) }
      return
    }
    if g.openLines == 0 && model.open {
      model.open = false
    }
    place(animated: panel.isVisible)
    if !panel.isVisible { panel.orderFrontRegardless() }
    syncPointerHover()
  }

  /**
   * For checking how it looks without screen recording: draws the island closed and open as it would be on the screen
   * it would use, into closed.png and open.png in dir, and writes where the panel would go to frames.txt.
   */
  func snapshot(into dir: String) {
    guard let screen = islandScreen() else { return }
    let shape = shapeOf(screen)
    var lines: [String] = []
    for open in [false, true] {
      model.open = open
      place(animated: false)
      let frame = IslandLayout.frame(
        on: shape,
        open: open,
        rows: model.glance.openLines,
        compactStyle: model.glance.compactStyle,
        hasOverflow: IslandLayout.overflowCount(for: model.glance) > 0
      )
      lines.append("\(open ? "open" : "closed") \(frame)")
      let renderer = ImageRenderer(content: IslandView(model: model, font: font, onOpen: { _ in }).frame(width: frame.width, height: frame.height))
      renderer.scale = 2
      if let image = renderer.cgImage {
        let rep = NSBitmapImageRep(cgImage: image)
        try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: dir).appendingPathComponent(open ? "open.png" : "closed.png"))
      }
    }
    try? lines.joined(separator: "\n").write(toFile: dir + "/frames.txt", atomically: true, encoding: .utf8)
  }

  private func syncPointerHover() {
    guard panel.isVisible, let screen = islandScreen() else {
      if pointerInside {
        pointerInside = false
        hover(false)
      }
      return
    }
    let hit = IslandLayout.hitFrame(for: panel.frame, on: shapeOf(screen), open: model.open)
    let inside = hit.contains(NSEvent.mouseLocation)
    if inside != pointerInside || (inside && !model.open && model.glance.openLines > 0) {
      pointerInside = inside
      hover(inside)
    }
  }

  private func hover(_ inside: Bool) {
    closing?.cancel()
    if inside {
      guard model.glance.openLines > 0 else { return }
      setOpen(true)
    } else {
      // A short grace, so a pointer passing over the edge does not make it flicker.
      let item = DispatchWorkItem { [weak self] in
        MainActor.assumeIsolated {
          guard let self, !self.pointerInside else { return }
          self.setOpen(false)
        }
      }
      closing = item
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.25, execute: item)
    }
  }

  private func setOpen(_ open: Bool) {
    guard model.open != open else { return }
    model.open = open
    place(animated: true)
  }

  private func openIssue(_ issue: String) {
    islandLog.info("opening issue from island")
    print(openLine(issue: issue))
    fflush(stdout)
    pointerInside = false
    setOpen(false)
  }

  private func place(animated: Bool) {
    guard let screen = islandScreen() else { return }
    let shape = shapeOf(screen)
    let nextNotchWidth = shape.notch?.width ?? 0
    if model.notchWidth != nextNotchWidth {
      model.notchWidth = nextNotchWidth
    }
    let nextStripHeight = IslandLayout.stripHeight(shape)
    if model.stripHeight != nextStripHeight {
      model.stripHeight = nextStripHeight
    }
    let frame = IslandLayout.frame(
      on: shape,
      open: model.open,
      rows: model.glance.openLines,
      compactStyle: model.glance.compactStyle,
      hasOverflow: IslandLayout.overflowCount(for: model.glance) > 0
    )
    guard panel.frame != frame else { return }
    guard animated else { return panel.setFrame(frame, display: true) }
    NSAnimationContext.runAnimationGroup { context in
      context.duration = 0.2
      context.timingFunction = CAMediaTimingFunction(name: .easeOut)
      panel.animator().setFrame(frame, display: true)
    }
  }
}

/** The built-in display when there is one (it has the notch), else the one with the menu bar. */
@MainActor
private func islandScreen() -> NSScreen? {
  let builtIn = NSScreen.screens.first { screen in
    guard let id = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? CGDirectDisplayID else { return false }
    return CGDisplayIsBuiltin(id) != 0
  }
  return builtIn ?? NSScreen.screens.first
}

@MainActor
private func shapeOf(_ screen: NSScreen) -> ScreenShape {
  let frame = screen.frame
  let notch = IslandLayout.notch(
    frame: frame,
    topInset: screen.safeAreaInsets.top,
    leftWidth: screen.auxiliaryTopLeftArea?.width ?? 0,
    rightWidth: screen.auxiliaryTopRightArea?.width ?? 0
  )
  return ScreenShape(frame: frame, notch: notch, menuBarHeight: frame.maxY - screen.visibleFrame.maxY)
}

/** Optional custom font override; falls back to the macOS system font when nil. */
private func registerFont(_ path: String) -> String? {
  let url = URL(fileURLWithPath: path) as CFURL
  CTFontManagerRegisterFontsForURL(url, .process, nil)
  guard let descriptors = CTFontManagerCreateFontDescriptorsFromURL(url) as? [CTFontDescriptor], let first = descriptors.first else { return nil }
  return CTFontDescriptorCopyAttribute(first, kCTFontNameAttribute) as? String
}

// Palette aligned with design/tokens.json (cream-100 #eedcb2, muted dim #a89a7a, leaf-500 #74a046, wheat #e5a93c, berry-500 #c84a3a, water-500 #4f8fbd).
private let cream = Color(red: 0xEE / 255, green: 0xDC / 255, blue: 0xB2 / 255)
private let dim = Color(red: 0xA8 / 255, green: 0x9A / 255, blue: 0x7A / 255)
private let avatarPaper = Color(red: 0xFF / 255, green: 0xFA / 255, blue: 0xF0 / 255)
private let barkDark = Color(red: 0x2F / 255, green: 0x1F / 255, blue: 0x13 / 255)
private let leafColor = Color(red: 0x74 / 255, green: 0xA0 / 255, blue: 0x46 / 255)
private let wheatColor = Color(red: 0xE5 / 255, green: 0xA9 / 255, blue: 0x3C / 255)
private let berryColor = Color(red: 0xC8 / 255, green: 0x4A / 255, blue: 0x3A / 255)
private let waterColor = Color(red: 0x4F / 255, green: 0x8F / 255, blue: 0xBD / 255)

private func toneColor(_ tone: Tone) -> Color {
  switch tone {
  case .working: leafColor
  case .waiting: wheatColor
  case .stuck: berryColor
  }
}

private func ringColor(for row: IslandRow) -> Color {
  guard let custom = row.ringTone?.trimmingCharacters(in: .whitespacesAndNewlines), !custom.isEmpty else {
    return toneColor(row.tone)
  }
  switch custom.lowercased() {
  case "leaf": return leafColor
  case "wheat": return wheatColor
  case "berry": return berryColor
  case "water": return waterColor
  default:
    if let parsed = parseHexColor(custom) {
      return parsed
    }
    return toneColor(row.tone)
  }
}

private func parseHexColor(_ raw: String) -> Color? {
  let hex = raw.hasPrefix("#") ? String(raw.dropFirst()) : raw
  guard hex.count == 6, let value = UInt32(hex, radix: 16) else { return nil }
  let r = Double((value >> 16) & 0xFF) / 255.0
  let g = Double((value >> 8) & 0xFF) / 255.0
  let b = Double(value & 0xFF) / 255.0
  return Color(red: r, green: g, blue: b)
}

private func activitySymbol(_ kind: ActivityKind) -> String {
  switch kind {
  case .editing: "pencil"
  case .runningCmd: "terminal"
  case .thinking: "sparkles"
  case .searching: "magnifyingglass"
  case .asking: "questionmark.circle.fill"
  case .reviewing: "checkmark.circle.fill"
  case .error: "exclamationmark.triangle.fill"
  case .working: "gearshape.fill"
  }
}

private func formatElapsed(_ seconds: Int) -> String {
  let clamped = max(0, seconds)
  if clamped < 60 {
    return "\(clamped)s"
  }
  let mins = clamped / 60
  if mins < 60 {
    return "\(mins)m"
  }
  let hours = mins / 60
  let remMins = mins % 60
  return remMins > 0 ? "\(hours)h\(remMins)m" : "\(hours)h"
}

private func agentMonogram(for row: IslandRow) -> String? {
  guard let name = row.agentName?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty else {
    return nil
  }
  guard let first = name.first(where: { $0.isLetter || $0.isNumber }) ?? name.first else {
    return nil
  }
  return String(first).uppercased()
}

/** Square at the top, where it meets the screen's edge; round below, like the notch. */
private struct IslandShape: Shape {
  var radius: CGFloat
  var animatableData: CGFloat {
    get { radius }
    set { radius = newValue }
  }

  func path(in r: CGRect) -> Path {
    var p = Path()
    p.move(to: CGPoint(x: r.minX, y: r.minY))
    p.addLine(to: CGPoint(x: r.maxX, y: r.minY))
    p.addLine(to: CGPoint(x: r.maxX, y: r.maxY - radius))
    p.addQuadCurve(to: CGPoint(x: r.maxX - radius, y: r.maxY), control: CGPoint(x: r.maxX, y: r.maxY))
    p.addLine(to: CGPoint(x: r.minX + radius, y: r.maxY))
    p.addQuadCurve(to: CGPoint(x: r.minX, y: r.maxY - radius), control: CGPoint(x: r.minX, y: r.maxY))
    p.closeSubpath()
    return p
  }
}

private struct AgentAvatarView: View {
  let row: IslandRow
  let size: CGFloat
  let showEngineBadge: Bool
  let font: Font
  @State private var breathing = false

  private var isAnimated: Bool {
    row.tone == .working
  }

  private func syncBreathing(_ active: Bool) {
    if active {
      guard !breathing else { return }
      withAnimation(.easeInOut(duration: 1.4).repeatForever(autoreverses: true)) {
        breathing = true
      }
    } else if breathing {
      withAnimation(.easeOut(duration: 0.15)) {
        breathing = false
      }
    }
  }

  var body: some View {
    let ring = ringColor(for: row)
    let active = isAnimated

    ZStack(alignment: .bottomTrailing) {
      ZStack {
        Circle()
          .fill(avatarPaper)
        if let nsImage = AvatarImageCache.shared.image(at: row.avatarPath) {
          Image(nsImage: nsImage)
            .resizable()
            .scaledToFill()
            .frame(width: size - 3, height: size - 3)
            .clipShape(Circle())
        } else if let initial = agentMonogram(for: row) {
          Text(initial)
            .font(font)
            .foregroundStyle(barkDark)
        } else {
          Image(systemName: activitySymbol(row.activityKind))
            .font(.system(size: max(8, size * 0.45), weight: .semibold))
            .foregroundStyle(ring)
        }
      }
      .frame(width: size, height: size)
      .overlay(
        Circle()
          .strokeBorder(ring, lineWidth: 1.5)
          .drawingGroup()
          .opacity(active ? (breathing ? 1.0 : 0.45) : 0.95)
      )
      .onAppear {
        syncBreathing(active)
      }
      .onChange(of: active) { next in
        syncBreathing(next)
      }

      if showEngineBadge, row.showRuntimeBadge, let engineImage = AvatarImageCache.shared.image(at: row.runtimeIconPath) {
        ZStack {
          Circle()
            .fill(avatarPaper)
          Image(nsImage: engineImage)
            .resizable()
            .scaledToFit()
            .frame(width: 9, height: 9)
        }
        .frame(width: 12, height: 12)
        .overlay(Circle().stroke(Color.black.opacity(0.65), lineWidth: 0.75))
        .offset(x: 2, y: 2)
      }
    }
    .frame(width: size, height: size)
  }
}

struct IslandView: View {
  @ObservedObject var model: IslandModel
  let font: String?
  let onOpen: (String) -> Void

  private func text(_ size: CGFloat, weight: Font.Weight = .regular) -> Font {
    font.map { Font.custom($0, size: size).weight(weight) } ?? .system(size: size, weight: weight)
  }

  var body: some View {
    VStack(spacing: 0) {
      strip.frame(height: model.stripHeight)
      if model.open && model.glance.rows.isEmpty && model.glance.openLines > 0 {
        Text(model.glance.strip.idle)
          .font(text(11.5))
          .foregroundStyle(dim)
          .lineLimit(1)
          .truncationMode(.tail)
          .frame(maxWidth: .infinity, alignment: .leading)
          .padding(.horizontal, 14)
          .frame(height: IslandLayout.rowHeight)
          .padding(.vertical, IslandLayout.openPadding)
          .transition(.opacity)
      } else if model.open && !model.glance.rows.isEmpty {
        TimelineView(.periodic(from: .now, by: 15)) { context in
          VStack(spacing: 0) {
            ForEach(model.glance.rows.prefix(IslandLayout.maxRows)) { row in
              RowView(
                row: row,
                now: context.date,
                titleFont: text(11.5, weight: .medium),
                detailFont: text(10.5),
                badgeFont: text(9.5, weight: .semibold),
                onOpen: onOpen
              )
            }
            let overflow = IslandLayout.overflowCount(for: model.glance)
            if overflow > 0 {
              Text("+\(overflow) more")
                .font(text(10, weight: .medium))
                .foregroundStyle(dim)
                .frame(maxWidth: .infinity, alignment: .center)
                .frame(height: IslandLayout.overflowFooterHeight)
            }
          }
        }
        .padding(.vertical, IslandLayout.openPadding)
        .transition(.opacity)
      }
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
    .background(IslandShape(radius: model.open && model.glance.openLines > 0 ? 16 : 11).fill(Color.black))
    .animation(.easeOut(duration: 0.2), value: model.open)
  }

  @ViewBuilder
  private var strip: some View {
    switch model.glance.compactStyle {
    case .avatarsAndAction:
      avatarsStrip
    case .countDots:
      countDotsStrip
    case .minimalBar:
      minimalBarStrip
    }
  }

  /** Left wing: 1–2 Papertrails avatars + +N pill; Right wing: live verb / waiting alert pill. */
  private var avatarsStrip: some View {
    HStack(spacing: 6) {
      leftAvatarCluster
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      rightActionWing
    }
    .padding(.horizontal, 11)
  }

  @ViewBuilder
  private var leftAvatarCluster: some View {
    if model.glance.rows.isEmpty {
      HStack(spacing: 5) {
        Circle().fill(leafColor.opacity(0.65)).frame(width: 7, height: 7)
        Text(model.glance.strip.working.isEmpty ? "0" : model.glance.strip.working)
          .font(text(11, weight: .medium))
          .foregroundStyle(dim)
          .lineLimit(1)
      }
    } else {
      let shown = IslandLayout.compactAvatars(from: model.glance.rows, limit: 2)
      let total = max(model.glance.rows.count, model.glance.working + model.glance.waiting)
      let extra = max(0, total - shown.count)
      HStack(spacing: 4) {
        HStack(spacing: -5) {
          ForEach(Array(shown.enumerated()), id: \.element.id) { idx, row in
            AgentAvatarView(
              row: row,
              size: 18,
              showEngineBadge: false,
              font: text(9, weight: .bold)
            )
            .zIndex(Double(shown.count - idx))
          }
        }
        if extra > 0 {
          Text("+\(extra)")
            .font(text(9.5, weight: .semibold))
            .foregroundStyle(cream)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Capsule().fill(Color.white.opacity(0.14)))
        }
      }
    }
  }

  @ViewBuilder
  private var rightActionWing: some View {
    if model.glance.waiting > 0 {
      let alertRow = model.glance.rows.first(where: { $0.needsHuman || $0.tone != .working })
      let alertColor = alertRow.map { toneColor($0.tone) } ?? wheatColor
      HStack(spacing: 4) {
        Circle().fill(alertColor).frame(width: 5, height: 5)
        Text(model.glance.strip.waiting.isEmpty ? "\(model.glance.waiting)" : model.glance.strip.waiting)
          .font(text(11, weight: .semibold))
          .foregroundStyle(alertColor)
          .lineLimit(1)
          .truncationMode(.tail)
      }
      .padding(.horizontal, 6)
      .padding(.vertical, 2)
      .background(Capsule().fill(alertColor.opacity(0.16)))
    } else if let lead = model.glance.rows.first {
      HStack(spacing: 4) {
        Image(systemName: activitySymbol(lead.activityKind))
          .font(.system(size: 9, weight: .semibold))
          .foregroundStyle(ringColor(for: lead))
        Text(lead.activityDetail.isEmpty ? model.glance.strip.working : lead.activityDetail)
          .font(text(11))
          .foregroundStyle(cream)
          .lineLimit(1)
          .truncationMode(.tail)
      }
    } else {
      Circle().fill(dim.opacity(0.4)).frame(width: 6, height: 6)
    }
  }

  private var countDotsStrip: some View {
    HStack(spacing: 6) {
      HStack(spacing: 4) {
        if model.glance.rows.isEmpty {
          Circle().fill(dim.opacity(0.5)).frame(width: 6, height: 6)
        } else {
          ForEach(model.glance.rows.prefix(4)) { row in
            Circle().fill(ringColor(for: row)).frame(width: 6, height: 6)
          }
        }
        Text(model.glance.strip.working)
          .font(text(11, weight: .medium))
          .foregroundStyle(cream)
          .lineLimit(1)
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      if model.glance.waiting > 0 {
        Text(model.glance.strip.waiting)
          .font(text(11, weight: .semibold))
          .foregroundStyle(wheatColor)
          .lineLimit(1)
      }
    }
    .padding(.horizontal, 12)
  }

  private var minimalBarStrip: some View {
    let leadColor = model.glance.rows.first.map(ringColor(for:)) ?? dim.opacity(0.45)
    return HStack(spacing: 6) {
      HStack(spacing: 5) {
        Capsule().fill(leadColor).frame(width: 18, height: 3.5)
        Text("\(model.glance.working + model.glance.waiting)")
          .font(text(10.5, weight: .semibold))
          .foregroundStyle(cream)
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      if model.glance.waiting > 0 {
        Circle().fill(wheatColor).frame(width: 6, height: 6)
      } else if !model.glance.rows.isEmpty {
        Circle().fill(leafColor).frame(width: 5, height: 5)
      }
    }
    .padding(.horizontal, 12)
  }
}

private struct RowView: View {
  let row: IslandRow
  let now: Date
  let titleFont: Font
  let detailFont: Font
  let badgeFont: Font
  let onOpen: (String) -> Void
  @State private var hovered = false

  var body: some View {
    HStack(spacing: 10) {
      AgentAvatarView(
        row: row,
        size: 28,
        showEngineBadge: true,
        font: titleFont
      )

      VStack(alignment: .leading, spacing: 2) {
        HStack(spacing: 5) {
          if let name = row.agentName, !name.isEmpty {
            Text(name)
              .font(titleFont)
              .foregroundStyle(cream)
              .lineLimit(1)
          }
          if let code = row.agentCode, !code.isEmpty {
            Text(code)
              .font(badgeFont)
              .foregroundStyle(dim)
              .padding(.horizontal, 4)
              .padding(.vertical, 0.5)
              .background(RoundedRectangle(cornerRadius: 3).fill(Color.white.opacity(0.08)))
          }
          if row.number > 0 {
            Text("#\(row.number)")
              .font(detailFont)
              .foregroundStyle(dim)
          }
          Text(row.title)
            .font(titleFont)
            .foregroundStyle(cream.opacity(0.88))
            .lineLimit(1)
            .truncationMode(.tail)
        }

        HStack(spacing: 4) {
          Image(systemName: activitySymbol(row.activityKind))
            .font(.system(size: 9.5, weight: .medium))
            .foregroundStyle(row.tone == .working ? dim : toneColor(row.tone))
          Text(row.activityDetail)
            .font(detailFont)
            .foregroundStyle(row.tone == .working ? dim : toneColor(row.tone))
            .lineLimit(1)
            .truncationMode(.tail)
          if let sinceMs = row.sinceMs, sinceMs > 0 {
            let nowMs = Int64(now.timeIntervalSince1970 * 1000.0)
            let sec = Int(max(0, (nowMs - sinceMs) / 1000))
            Text("· \(formatElapsed(sec))")
              .font(detailFont)
              .foregroundStyle(dim.opacity(0.75))
              .lineLimit(1)
          }
        }
      }

      Spacer(minLength: 6)

      if row.needsHuman {
        let badgeColor = row.tone == .stuck ? berryColor : wheatColor
        let label = row.tone == .stuck ? "去处理" : "去拍板"
        Text(label)
          .font(badgeFont)
          .foregroundStyle(barkDark)
          .padding(.horizontal, 7)
          .padding(.vertical, 3)
          .background(Capsule().fill(badgeColor))
      }
    }
    .padding(.horizontal, 14)
    .frame(height: IslandLayout.rowHeight)
    .background(hovered ? Color.white.opacity(0.08) : Color.clear)
    .contentShape(Rectangle())
    .onHover { hovered = $0 }
    .onTapGesture { onOpen(row.issue) }
  }
}
