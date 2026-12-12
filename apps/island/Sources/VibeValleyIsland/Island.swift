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
  private var machine = IslandStateMachine()
  private let model = IslandModel()
  private let panel = IslandPanel()
  private var hoverIntentWork: DispatchWorkItem?
  private var closingWork: DispatchWorkItem?
  private var hidePanelWork: DispatchWorkItem?
  private var pulseResetWork: DispatchWorkItem?
  private var glowResetWork: DispatchWorkItem?
  private var globalMouseMonitor: Any?
  private var localMouseMonitor: Any?

  private let font: String?
  private let screenPolicyOverride: String?

  init(fontPath: String?, screenPolicyOverride: String? = nil) {
    let font = fontPath.flatMap(registerFont)
    self.font = font
    self.screenPolicyOverride = screenPolicyOverride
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
    NotificationCenter.default.addObserver(forName: NSApplication.didChangeScreenParametersNotification, object: nil, queue: .main) { [weak self] _ in
      MainActor.assumeIsolated {
        self?.cachedHoverHitFrame = nil
        self?.syncLayout(animated: false)
      }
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

  private var activeScreenPolicy: ScreenPolicy {
    ScreenSelector.resolvePolicy(
      glancePolicy: machine.glance.screenPolicy,
      cliPolicy: screenPolicyOverride,
      envPolicy: ProcessInfo.processInfo.environment["VIBEVALLEY_ISLAND_SCREEN"]
    )
  }

  private func installMouseMonitorsIfNeeded() {
    guard panel.isVisible else { return }
    // Accessory panels over the menu bar / notch can miss NSTrackingArea while another app is frontmost
    // or while `ignoresMouseEvents` is true; mirror global + local mouse motion ONLY while visible.
    if globalMouseMonitor == nil {
      globalMouseMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.mouseMoved, .leftMouseDragged, .rightMouseDragged]) { [weak self] _ in
        DispatchQueue.main.async {
          MainActor.assumeIsolated { self?.syncPointerHover() }
        }
      }
    }
    if localMouseMonitor == nil {
      localMouseMonitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved, .mouseEntered, .mouseExited]) { [weak self] event in
        MainActor.assumeIsolated { self?.syncPointerHover() }
        return event
      }
    }
  }

  private func removeMouseMonitors() {
    if let globalMouseMonitor {
      NSEvent.removeMonitor(globalMouseMonitor)
      self.globalMouseMonitor = nil
    }
    if let localMouseMonitor {
      NSEvent.removeMonitor(localMouseMonitor)
      self.localMouseMonitor = nil
    }
  }

  func show(_ g: Glance) {
    let effects = machine.receiveGlance(g)
    apply(effects)
  }

  /**
   * For checking how it looks without screen recording: draws the island closed and open as it would be on the screen
   * it would use, into closed.png and open.png in dir, and writes where the panel would go to frames.txt.
   */
  func snapshot(into dir: String) {
    guard let screen = islandScreen(policy: activeScreenPolicy) else { return }
    let shape = shapeOf(screen)
    var lines: [String] = []
    model.appeared = true
    model.pulseStretch = 0
    model.pulseGlowStrength = 0
    model.stripHovered = false
    for open in [false, true] {
      model.open = open
      syncLayout(animated: false)
      let metrics = IslandLayout.pillMetrics(on: shape, glance: model.glance, open: open)
      lines.append("\(open ? "open" : "closed") \(metrics.pillFrame)")
      let renderSize = IslandLayout.snapshotRenderSize(for: metrics.pillFrame, open: open, stripHeight: metrics.stripHeight)
      let content = IslandView(
        model: model,
        font: font,
        snapshotMode: true,
        onStripTap: {},
        onOpen: { _ in }
      )
      .frame(width: renderSize.width, height: renderSize.height, alignment: .top)
      let renderer = ImageRenderer(content: content)
      renderer.scale = 2
      if let image = renderer.cgImage {
        let rep = NSBitmapImageRep(cgImage: image)
        try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: dir).appendingPathComponent(open ? "open.png" : "closed.png"))
      }
    }
    try? lines.joined(separator: "\n").write(toFile: dir + "/frames.txt", atomically: true, encoding: .utf8)
  }

  private func apply(_ effects: [IslandEffect]) {
    if panel.ignoresMouseEvents != machine.ignoresMouseEvents {
      panel.ignoresMouseEvents = machine.ignoresMouseEvents
    }
    if effects.isEmpty &&
      model.glance == machine.glance &&
      model.open == machine.open &&
      model.stripHovered == machine.stripHovered &&
      model.appeared == machine.appeared {
      return
    }

    let animatesGlance = effects.contains(.animateGlanceUpdate)
    let animatesOpen = effects.contains(.animateOpen(true)) || effects.contains(.animateOpen(false))
    let animatesHover = effects.contains(.animateStripHovered(true)) || effects.contains(.animateStripHovered(false))
    let animatesAppeared = effects.contains(.animateAppearance(appeared: true)) || effects.contains(.animateAppearance(appeared: false))

    if !animatesGlance && model.glance != machine.glance { model.glance = machine.glance }
    if !animatesOpen && model.open != machine.open { model.open = machine.open }
    if !animatesHover && model.stripHovered != machine.stripHovered { model.stripHovered = machine.stripHovered }
    if !animatesAppeared && model.appeared != machine.appeared { model.appeared = machine.appeared }

    for effect in effects {
      switch effect {
      case .orderFrontPanel:
        panel.orderFrontRegardless()
        installMouseMonitorsIfNeeded()
      case .orderOutPanel:
        panel.orderOut(nil)
        removeMouseMonitors()
      case .syncLayout(let animated):
        syncLayout(animated: animated)
      case .animateGlanceUpdate:
        withAnimation(model.reduceMotion ? .easeOut(duration: 0.15) : .spring(duration: 0.34, bounce: 0.16)) {
          model.glance = machine.glance
        }
      case .scheduleEntrance:
        DispatchQueue.main.async { [weak self] in
          MainActor.assumeIsolated {
            guard let self else { return }
            let next = self.machine.completeEntrance()
            self.apply(next)
          }
        }
      case .animateAppearance(let appeared):
        let anim: Animation = if model.reduceMotion {
          .easeOut(duration: appeared ? 0.16 : 0.14)
        } else if appeared {
          .spring(duration: 0.40, bounce: 0.22)
        } else {
          .spring(duration: 0.26, bounce: 0.08)
        }
        withAnimation(anim) {
          model.appeared = appeared
        }
      case .animateStripHovered(let hovered):
        let anim: Animation = if hovered {
          model.reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.26, bounce: 0.22)
        } else {
          .easeOut(duration: 0.15)
        }
        withAnimation(anim) {
          model.stripHovered = hovered
        }
      case .animateOpen(let open):
        let anim: Animation = if model.reduceMotion {
          .easeOut(duration: 0.15)
        } else if open {
          .spring(duration: 0.42, bounce: 0.24)
        } else {
          .spring(duration: 0.28, bounce: 0.08)
        }
        withAnimation(anim) {
          model.open = open
          syncPillMetrics()
        }
      case .triggerPulse(let pulse):
        triggerPulse(pulse)
      case .performHaptic(let haptic):
        let pattern: NSHapticFeedbackManager.FeedbackPattern = haptic == .alignment ? .alignment : .generic
        NSHapticFeedbackManager.defaultPerformer.perform(pattern, performanceTime: .now)
      case .scheduleTimer(let kind, let delay):
        scheduleTimer(kind, delay: delay)
      case .cancelTimer(let kind):
        cancelTimer(kind)
      case .emitOpenIssue(let issue):
        islandLog.info("opening issue from island")
        print(openLine(issue: issue))
        fflush(stdout)
      case .syncPointerHover:
        syncPointerHover()
      }
    }
  }

  private func scheduleTimer(_ kind: IslandTimerKind, delay: TimeInterval) {
    cancelTimer(kind)
    let work = DispatchWorkItem { [weak self] in
      MainActor.assumeIsolated {
        guard let self else { return }
        let effects: [IslandEffect]
        switch kind {
        case .hoverIntent:
          self.hoverIntentWork = nil
          effects = self.machine.hoverIntentFired(dragging: NSEvent.pressedMouseButtons != 0)
        case .closeGrace:
          self.closingWork = nil
          effects = self.machine.closeGraceFired()
        case .hidePanel:
          self.hidePanelWork = nil
          effects = self.machine.hidePanelFired()
        }
        self.apply(effects)
      }
    }
    switch kind {
    case .hoverIntent: hoverIntentWork = work
    case .closeGrace: closingWork = work
    case .hidePanel: hidePanelWork = work
    }
    DispatchQueue.main.asyncAfter(deadline: .now() + delay, execute: work)
  }

  private func cancelTimer(_ kind: IslandTimerKind) {
    switch kind {
    case .hoverIntent:
      hoverIntentWork?.cancel()
      hoverIntentWork = nil
    case .closeGrace:
      closingWork?.cancel()
      closingWork = nil
    case .hidePanel:
      hidePanelWork?.cancel()
      hidePanelWork = nil
    }
  }

  private func triggerPulse(_ pulse: GlancePulse) {
    guard let spec = IslandPulseSpec.resolve(for: pulse, reduceMotion: model.reduceMotion) else { return }
    switch spec {
    case .elastic(let stretch, let tone, let glow, let holdDuration, let glowDecay):
      runElasticPulse(stretch: stretch, color: islandToneColor(tone), glow: glow, holdDuration: holdDuration, glowDecay: glowDecay)
    case .activityBump(let duration):
      withAnimation(.spring(duration: 0.22, bounce: 0.42)) {
        model.activityBump = true
      }
      DispatchQueue.main.asyncAfter(deadline: .now() + duration) { [weak self] in
        MainActor.assumeIsolated {
          withAnimation(.spring(duration: 0.30, bounce: 0.16)) {
            self?.model.activityBump = false
          }
        }
      }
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

  private var cachedHoverHitFrame: CGRect?
  private var cachedHoverOpen: Bool = false
  private var cachedHoverGlance: Glance?
  private var cachedHoverPolicy: ScreenPolicy?

  private func syncPointerHover() {
    guard panel.isVisible else { return }
    let loc = NSEvent.mouseLocation
    if let hit = cachedHoverHitFrame,
      cachedHoverOpen == machine.open,
      cachedHoverGlance == machine.glance,
      cachedHoverPolicy == activeScreenPolicy {
      let inside = hit.contains(loc)
      if !inside && !machine.stripHovered && !machine.open {
        return
      }
      let dragging = NSEvent.pressedMouseButtons != 0
      apply(machine.pointerChanged(inside: inside, dragging: dragging, screenAvailable: true))
      return
    }
    guard let screen = islandScreen(policy: activeScreenPolicy) else {
      cachedHoverHitFrame = nil
      apply(machine.pointerChanged(inside: false, dragging: false, screenAvailable: false))
      return
    }
    let shape = shapeOf(screen)
    let metrics = IslandLayout.pillMetrics(on: shape, glance: machine.glance, open: machine.open)
    cachedHoverHitFrame = metrics.hitFrame
    cachedHoverOpen = machine.open
    cachedHoverGlance = machine.glance
    cachedHoverPolicy = activeScreenPolicy
    let inside = metrics.hitFrame.contains(loc)
    let dragging = NSEvent.pressedMouseButtons != 0
    apply(machine.pointerChanged(inside: inside, dragging: dragging, screenAvailable: true))
  }

  private func toggleFromStripTap() {
    apply(machine.toggleFromStripTap())
  }

  private func openIssue(_ issue: String) {
    apply(machine.selectRow(issue: issue))
  }

  private func syncPanelLevel(for shape: ScreenShape) {
    let targetLevel: NSWindow.Level = IslandLayout.usesNonIntrusiveWindowLevel(for: shape, open: model.open)
      ? .floating
      : NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.mainMenuWindow)) + 3)
    if panel.level != targetLevel {
      panel.level = targetLevel
    }
  }

  private func syncPillMetrics() {
    guard let screen = islandScreen(policy: activeScreenPolicy) else { return }
    let shape = shapeOf(screen)
    syncPanelLevel(for: shape)
    let metrics = IslandLayout.pillMetrics(on: shape, glance: model.glance, open: model.open)
    if model.notchWidth != metrics.notchWidth {
      model.notchWidth = metrics.notchWidth
    }
    if model.stripHeight != metrics.stripHeight {
      model.stripHeight = metrics.stripHeight
    }
    if model.pillWidth != metrics.pillFrame.width {
      model.pillWidth = metrics.pillFrame.width
    }
    if model.pillHeight != metrics.pillFrame.height {
      model.pillHeight = metrics.pillFrame.height
    }
  }

  private func syncLayout(animated: Bool) {
    guard let screen = islandScreen(policy: activeScreenPolicy) else { return }
    let shape = shapeOf(screen)
    syncPanelLevel(for: shape)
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

/** Picks the target display honoring `ScreenPolicy` (`.builtin`, `.active`, or `.primary`). */
@MainActor
private func islandScreen(policy: ScreenPolicy) -> NSScreen? {
  let screens = NSScreen.screens
  guard !screens.isEmpty else { return nil }
  let mainScreen = NSScreen.main
  let candidates: [ScreenCandidate] = screens.enumerated().map { idx, screen in
    let displayID = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? CGDirectDisplayID
    let isBuiltin = displayID.map { CGDisplayIsBuiltin($0) != 0 } ?? false
    let isMain = (screen == mainScreen)
    let isPrimary = (idx == 0)
    let hasNotch = screen.safeAreaInsets.top > 0
    return ScreenCandidate(
      id: displayID.map(String.init) ?? "screen-\(idx)",
      isBuiltin: isBuiltin,
      isMain: isMain,
      isPrimary: isPrimary,
      hasNotch: hasNotch
    )
  }
  guard let chosen = ScreenSelector.selectIndex(from: candidates, policy: policy), screens.indices.contains(chosen) else {
    return screens.first
  }
  return screens[chosen]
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

  private var presentation: IslandPresentation {
    IslandPresentation(
      glance: model.glance,
      open: model.open,
      stripHovered: model.stripHovered,
      stripHeight: model.stripHeight,
      pillWidth: model.pillWidth,
      pulseStretch: model.pulseStretch,
      pulseGlowStrength: model.pulseGlowStrength,
      reduceMotion: model.reduceMotion,
      snapshotMode: snapshotMode
    )
  }

  private func alertColor(for p: IslandPresentation) -> Color? {
    p.alertTone.map(islandToneColor)
  }

  private func rimAccentColor(for p: IslandPresentation) -> Color {
    if model.pulseGlowStrength > 0.05, let pulseColor = model.pulseGlowColor {
      return pulseColor
    }
    return alertColor(for: p) ?? islandCream
  }

  var body: some View {
    let p = presentation
    let shape = NotchIslandShape(bottomRadius: p.bottomRadius, earRadius: p.earRadius)
    let isVisible = snapshotMode || model.appeared
    let auraColor = (model.pulseGlowStrength > 0.02 ? model.pulseGlowColor : alertColor(for: p)) ?? islandCream

    ZStack(alignment: .top) {
      Color.clear

      ZStack(alignment: .top) {
        // Pitch-black hardware-matched obsidian shell + living macOS 26 MeshGradient aura + specular rim
        shape
          .fill(Color.black)
          .overlay(
            ObsidianAuraView(
              accent: auraColor,
              intensity: p.auraIntensity,
              isExpanded: p.isExpanded,
              animate: p.shouldAnimateAura
            )
            .clipShape(shape)
          )
          .overlay(rimHighlight(for: shape, presentation: p))

        // Foreground content safely inset inside the concave ears
        VStack(spacing: 0) {
          if let first = model.glance.rows.first, let control = DesktopControl(row: first, in: model.glance) {
            DesktopControlView(control: control, compact: true, expanded: p.isExpanded, height: model.stripHeight, details: onStripTap, onOpen: onOpen)
          } else {
            Button(action: onStripTap) {
              strip(for: p)
                .frame(height: model.stripHeight)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityLabel(p.stripAccessibilityLabel)
            .accessibilityValue(p.stripAccessibilityValue)
            .accessibilityHint(p.stripAccessibilityHint)
          }

          if p.isExpanded {
            Rectangle()
              .fill(
                LinearGradient(
                  colors: [.clear, rimAccentColor(for: p).opacity(0.18), .clear],
                  startPoint: .leading,
                  endPoint: .trailing
                )
              )
              .frame(height: 0.5)
              .padding(.horizontal, 16)
              .transition(.opacity)
          }

          switch p.expandedContent {
          case .collapsed:
            EmptyView()
          case .idle(let message):
            ZenIdleView(
              message: message,
              font: text(11.5, weight: .medium),
              reduceMotion: model.reduceMotion || snapshotMode
            )
            .padding(.vertical, IslandLayout.openPadding)
            .transition(.blurReplace)
          case .rows(let visible, let overflow):
            let nowMs = Int64(Date().timeIntervalSince1970 * 1000.0)
            let cadence = IslandPresentation.refreshCadence(for: model.glance, nowMs: nowMs, snapshotMode: snapshotMode)
            TimelineView(.periodic(from: .now, by: cadence)) { context in
              VStack(spacing: 0) {
                ForEach(Array(visible.enumerated()), id: \.element.id) { idx, row in
                  if let control = DesktopControl(row: row, in: model.glance) {
                    DesktopControlView(
                      control: control, compact: false, expanded: true, height: IslandLayout.rowHeight,
                      details: { onOpen(DesktopControl.details) }, onOpen: onOpen
                    )
                  } else {
                    IslandRowView(
                      row: row,
                      index: idx,
                      now: context.date,
                      reduceMotion: model.reduceMotion,
                      snapshotMode: snapshotMode,
                      titleFont: text(11.5, weight: .medium),
                      detailFont: text(10.5),
                      badgeFont: text(9.5, weight: .semibold),
                      ctaLabel: IslandPresentation.ctaLabel(for: row, in: model.glance),
                      accessibilityLabelText: IslandPresentation.rowAccessibilityLabel(for: row, in: model.glance),
                      accessibilityValueText: IslandPresentation.rowAccessibilityValue(for: row),
                      accessibilityHintText: IslandPresentation.rowAccessibilityHint(for: model.glance),
                      onOpen: onOpen
                    )
                  }
                }
                if overflow > 0 {
                  let overflowText = p.overflowLabel ?? IslandPresentation.overflowLabel(count: overflow, in: model.glance)
                  Button(action: { onOpen("inbox") }) {
                    HStack(spacing: 6) {
                      Capsule().fill(islandDim.opacity(0.28)).frame(width: 16, height: 1)
                      Text(overflowText)
                        .font(text(10, weight: .medium).monospacedDigit())
                        .foregroundStyle(islandDim.opacity(0.85))
                        .contentTransition(.numericText())
                      Capsule().fill(islandDim.opacity(0.28)).frame(width: 16, height: 1)
                    }
                    .frame(maxWidth: .infinity, alignment: .center)
                    .frame(height: IslandLayout.overflowFooterHeight)
                    .contentShape(Rectangle())
                  }
                  .buttonStyle(IslandPressButtonStyle(reduceMotion: model.reduceMotion))
                  .accessibilityLabel(overflowText)
                  .accessibilityHint(p.overflowAccessibilityHint)
                }
              }
            }
            .padding(.vertical, IslandLayout.openPadding)
            .transition(.opacity)
          }
        }
        .frame(width: p.bodyWidth, height: model.pillHeight, alignment: .top)
        .padding(.horizontal, p.earRadius)
        .clipShape(shape)
      }
      .frame(width: p.shapeWidth, height: model.pillHeight, alignment: .top)
      .shadow(
        color: Color.black.opacity(p.isExpanded ? 0.54 : 0.28),
        radius: p.isExpanded ? 18 : 5,
        x: 0,
        y: p.isExpanded ? 10 : 2
      )
      .scaleEffect(x: isVisible ? 1.0 : 0.88, y: isVisible ? 1.0 : 0.72, anchor: .top)
      .opacity(isVisible ? 1.0 : 0.0)
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
  }

  private func rimHighlight(for shape: NotchIslandShape, presentation p: IslandPresentation) -> some View {
    let accent = rimAccentColor(for: p)
    return shape
      .stroke(
        LinearGradient(
          stops: [
            .init(color: .clear, location: 0.0),
            .init(color: .clear, location: 0.18),
            .init(color: accent.opacity((p.rimBaseOpacity + p.rimPulseBoost) * 0.65), location: 0.52),
            .init(color: accent.opacity(p.rimBaseOpacity + p.rimPulseBoost), location: 1.0),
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
  private func strip(for p: IslandPresentation) -> some View {
    switch model.glance.compactStyle {
    case .avatarsAndAction:
      avatarsStrip(for: p)
    case .countDots:
      countDotsStrip(for: p)
    case .minimalBar:
      minimalBarStrip(for: p)
    }
  }

  /** Left wing: 1–2 Papertrails avatars + rolling +N pill; Right wing: live waveform + verb or alert ripple pill. */
  private func avatarsStrip(for p: IslandPresentation) -> some View {
    HStack(spacing: 6) {
      leftAvatarCluster(for: p.avatarCluster)
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      rightActionWing(for: p.rightWing, isExpanded: p.isExpanded)
    }
    .padding(.horizontal, p.isExpanded ? 14 : 11)
  }

  @ViewBuilder
  private func leftAvatarCluster(for cluster: IslandPresentation.AvatarCluster) -> some View {
    switch cluster {
    case .idle(let label):
      HStack(spacing: 5) {
        Circle()
          .fill(islandLeaf.opacity(model.stripHovered ? 0.95 : 0.68))
          .frame(width: 6.5, height: 6.5)
          .shadow(color: islandLeaf.opacity(0.45), radius: 2, x: 0, y: 0)
        Text(label)
          .font(text(11, weight: .medium).monospacedDigit())
          .foregroundStyle(islandDim)
          .contentTransition(.numericText())
          .lineLimit(1)
      }
    case .avatars(let shown, let extra, let overlap):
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
  private func rightActionWing(for wing: IslandPresentation.RightWing, isExpanded: Bool) -> some View {
    switch wing {
    case .alert(let tone, let label):
      let alertColor = islandToneColor(tone)
      HStack(spacing: 3) {
        AlertRippleDot(
          color: alertColor,
          size: 5.5,
          active: !snapshotMode,
          reduceMotion: model.reduceMotion
        )
        Text(label)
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
    case .activity(let lead, let label):
      let accent = islandRingColor(for: lead)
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
    case .idleDot:
      Circle().fill(islandDim.opacity(0.45)).frame(width: 6, height: 6)
    case .empty:
      EmptyView()
    }
  }

  private func countDotsStrip(for p: IslandPresentation) -> some View {
    let dots = p.countDots
    return HStack(spacing: 6) {
      HStack(spacing: 5) {
        if dots.rows.isEmpty {
          Circle().fill(islandDim.opacity(0.5)).frame(width: 6, height: 6)
        } else {
          HStack(spacing: 3.5) {
            ForEach(Array(dots.rows.enumerated()), id: \.element.id) { idx, row in
              BreathingStatusDot(
                color: islandRingColor(for: row),
                active: row.tone == .working && !snapshotMode,
                delay: Double(idx) * 0.25,
                reduceMotion: model.reduceMotion
              )
            }
          }
        }
        Text(dots.workingLabel)
          .font(text(11, weight: .medium).monospacedDigit())
          .foregroundStyle(islandCream)
          .contentTransition(.numericText())
          .lineLimit(1)
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      if let waitingLabel = dots.waitingLabel {
        let color = dots.alertTone.map(islandToneColor) ?? islandWheat
        HStack(spacing: 3) {
          AlertRippleDot(color: color, size: 5, active: !snapshotMode, reduceMotion: model.reduceMotion)
          Text(waitingLabel)
            .font(text(11, weight: .semibold).monospacedDigit())
            .foregroundStyle(color)
            .contentTransition(.numericText())
            .lineLimit(1)
        }
        .transition(.blurReplace)
      }
    }
    .padding(.horizontal, p.isExpanded ? 14 : 12)
  }

  private func minimalBarStrip(for p: IslandPresentation) -> some View {
    let bar = p.minimalBar
    let leadColor = bar.lead.map(islandRingColor(for:)) ?? islandDim.opacity(0.45)
    return HStack(spacing: 6) {
      HStack(spacing: 5) {
        if bar.isWorking {
          LivingWaveformView(
            kind: bar.lead?.activityKind ?? .working,
            color: leadColor,
            active: !snapshotMode,
            reduceMotion: model.reduceMotion,
            barWidth: 2,
            maxHeight: 9
          )
        } else {
          Capsule(style: .continuous).fill(leadColor).frame(width: 14, height: 3.5)
        }
        Text("\(bar.totalCount)")
          .font(text(10.5, weight: .semibold).monospacedDigit())
          .foregroundStyle(islandCream)
          .contentTransition(.numericText())
      }
      Spacer(minLength: model.notchWidth > 0 ? model.notchWidth : 8)
      switch bar.trailing {
      case .alert(let tone):
        AlertRippleDot(
          color: islandToneColor(tone),
          size: 5.5,
          active: !snapshotMode,
          reduceMotion: model.reduceMotion
        )
      case .workingDot:
        BreathingStatusDot(color: islandLeaf, active: !snapshotMode, delay: 0, reduceMotion: model.reduceMotion)
      case .none:
        EmptyView()
      }
    }
    .padding(.horizontal, p.isExpanded ? 14 : 12)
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
