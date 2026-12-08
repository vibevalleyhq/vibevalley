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
  public var overflowLabel: String?
  public var avatarCluster: AvatarCluster
  public var rightWing: RightWing
  public var countDots: CountDots
  public var minimalBar: MinimalBar
  public var stripAccessibilityLabel: String
  public var stripAccessibilityValue: String
  public var stripAccessibilityHint: String
  public var overflowAccessibilityHint: String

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
      self.overflowLabel = nil
    } else if glance.rows.isEmpty {
      self.expandedContent = .idle(message: glance.strip.idle)
      self.overflowLabel = nil
    } else {
      let overflow = IslandLayout.overflowCount(for: glance)
      self.expandedContent = .rows(
        visible: Array(glance.rows.prefix(IslandLayout.maxRows)),
        overflow: overflow
      )
      self.overflowLabel = overflow > 0 ? Self.overflowLabel(count: overflow, in: glance) : nil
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

    let zh = Self.prefersChinese(for: glance)
    self.stripAccessibilityLabel = zh ? "VibeValley 灵动岛" : "VibeValley Dynamic Island"
    var valueParts: [String] = []
    if !glance.strip.waiting.isEmpty {
      valueParts.append(glance.strip.waiting)
    } else if glance.waiting > 0 {
      valueParts.append(zh ? "\(glance.waiting) 项等待处理" : "\(glance.waiting) waiting")
    }
    if !glance.strip.working.isEmpty {
      valueParts.append(glance.strip.working)
    } else if glance.working > 0 {
      valueParts.append(zh ? "\(glance.working) 项进行中" : "\(glance.working) working")
    }
    if valueParts.isEmpty {
      valueParts.append(glance.strip.idle.isEmpty ? (zh ? "当前空闲" : "Idle") : glance.strip.idle)
    }
    self.stripAccessibilityValue = valueParts.joined(separator: zh ? "，" : ", ")
    if glance.openLines > 0 {
      if expanded {
        self.stripAccessibilityHint = zh ? "轻点收起详情" : "Activate to collapse details"
      } else {
        self.stripAccessibilityHint = zh ? "轻点展开详情" : "Activate to expand details"
      }
    } else {
      self.stripAccessibilityHint = ""
    }
    self.overflowAccessibilityHint = zh ? "在 VibeValley 收件箱中查看全部" : "Opens inbox in VibeValley"
  }

  /** Infers whether the host glance copy is in Chinese by inspecting strip/row text for CJK characters. */
  public static func prefersChinese(for glance: Glance) -> Bool {
    let samples: [String] = [
      glance.strip.working,
      glance.strip.waiting,
      glance.strip.idle,
      glance.strip.ctaWaiting ?? "",
      glance.strip.ctaStuck ?? "",
      glance.strip.overflow ?? "",
      glance.rows.first?.doing ?? "",
      glance.rows.first?.activityDetail ?? "",
    ]
    for s in samples where !s.isEmpty {
      for scalar in s.unicodeScalars {
        if (0x4E00...0x9FFF).contains(scalar.value) || (0x3400...0x4DBF).contains(scalar.value) {
          return true
        }
      }
    }
    return false
  }

  /** Resolves the localized CTA label for a waiting/stuck row, preferring host-supplied strings. */
  public static func ctaLabel(for row: IslandRow, in glance: Glance) -> String {
    if let explicit = row.ctaLabel?.trimmingCharacters(in: .whitespacesAndNewlines), !explicit.isEmpty {
      return explicit
    }
    if row.tone == .stuck {
      if let host = glance.strip.ctaStuck?.trimmingCharacters(in: .whitespacesAndNewlines), !host.isEmpty {
        return host
      }
      return prefersChinese(for: glance) ? "去处理" : "Handle"
    }
    if let host = glance.strip.ctaWaiting?.trimmingCharacters(in: .whitespacesAndNewlines), !host.isEmpty {
      return host
    }
    return prefersChinese(for: glance) ? "去拍板" : "Decide"
  }

  /** Resolves the localized overflow footer label, preferring host-supplied string or `{n}` template. */
  public static func overflowLabel(count: Int, in glance: Glance) -> String {
    if let host = glance.strip.overflow?.trimmingCharacters(in: .whitespacesAndNewlines), !host.isEmpty {
      if host.contains("{n}") {
        return host.replacingOccurrences(of: "{n}", with: "\(count)")
      }
      return host
    }
    return prefersChinese(for: glance) ? "还有 +\(count) 项" : "+\(count) more"
  }

  /** VoiceOver label for an expanded island row. */
  public static func rowAccessibilityLabel(for row: IslandRow, in glance: Glance) -> String {
    var parts: [String] = []
    if let name = row.agentName, !name.isEmpty {
      parts.append(name)
    }
    if row.number > 0 {
      parts.append("#\(row.number)")
    }
    if !row.title.isEmpty {
      parts.append(row.title)
    }
    if row.needsHuman {
      parts.append(ctaLabel(for: row, in: glance))
    }
    return parts.joined(separator: ", ")
  }

  /** VoiceOver value for an expanded island row. */
  public static func rowAccessibilityValue(for row: IslandRow) -> String {
    let detail = row.activityDetail.isEmpty ? row.doing : row.activityDetail
    return detail.isEmpty ? row.tone.rawValue : detail
  }

  /** VoiceOver hint for activating an expanded island row. */
  public static func rowAccessibilityHint(for glance: Glance) -> String {
    prefersChinese(for: glance) ? "在 VibeValley 中打开此项" : "Opens item in VibeValley"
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
