// Where the island goes on a screen, in AppKit's screen coordinates (origin bottom left, y up). On a screen with a
// notch it grows out of the notch: wings either side of the camera, as tall as the notch, and down from it when open.
// On a screen without one (an external display) it is a tab hanging from the middle of the menu bar.

import CoreGraphics
import Foundation

/** What the island needs to know of a screen. */
public struct ScreenShape: Equatable, Sendable {
  public var frame: CGRect
  /** The camera housing; nil on a screen without a notch. */
  public var notch: CGRect?
  public var menuBarHeight: CGFloat

  /** True on non-notched screens where the macOS menu bar is auto-hidden (`menuBarHeight == 0`). */
  public var hasAutoHiddenMenuBar: Bool {
    notch == nil && menuBarHeight <= 0
  }

  public init(frame: CGRect, notch: CGRect?, menuBarHeight: CGFloat) {
    self.frame = frame
    self.notch = notch
    self.menuBarHeight = menuBarHeight
  }
}

/** Pure screen descriptor used to pick the target display for a given `ScreenPolicy`. */
public struct ScreenCandidate: Equatable, Sendable {
  public var id: String
  public var isBuiltin: Bool
  public var isMain: Bool
  public var isPrimary: Bool
  public var hasNotch: Bool

  public init(id: String, isBuiltin: Bool, isMain: Bool, isPrimary: Bool, hasNotch: Bool = false) {
    self.id = id
    self.isBuiltin = isBuiltin
    self.isMain = isMain
    self.isPrimary = isPrimary
    self.hasNotch = hasNotch
  }
}

/** Pure display-selection logic honoring `ScreenPolicy` (glance > CLI > env > default `.active`). */
public enum ScreenSelector {
  public static func resolvePolicy(
    glancePolicy: ScreenPolicy?,
    cliPolicy: String? = nil,
    envPolicy: String? = nil
  ) -> ScreenPolicy {
    if let glancePolicy { return glancePolicy }
    for raw in [cliPolicy, envPolicy] {
      if let raw {
        let normalized = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if let parsed = ScreenPolicy(rawValue: normalized) {
          return parsed
        }
      }
    }
    return .active
  }

  public static func selectIndex(from candidates: [ScreenCandidate], policy: ScreenPolicy) -> Int? {
    guard !candidates.isEmpty else { return nil }
    switch policy {
    case .builtin:
      return candidates.firstIndex(where: \.isBuiltin)
        ?? candidates.firstIndex(where: \.isMain)
        ?? candidates.firstIndex(where: \.isPrimary)
        ?? 0
    case .active:
      return candidates.firstIndex(where: \.isMain)
        ?? candidates.firstIndex(where: \.isPrimary)
        ?? candidates.firstIndex(where: \.isBuiltin)
        ?? 0
    case .primary:
      return candidates.firstIndex(where: \.isPrimary)
        ?? candidates.firstIndex(where: \.isMain)
        ?? 0
    }
  }
}

public enum IslandLayout {
  /** Each wing beside the notch: room for Papertrails avatars on the left and live action on the right. */
  public static let wing: CGFloat = 116
  /** Slimmer wing width when compact style is minimalBar. */
  public static let minimalWing: CGFloat = 64
  /** The tab on a screen without a notch. */
  public static let tabWidth: CGFloat = 250
  /** Slimmer tab width on non-notch screens when compact style is minimalBar. */
  public static let minimalTabWidth: CGFloat = 172
  public static let openWidth: CGFloat = 440
  public static let rowHeight: CGFloat = 46
  /** Footer row height when total active/waiting items exceed `maxRows`. */
  public static let overflowFooterHeight: CGFloat = 24
  /** Space under the top strip and under the last row, when open. */
  public static let openPadding: CGFloat = 10
  /** At most this many rows are shown open; the rest are counted in the strip. */
  public static let maxRows = 6
  /** Concave top shoulder flare radius when closed vs open (merges organically with top bezel). */
  public static let closedEarRadius: CGFloat = 7
  public static let openEarRadius: CGFloat = 11
  /** Transparent canvas bleed around the pill so spring overshoot, ears, and ambient shadow never clip. */
  public static let canvasHorizontalBleed: CGFloat = 32
  public static let canvasBottomBleed: CGFloat = 34
  /** Hover-intent dwell (seconds) before opening on passive mouse enter, preventing stray menu-bar flickers. */
  public static let hoverIntentDelay: TimeInterval = 0.065
  /** Exit grace (seconds) before collapsing after pointer leaves the expanded pill. */
  public static let closeGraceDelay: TimeInterval = 0.26
  /** Delay (seconds) after exit animation begins before ordering the panel out. */
  public static let hidePanelDelay: TimeInterval = 0.26

  /** The notch as a rectangle in screen coordinates, from the parts of the menu bar either side of it. */
  public static func notch(frame: CGRect, topInset: CGFloat, leftWidth: CGFloat, rightWidth: CGFloat) -> CGRect? {
    let width = frame.width - leftWidth - rightWidth
    guard topInset > 0, width > 0 else { return nil }
    return CGRect(x: frame.minX + leftWidth, y: frame.maxY - topInset, width: width, height: topInset)
  }

  /** Compact non-intrusive strip height when the menu bar is auto-hidden on a non-notched display. */
  public static let autoHideStripHeight: CGFloat = 18

  /** The strip at the top: the notch's height, a compact 18pt sliver when menu bar auto-hides, or the menu bar's (24–32pt). */
  public static func stripHeight(_ s: ScreenShape) -> CGFloat {
    if let notch = s.notch {
      return notch.height
    }
    if s.hasAutoHiddenMenuBar {
      return autoHideStripHeight
    }
    return min(max(s.menuBarHeight, 24), 32)
  }

  /**
   * Returns true when the panel should use a lower, non-intrusive window level (`.floating` instead of
   * `mainMenuWindow + 3`) so a collapsed strip never covers browser tabs or window titlebars on displays
   * with an auto-hidden menu bar.
   */
  public static func usesNonIntrusiveWindowLevel(for s: ScreenShape, open: Bool) -> Bool {
    s.hasAutoHiddenMenuBar && !open
  }

  /** How many tracked items remain hidden beyond the expanded row cap. */
  public static func overflowCount(for glance: Glance) -> Int {
    let total = max(glance.rows.count, glance.working + glance.waiting)
    let visible = min(glance.rows.count, maxRows)
    return max(0, total - visible)
  }

  /**
   * Picks up to `limit` rows for the collapsed left-wing avatar cluster:
   * actively working agents with real avatars first (deduplicated by agent), then other working agents,
   * then waiting/stuck rows with avatars, before falling back to remaining rows.
   */
  public static func compactAvatars(from rows: [IslandRow], limit: Int = 2) -> [IslandRow] {
    guard limit > 0, !rows.isEmpty else { return [] }
    func rank(_ row: IslandRow) -> Int {
      let hasAvatar = row.avatarPath?.isEmpty == false
      let hasAgent = row.agentName?.isEmpty == false || row.agentId?.isEmpty == false
      switch (row.tone == .working, hasAvatar, hasAgent) {
      case (true, true, _): return 0
      case (true, false, true): return 1
      case (false, true, _): return 2
      case (false, false, true): return 3
      case (true, false, false): return 4
      case (false, false, false): return 5
      }
    }
    let ordered = rows.enumerated().sorted { lhs, rhs in
      let rl = rank(lhs.element)
      let rr = rank(rhs.element)
      return rl != rr ? rl < rr : lhs.offset < rhs.offset
    }.map(\.element)

    var picked: [IslandRow] = []
    var seenAgents = Set<String>()
    for row in ordered {
      if picked.count >= limit { break }
      if let agentKey = row.agentId, !agentKey.isEmpty {
        if !seenAgents.insert(agentKey).inserted { continue }
      }
      picked.append(row)
    }
    if picked.count < limit {
      for row in ordered where !picked.contains(where: { $0.id == row.id }) {
        if picked.count >= limit { break }
        picked.append(row)
      }
    }
    return picked
  }

  /**
   * Pointer hit region in AppKit screen coordinates. Bleeds past the screen's top edge so a cursor
   * resting against the top bezel / camera notch still registers as hovering the island.
   */
  public static func hitFrame(for panelFrame: CGRect, on shape: ScreenShape, open: Bool) -> CGRect {
    let horizPad: CGFloat = 4
    let bottomPad: CGFloat = open ? 6 : 4
    let topEdge = max(panelFrame.maxY, shape.frame.maxY) + 4
    let minY = panelFrame.minY - bottomPad
    return CGRect(
      x: panelFrame.minX - horizPad,
      y: minY,
      width: panelFrame.width + horizPad * 2,
      height: max(0, topEdge - minY)
    )
  }

  /** The island's frame: closed, the strip; open, the strip and its rows, wider. Centred on the notch (or the screen). */
  public static func frame(
    on s: ScreenShape,
    open: Bool,
    rows: Int,
    compactStyle: CompactStyle = .avatarsAndAction,
    hasOverflow: Bool = false
  ) -> CGRect {
    let strip = stripHeight(s)
    let activeWing = compactStyle == .minimalBar ? minimalWing : wing
    let activeTab = compactStyle == .minimalBar ? minimalTabWidth : tabWidth
    let closedWidth = s.notch.map { $0.width + 2 * activeWing } ?? activeTab
    let shown = min(max(rows, 0), maxRows)
    let isExpanded = open && shown > 0
    let width = isExpanded ? max(closedWidth, openWidth) : closedWidth
    let footer = isExpanded && hasOverflow ? overflowFooterHeight : 0
    let height = isExpanded ? strip + openPadding + CGFloat(shown) * rowHeight + footer + openPadding : strip
    let midX = s.notch?.midX ?? s.frame.midX
    return CGRect(x: (midX - width / 2).rounded(), y: s.frame.maxY - height, width: width, height: height)
  }

  /**
   * Stable transparent NSPanel canvas anchored to the top bezel. Always large enough to hold the
   * maximum expanded island plus concave ears, spring overshoot, and floating shadow so CoreAnimation
   * and SwiftUI can run 120Hz springs without AppKit window-server frame resize jank.
   */
  public static func canvasFrame(on s: ScreenShape) -> CGRect {
    let maxExpanded = frame(on: s, open: true, rows: maxRows, compactStyle: .avatarsAndAction, hasOverflow: true)
    let width = maxExpanded.width + 2 * canvasHorizontalBleed
    let height = maxExpanded.height + canvasBottomBleed
    let midX = s.notch?.midX ?? s.frame.midX
    return CGRect(x: (midX - width / 2).rounded(), y: s.frame.maxY - height, width: width, height: height)
  }

  /** Derived geometry for a screen, glance, and expansion state. */
  public struct PillMetrics: Equatable, Sendable {
    public var notchWidth: CGFloat
    public var stripHeight: CGFloat
    public var pillFrame: CGRect
    public var canvasFrame: CGRect
    public var hitFrame: CGRect

    public init(notchWidth: CGFloat, stripHeight: CGFloat, pillFrame: CGRect, canvasFrame: CGRect, hitFrame: CGRect) {
      self.notchWidth = notchWidth
      self.stripHeight = stripHeight
      self.pillFrame = pillFrame
      self.canvasFrame = canvasFrame
      self.hitFrame = hitFrame
    }
  }

  /** Computes all layout frames for the island in a single pass. */
  public static func pillMetrics(on s: ScreenShape, glance: Glance, open: Bool) -> PillMetrics {
    let strip = stripHeight(s)
    let pill = frame(
      on: s,
      open: open,
      rows: glance.openLines,
      compactStyle: glance.compactStyle,
      hasOverflow: overflowCount(for: glance) > 0
    )
    let canvas = canvasFrame(on: s)
    let hit = hitFrame(for: pill, on: s, open: open)
    return PillMetrics(
      notchWidth: s.notch?.width ?? 0,
      stripHeight: strip,
      pillFrame: pill,
      canvasFrame: canvas,
      hitFrame: hit
    )
  }

  /** Off-screen snapshot image bounds around a pill frame, including ears and shadow padding. */
  public static func snapshotRenderSize(for frame: CGRect, open: Bool, stripHeight: CGFloat) -> CGSize {
    let ear = open ? openEarRadius : min(closedEarRadius, stripHeight * 0.26)
    let padX = ear + (open ? 14 : 6)
    let padBottom: CGFloat = open ? 22 : 10
    return CGSize(width: frame.width + padX * 2, height: frame.height + padBottom)
  }
}
