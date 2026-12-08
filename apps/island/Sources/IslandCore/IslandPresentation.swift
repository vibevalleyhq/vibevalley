// Pure presentation / view-model derivation for the Dynamic Island view and pulse micro-animations.
// Keeps all slicing, fallback labels, alert tone precedence, aura/rim math, and pulse specs testable without SwiftUI.

import CoreGraphics
import Foundation

/** Animation parameters derived from a `GlancePulse` transition. */
public enum IslandPulseSpec: Equatable, Sendable {
  case elastic(stretch: CGFloat, tone: Tone, glow: Double, holdDuration: TimeInterval, glowDecay: TimeInterval)
  case activityBump(duration: TimeInterval)

  public static func resolve(for pulse: GlancePulse, reduceMotion: Bool) -> IslandPulseSpec? {
    guard pulse != .none, !reduceMotion else { return nil }
    switch pulse {
    case .none:
      return nil
    case .urgentArrived(let tone):
      return .elastic(stretch: 13, tone: tone, glow: 1.0, holdDuration: 0.24, glowDecay: 1.1)
    case .workStarted:
      return .elastic(stretch: 7, tone: .working, glow: 0.68, holdDuration: 0.20, glowDecay: 0.8)
    case .activityChanged:
      return .activityBump(duration: 0.16)
    case .allClear:
      return .elastic(stretch: 4, tone: .working, glow: 0.82, holdDuration: 0.18, glowDecay: 0.95)
    }
  }
}

/** Pure, immutable view-model snapshot computed for `IslandView`. */
public struct IslandPresentation: Equatable, Sendable {
  public enum ExpandedContent: Equatable, Sendable {
    case collapsed
    case idle(message: String)
    case rows(visible: [IslandRow], overflow: Int)
  }

  public enum AvatarCluster: Equatable, Sendable {
    case idle(label: String)
    case avatars(shown: [IslandRow], extraCount: Int, overlap: CGFloat)
  }

  public enum RightWing: Equatable, Sendable {
    case alert(tone: Tone, label: String)
    case activity(row: IslandRow, label: String)
    case idleDot
    case empty
  }

  public struct CountDots: Equatable, Sendable {
    public var rows: [IslandRow]
    public var workingLabel: String
    public var waitingLabel: String?
    public var alertTone: Tone?
  }

  public struct MinimalBar: Equatable, Sendable {
    public enum TrailingIndicator: Equatable, Sendable {
      case alert(Tone)
      case workingDot
      case none
    }

    public var lead: IslandRow?
    public var isWorking: Bool
    public var totalCount: Int
    public var trailing: TrailingIndicator
  }

  public var isExpanded: Bool
  public var earRadius: CGFloat
  public var bottomRadius: CGFloat
  public var bodyWidth: CGFloat
  public var shapeWidth: CGFloat
  public var alertTone: Tone?
  public var auraIntensity: Double
  public var shouldAnimateAura: Bool
  public var rimBaseOpacity: Double
  public var rimPulseBoost: Double
  public var expandedContent: ExpandedContent
  public var avatarCluster: AvatarCluster
  public var rightWing: RightWing
  public var countDots: CountDots
  public var minimalBar: MinimalBar

  public init(
    glance: Glance,
    open: Bool,
    stripHovered: Bool,
    stripHeight: CGFloat,
    pillWidth: CGFloat,
    pulseStretch: CGFloat = 0,
    pulseGlowStrength: Double = 0,
    reduceMotion: Bool = false,
    snapshotMode: Bool = false
  ) {
    let expanded = open && glance.openLines > 0
    self.isExpanded = expanded

    let ear = expanded ? IslandLayout.openEarRadius : min(IslandLayout.closedEarRadius, stripHeight * 0.26)
    self.earRadius = ear
    self.bottomRadius = expanded ? 20 : min(13, stripHeight * 0.44)

    let body = pillWidth + (expanded ? 0 : pulseStretch)
    self.bodyWidth = body
    self.shapeWidth = body + 2 * ear

    let resolvedAlertTone = Self.resolveAlertTone(for: glance)
    self.alertTone = resolvedAlertTone

    let baseAura: Double = if resolvedAlertTone != nil {
      expanded ? 0.14 : 0.10
    } else if expanded {
      0.04
    } else {
      0.0
    }
    self.auraIntensity = max(baseAura, pulseGlowStrength * 0.24)
    self.shouldAnimateAura = !snapshotMode && !reduceMotion && (expanded || resolvedAlertTone != nil || pulseGlowStrength > 0.02)
    self.rimBaseOpacity = expanded ? 0.22 : (stripHovered ? 0.24 : 0.12)
    self.rimPulseBoost = pulseGlowStrength * 0.26

    if !expanded {
      self.expandedContent = .collapsed
    } else if glance.rows.isEmpty {
      self.expandedContent = .idle(message: glance.strip.idle)
    } else {
      self.expandedContent = .rows(
        visible: Array(glance.rows.prefix(IslandLayout.maxRows)),
        overflow: IslandLayout.overflowCount(for: glance)
      )
    }

    if glance.rows.isEmpty {
      self.avatarCluster = .idle(label: glance.strip.working.isEmpty ? "0" : glance.strip.working)
    } else {
      let shown = IslandLayout.compactAvatars(from: glance.rows, limit: 2)
      let total = max(glance.rows.count, glance.working + glance.waiting)
      let extra = max(0, total - shown.count)
      let overlap: CGFloat = (stripHovered || expanded) ? -3 : -5
      self.avatarCluster = .avatars(shown: shown, extraCount: extra, overlap: overlap)
    }

    if glance.waiting > 0 {
      let label = glance.strip.waiting.isEmpty ? "\(glance.waiting)" : glance.strip.waiting
      self.rightWing = .alert(tone: resolvedAlertTone ?? .waiting, label: label)
    } else if let lead = glance.rows.first {
      let label = expanded
        ? (glance.strip.working.isEmpty ? lead.activityDetail : glance.strip.working)
        : (lead.activityDetail.isEmpty ? glance.strip.working : lead.activityDetail)
      self.rightWing = .activity(row: lead, label: label)
    } else if !expanded {
      self.rightWing = .idleDot
    } else {
      self.rightWing = .empty
    }

    self.countDots = CountDots(
      rows: Array(glance.rows.prefix(4)),
      workingLabel: glance.strip.working,
      waitingLabel: glance.waiting > 0 ? glance.strip.waiting : nil,
      alertTone: resolvedAlertTone
    )

    let trailing: MinimalBar.TrailingIndicator = if glance.waiting > 0 {
      .alert(resolvedAlertTone ?? .waiting)
    } else if !glance.rows.isEmpty {
      .workingDot
    } else {
      .none
    }
    self.minimalBar = MinimalBar(
      lead: glance.rows.first,
      isWorking: glance.working > 0,
      totalCount: glance.working + glance.waiting,
      trailing: trailing
    )
  }

  /** Resolves the highest-priority alert tone when items are waiting (stuck beats waiting). */
  public static func resolveAlertTone(for glance: Glance) -> Tone? {
    guard glance.waiting > 0 else { return nil }
    let urgent = glance.rows.first(where: { $0.tone == .stuck })
      ?? glance.rows.first(where: { $0.needsHuman || $0.tone != .working })
    return urgent?.tone ?? .waiting
  }

  /** Elapsed-time refresh cadence (seconds) for the expanded row list. */
  public static func refreshCadence(for glance: Glance, nowMs: Int64, snapshotMode: Bool) -> TimeInterval {
    (!snapshotMode && GlanceDiff.needsFastTimer(for: glance, nowMs: nowMs)) ? 1 : 15
  }
}
