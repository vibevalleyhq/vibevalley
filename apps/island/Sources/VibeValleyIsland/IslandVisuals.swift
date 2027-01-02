// Organic notch geometry, macOS 26 living MeshGradient aura, activity waveform,
// Papertrails avatars with breathing halos, and tactile row cards.

import AppKit
import IslandCore
import SwiftUI

// Palette aligned with design/tokens.json (cream-100 #eedcb2, muted dim #a89a7a, leaf-500 #74a046, wheat #e5a93c, berry-500 #c84a3a, water-500 #4f8fbd).
let islandCream = Color(red: 0xEE / 255, green: 0xDC / 255, blue: 0xB2 / 255)
let islandDim = Color(red: 0xA8 / 255, green: 0x9A / 255, blue: 0x7A / 255)
let islandAvatarPaper = Color(red: 0xFF / 255, green: 0xFA / 255, blue: 0xF0 / 255)
let islandBarkDark = Color(red: 0x2F / 255, green: 0x1F / 255, blue: 0x13 / 255)
let islandLeaf = Color(red: 0x74 / 255, green: 0xA0 / 255, blue: 0x46 / 255)
let islandWheat = Color(red: 0xE5 / 255, green: 0xA9 / 255, blue: 0x3C / 255)
let islandBerry = Color(red: 0xC8 / 255, green: 0x4A / 255, blue: 0x3A / 255)
let islandWater = Color(red: 0x4F / 255, green: 0x8F / 255, blue: 0xBD / 255)

func islandToneColor(_ tone: Tone) -> Color {
  switch tone {
  case .working: islandLeaf
  case .waiting: islandWheat
  case .stuck: islandBerry
  }
}

func islandRingColor(for row: IslandRow) -> Color {
  guard let custom = row.ringTone?.trimmingCharacters(in: .whitespacesAndNewlines), !custom.isEmpty else {
    return islandToneColor(row.tone)
  }
  switch custom.lowercased() {
  case "leaf": return islandLeaf
  case "wheat": return islandWheat
  case "berry": return islandBerry
  case "water": return islandWater
  default:
    if let parsed = parseHexColor(custom) {
      return parsed
    }
    return islandToneColor(row.tone)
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

func islandActivitySymbol(_ kind: ActivityKind) -> String {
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

/**
 * Organic Apple Dynamic Island silhouette: concave top "liquid ears" that flow out of the top
 * screen bezel/notch seamlessly, paired with continuous-curvature bottom corners.
 * Both `bottomRadius` and `earRadius` interpolate at 120Hz during spring morphs.
 */
struct NotchIslandShape: Shape {
  var bottomRadius: CGFloat
  var earRadius: CGFloat

  var animatableData: AnimatablePair<CGFloat, CGFloat> {
    get { AnimatablePair(bottomRadius, earRadius) }
    set {
      bottomRadius = newValue.first
      earRadius = newValue.second
    }
  }

  func path(in r: CGRect) -> Path {
    let e = max(0, min(earRadius, r.height * 0.36, r.width * 0.12))
    let bodyWidth = max(0, r.width - 2 * e)
    let b = max(0, min(bottomRadius, bodyWidth * 0.5, max(0, r.height - e)))
    let kEar: CGFloat = 0.55228
    let kBottom: CGFloat = 0.60

    var p = Path()
    p.move(to: CGPoint(x: r.minX, y: r.minY))
    p.addLine(to: CGPoint(x: r.maxX, y: r.minY))
    if e > 0 {
      p.addCurve(
        to: CGPoint(x: r.maxX - e, y: r.minY + e),
        control1: CGPoint(x: r.maxX - e * kEar, y: r.minY),
        control2: CGPoint(x: r.maxX - e, y: r.minY + e * (1 - kEar))
      )
    }
    p.addLine(to: CGPoint(x: r.maxX - e, y: r.maxY - b))
    if b > 0 {
      p.addCurve(
        to: CGPoint(x: r.maxX - e - b, y: r.maxY),
        control1: CGPoint(x: r.maxX - e, y: r.maxY - b * (1 - kBottom)),
        control2: CGPoint(x: r.maxX - e - b * (1 - kBottom), y: r.maxY)
      )
    }
    p.addLine(to: CGPoint(x: r.minX + e + b, y: r.maxY))
    if b > 0 {
      p.addCurve(
        to: CGPoint(x: r.minX + e, y: r.maxY - b),
        control1: CGPoint(x: r.minX + e + b * (1 - kBottom), y: r.maxY),
        control2: CGPoint(x: r.minX + e, y: r.maxY - b * (1 - kBottom))
      )
    }
    p.addLine(to: CGPoint(x: r.minX + e, y: r.minY + e))
    if e > 0 {
      p.addCurve(
        to: CGPoint(x: r.minX, y: r.minY),
        control1: CGPoint(x: r.minX + e, y: r.minY + e * (1 - kEar)),
        control2: CGPoint(x: r.minX + e * kEar, y: r.minY)
      )
    }
    p.closeSubpath()
    return p
  }
}

private extension View {
  @ViewBuilder
  func magicSymbolReplace() -> some View {
    if #available(macOS 15.0, *) {
      self.contentTransition(.symbolEffect(.replace.magic(fallback: .replace)))
    } else {
      self.contentTransition(.symbolEffect(.replace))
    }
  }

  @ViewBuilder
  func breatheSymbolEffect(isActive: Bool) -> some View {
    if #available(macOS 15.0, *) {
      self.symbolEffect(.breathe.plain.byLayer, options: .repeating.speed(0.55), isActive: isActive)
    } else {
      self.symbolEffect(.pulse.byLayer, options: .repeating.speed(0.55), isActive: isActive)
    }
  }
}

/**
 * Subtle living 3x3 MeshGradient inside the obsidian island shell (macOS 15+/26).
 * Keeps the entire top row pure pitch-black so the hardware notch seam stays invisible,
 * while gently drifting warm semantic light along the lower curve when expanded or alerted.
 */
struct ObsidianAuraView: View {
  let accent: Color
  let intensity: Double
  let isExpanded: Bool
  let animate: Bool

  var body: some View {
    TimelineView(.animation(minimumInterval: 1.0 / 24.0, paused: !animate || intensity <= 0.01)) { context in
      let t = animate ? context.date.timeIntervalSinceReferenceDate * 0.55 : 0.4
      let driftX = Float(0.5 + 0.16 * sin(t))
      let driftY = Float(isExpanded ? (0.58 + 0.08 * cos(t * 0.8)) : 0.52)
      let bottomGlow = accent.opacity(intensity)
      let sideGlow = accent.opacity(intensity * 0.55)
      let softCore = islandCream.opacity(isExpanded ? 0.032 : 0.0)

      if #available(macOS 15.0, *) {
        MeshGradient(
          width: 3,
          height: 3,
          points: [
            SIMD2(0.0, 0.0), SIMD2(0.5, 0.0), SIMD2(1.0, 0.0),
            SIMD2(0.0, 0.5), SIMD2(driftX, driftY), SIMD2(1.0, 0.5),
            SIMD2(0.0, 1.0), SIMD2(Float(0.5 - 0.12 * cos(t)), 1.0), SIMD2(1.0, 1.0),
          ],
          colors: [
            .black, .black, .black,
            .black, softCore, sideGlow,
            sideGlow, bottomGlow, bottomGlow,
          ],
          smoothsColors: true
        )
      } else {
        LinearGradient(
          colors: [.black, .black, sideGlow, bottomGlow],
          startPoint: .top,
          endPoint: .bottom
        )
      }
    }
    .allowsHitTesting(false)
  }
}

/**
 * Tiny 3-bar organic activity waveform whose cadence adapts to `ActivityKind`.
 * Pauses automatically when idle or when macOS Reduce Motion is enabled (zero idle CPU cost).
 */
struct LivingWaveformView: View {
  let kind: ActivityKind
  let color: Color
  let active: Bool
  let reduceMotion: Bool
  var barWidth: CGFloat = 2
  var maxHeight: CGFloat = 10

  private func frequencies() -> (Double, Double, Double, Double, Double, Double) {
    switch kind {
    case .editing: (5.6, 7.2, 4.7, 0.0, 1.3, 2.5)
    case .runningCmd: (4.4, 4.4, 4.4, 0.0, 1.15, 2.3)
    case .thinking: (2.0, 2.5, 1.7, 0.0, 0.8, 1.9)
    case .searching: (3.6, 3.6, 3.6, 0.0, 0.9, 1.8)
    default: (3.2, 4.2, 2.8, 0.2, 1.4, 2.7)
    }
  }

  private func barFraction(index: Int, time: TimeInterval) -> CGFloat {
    guard active && !reduceMotion else {
      let resting: [CGFloat] = [0.46, 0.88, 0.60]
      return resting[index % 3]
    }
    let (f0, f1, f2, p0, p1, p2) = frequencies()
    let freq = index == 0 ? f0 : (index == 1 ? f1 : f2)
    let phase = index == 0 ? p0 : (index == 1 ? p1 : p2)
    let wave = 0.5 + 0.5 * sin(time * freq + phase)
    let harmonic = 0.5 + 0.5 * cos(time * (freq * 0.63) + phase * 1.7)
    return CGFloat(0.28 + 0.72 * (wave * 0.72 + harmonic * 0.28))
  }

  var body: some View {
    TimelineView(.animation(minimumInterval: 1.0 / 30.0, paused: !active || reduceMotion)) { context in
      let t = context.date.timeIntervalSinceReferenceDate
      HStack(alignment: .center, spacing: 1.8) {
        ForEach(0..<3, id: \.self) { idx in
          Capsule(style: .continuous)
            .fill(color)
            .frame(width: barWidth, height: max(2.5, maxHeight * barFraction(index: idx, time: t)))
        }
      }
      .frame(height: maxHeight, alignment: .center)
    }
  }
}

/**
 * Alert status dot with a concentric breathing radar ripple.
 * Gently draws peripheral attention when an agent needs a decision or is blocked.
 */
struct AlertRippleDot: View {
  let color: Color
  let size: CGFloat
  let active: Bool
  let reduceMotion: Bool
  @State private var rippling = false

  var body: some View {
    ZStack {
      if active && !reduceMotion {
        Circle()
          .stroke(color.opacity(rippling ? 0.0 : 0.7), lineWidth: 1.2)
          .frame(width: size, height: size)
          .scaleEffect(rippling ? 2.45 : 1.0)
      }
      Circle()
        .fill(color)
        .frame(width: size, height: size)
        .shadow(color: color.opacity(0.55), radius: 2.5, x: 0, y: 0)
    }
    .frame(width: size + 6, height: size + 6)
    .onAppear {
      syncRipple(active && !reduceMotion)
    }
    .onChange(of: active) { _, next in
      syncRipple(next && !reduceMotion)
    }
    .onChange(of: reduceMotion) { _, next in
      syncRipple(active && !next)
    }
  }

  private func syncRipple(_ shouldRun: Bool) {
    if shouldRun {
      rippling = false
      withAnimation(.easeOut(duration: 1.65).repeatForever(autoreverses: false)) {
        rippling = true
      }
    } else {
      withAnimation(.easeOut(duration: 0.15)) {
        rippling = false
      }
    }
  }
}

/**
 * Papertrails circular avatar with semantic status ring, soft breathing halo while working,
 * optional crisp black cutout collar for overlapping clusters, and bottom-right engine badge.
 */
struct AgentAvatarView: View {
  let row: IslandRow
  let size: CGFloat
  let showEngineBadge: Bool
  let cutoutCollar: Bool
  let reduceMotion: Bool
  let font: Font
  @State private var breathing = false

  private var isAnimated: Bool {
    row.tone == .working && !reduceMotion
  }

  private func syncBreathing(_ active: Bool) {
    if active {
      guard !breathing else { return }
      withAnimation(.easeInOut(duration: 1.5).repeatForever(autoreverses: true)) {
        breathing = true
      }
    } else if breathing {
      withAnimation(.easeOut(duration: 0.18)) {
        breathing = false
      }
    }
  }

  var body: some View {
    let ring = islandRingColor(for: row)
    let active = isAnimated

    ZStack(alignment: .bottomTrailing) {
      ZStack {
        Circle()
          .fill(islandAvatarPaper)
        if let nsImage = AvatarImageCache.shared.image(at: row.avatarPath) {
          Image(nsImage: nsImage)
            .resizable()
            .scaledToFill()
            .frame(width: size - 3, height: size - 3)
            .clipShape(Circle())
        } else if let initial = GlanceDiff.agentMonogram(for: row) {
          Text(initial)
            .font(font)
            .foregroundStyle(islandBarkDark)
        } else {
          Image(systemName: islandActivitySymbol(row.activityKind))
            .font(.system(size: max(8, size * 0.44), weight: .semibold))
            .foregroundStyle(ring)
            .magicSymbolReplace()
        }
      }
      .frame(width: size, height: size)
      .overlay(
        Circle()
          .strokeBorder(ring, lineWidth: 1.6)
          .opacity(active ? (breathing ? 1.0 : 0.52) : 0.96)
      )
      .background {
        if cutoutCollar {
          Circle()
            .fill(Color.black)
            .frame(width: size + 2.8, height: size + 2.8)
        }
      }
      .shadow(
        color: ring.opacity(active ? (breathing ? 0.55 : 0.14) : (row.tone == .working ? 0.18 : 0.34)),
        radius: active ? (breathing ? 4.5 : 1.5) : 3,
        x: 0,
        y: 0
      )
      .onAppear {
        syncBreathing(active)
      }
      .onChange(of: active) { _, next in
        syncBreathing(next)
      }

      if showEngineBadge, row.showRuntimeBadge, let engineImage = AvatarImageCache.shared.image(at: row.runtimeIconPath) {
        ZStack {
          Circle()
            .fill(islandAvatarPaper)
          Image(nsImage: engineImage)
            .resizable()
            .scaledToFill()
            .frame(width: 11, height: 11)
            .clipShape(Circle())
        }
        .frame(width: 12.5, height: 12.5)
        .overlay(Circle().stroke(Color.black, lineWidth: 1.3))
        .offset(x: 2.5, y: 2.5)
      }
    }
    .frame(width: size, height: size)
  }
}

/** Springy tactile press feedback for interactive island rows and controls. */
struct IslandPressButtonStyle: ButtonStyle {
  let reduceMotion: Bool

  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .scaleEffect(configuration.isPressed && !reduceMotion ? 0.974 : 1.0)
      .animation(
        reduceMotion ? .easeOut(duration: 0.1) : .spring(duration: 0.22, bounce: 0.28),
        value: configuration.isPressed
      )
  }
}

/**
 * Expanded island row card with blur-to-sharp staggered entrance, warm specular hover card,
 * semantic accent rail, avatar micro-lift, live waveform / magic SF Symbols, and spring press.
 */
struct IslandRowView: View {
  let row: IslandRow
  let index: Int
  let now: Date
  let reduceMotion: Bool
  let snapshotMode: Bool
  let titleFont: Font
  let detailFont: Font
  let badgeFont: Font
  let ctaLabel: String
  let accessibilityLabelText: String
  let accessibilityValueText: String
  let accessibilityHintText: String
  let onOpen: (String) -> Void

  @State private var hovered = false
  @State private var revealed = false

  private var accent: Color {
    islandRingColor(for: row)
  }

  var body: some View {
    let isShown = snapshotMode || revealed
    let animateSymbols = !reduceMotion && !snapshotMode

    Button(action: { onOpen(row.issue) }) {
      HStack(spacing: 10) {
        // Semantic left rail that glides smoothly on hover (or softly marks urgent items).
        Capsule(style: .continuous)
          .fill(accent)
          .frame(width: 2.5, height: hovered ? 22 : (row.needsHuman ? 14 : 6))
          .opacity(hovered ? 0.95 : (row.needsHuman ? 0.65 : 0.0))
          .animation(reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.28, bounce: 0.22), value: hovered)

        AgentAvatarView(
          row: row,
          size: 29,
          showEngineBadge: true,
          cutoutCollar: false,
          reduceMotion: reduceMotion || snapshotMode,
          font: titleFont
        )
        .scaleEffect(hovered && !reduceMotion ? 1.06 : 1.0)
        .animation(reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.28, bounce: 0.30), value: hovered)

        VStack(alignment: .leading, spacing: 2.5) {
          HStack(spacing: 5) {
            if let name = row.agentName, !name.isEmpty {
              Text(name)
                .font(titleFont)
                .foregroundStyle(islandCream)
                .lineLimit(1)
            }
            if let code = row.agentCode, !code.isEmpty {
              Text(code)
                .font(badgeFont)
                .foregroundStyle(islandDim)
                .padding(.horizontal, 4.5)
                .padding(.vertical, 1)
                .background(
                  RoundedRectangle(cornerRadius: 4, style: .continuous)
                    .fill(Color.white.opacity(0.08))
                    .overlay(
                      RoundedRectangle(cornerRadius: 4, style: .continuous)
                        .strokeBorder(Color.white.opacity(0.08), lineWidth: 0.5)
                    )
                )
            }
            if row.number > 0 {
              Text("#\(row.number)")
                .font(detailFont.monospacedDigit())
                .foregroundStyle(islandDim.opacity(0.85))
            }
            Text(row.title)
              .font(titleFont)
              .foregroundStyle(islandCream.opacity(hovered ? 0.98 : 0.86))
              .lineLimit(1)
              .truncationMode(.tail)
          }

          HStack(spacing: 5) {
            if row.tone == .working {
              LivingWaveformView(
                kind: row.activityKind,
                color: accent.opacity(0.92),
                active: !snapshotMode,
                reduceMotion: reduceMotion,
                barWidth: 1.8,
                maxHeight: 8.5
              )
            } else {
              Image(systemName: islandActivitySymbol(row.activityKind))
                .font(.system(size: 9.5, weight: .semibold))
                .foregroundStyle(islandToneColor(row.tone))
                .magicSymbolReplace()
                .symbolEffect(.pulse.byLayer, options: .repeating.speed(0.75), isActive: animateSymbols)
            }

            Text(row.activityDetail)
              .font(detailFont)
              .foregroundStyle(row.tone == .working ? islandDim : islandToneColor(row.tone))
              .lineLimit(1)
              .truncationMode(.tail)
              .id("\(row.id)-\(row.activityDetail)")
              .transition(.blurReplace)

            if let sinceMs = row.sinceMs, sinceMs > 0 {
              let nowMs = Int64(now.timeIntervalSince1970 * 1000.0)
              let sec = Int(max(0, (nowMs - sinceMs) / 1000))
              Text("· \(GlanceDiff.formatElapsed(sec))")
                .font(detailFont.monospacedDigit())
                .foregroundStyle(islandDim.opacity(0.72))
                .contentTransition(.numericText())
                .lineLimit(1)
            }
          }
        }

        Spacer(minLength: 6)

        if row.needsHuman {
          let badgeColor = row.tone == .stuck ? islandBerry : islandWheat
          HStack(spacing: 3) {
            Text(ctaLabel)
              .font(badgeFont)
            Image(systemName: "arrow.up.right")
              .font(.system(size: 8, weight: .bold))
              .symbolEffect(.bounce.up.byLayer, value: hovered)
              .offset(x: hovered ? 1.5 : 0, y: hovered ? -0.5 : 0)
          }
          .foregroundStyle(islandBarkDark)
          .padding(.horizontal, 8.5)
          .padding(.vertical, 3.5)
          .background(
            Capsule(style: .continuous)
              .fill(badgeColor)
              .overlay(
                Capsule(style: .continuous)
                  .strokeBorder(
                    LinearGradient(
                      colors: [Color.white.opacity(0.36), Color.clear],
                      startPoint: .top,
                      endPoint: .bottom
                    ),
                    lineWidth: 0.75
                  )
              )
              .shadow(color: badgeColor.opacity(hovered ? 0.52 : 0.22), radius: hovered ? 7 : 3, x: 0, y: 1)
          )
          .scaleEffect(hovered && !reduceMotion ? 1.045 : 1.0)
          .animation(reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.26, bounce: 0.30), value: hovered)
        } else {
          Image(systemName: "chevron.right")
            .font(.system(size: 10, weight: .semibold))
            .foregroundStyle(islandDim.opacity(hovered ? 0.92 : 0.24))
            .offset(x: hovered ? 2.5 : 0)
            .animation(reduceMotion ? .easeOut(duration: 0.12) : .spring(duration: 0.26, bounce: 0.24), value: hovered)
        }
      }
      .padding(.leading, 8)
      .padding(.trailing, 11)
      .frame(height: IslandLayout.rowHeight - 4)
      .background(
        RoundedRectangle(cornerRadius: 11, style: .continuous)
          .fill(hovered ? Color.white.opacity(0.088) : (row.needsHuman ? accent.opacity(0.05) : Color.clear))
          .overlay(
            RoundedRectangle(cornerRadius: 11, style: .continuous)
              .strokeBorder(
                LinearGradient(
                  colors: hovered
                    ? [Color.white.opacity(0.18), accent.opacity(0.24)]
                    : (row.needsHuman ? [accent.opacity(0.18), accent.opacity(0.08)] : [.clear, .clear]),
                  startPoint: .top,
                  endPoint: .bottom
                ),
                lineWidth: 0.75
              )
          )
      )
      .padding(.horizontal, 8)
      .frame(height: IslandLayout.rowHeight)
      .contentShape(Rectangle())
    }
    .buttonStyle(IslandPressButtonStyle(reduceMotion: reduceMotion))
    .accessibilityElement(children: .combine)
    .accessibilityLabel(accessibilityLabelText)
    .accessibilityValue(accessibilityValueText)
    .accessibilityHint(accessibilityHintText)
    .onHover { isOver in
      withAnimation(.easeOut(duration: 0.14)) {
        hovered = isOver
      }
    }
    .opacity(isShown ? 1 : 0)
    .offset(y: isShown ? 0 : -7)
    .scaleEffect(isShown ? 1 : 0.97)
    .blur(radius: isShown || reduceMotion ? 0 : 4.5)
    .onAppear {
      guard !snapshotMode else {
        revealed = true
        return
      }
      if reduceMotion {
        withAnimation(.easeOut(duration: 0.14)) {
          revealed = true
        }
      } else {
        let delay = min(0.16, Double(index) * 0.028)
        withAnimation(.spring(duration: 0.36, bounce: 0.18).delay(delay)) {
          revealed = true
        }
      }
    }
  }
}

/** Calm Papertrails idle card shown when hovering an always-on island with nothing in flight. */
struct ZenIdleView: View {
  let message: String
  let font: Font
  let reduceMotion: Bool
  @State private var breathing = false

  var body: some View {
    HStack(spacing: 10) {
      ZStack {
        Circle()
          .fill(islandLeaf.opacity(breathing ? 0.22 : 0.12))
          .frame(width: 24, height: 24)
          .scaleEffect(breathing ? 1.07 : 0.96)
        Image(systemName: "leaf.fill")
          .font(.system(size: 10.5, weight: .semibold))
          .foregroundStyle(islandLeaf.opacity(0.92))
          .breatheSymbolEffect(isActive: !reduceMotion)
      }
      Text(message)
        .font(font)
        .foregroundStyle(islandCream.opacity(0.82))
        .lineLimit(1)
        .truncationMode(.tail)
      Spacer(minLength: 8)
      Circle()
        .fill(islandLeaf.opacity(breathing ? 0.85 : 0.35))
        .frame(width: 5, height: 5)
    }
    .padding(.horizontal, 14)
    .frame(height: IslandLayout.rowHeight)
    .accessibilityElement(children: .combine)
    .accessibilityLabel(message)
    .onAppear {
      guard !reduceMotion else { return }
      withAnimation(.easeInOut(duration: 2.2).repeatForever(autoreverses: true)) {
        breathing = true
      }
    }
  }
}
