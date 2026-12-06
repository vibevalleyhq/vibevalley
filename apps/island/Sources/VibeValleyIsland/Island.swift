// The window at the notch and what is in it (macOS 26+). The panel never becomes key or active, so the app in front
// stays in front; it is on every Space but not over full-screen apps (no fullScreenAuxiliary).
// The NSPanel hosts a stable transparent canvas so SwiftUI drives 120Hz perceptual spring morphing, concave liquid
// ears, living MeshGradient ambient auras, and floating shadows without AppKit window-resize jank.

import AppKit
import CoreText
import IslandCore
import Observation
import SwiftUI
import os

private let islandLog = Logger(subsystem: "dev.vibevalley.island", category: "island")

@MainActor
@Observable
final class IslandModel {
  var glance = Glance.empty
  var open = false
  var appeared = true
  var stripHovered = false
  /** The notch's width (0 without one): the middle of the strip the camera covers. */
  var notchWidth: CGFloat = 0
  var stripHeight: CGFloat = 24
  var pillWidth: CGFloat = IslandLayout.tabWidth
  var pillHeight: CGFloat = 24
  /** Elastic horizontal width boost for state-change attention pops. */
  var pulseStretch: CGFloat = 0
  var pulseGlowColor: Color?
  var pulseGlowStrength: Double = 0
  var activityBump = false
  var reduceMotion = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
}

@MainActor
final class AvatarImageCache {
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

/** Over the menu bar, not focusable. Transparent margins pass clicks through via `ignoresMouseEvents`. */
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
    ignoresMouseEvents = true
    acceptsMouseMovedEvents = true
  }

  override var canBecomeKey: Bool { false }
  override var canBecomeMain: Bool { false }
}

/**
 * Takes the first click (the panel is never key) and reports pointer motion while active over the pill.
 * SwiftUI's own tracking areas (the rows' onHover) are preserved by forwarding non-matching areas to super.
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
  private var hoverIntentWork: DispatchWorkItem?
  private var closingWork: DispatchWorkItem?
  private var hidePanelWork: DispatchWorkItem?
  private var pulseResetWork: DispatchWorkItem?
  private var glowResetWork: DispatchWorkItem?
  private var pointerInside = false
  /** Suppresses passive hover re-open after an explicit strip-close or row-click until the cursor exits. */
  private var suppressedUntilPointerExit = false
  private var globalMouseMonitor: Any?
  private var localMouseMonitor: Any?

  private let font: String?

  init(fontPath: String?) {
    let font = fontPath.flatMap(registerFont)
    self.font = font
    let host = IslandHostingView(
      rootView: IslandView(
        model: model,
        font: font,
        snapshotMode: false,
        onStripTap: { [weak self] in self?.toggleFromStripTap() },
        onOpen: { [weak self] in self?.openIssue($0) }
      )
    )
    host.hovered = { [weak self] _ in self?.syncPointerHover() }
    panel.contentView = host
    // Accessory panels over the menu bar / notch can miss NSTrackingArea while another app is frontmost
    // or while `ignoresMouseEvents` is true; mirror global + local mouse motion against the live pill hit rect.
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
      MainActor.assumeIsolated { self?.syncLayout(animated: false) }
    }
    NSWorkspace.shared.notificationCenter.addObserver(
      forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification,
      object: nil,
      queue: .main
    ) { [weak self] _ in
      MainActor.assumeIsolated {
        self?.model.reduceMotion = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
      }
    }
  }

  func show(_ g: Glance) {
    let previous = model.glance
    let wasVisible = panel.isVisible && model.appeared
    let pulse = wasVisible ? GlanceDiff.pulse(from: previous, to: g) : .none

    let shouldShow = !g.rows.isEmpty || g.triggerMode == .always
    guard shouldShow else {
      hoverIntentWork?.cancel()
      closingWork?.cancel()
      pointerInside = false
      suppressedUntilPointerExit = false
      panel.ignoresMouseEvents = true
      if model.stripHovered { model.stripHovered = false }
      if model.open { model.open = false }
      if model.glance != g { model.glance = g }
      if panel.isVisible {
        hidePanelWork?.cancel()
        withAnimation(model.reduceMotion ? .easeOut(duration: 0.14) : .spring(duration: 0.26, bounce: 0.08)) {
          model.appeared = false
        }
        let work = DispatchWorkItem { [weak self] in
          MainActor.assumeIsolated {
            guard let self, !self.model.appeared else { return }
            self.panel.orderOut(nil)
          }
        }
        hidePanelWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.26, execute: work)
      }
      return
    }

    hidePanelWork?.cancel()
    let animatedUpdate = wasVisible
    if model.glance != g {
      if animatedUpdate {
        withAnimation(model.reduceMotion ? .easeOut(duration: 0.15) : .spring(duration: 0.34, bounce: 0.16)) {
          model.glance = g
        }
      } else {
        model.glance = g
      }
    }
    if g.openLines == 0 && model.open {
      model.open = false
    }

    let needsEntrance = !panel.isVisible || !model.appeared
    if needsEntrance {
      model.appeared = false
      syncLayout(animated: false)
      panel.orderFrontRegardless()
      DispatchQueue.main.async { [weak self] in
        MainActor.assumeIsolated {
          guard let self else { return }
          withAnimation(self.model.reduceMotion ? .easeOut(duration: 0.16) : .spring(duration: 0.40, bounce: 0.22)) {
            self.model.appeared = true
          }
        }
      }
    } else {
      syncLayout(animated: true)
      triggerPulse(pulse)
    }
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
    model.appeared = true
    model.pulseStretch = 0
    model.pulseGlowStrength = 0
    model.stripHovered = false
    for open in [false, true] {
      model.open = open
      syncLayout(animated: false)
      let frame = IslandLayout.frame(
        on: shape,
        open: open,
        rows: model.glance.openLines,
        compactStyle: model.glance.compactStyle,
        hasOverflow: IslandLayout.overflowCount(for: model.glance) > 0
      )
      lines.append("\(open ? "open" : "closed") \(frame)")
      let ear = open ? IslandLayout.openEarRadius : min(IslandLayout.closedEarRadius, model.stripHeight * 0.26)
      let padX = ear + (open ? 14 : 6)
      let padBottom: CGFloat = open ? 22 : 10
      let renderWidth = frame.width + padX * 2
      let renderHeight = frame.height + padBottom
      let content = IslandView(
        model: model,
        font: font,
        snapshotMode: true,
        onStripTap: {},
        onOpen: { _ in }
      )
      .frame(width: renderWidth, height: renderHeight, alignment: .top)
      let renderer = ImageRenderer(content: content)
      renderer.scale = 2
      if let image = renderer.cgImage {
        let rep = NSBitmapImageRep(cgImage: image)
        try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: dir).appendingPathComponent(open ? "open.png" : "closed.png"))
      }
    }
    try? lines.joined(separator: "\n").write(toFile: dir + "/frames.txt", atomically: true, encoding: .utf8)
  }

  private func triggerPulse(_ pulse: GlancePulse) {
    guard pulse != .none, !model.reduceMotion else { return }
    switch pulse {
    case .none:
      break
    case .urgentArrived(let tone):
      runElasticPulse(stretch: 13, color: islandToneColor(tone), glow: 1.0, holdDuration: 0.24, glowDecay: 1.1)
    case .workStarted:
      runElasticPulse(stretch: 7, color: islandLeaf, glow: 0.68, holdDuration: 0.20, glowDecay: 0.8)
    case .activityChanged:
      withAnimation(.spring(duration: 0.22, bounce: 0.42)) {
        model.activityBump = true
      }
      DispatchQueue.main.asyncAfter(deadline: .now() + 0.16) { [weak self] in
        MainActor.assumeIsolated {
          withAnimation(.spring(duration: 0.30, bounce: 0.16)) {
            self?.model.activityBump = false
          }
        }
      }
    case .allClear:
      runElasticPulse(stretch: 4, color: islandLeaf, glow: 0.82, holdDuration: 0.18, glowDecay: 0.95)
    }
  }

  private func runElasticPulse(stretch: CGFloat, color: Color, glow: Double, holdDuration: TimeInterval, glowDecay: TimeInterval) {
    pulseResetWork?.cancel()
    glowResetWork?.cancel()
    model.pulseGlowColor = color
    withAnimation(.spring(duration: 0.28, bounce: 0.44)) {
      model.pulseStretch = stretch
      model.pulseGlowStrength = glow
    }
    let resetStretch = DispatchWorkItem { [weak self] in
      MainActor.assumeIsolated {
        guard let self else { return }
        withAnimation(.spring(duration: 0.40, bounce: 0.24)) {
          self.model.pulseStretch = 0
        }
      }
    }
    pulseResetWork = resetStretch
    DispatchQueue.main.asyncAfter(deadline: .now() + holdDuration, execute: resetStretch)

    let resetGlow = DispatchWorkItem { [weak self] in
      MainActor.assumeIsolated {
        guard let self else { return }
        withAnimation(.easeOut(duration: 0.5)) {
          self.model.pulseGlowStrength = 0
        }
      }
    }
    glowResetWork = resetGlow
    DispatchQueue.main.asyncAfter(deadline: .now() + glowDecay, execute: resetGlow)
  }

  private func currentPillFrame(on shape: ScreenShape) -> CGRect {
    IslandLayout.frame(
      on: shape,
      open: model.open,
      rows: model.glance.openLines,
      compactStyle: model.glance.compactStyle,
      hasOverflow: IslandLayout.overflowCount(for: model.glance) > 0
    )
  }

  private func syncPointerHover() {
    guard panel.isVisible, model.appeared, let screen = islandScreen() else {
      panel.ignoresMouseEvents = true
      if pointerInside {
        pointerInside = false
        hover(false)
      }
      return
    }
    let shape = shapeOf(screen)
    let pillFrame = currentPillFrame(on: shape)
    let hit = IslandLayout.hitFrame(for: pillFrame, on: shape, open: model.open)
    let inside = hit.contains(NSEvent.mouseLocation)
    let dragging = NSEvent.pressedMouseButtons != 0

    // Never hijack window drags across the menu bar while the island is closed.
    if !model.open && dragging {
      panel.ignoresMouseEvents = true
      if pointerInside || model.stripHovered {
        pointerInside = false
        hoverIntentWork?.cancel()
        if model.stripHovered {
          withAnimation(.easeOut(duration: 0.12)) { model.stripHovered = false }
        }
      }
      return
    }

    panel.ignoresMouseEvents = !inside
    if !inside {
      suppressedUntilPointerExit = false
    }
    let canAutoOpen = !suppressedUntilPointerExit && !model.open && model.glance.openLines > 0 && hoverIntentWork == nil
    if inside != pointerInside || (inside && canAutoOpen) {
      pointerInside = inside
      hover(inside)
    }
  }

  private func hover(_ inside: Bool) {
    closingWork?.cancel()
    closingWork = nil
    if inside {
      if !model.stripHovered {
        withAnimation(model.reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.26, bounce: 0.22)) {
          model.stripHovered = true
        }
      }
      guard !suppressedUntilPointerExit, !model.open, model.glance.openLines > 0 else { return }
      hoverIntentWork?.cancel()
      let intent = DispatchWorkItem { [weak self] in
        MainActor.assumeIsolated {
          guard let self, self.pointerInside, !self.suppressedUntilPointerExit, !self.model.open, NSEvent.pressedMouseButtons == 0 else { return }
          self.hoverIntentWork = nil
          self.setOpen(true, haptic: true)
        }
      }
      hoverIntentWork = intent
      DispatchQueue.main.asyncAfter(deadline: .now() + IslandLayout.hoverIntentDelay, execute: intent)
    } else {
      hoverIntentWork?.cancel()
      hoverIntentWork = nil
      if model.stripHovered {
        withAnimation(.easeOut(duration: 0.15)) {
          model.stripHovered = false
        }
      }
      guard model.open else { return }
      // A forgiving grace window so moving diagonally toward a row never flickers the island shut.
      let item = DispatchWorkItem { [weak self] in
        MainActor.assumeIsolated {
          guard let self, !self.pointerInside else { return }
          self.closingWork = nil
          self.setOpen(false, haptic: false)
        }
      }
      closingWork = item
      DispatchQueue.main.asyncAfter(deadline: .now() + IslandLayout.closeGraceDelay, execute: item)
    }
  }

  private func toggleFromStripTap() {
    guard model.glance.openLines > 0 else { return }
    hoverIntentWork?.cancel()
    hoverIntentWork = nil
    closingWork?.cancel()
    closingWork = nil
    let nextOpen = !model.open
    suppressedUntilPointerExit = !nextOpen
    setOpen(nextOpen, haptic: true)
  }

  private func setOpen(_ open: Bool, haptic: Bool) {
    guard model.open != open else { return }
    if haptic {
      NSHapticFeedbackManager.defaultPerformer.perform(.alignment, performanceTime: .now)
    }
    let animation: Animation = if model.reduceMotion {
      .easeOut(duration: 0.15)
    } else if open {
      .spring(duration: 0.42, bounce: 0.24)
    } else {
      .spring(duration: 0.28, bounce: 0.08)
    }
    withAnimation(animation) {
      model.open = open
      syncPillMetrics()
    }
    syncPointerHover()
  }

  private func openIssue(_ issue: String) {
    islandLog.info("opening issue from island")
    NSHapticFeedbackManager.defaultPerformer.perform(.generic, performanceTime: .now)
    print(openLine(issue: issue))
    fflush(stdout)
    pointerInside = false
    suppressedUntilPointerExit = true
    panel.ignoresMouseEvents = true
    setOpen(false, haptic: false)
  }

  private func syncPillMetrics() {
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
    let pill = currentPillFrame(on: shape)
    if model.pillWidth != pill.width {
      model.pillWidth = pill.width
    }
    if model.pillHeight != pill.height {
      model.pillHeight = pill.height
    }
  }

  private func syncLayout(animated: Bool) {
    guard let screen = islandScreen() else { return }
    let shape = shapeOf(screen)
    let canvas = IslandLayout.canvasFrame(on: shape)
    if panel.frame != canvas {
      panel.setFrame(canvas, display: true)
    }
    if animated {
      let anim: Animation = model.reduceMotion ? .easeOut(duration: 0.15) : .spring(duration: 0.34, bounce: 0.16)
      withAnimation(anim) {
        syncPillMetrics()
      }
    } else {
      syncPillMetrics()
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

struct IslandView: View {
  let model: IslandModel
  let font: String?
  let snapshotMode: Bool
  let onStripTap: () -> Void
  let onOpen: (String) -> Void

  private func text(_ size: CGFloat, weight: Font.Weight = .regular) -> Font {
    font.map { Font.custom($0, size: size).weight(weight) } ?? .system(size: size, weight: weight)
  }

  private var isExpanded: Bool {
    model.open && model.glance.openLines > 0
  }

  private var earRadius: CGFloat {
    isExpanded ? IslandLayout.openEarRadius : min(IslandLayout.closedEarRadius, model.stripHeight * 0.26)
  }

  private var bottomRadius: CGFloat {
    isExpanded ? 20 : min(13, model.stripHeight * 0.44)
  }

  private var alertToneColor: Color? {
    guard model.glance.waiting > 0 else { return nil }
    let urgent = model.glance.rows.first(where: { $0.tone == .stuck }) ?? model.glance.rows.first(where: { $0.needsHuman || $0.tone != .working })
    return urgent.map { islandToneColor($0.tone) } ?? islandWheat
  }

  private var rimAccentColor: Color {
    if model.pulseGlowStrength > 0.05, let pulseColor = model.pulseGlowColor {
      return pulseColor
    }
    return alertToneColor ?? islandCream
  }

  private var auraIntensity: Double {
    let base: Double = if alertToneColor != nil {
      isExpanded ? 0.14 : 0.10
    } else if isExpanded {
      0.04
    } else {
      0.0
    }
    return max(base, model.pulseGlowStrength * 0.24)
  }

  var body: some View {
    let bodyWidth = model.pillWidth + (isExpanded ? 0 : model.pulseStretch)
    let shapeWidth = bodyWidth + 2 * earRadius
    let shape = NotchIslandShape(bottomRadius: bottomRadius, earRadius: earRadius)
    let isVisible = snapshotMode || model.appeared
    let auraColor = (model.pulseGlowStrength > 0.02 ? model.pulseGlowColor : alertToneColor) ?? islandCream

    ZStack(alignment: .top) {
      Color.clear

      ZStack(alignment: .top) {
        // Pitch-black hardware-matched obsidian shell + living macOS 26 MeshGradient aura + specular rim
        shape
          .fill(Color.black)
          .overlay(
            ObsidianAuraView(
              accent: auraColor,
              intensity: auraIntensity,
              isExpanded: isExpanded,
              animate: !snapshotMode && !model.reduceMotion && (isExpanded || alertToneColor != nil || model.pulseGlowStrength > 0.02)
            )
            .clipShape(shape)
          )
          .overlay(rimHighlight(for: shape))

        // Foreground content safely inset inside the concave ears
        VStack(spacing: 0) {
          strip
            .frame(height: model.stripHeight)
            .contentShape(Rectangle())
            .onTapGesture {
              onStripTap()
            }

          if isExpanded {
            Rectangle()
              .fill(
                LinearGradient(
                  colors: [.clear, rimAccentColor.opacity(0.18), .clear],
                  startPoint: .leading,
                  endPoint: .trailing
                )
              )
              .frame(height: 0.5)
              .padding(.horizontal, 16)
              .transition(.opacity)
          }

          if isExpanded && model.glance.rows.isEmpty {
            ZenIdleView(
              message: model.glance.strip.idle,
              font: text(11.5, weight: .medium),
              reduceMotion: model.reduceMotion || snapshotMode
            )
            .padding(.vertical, IslandLayout.openPadding)
            .transition(.blurReplace)
          } else if isExpanded && !model.glance.rows.isEmpty {
            let nowMs = Int64(Date().timeIntervalSince1970 * 1000.0)
            let cadence: TimeInterval = (!snapshotMode && GlanceDiff.needsFastTimer(for: model.glance, nowMs: nowMs)) ? 1 : 15
            TimelineView(.periodic(from: .now, by: cadence)) { context in
              VStack(spacing: 0) {
                ForEach(Array(model.glance.rows.prefix(IslandLayout.maxRows).enumerated()), id: \.element.id) { idx, row in
                  IslandRowView(
                    row: row,
                    index: idx,
                    now: context.date,
                    reduceMotion: model.reduceMotion,
                    snapshotMode: snapshotMode,
                    titleFont: text(11.5, weight: .medium),
                    detailFont: text(10.5),
                    badgeFont: text(9.5, weight: .semibold),
                    onOpen: onOpen
                  )
                }
                let overflow = IslandLayout.overflowCount(for: model.glance)
                if overflow > 0 {
                  HStack(spacing: 6) {
                    Capsule().fill(islandDim.opacity(0.28)).frame(width: 16, height: 1)
                    Text("+\(overflow) more")
                      .font(text(10, weight: .medium).monospacedDigit())
                      .foregroundStyle(islandDim.opacity(0.85))
                      .contentTransition(.numericText())
                    Capsule().fill(islandDim.opacity(0.28)).frame(width: 16, height: 1)
                  }
                  .frame(maxWidth: .infinity, alignment: .center)
                  .frame(height: IslandLayout.overflowFooterHeight)
                }
              }
            }
            .padding(.vertical, IslandLayout.openPadding)
            .transition(.opacity)
          }
        }
        .frame(width: bodyWidth, height: model.pillHeight, alignment: .top)
        .padding(.horizontal, earRadius)
        .clipShape(shape)
      }
      .frame(width: shapeWidth, height: model.pillHeight, alignment: .top)
      .shadow(
        color: Color.black.opacity(isExpanded ? 0.54 : 0.28),
        radius: isExpanded ? 18 : 5,
        x: 0,
        y: isExpanded ? 10 : 2
      )
      .scaleEffect(x: isVisible ? 1.0 : 0.88, y: isVisible ? 1.0 : 0.72, anchor: .top)
      .opacity(isVisible ? 1.0 : 0.0)
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
  }

  private func rimHighlight(for shape: NotchIslandShape) -> some View {
    let baseOpacity: Double = isExpanded ? 0.22 : (model.stripHovered ? 0.24 : 0.12)
    let pulseBoost = model.pulseGlowStrength * 0.26
    return shape
      .stroke(
        LinearGradient(
          stops: [
            .init(color: .clear, location: 0.0),
            .init(color: .clear, location: 0.18),
            .init(color: rimAccentColor.opacity((baseOpacity + pulseBoost) * 0.65), location: 0.52),
            .init(color: rimAccentColor.opacity(baseOpacity + pulseBoost), location: 1.0),
          ],
          startPoint: .top,
          endPoint: .bottom
        ),
        lineWidth: 1.5
      )
      .clipShape(shape)
      .allowsHitTesting(false)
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

  /** Left wing: 1–2 Papertrails avatars + rolling +N pill; Right wing: live waveform + verb or alert ripple pill. */
  private var avatarsStrip: some View {
    HStack(spacing: 6) {
      leftAvatarCluster
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      rightActionWing
    }
    .padding(.horizontal, isExpanded ? 14 : 11)
  }

  @ViewBuilder
  private var leftAvatarCluster: some View {
    if model.glance.rows.isEmpty {
      HStack(spacing: 5) {
        Circle()
          .fill(islandLeaf.opacity(model.stripHovered ? 0.95 : 0.68))
          .frame(width: 6.5, height: 6.5)
          .shadow(color: islandLeaf.opacity(0.45), radius: 2, x: 0, y: 0)
        Text(model.glance.strip.working.isEmpty ? "0" : model.glance.strip.working)
          .font(text(11, weight: .medium).monospacedDigit())
          .foregroundStyle(islandDim)
          .contentTransition(.numericText())
          .lineLimit(1)
      }
    } else {
      let shown = IslandLayout.compactAvatars(from: model.glance.rows, limit: 2)
      let total = max(model.glance.rows.count, model.glance.working + model.glance.waiting)
      let extra = max(0, total - shown.count)
      let overlap: CGFloat = (model.stripHovered || isExpanded) ? -3 : -5
      HStack(spacing: 5) {
        HStack(spacing: overlap) {
          ForEach(Array(shown.enumerated()), id: \.element.id) { idx, row in
            AgentAvatarView(
              row: row,
              size: 18,
              showEngineBadge: false,
              cutoutCollar: true,
              reduceMotion: model.reduceMotion || snapshotMode,
              font: text(9, weight: .bold)
            )
            .zIndex(Double(shown.count - idx))
          }
        }
        .animation(model.reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.30, bounce: 0.24), value: overlap)

        if extra > 0 {
          Text("+\(extra)")
            .font(text(9.5, weight: .semibold).monospacedDigit())
            .foregroundStyle(islandCream)
            .contentTransition(.numericText())
            .padding(.horizontal, 5.5)
            .padding(.vertical, 1.5)
            .background(
              Capsule(style: .continuous)
                .fill(Color.white.opacity(0.14))
                .overlay(
                  Capsule(style: .continuous)
                    .strokeBorder(Color.white.opacity(0.12), lineWidth: 0.5)
                )
            )
        }
      }
    }
  }

  @ViewBuilder
  private var rightActionWing: some View {
    if model.glance.waiting > 0 {
      let alertRow = model.glance.rows.first(where: { $0.tone == .stuck }) ?? model.glance.rows.first(where: { $0.needsHuman || $0.tone != .working })
      let alertColor = alertRow.map { islandToneColor($0.tone) } ?? islandWheat
      HStack(spacing: 3) {
        AlertRippleDot(
          color: alertColor,
          size: 5.5,
          active: !snapshotMode,
          reduceMotion: model.reduceMotion
        )
        Text(model.glance.strip.waiting.isEmpty ? "\(model.glance.waiting)" : model.glance.strip.waiting)
          .font(text(11, weight: .semibold).monospacedDigit())
          .foregroundStyle(alertColor)
          .contentTransition(.numericText())
          .lineLimit(1)
          .truncationMode(.tail)
      }
      .padding(.leading, 4)
      .padding(.trailing, 7)
      .padding(.vertical, 2)
      .background(
        Capsule(style: .continuous)
          .fill(alertColor.opacity(0.17))
          .overlay(
            Capsule(style: .continuous)
              .strokeBorder(
                LinearGradient(
                  colors: [alertColor.opacity(0.42), alertColor.opacity(0.18)],
                  startPoint: .top,
                  endPoint: .bottom
                ),
                lineWidth: 0.65
              )
          )
      )
      .transition(.blurReplace)
    } else if let lead = model.glance.rows.first {
      let accent = islandRingColor(for: lead)
      let label = isExpanded
        ? (model.glance.strip.working.isEmpty ? lead.activityDetail : model.glance.strip.working)
        : (lead.activityDetail.isEmpty ? model.glance.strip.working : lead.activityDetail)
      HStack(spacing: 5) {
        LivingWaveformView(
          kind: lead.activityKind,
          color: accent,
          active: !snapshotMode && lead.tone == .working,
          reduceMotion: model.reduceMotion,
          barWidth: 1.9,
          maxHeight: 9.5
        )
        .scaleEffect(model.activityBump ? 1.20 : 1.0)

        Text(label)
          .font(text(11, weight: isExpanded ? .medium : .regular).monospacedDigit())
          .foregroundStyle(islandCream)
          .contentTransition(.numericText())
          .lineLimit(1)
          .truncationMode(.tail)
          .id(label)
          .transition(.blurReplace)
      }
      .clipped()
    } else if !isExpanded {
      Circle().fill(islandDim.opacity(0.45)).frame(width: 6, height: 6)
    }
  }

  private var countDotsStrip: some View {
    HStack(spacing: 6) {
      HStack(spacing: 5) {
        if model.glance.rows.isEmpty {
          Circle().fill(islandDim.opacity(0.5)).frame(width: 6, height: 6)
        } else {
          HStack(spacing: 3.5) {
            ForEach(Array(model.glance.rows.prefix(4).enumerated()), id: \.element.id) { idx, row in
              BreathingStatusDot(
                color: islandRingColor(for: row),
                active: row.tone == .working && !snapshotMode,
                delay: Double(idx) * 0.25,
                reduceMotion: model.reduceMotion
              )
            }
          }
        }
        Text(model.glance.strip.working)
          .font(text(11, weight: .medium).monospacedDigit())
          .foregroundStyle(islandCream)
          .contentTransition(.numericText())
          .lineLimit(1)
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      if model.glance.waiting > 0 {
        let alertColor = alertToneColor ?? islandWheat
        HStack(spacing: 3) {
          AlertRippleDot(color: alertColor, size: 5, active: !snapshotMode, reduceMotion: model.reduceMotion)
          Text(model.glance.strip.waiting)
            .font(text(11, weight: .semibold).monospacedDigit())
            .foregroundStyle(alertColor)
            .contentTransition(.numericText())
            .lineLimit(1)
        }
        .transition(.blurReplace)
      }
    }
    .padding(.horizontal, isExpanded ? 14 : 12)
  }

  private var minimalBarStrip: some View {
    let lead = model.glance.rows.first
    let leadColor = lead.map(islandRingColor(for:)) ?? islandDim.opacity(0.45)
    let isWorking = model.glance.working > 0
    return HStack(spacing: 6) {
      HStack(spacing: 5) {
        if isWorking {
          LivingWaveformView(
            kind: lead?.activityKind ?? .working,
            color: leadColor,
            active: !snapshotMode,
            reduceMotion: model.reduceMotion,
            barWidth: 2,
            maxHeight: 9
          )
        } else {
          Capsule(style: .continuous).fill(leadColor).frame(width: 14, height: 3.5)
        }
        Text("\(model.glance.working + model.glance.waiting)")
          .font(text(10.5, weight: .semibold).monospacedDigit())
          .foregroundStyle(islandCream)
          .contentTransition(.numericText())
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      if model.glance.waiting > 0 {
        AlertRippleDot(
          color: alertToneColor ?? islandWheat,
          size: 5.5,
          active: !snapshotMode,
          reduceMotion: model.reduceMotion
        )
      } else if !model.glance.rows.isEmpty {
        BreathingStatusDot(color: islandLeaf, active: !snapshotMode, delay: 0, reduceMotion: model.reduceMotion)
      }
    }
    .padding(.horizontal, isExpanded ? 14 : 12)
  }
}

private struct BreathingStatusDot: View {
  let color: Color
  let active: Bool
  let delay: Double
  let reduceMotion: Bool
  @State private var pulse = false

  var body: some View {
    Circle()
      .fill(color)
      .frame(width: 6, height: 6)
      .scaleEffect(active && !reduceMotion ? (pulse ? 1.15 : 0.85) : 1.0)
      .opacity(active && !reduceMotion ? (pulse ? 1.0 : 0.55) : 0.9)
      .shadow(color: color.opacity(active && pulse ? 0.55 : 0.15), radius: 2.5, x: 0, y: 0)
      .onAppear {
        guard active && !reduceMotion else { return }
        withAnimation(.easeInOut(duration: 1.3).repeatForever(autoreverses: true).delay(delay)) {
          pulse = true
        }
      }
  }
}
