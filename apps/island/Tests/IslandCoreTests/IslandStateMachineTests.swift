import Foundation
import Testing

@testable import IslandCore

@Suite struct IslandStateMachineTests {
  private func row(
    id: String = "i1",
    tone: Tone = .working,
    kind: ActivityKind = .editing,
    detail: String = "正在编辑 Island.swift"
  ) -> IslandRow {
    IslandRow(
      issue: id,
      number: 1,
      title: "Fix island",
      doing: detail,
      tone: tone,
      agentName: "阿狐",
      activityKind: kind,
      activityDetail: detail
    )
  }

  private func activeGlance(
    rows: [IslandRow]? = nil,
    working: Int = 1,
    waiting: Int = 0,
    triggerMode: TriggerMode = .activeOrWaiting
  ) -> Glance {
    Glance(
      working: working,
      waiting: waiting,
      strip: Strip(working: "\(working) 在干", waiting: waiting > 0 ? "\(waiting) 等你" : ""),
      rows: rows ?? [row()],
      triggerMode: triggerMode
    )
  }

  private func idleAlwaysGlance(idleText: String = "现在没有在跑的工单") -> Glance {
    Glance(
      working: 0,
      waiting: 0,
      strip: Strip(working: "0 在干", waiting: "", idle: idleText),
      rows: [],
      triggerMode: .always
    )
  }

  private func visibleMachine(with glance: Glance? = nil) -> IslandStateMachine {
    var m = IslandStateMachine()
    _ = m.receiveGlance(glance ?? activeGlance())
    _ = m.completeEntrance()
    return m
  }

  @Test func shouldShowMatchesTriggerModeAndRowPresence() {
    #expect(!IslandStateMachine.shouldShow(.empty))
    #expect(IslandStateMachine.shouldShow(idleAlwaysGlance()))
    #expect(IslandStateMachine.shouldShow(activeGlance(triggerMode: .alertsOnly)))
    #expect(!IslandStateMachine.shouldShow(Glance(working: 0, waiting: 0, strip: Strip(working: "", waiting: ""), rows: [], triggerMode: .alertsOnly)))
  }

  @Test func initialActiveGlanceRunsEntranceSequenceAndCompletes() {
    var m = IslandStateMachine()
    let g = activeGlance()

    let effects = m.receiveGlance(g)
    #expect(m.panelVisible == true)
    #expect(m.appeared == false)
    #expect(m.glance == g)
    #expect(effects == [.syncLayout(animated: false), .orderFrontPanel, .scheduleEntrance, .syncPointerHover])

    let entranceEffects = m.completeEntrance()
    #expect(m.appeared == true)
    #expect(entranceEffects == [.animateAppearance(appeared: true)])

    // Repeating completeEntrance is a no-op.
    #expect(m.completeEntrance().isEmpty)
  }

  @Test func liveGlanceUpdateAnimatesAndPulsesWithoutReEntering() {
    var m = visibleMachine()
    let next = activeGlance(
      rows: [row(id: "i2", tone: .waiting, kind: .asking, detail: "等你拍板"), row(id: "i1")],
      working: 1,
      waiting: 1
    )

    let effects = m.receiveGlance(next)
    #expect(m.panelVisible == true)
    #expect(m.appeared == true)
    #expect(effects == [
      .animateGlanceUpdate,
      .syncLayout(animated: true),
      .triggerPulse(.urgentArrived(.waiting)),
      .syncPointerHover,
    ])
  }

  @Test func emptyGlanceHidesPanelAndCancelsInFlightTimers() {
    var m = visibleMachine()
    // Start hover intent so there is an active timer to cancel.
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.hoverIntentPending == true)
    #expect(m.stripHovered == true)

    let hideEffects = m.receiveGlance(.empty)
    #expect(m.hoverIntentPending == false)
    #expect(m.pointerInside == false)
    #expect(m.stripHovered == false)
    #expect(m.open == false)
    #expect(m.ignoresMouseEvents == true)
    #expect(m.appeared == false)
    #expect(m.panelVisible == true)
    #expect(m.hidePanelPending == true)
    #expect(hideEffects == [
      .cancelTimer(.hoverIntent),
      .animateAppearance(appeared: false),
      .scheduleTimer(.hidePanel, delay: IslandLayout.hidePanelDelay),
    ])

    // Deferred entrance cannot resurrect a hiding panel.
    #expect(m.completeEntrance().isEmpty)

    let outEffects = m.hidePanelFired()
    #expect(m.panelVisible == false)
    #expect(m.hidePanelPending == false)
    #expect(outEffects == [.orderOutPanel])
  }

  @Test func newActiveGlanceCancelsPendingHidePanelTimer() {
    var m = visibleMachine()
    _ = m.receiveGlance(.empty)
    #expect(m.hidePanelPending == true)

    let reviveEffects = m.receiveGlance(activeGlance())
    #expect(m.hidePanelPending == false)
    #expect(reviveEffects.first == .cancelTimer(.hidePanel))
    #expect(reviveEffects.contains(.orderFrontPanel))
    #expect(reviveEffects.contains(.scheduleEntrance))

    // Stale hidePanelFired does nothing.
    #expect(m.hidePanelFired().isEmpty)
  }

  @Test func openIslandAutoCollapsesWhenOpenLinesDropsToZero() {
    var m = visibleMachine(with: idleAlwaysGlance(idleText: "空闲"))
    _ = m.toggleFromStripTap()
    #expect(m.open == true)

    _ = m.receiveGlance(idleAlwaysGlance(idleText: ""))
    #expect(m.open == false)
    #expect(m.isExpanded == false)
  }

  @Test func hoverIntentOpensAfterDwellAndCloseGraceCollapsesAfterExit() {
    var m = visibleMachine()

    let enterEffects = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.pointerInside == true)
    #expect(m.stripHovered == true)
    #expect(m.ignoresMouseEvents == false)
    #expect(m.hoverIntentPending == true)
    #expect(enterEffects == [
      .animateStripHovered(true),
      .scheduleTimer(.hoverIntent, delay: IslandLayout.hoverIntentDelay),
    ])

    let openEffects = m.hoverIntentFired(dragging: false)
    #expect(m.open == true)
    #expect(m.hoverIntentPending == false)
    #expect(openEffects == [.performHaptic(.alignment), .animateOpen(true), .syncPointerHover])

    // Pointer leaves: starts close grace timer without collapsing immediately.
    let leaveEffects = m.pointerChanged(inside: false, dragging: false, screenAvailable: true)
    #expect(m.open == true)
    #expect(m.stripHovered == false)
    #expect(m.ignoresMouseEvents == true)
    #expect(m.closeGracePending == true)
    #expect(leaveEffects == [
      .animateStripHovered(false),
      .scheduleTimer(.closeGrace, delay: IslandLayout.closeGraceDelay),
    ])

    // Re-entering before grace fires cancels close and keeps island open.
    let reenterEffects = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.closeGracePending == false)
    #expect(m.open == true)
    #expect(reenterEffects == [.cancelTimer(.closeGrace), .animateStripHovered(true)])
    #expect(m.closeGraceFired().isEmpty)

    // Leave again and let close grace expire.
    _ = m.pointerChanged(inside: false, dragging: false, screenAvailable: true)
    let closeEffects = m.closeGraceFired()
    #expect(m.open == false)
    #expect(m.closeGracePending == false)
    #expect(closeEffects == [.animateOpen(false), .syncPointerHover])
  }

  @Test func hoverIntentIgnoredWhenDraggingOrPointerLeft() {
    var m = visibleMachine()
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.hoverIntentPending == true)

    // Dragging when timer fires suppresses opening.
    let dragFired = m.hoverIntentFired(dragging: true)
    #expect(dragFired.isEmpty)
    #expect(m.open == false)
    #expect(m.hoverIntentPending == false)

    // Leaving before dwell fires cancels hover intent.
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    let leaveEffects = m.pointerChanged(inside: false, dragging: false, screenAvailable: true)
    #expect(leaveEffects == [.cancelTimer(.hoverIntent), .animateStripHovered(false)])
    #expect(m.hoverIntentFired(dragging: false).isEmpty)
  }

  @Test func draggingAcrossClosedIslandDoesNotHijackMouse() {
    var m = visibleMachine()
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.ignoresMouseEvents == false)
    #expect(m.hoverIntentPending == true)

    let dragEffects = m.pointerChanged(inside: true, dragging: true, screenAvailable: true)
    #expect(m.ignoresMouseEvents == true)
    #expect(m.pointerInside == false)
    #expect(m.stripHovered == false)
    #expect(m.hoverIntentPending == false)
    #expect(dragEffects == [.cancelTimer(.hoverIntent), .animateStripHovered(false)])
  }

  @Test func stripTapTogglesAndSuppressesPassiveReopenUntilPointerExits() {
    var m = visibleMachine()
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)

    // Tap while closed -> cancels pending hover intent, opens with haptic.
    let openEffects = m.toggleFromStripTap()
    #expect(m.open == true)
    #expect(m.suppressedUntilPointerExit == false)
    #expect(openEffects == [.cancelTimer(.hoverIntent), .performHaptic(.alignment), .animateOpen(true), .syncPointerHover])

    // Tap while open -> closes with haptic and suppresses passive re-open.
    let closeEffects = m.toggleFromStripTap()
    #expect(m.open == false)
    #expect(m.suppressedUntilPointerExit == true)
    #expect(closeEffects == [.performHaptic(.alignment), .animateOpen(false), .syncPointerHover])

    // Moving pointer while still inside does NOT schedule hoverIntent.
    let stayEffects = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(stayEffects.isEmpty)
    #expect(m.hoverIntentPending == false)

    // Leaving clears suppression; re-entering can auto-open again.
    _ = m.pointerChanged(inside: false, dragging: false, screenAvailable: true)
    #expect(m.suppressedUntilPointerExit == false)

    let reenterEffects = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.hoverIntentPending == true)
    #expect(reenterEffects.contains(.scheduleTimer(.hoverIntent, delay: IslandLayout.hoverIntentDelay)))
  }

  @Test func stripTapIsNoOpWhenNoOpenLines() {
    var m = visibleMachine(with: idleAlwaysGlance(idleText: ""))
    #expect(m.toggleFromStripTap().isEmpty)
    #expect(m.open == false)
  }

  @Test func selectingRowEmitsOpenCommandCollapsesAndSuppressesReopen() {
    var m = visibleMachine()
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    _ = m.hoverIntentFired(dragging: false)
    #expect(m.open == true)

    let effects = m.selectRow(issue: "issue-42")
    #expect(m.open == false)
    #expect(m.pointerInside == false)
    #expect(m.stripHovered == false)
    #expect(m.suppressedUntilPointerExit == true)
    #expect(m.ignoresMouseEvents == true)
    #expect(effects == [
      .performHaptic(.generic),
      .emitOpenIssue("issue-42"),
      .animateStripHovered(false),
      .animateOpen(false),
      .syncPointerHover,
    ])

    // Pointer still sitting over the collapsed pill does not immediately schedule hoverIntent.
    let afterClickHover = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    #expect(m.hoverIntentPending == false)
    #expect(afterClickHover == [.animateStripHovered(true)])
  }

  @Test func unavailableScreenReleasesMouseCaptureAndStartsCloseGraceIfOpen() {
    var m = visibleMachine()
    _ = m.pointerChanged(inside: true, dragging: false, screenAvailable: true)
    _ = m.hoverIntentFired(dragging: false)
    #expect(m.open == true)
    #expect(m.ignoresMouseEvents == false)

    let lostScreen = m.pointerChanged(inside: true, dragging: false, screenAvailable: false)
    #expect(m.ignoresMouseEvents == true)
    #expect(m.pointerInside == false)
    #expect(m.closeGracePending == true)
    #expect(lostScreen == [.animateStripHovered(false), .scheduleTimer(.closeGrace, delay: IslandLayout.closeGraceDelay)])
  }

  @Test func clickingOverflowFooterEmitsOpenInboxAndCollapses() {
    var m = visibleMachine()
    _ = m.toggleFromStripTap()
    #expect(m.open == true)

    let effects = m.selectRow(issue: "inbox")
    #expect(m.open == false)
    #expect(effects.contains(.emitOpenIssue("inbox")))
    #expect(openLine(issue: "inbox") == #"{"open":"inbox"}"#)
  }
}
