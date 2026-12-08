// Pure state machine for the Dynamic Island controller: visibility, entrance/exit, hover intent,
// close grace, strip-tap toggling, drag-through suppression, and row selection.
// AppKit/SwiftUI (`VibeValleyIsland`) executes the returned effects without duplicating state logic.

import Foundation

/** Timers scheduled and cancelled by the island state machine. */
public enum IslandTimerKind: Equatable, Sendable {
  case hoverIntent
  case closeGrace
  case hidePanel
}

/** Tactile feedback cues requested by state transitions. */
public enum IslandHaptic: Equatable, Sendable {
  case alignment
  case generic
}

/** Side effects emitted by `IslandStateMachine` for the AppKit/SwiftUI host to execute. */
public enum IslandEffect: Equatable, Sendable {
  case orderFrontPanel
  case orderOutPanel
  case syncLayout(animated: Bool)
  case animateGlanceUpdate
  case scheduleEntrance
  case animateAppearance(appeared: Bool)
  case animateStripHovered(Bool)
  case animateOpen(Bool)
  case triggerPulse(GlancePulse)
  case performHaptic(IslandHaptic)
  case scheduleTimer(IslandTimerKind, delay: TimeInterval)
  case cancelTimer(IslandTimerKind)
  case emitOpenIssue(String)
  case syncPointerHover
}

/**
 * Pure controller state machine for the island panel.
 * Every input mutates state deterministically and returns ordered `IslandEffect` values.
 */
public struct IslandStateMachine: Equatable, Sendable {
  public private(set) var glance: Glance
  public private(set) var open: Bool
  public private(set) var panelVisible: Bool
  public private(set) var appeared: Bool
  public private(set) var stripHovered: Bool
  public private(set) var pointerInside: Bool
  /** Suppresses passive hover re-open after an explicit strip-close or row-click until the cursor exits. */
  public private(set) var suppressedUntilPointerExit: Bool
  public private(set) var ignoresMouseEvents: Bool
  public private(set) var hoverIntentPending: Bool
  public private(set) var closeGracePending: Bool
  public private(set) var hidePanelPending: Bool

  public init(
    glance: Glance = .empty,
    open: Bool = false,
    panelVisible: Bool = false,
    appeared: Bool = true,
    stripHovered: Bool = false,
    pointerInside: Bool = false,
    suppressedUntilPointerExit: Bool = false,
    ignoresMouseEvents: Bool = true,
    hoverIntentPending: Bool = false,
    closeGracePending: Bool = false,
    hidePanelPending: Bool = false
  ) {
    self.glance = glance
    self.open = open
    self.panelVisible = panelVisible
    self.appeared = appeared
    self.stripHovered = stripHovered
    self.pointerInside = pointerInside
    self.suppressedUntilPointerExit = suppressedUntilPointerExit
    self.ignoresMouseEvents = ignoresMouseEvents
    self.hoverIntentPending = hoverIntentPending
    self.closeGracePending = closeGracePending
    self.hidePanelPending = hidePanelPending
  }

  /** Whether the island panel should be shown for a given glance. */
  public static func shouldShow(_ glance: Glance) -> Bool {
    !glance.rows.isEmpty || glance.triggerMode == .always
  }

  /** Whether the island is currently expanded with at least one open line. */
  public var isExpanded: Bool {
    open && glance.openLines > 0
  }

  /** Processes a new glance pushed from the desktop app. */
  public mutating func receiveGlance(_ next: Glance) -> [IslandEffect] {
    var effects: [IslandEffect] = []
    let previous = glance
    let wasVisible = panelVisible && appeared
    let pulse = wasVisible ? GlanceDiff.pulse(from: previous, to: next) : .none

    guard Self.shouldShow(next) else {
      if hoverIntentPending {
        hoverIntentPending = false
        effects.append(.cancelTimer(.hoverIntent))
      }
      if closeGracePending {
        closeGracePending = false
        effects.append(.cancelTimer(.closeGrace))
      }
      pointerInside = false
      suppressedUntilPointerExit = false
      ignoresMouseEvents = true
      stripHovered = false
      open = false
      glance = next

      if panelVisible {
        if hidePanelPending {
          effects.append(.cancelTimer(.hidePanel))
        }
        appeared = false
        hidePanelPending = true
        effects.append(.animateAppearance(appeared: false))
        effects.append(.scheduleTimer(.hidePanel, delay: IslandLayout.hidePanelDelay))
      }
      return effects
    }

    if hidePanelPending {
      hidePanelPending = false
      effects.append(.cancelTimer(.hidePanel))
    }

    let glanceChanged = glance != next
    glance = next
    if glanceChanged && wasVisible {
      effects.append(.animateGlanceUpdate)
    }

    if next.openLines == 0 && open {
      open = false
    }

    let needsEntrance = !panelVisible || !appeared
    if needsEntrance {
      appeared = false
      panelVisible = true
      effects.append(.syncLayout(animated: false))
      effects.append(.orderFrontPanel)
      effects.append(.scheduleEntrance)
    } else {
      effects.append(.syncLayout(animated: true))
      if pulse != .none {
        effects.append(.triggerPulse(pulse))
      }
    }
    effects.append(.syncPointerHover)
    return effects
  }

  /** Completes the deferred entrance animation scheduled after ordering the panel front. */
  public mutating func completeEntrance() -> [IslandEffect] {
    guard panelVisible, !hidePanelPending, !appeared else { return [] }
    appeared = true
    return [.animateAppearance(appeared: true)]
  }

  /** Processes pointer hit-test and drag state updates. */
  public mutating func pointerChanged(inside: Bool, dragging: Bool, screenAvailable: Bool) -> [IslandEffect] {
    var effects: [IslandEffect] = []
    guard panelVisible, appeared, screenAvailable else {
      ignoresMouseEvents = true
      if pointerInside {
        pointerInside = false
        effects += handleHover(inside: false)
      }
      return effects
    }

    // Never hijack window drags across the menu bar while the island is closed.
    if !open && dragging {
      ignoresMouseEvents = true
      if pointerInside || stripHovered {
        pointerInside = false
        if hoverIntentPending {
          hoverIntentPending = false
          effects.append(.cancelTimer(.hoverIntent))
        }
        if stripHovered {
          stripHovered = false
          effects.append(.animateStripHovered(false))
        }
      }
      return effects
    }

    ignoresMouseEvents = !inside
    if !inside {
      suppressedUntilPointerExit = false
    }

    let canAutoOpen = !suppressedUntilPointerExit && !open && glance.openLines > 0 && !hoverIntentPending
    if inside != pointerInside || (inside && canAutoOpen) {
      pointerInside = inside
      effects += handleHover(inside: inside)
    }
    return effects
  }

  /** Called when the hover-intent dwell timer fires. */
  public mutating func hoverIntentFired(dragging: Bool) -> [IslandEffect] {
    guard hoverIntentPending else { return [] }
    hoverIntentPending = false
    guard pointerInside, !suppressedUntilPointerExit, !open, !dragging, glance.openLines > 0 else {
      return []
    }
    return setOpen(true, haptic: true)
  }

  /** Called when the close-grace exit timer fires. */
  public mutating func closeGraceFired() -> [IslandEffect] {
    guard closeGracePending else { return [] }
    closeGracePending = false
    guard !pointerInside, open else { return [] }
    return setOpen(false, haptic: false)
  }

  /** Called when the exit-animation hide timer fires. */
  public mutating func hidePanelFired() -> [IslandEffect] {
    guard hidePanelPending else { return [] }
    hidePanelPending = false
    guard !appeared, panelVisible else { return [] }
    panelVisible = false
    return [.orderOutPanel]
  }

  /** Toggles expansion in response to an explicit click on the top strip. */
  public mutating func toggleFromStripTap() -> [IslandEffect] {
    guard glance.openLines > 0 else { return [] }
    var effects: [IslandEffect] = []
    if hoverIntentPending {
      hoverIntentPending = false
      effects.append(.cancelTimer(.hoverIntent))
    }
    if closeGracePending {
      closeGracePending = false
      effects.append(.cancelTimer(.closeGrace))
    }
    let nextOpen = !open
    suppressedUntilPointerExit = !nextOpen
    effects += setOpen(nextOpen, haptic: true)
    return effects
  }

  /** Handles clicking a row in the expanded island: emits the open command and collapses cleanly. */
  public mutating func selectRow(issue: String) -> [IslandEffect] {
    var effects: [IslandEffect] = []
    if hoverIntentPending {
      hoverIntentPending = false
      effects.append(.cancelTimer(.hoverIntent))
    }
    if closeGracePending {
      closeGracePending = false
      effects.append(.cancelTimer(.closeGrace))
    }
    effects.append(.performHaptic(.generic))
    effects.append(.emitOpenIssue(issue))
    pointerInside = false
    suppressedUntilPointerExit = true
    ignoresMouseEvents = true
    if stripHovered {
      stripHovered = false
      effects.append(.animateStripHovered(false))
    }
    effects += setOpen(false, haptic: false)
    return effects
  }

  private mutating func handleHover(inside: Bool) -> [IslandEffect] {
    var effects: [IslandEffect] = []
    if closeGracePending {
      closeGracePending = false
      effects.append(.cancelTimer(.closeGrace))
    }
    if inside {
      if !stripHovered {
        stripHovered = true
        effects.append(.animateStripHovered(true))
      }
      guard !suppressedUntilPointerExit, !open, glance.openLines > 0 else {
        return effects
      }
      if hoverIntentPending {
        effects.append(.cancelTimer(.hoverIntent))
      }
      hoverIntentPending = true
      effects.append(.scheduleTimer(.hoverIntent, delay: IslandLayout.hoverIntentDelay))
    } else {
      if hoverIntentPending {
        hoverIntentPending = false
        effects.append(.cancelTimer(.hoverIntent))
      }
      if stripHovered {
        stripHovered = false
        effects.append(.animateStripHovered(false))
      }
      guard open else { return effects }
      closeGracePending = true
      effects.append(.scheduleTimer(.closeGrace, delay: IslandLayout.closeGraceDelay))
    }
    return effects
  }

  private mutating func setOpen(_ nextOpen: Bool, haptic: Bool) -> [IslandEffect] {
    guard open != nextOpen else { return [] }
    open = nextOpen
    var effects: [IslandEffect] = []
    if haptic {
      effects.append(.performHaptic(.alignment))
    }
    effects.append(.animateOpen(nextOpen))
    effects.append(.syncPointerHover)
    return effects
  }
}
