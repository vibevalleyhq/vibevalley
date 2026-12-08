// What the desktop app and the island say to each other: one JSON object a line, the app's on the island's stdin, the
// island's on its stdout. The shapes mirror apps/mac/src/island_glance.rs (Glance, Row); keep the two the same.

import Foundation

/** How a row is drawn: at work, waiting on the owner, or stuck. */
public enum Tone: String, Codable, Sendable {
  case working
  case waiting
  case stuck
}

/** Fine-grained real-time agent activity kind shown in compact wings and expanded rows. */
public enum ActivityKind: String, Codable, Sendable {
  case editing
  case runningCmd
  case thinking
  case searching
  case asking
  case reviewing
  case error
  case working
}

/** Visual presentation of the collapsed notch wings. */
public enum CompactStyle: String, Codable, Sendable {
  case avatarsAndAction
  case countDots
  case minimalBar
}

/** When the Dynamic Island automatically shows itself. */
public enum TriggerMode: String, Codable, Sendable {
  case always
  case activeOrWaiting
  case alertsOnly
}

/** Which display the Dynamic Island attaches to on multi-monitor setups. */
public enum ScreenPolicy: String, Codable, Equatable, Sendable {
  case builtin
  case active
  case primary
}

/** One issue or active session in flight: who works it, its Papertrails avatar, and live activity verb. */
public struct IslandRow: Codable, Equatable, Sendable, Identifiable {
  public var issue: String
  public var number: Int
  public var title: String
  public var doing: String
  public var tone: Tone
  public var agentId: String?
  public var agentName: String?
  public var agentCode: String?
  public var avatarPath: String?
  public var runtimeIconPath: String?
  public var activityKind: ActivityKind
  public var activityDetail: String
  public var sinceMs: Int64?
  public var needsHuman: Bool
  public var ringTone: String?
  public var showRuntimeBadge: Bool
  /** Optional host-localized action button label for waiting/stuck rows (e.g. "Decide", "Handle"). */
  public var ctaLabel: String?

  public var id: String { issue }

  public init(
    issue: String,
    number: Int,
    title: String,
    doing: String,
    tone: Tone,
    agentId: String? = nil,
    agentName: String? = nil,
    agentCode: String? = nil,
    avatarPath: String? = nil,
    runtimeIconPath: String? = nil,
    activityKind: ActivityKind? = nil,
    activityDetail: String? = nil,
    sinceMs: Int64? = nil,
    needsHuman: Bool? = nil,
    ringTone: String? = nil,
    showRuntimeBadge: Bool = true,
    ctaLabel: String? = nil
  ) {
    self.issue = issue
    self.number = number
    self.title = title
    self.doing = doing
    self.tone = tone
    self.agentId = agentId
    self.agentName = agentName
    self.agentCode = agentCode
    self.avatarPath = avatarPath
    self.runtimeIconPath = runtimeIconPath
    self.activityKind = activityKind ?? Self.defaultActivityKind(for: tone)
    self.activityDetail = activityDetail ?? doing
    self.sinceMs = sinceMs
    self.needsHuman = needsHuman ?? (tone != .working)
    self.ringTone = ringTone
    self.showRuntimeBadge = showRuntimeBadge
    self.ctaLabel = ctaLabel
  }

  private enum CodingKeys: String, CodingKey {
    case issue, number, title, doing, tone
    case agentId, agentName, agentCode, avatarPath, runtimeIconPath
    case activityKind, activityDetail, sinceMs, needsHuman, ringTone, showRuntimeBadge, ctaLabel
  }

  public init(from decoder: Decoder) throws {
    let c = try decoder.container(keyedBy: CodingKeys.self)
    issue = try c.decode(String.self, forKey: .issue)
    number = try c.decode(Int.self, forKey: .number)
    title = try c.decode(String.self, forKey: .title)
    doing = try c.decode(String.self, forKey: .doing)
    tone = try c.decode(Tone.self, forKey: .tone)
    agentId = try c.decodeIfPresent(String.self, forKey: .agentId)
    agentName = try c.decodeIfPresent(String.self, forKey: .agentName)
    agentCode = try c.decodeIfPresent(String.self, forKey: .agentCode)
    avatarPath = try c.decodeIfPresent(String.self, forKey: .avatarPath)
    runtimeIconPath = try c.decodeIfPresent(String.self, forKey: .runtimeIconPath)
    activityKind = try c.decodeIfPresent(ActivityKind.self, forKey: .activityKind) ?? Self.defaultActivityKind(for: tone)
    activityDetail = try c.decodeIfPresent(String.self, forKey: .activityDetail) ?? doing
    sinceMs = try c.decodeIfPresent(Int64.self, forKey: .sinceMs)
    needsHuman = try c.decodeIfPresent(Bool.self, forKey: .needsHuman) ?? (tone != .working)
    ringTone = try c.decodeIfPresent(String.self, forKey: .ringTone)
    showRuntimeBadge = try c.decodeIfPresent(Bool.self, forKey: .showRuntimeBadge) ?? true
    ctaLabel = try c.decodeIfPresent(String.self, forKey: .ctaLabel)
  }

  private static func defaultActivityKind(for tone: Tone) -> ActivityKind {
    switch tone {
    case .working: .working
    case .waiting: .asking
    case .stuck: .error
    }
  }
}

/** The strip's words, in the farm's language: the app writes them, the island only shows them. */
public struct Strip: Codable, Equatable, Sendable {
  public var working: String
  public var waiting: String
  /** The one line shown when the pointer opens an island with nothing in flight; empty keeps it closed. */
  public var idle: String
  /** Optional host-localized CTA label for waiting rows. */
  public var ctaWaiting: String?
  /** Optional host-localized CTA label for stuck rows. */
  public var ctaStuck: String?
  /** Optional host-localized overflow label or template (e.g. "+3 more" or "还有 +{n} 项"). */
  public var overflow: String?

  public init(
    working: String,
    waiting: String,
    idle: String = "",
    ctaWaiting: String? = nil,
    ctaStuck: String? = nil,
    overflow: String? = nil
  ) {
    self.working = working
    self.waiting = waiting
    self.idle = idle
    self.ctaWaiting = ctaWaiting
    self.ctaStuck = ctaStuck
    self.overflow = overflow
  }

  private enum CodingKeys: String, CodingKey {
    case working, waiting, idle, ctaWaiting, ctaStuck, overflow
  }

  public init(from decoder: Decoder) throws {
    let c = try decoder.container(keyedBy: CodingKeys.self)
    working = try c.decode(String.self, forKey: .working)
    waiting = try c.decode(String.self, forKey: .waiting)
    idle = try c.decodeIfPresent(String.self, forKey: .idle) ?? ""
    ctaWaiting = try c.decodeIfPresent(String.self, forKey: .ctaWaiting)
    ctaStuck = try c.decodeIfPresent(String.self, forKey: .ctaStuck)
    overflow = try c.decodeIfPresent(String.self, forKey: .overflow)
  }
}

/** The farm at a glance: how many at work, how many wait on the owner, the strip's words, style, and the rows. */
public struct Glance: Codable, Equatable, Sendable {
  public var working: Int
  public var waiting: Int
  public var strip: Strip
  public var rows: [IslandRow]
  public var compactStyle: CompactStyle
  public var triggerMode: TriggerMode
  /** Optional display placement preference ("builtin", "active", "primary"). */
  public var screenPolicy: ScreenPolicy?

  public init(
    working: Int,
    waiting: Int,
    strip: Strip,
    rows: [IslandRow],
    compactStyle: CompactStyle = .avatarsAndAction,
    triggerMode: TriggerMode = .activeOrWaiting,
    screenPolicy: ScreenPolicy? = nil
  ) {
    self.working = working
    self.waiting = waiting
    self.strip = strip
    self.rows = rows
    self.compactStyle = compactStyle
    self.triggerMode = triggerMode
    self.screenPolicy = screenPolicy
  }

  private enum CodingKeys: String, CodingKey {
    case working, waiting, strip, rows, compactStyle, triggerMode, screenPolicy
  }

  public init(from decoder: Decoder) throws {
    let c = try decoder.container(keyedBy: CodingKeys.self)
    working = try c.decode(Int.self, forKey: .working)
    waiting = try c.decode(Int.self, forKey: .waiting)
    strip = try c.decodeIfPresent(Strip.self, forKey: .strip) ?? Strip(working: "", waiting: "")
    rows = try c.decode([IslandRow].self, forKey: .rows)
    compactStyle = try c.decodeIfPresent(CompactStyle.self, forKey: .compactStyle) ?? .avatarsAndAction
    triggerMode = try c.decodeIfPresent(TriggerMode.self, forKey: .triggerMode) ?? .activeOrWaiting
    screenPolicy = try c.decodeIfPresent(ScreenPolicy.self, forKey: .screenPolicy)
  }

  /** The lines the island shows open: its rows, or the idle line when nothing is in flight. */
  public var openLines: Int {
    rows.isEmpty ? (strip.idle.isEmpty ? 0 : 1) : rows.count
  }

  public static let empty = Glance(working: 0, waiting: 0, strip: Strip(working: "", waiting: ""), rows: [])
}

private struct GlanceLine: Decodable {
  let glance: Glance
}

private struct OpenLine: Encodable {
  let open: String
}

/** A line from the app: {"glance": …}. Anything else (a line it does not know, a broken one) is nil. */
public func glance(fromLine line: String) -> Glance? {
  guard let data = line.data(using: .utf8) else { return nil }
  return try? JSONDecoder().decode(GlanceLine.self, from: data).glance
}

/** The line that asks the app to open an issue: {"open": "<issue id>"}. */
public func openLine(issue: String) -> String {
  let data = (try? JSONEncoder().encode(OpenLine(open: issue))) ?? Data()
  return String(decoding: data, as: UTF8.self)
}
