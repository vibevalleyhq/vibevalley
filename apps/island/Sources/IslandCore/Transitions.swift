// Pure state-change analysis and formatting helpers shared by the SwiftUI island view and headless tests.

import Foundation

/** Meaningful transition between two consecutive glances, used to drive organic micro-animations. */
public enum GlancePulse: Equatable, Sendable {
  case none
  /** A new waiting or stuck item arrived (or escalated) — triggers elastic attention stretch + alert ripple. */
  case urgentArrived(Tone)
  /** Fresh agent work started — triggers a gentle arrival bloom. */
  case workStarted
  /** The lead agent shifted to a new tool/action — triggers a crisp icon micro-pop. */
  case activityChanged(ActivityKind)
  /** All active/waiting items cleared back to calm idle — triggers a brief completion shimmer. */
  case allClear
}

public enum GlanceDiff {
  /** Classifies the most salient user-facing transition from `previous` to `next`. */
  public static func pulse(from previous: Glance, to next: Glance) -> GlancePulse {
    guard previous != next else { return .none }

    let prevUrgentIds = Set(previous.rows.filter { $0.needsHuman || $0.tone != .working }.map(\.id))
    let newUrgent = next.rows.first { ($0.needsHuman || $0.tone != .working) && !prevUrgentIds.contains($0.id) }
    if let urgent = newUrgent {
      return .urgentArrived(urgent.tone == .stuck ? .stuck : .waiting)
    }
    if next.waiting > previous.waiting {
      let tone: Tone = next.rows.contains(where: { $0.tone == .stuck }) ? .stuck : .waiting
      return .urgentArrived(tone)
    }

    let prevActive = previous.working + previous.waiting
    let nextActive = next.working + next.waiting
    if prevActive > 0 && nextActive == 0 && next.rows.isEmpty {
      return .allClear
    }

    if (previous.rows.isEmpty && !next.rows.isEmpty) || next.working > previous.working {
      return .workStarted
    }

    if let prevLead = previous.rows.first, let nextLead = next.rows.first {
      if prevLead.id != nextLead.id || prevLead.activityKind != nextLead.activityKind || prevLead.activityDetail != nextLead.activityDetail {
        return .activityChanged(nextLead.activityKind)
      }
    }

    return .none
  }

  /** Formats elapsed seconds compactly for row metadata (e.g. `8s`, `4m`, `1h12m`). */
  public static func formatElapsed(_ seconds: Int) -> String {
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

  /** First uppercase alphanumeric character of an agent name for monogram avatar fallback. */
  public static func agentMonogram(for row: IslandRow) -> String? {
    guard let name = row.agentName?.trimmingCharacters(in: .whitespacesAndNewlines), !name.isEmpty else {
      return nil
    }
    guard let first = name.first(where: { $0.isLetter || $0.isNumber }) ?? name.first else {
      return nil
    }
    return String(first).uppercased()
  }

  /** True when the open view should refresh elapsed timers at 1s cadence (any visible row under 60s old). */
  public static func needsFastTimer(for glance: Glance, nowMs: Int64) -> Bool {
    glance.rows.prefix(IslandLayout.maxRows).contains { row in
      guard let since = row.sinceMs, since > 0 else { return false }
      return max(0, (nowMs - since) / 1000) < 60
    }
  }
}
