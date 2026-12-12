import CoreGraphics
import Foundation
import Testing

@testable import IslandCore

@Suite struct IslandPresentationTests {
  private func makeRow(
    id: String,
    tone: Tone = .working,
    kind: ActivityKind = .editing,
    detail: String = "正在编辑",
    agentId: String? = nil,
    agentName: String? = "阿狐",
    avatarPath: String? = nil,
    sinceMs: Int64? = nil
  ) -> IslandRow {
    IslandRow(
      issue: id,
      number: 1,
      title: "Issue \(id)",
      doing: detail,
      tone: tone,
      agentId: agentId,
      agentName: agentName,
      avatarPath: avatarPath,
      activityKind: kind,
      activityDetail: detail,
      sinceMs: sinceMs
    )
  }

  @Test func pulseSpecMapsEveryTransitionAndRespectsReduceMotion() {
    #expect(IslandPulseSpec.resolve(for: .none, reduceMotion: false) == nil)
    #expect(IslandPulseSpec.resolve(for: .urgentArrived(.stuck), reduceMotion: true) == nil)
    #expect(
      IslandPulseSpec.resolve(for: .urgentArrived(.stuck), reduceMotion: false)
        == .elastic(stretch: 13, tone: .stuck, glow: 1.0, holdDuration: 0.24, glowDecay: 1.1)
    )
    #expect(
      IslandPulseSpec.resolve(for: .workStarted, reduceMotion: false)
        == .elastic(stretch: 7, tone: .working, glow: 0.68, holdDuration: 0.20, glowDecay: 0.8)
    )
    #expect(
      IslandPulseSpec.resolve(for: .activityChanged(.runningCmd), reduceMotion: false)
        == .activityBump(duration: 0.16)
    )
    #expect(
      IslandPulseSpec.resolve(for: .allClear, reduceMotion: false)
        == .elastic(stretch: 4, tone: .working, glow: 0.82, holdDuration: 0.18, glowDecay: 0.95)
    )
  }

  @Test func alertTonePrioritizesStuckOverWaitingAndFallsBackWhenRowsEmpty() {
    let workingOnly = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [makeRow(id: "i1", tone: .working)])
    #expect(IslandPresentation.resolveAlertTone(for: workingOnly) == nil)

    let waitingAndStuck = Glance(
      working: 0,
      waiting: 2,
      strip: Strip(working: "", waiting: "2"),
      rows: [makeRow(id: "i1", tone: .waiting), makeRow(id: "i2", tone: .stuck)]
    )
    #expect(IslandPresentation.resolveAlertTone(for: waitingAndStuck) == .stuck)

    let waitingCountWithoutNonWorkingRow = Glance(
      working: 1,
      waiting: 1,
      strip: Strip(working: "1", waiting: "1"),
      rows: [makeRow(id: "i1", tone: .working)]
    )
    #expect(IslandPresentation.resolveAlertTone(for: waitingCountWithoutNonWorkingRow) == .waiting)
  }

  @Test func geometryAuraAndRimReflectExpandedHoverAndPulseState() {
    let glance = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [makeRow(id: "i1")])

    let closed = IslandPresentation(
      glance: glance,
      open: false,
      stripHovered: false,
      stripHeight: 32,
      pillWidth: 300,
      pulseStretch: 10,
      pulseGlowStrength: 0.5
    )
    #expect(closed.isExpanded == false)
    #expect(closed.bodyWidth == 310)
    #expect(closed.earRadius == IslandLayout.closedEarRadius)
    #expect(closed.shapeWidth == 310 + 2 * IslandLayout.closedEarRadius)
    #expect(closed.rimBaseOpacity == 0.12)
    #expect(closed.rimPulseBoost == 0.13)
    #expect(closed.auraIntensity == 0.12)
    #expect(closed.shouldAnimateAura == true)

    let expanded = IslandPresentation(
      glance: glance,
      open: true,
      stripHovered: true,
      stripHeight: 32,
      pillWidth: 440,
      pulseStretch: 10,
      pulseGlowStrength: 0,
      reduceMotion: false,
      snapshotMode: true
    )
    #expect(expanded.isExpanded == true)
    // Pulse stretch is ignored when expanded.
    #expect(expanded.bodyWidth == 440)
    #expect(expanded.earRadius == IslandLayout.openEarRadius)
    #expect(expanded.bottomRadius == 20)
    #expect(expanded.auraIntensity == 0.04)
    #expect(expanded.shouldAnimateAura == false)
    #expect(expanded.rimBaseOpacity == 0.22)
  }

  @Test func expandedContentSlicesRowsAndHandlesIdleAndOverflow() {
    let idle = Glance(working: 0, waiting: 0, strip: Strip(working: "0", waiting: "", idle: "田里安静"), rows: [], triggerMode: .always)
    let idlePres = IslandPresentation(glance: idle, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)
    #expect(idlePres.expandedContent == .idle(message: "田里安静"))

    let eightRows = (1...8).map { makeRow(id: "i\($0)") }
    let busy = Glance(working: 8, waiting: 2, strip: Strip(working: "8", waiting: "2"), rows: eightRows)
    let closedPres = IslandPresentation(glance: busy, open: false, stripHovered: false, stripHeight: 32, pillWidth: 300)
    #expect(closedPres.expandedContent == .collapsed)

    let openPres = IslandPresentation(glance: busy, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)
    #expect(openPres.expandedContent == .rows(visible: Array(eightRows.prefix(IslandLayout.maxRows)), overflow: 4))
  }

  @Test func stripWingsHandleAvatarsActivityAlertAndFallbacks() {
    // Idle with empty working label falls back to "0" and shows idleDot when collapsed, empty when expanded.
    let idle = Glance(working: 0, waiting: 0, strip: Strip(working: "", waiting: "", idle: "安静"), rows: [], triggerMode: .always)
    let idleClosed = IslandPresentation(glance: idle, open: false, stripHovered: false, stripHeight: 32, pillWidth: 250)
    #expect(idleClosed.avatarCluster == .idle(label: "0"))
    #expect(idleClosed.rightWing == .idleDot)
    #expect(idleClosed.minimalBar.trailing == .none)

    let idleOpen = IslandPresentation(glance: idle, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)
    #expect(idleOpen.rightWing == .empty)

    // Working lead row: collapsed prefers activityDetail, expanded prefers strip.working.
    let lead = makeRow(id: "i1", detail: "运行单测", agentId: "a1", avatarPath: "/tmp/a1.png")
    let second = makeRow(id: "i2", detail: "写文档", agentId: "a2", avatarPath: "/tmp/a2.png")
    let third = makeRow(id: "i3", detail: "查日志", agentId: "a3")
    let working = Glance(working: 3, waiting: 0, strip: Strip(working: "3 在干", waiting: ""), rows: [lead, second, third])

    let wClosed = IslandPresentation(glance: working, open: false, stripHovered: false, stripHeight: 32, pillWidth: 300)
    #expect(wClosed.avatarCluster == .avatars(shown: [lead, second], extraCount: 1, overlap: -5))
    #expect(wClosed.rightWing == .activity(row: lead, label: "运行单测"))
    #expect(wClosed.minimalBar.isWorking == true)
    #expect(wClosed.minimalBar.totalCount == 3)
    #expect(wClosed.minimalBar.trailing == .workingDot)

    let wOpen = IslandPresentation(glance: working, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)
    #expect(wOpen.avatarCluster == .avatars(shown: [lead, second], extraCount: 1, overlap: -3))
    #expect(wOpen.rightWing == .activity(row: lead, label: "3 在干"))

    // Waiting row with empty strip.waiting falls back to count string.
    let stuck = makeRow(id: "i9", tone: .stuck, detail: "编译失败")
    let alerted = Glance(working: 1, waiting: 2, strip: Strip(working: "1", waiting: ""), rows: [lead, stuck])
    let aClosed = IslandPresentation(glance: alerted, open: false, stripHovered: false, stripHeight: 32, pillWidth: 300)
    #expect(aClosed.rightWing == .alert(tone: .stuck, label: "2"))
    #expect(aClosed.minimalBar.trailing == .alert(.stuck))
  }

  @Test func countDotsCapsAtFourAndRefreshCadenceAdaptsToRowAge() {
    let nowMs: Int64 = 1_000_000
    let fiveRows = (1...5).map { makeRow(id: "i\($0)", sinceMs: nowMs - 10_000) }
    let glance = Glance(working: 5, waiting: 1, strip: Strip(working: "5", waiting: "1"), rows: fiveRows)
    let pres = IslandPresentation(glance: glance, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)

    #expect(pres.countDots.rows.count == 4)
    #expect(pres.countDots.waitingLabel == "1")
    #expect(IslandPresentation.refreshCadence(for: glance, nowMs: nowMs, snapshotMode: false) == 1)
    #expect(IslandPresentation.refreshCadence(for: glance, nowMs: nowMs, snapshotMode: true) == 15)
    #expect(IslandPresentation.refreshCadence(for: glance, nowMs: nowMs + 120_000, snapshotMode: false) == 15)
  }

  @Test func pillMetricsAndSnapshotRenderSizeCombineLayoutCorrectly() {
    let laptop = CGRect(x: 0, y: 0, width: 1512, height: 982)
    let notch = CGRect(x: 663.5, y: 950, width: 185, height: 32)
    let shape = ScreenShape(frame: laptop, notch: notch, menuBarHeight: 32)
    let glance = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [makeRow(id: "i1")])

    let metrics = IslandLayout.pillMetrics(on: shape, glance: glance, open: true)
    #expect(metrics.notchWidth == 185)
    #expect(metrics.stripHeight == 32)
    #expect(metrics.pillFrame == IslandLayout.frame(on: shape, open: true, rows: 1))
    #expect(metrics.canvasFrame == IslandLayout.canvasFrame(on: shape))
    #expect(metrics.hitFrame == IslandLayout.hitFrame(for: metrics.pillFrame, on: shape, open: true))

    let openRender = IslandLayout.snapshotRenderSize(for: metrics.pillFrame, open: true, stripHeight: metrics.stripHeight)
    #expect(openRender.width == metrics.pillFrame.width + (IslandLayout.openEarRadius + 14) * 2)
    #expect(openRender.height == metrics.pillFrame.height + 22)
  }

  @Test func localizesCTAAndOverflowLabelsForChineseEnglishAndHostOverrides() {
    let waitingRow = makeRow(id: "w1", tone: .waiting, kind: .asking, detail: "Waiting on you")
    let stuckRow = makeRow(id: "s1", tone: .stuck, kind: .error, detail: "Needs attention")

    // English glance (no CJK in strip)
    let enGlance = Glance(
      working: 1,
      waiting: 2,
      strip: Strip(working: "1 working", waiting: "2 waiting", idle: "Quiet courtyard"),
      rows: [waitingRow, stuckRow]
    )
    #expect(IslandPresentation.prefersChinese(for: enGlance) == false)
    #expect(IslandPresentation.ctaLabel(for: waitingRow, in: enGlance) == "Decide")
    #expect(IslandPresentation.ctaLabel(for: stuckRow, in: enGlance) == "Handle")
    #expect(IslandPresentation.overflowLabel(count: 3, in: enGlance) == "+3 more")

    // Chinese glance
    let zhGlance = Glance(
      working: 1,
      waiting: 2,
      strip: Strip(working: "1 在忙", waiting: "2 待定", idle: "小院静悄悄"),
      rows: [waitingRow, stuckRow]
    )
    #expect(IslandPresentation.prefersChinese(for: zhGlance) == true)
    #expect(IslandPresentation.ctaLabel(for: waitingRow, in: zhGlance) == "去拍板")
    #expect(IslandPresentation.ctaLabel(for: stuckRow, in: zhGlance) == "去处理")
    #expect(IslandPresentation.overflowLabel(count: 3, in: zhGlance) == "还有 +3 项")

    // Explicit host overrides take precedence over fallback
    var customRow = waitingRow
    customRow.ctaLabel = "Approve"
    let hostGlance = Glance(
      working: 1,
      waiting: 2,
      strip: Strip(working: "1 working", waiting: "2 waiting", ctaWaiting: "Confirm", ctaStuck: "Fix now", overflow: "{n} more in inbox"),
      rows: [customRow, stuckRow]
    )
    #expect(IslandPresentation.ctaLabel(for: customRow, in: hostGlance) == "Approve")
    #expect(IslandPresentation.ctaLabel(for: waitingRow, in: hostGlance) == "Confirm")
    #expect(IslandPresentation.ctaLabel(for: stuckRow, in: hostGlance) == "Fix now")
    #expect(IslandPresentation.overflowLabel(count: 4, in: hostGlance) == "4 more in inbox")
  }

  @Test func derivesVoiceOverAccessibilityStringsForStripRowsAndOverflow() {
    let rows = (1...8).map { makeRow(id: "i\($0)", tone: $0 == 1 ? .waiting : .working, detail: $0 == 1 ? "Waiting on you" : "Working") }
    let enGlance = Glance(
      working: 7,
      waiting: 1,
      strip: Strip(working: "7 working", waiting: "1 waiting"),
      rows: rows
    )
    let closed = IslandPresentation(glance: enGlance, open: false, stripHovered: false, stripHeight: 32, pillWidth: 300)
    #expect(closed.stripAccessibilityLabel == "VibeValley Dynamic Island")
    #expect(closed.stripAccessibilityValue == "1 waiting, 7 working")
    #expect(closed.stripAccessibilityHint == "Activate to expand details")
    #expect(closed.overflowLabel == nil)

    let open = IslandPresentation(glance: enGlance, open: true, stripHovered: false, stripHeight: 32, pillWidth: 440)
    #expect(open.stripAccessibilityHint == "Activate to collapse details")
    #expect(open.overflowLabel == "+2 more")
    #expect(open.overflowAccessibilityHint == "Opens inbox in VibeValley")
    #expect(IslandPresentation.rowAccessibilityLabel(for: rows[0], in: enGlance).contains("Decide"))
    #expect(IslandPresentation.rowAccessibilityValue(for: rows[0]) == "Waiting on you")
    #expect(IslandPresentation.rowAccessibilityHint(for: enGlance) == "Opens item in VibeValley")
  }
}

extension IslandPresentationTests {
  @Test func desktopControlReservesFirstRowAndSeparatesActions() throws {
    let control = IslandRow(
      issue: "computer:stop", number: 0, title: "最近有桌面操作", doing: "桌面",
      tone: .working, activityDetail: "所有会话的键盘与鼠标输入", ctaLabel: "急停桌面操控"
    )
    let alerts = (1...7).map { makeRow(id: String($0), tone: .waiting) }
    let glance = Glance(working: 0, waiting: 7, strip: Strip(working: "", waiting: "7 待定"), rows: [control] + alerts)
    let p = IslandPresentation(glance: glance, open: true, stripHovered: false, stripHeight: 30, pillWidth: 440)
    guard case let .rows(visible, overflow) = p.expandedContent else {
      Issue.record("Missing desktop action")
      return
    }
    #expect(visible.count == 6)
    #expect(overflow == 2)
    let stop = try #require(DesktopControl(row: visible[0], in: glance))
    #expect(stop.compactAction == "急停")
    #expect(stop.row.issue != DesktopControl.details)
    #expect(stop.detailsLabel == "查看桌面操控详情")
    #expect(stop.actionHint.contains("所有会话"))
    var halted = control
    halted.issue = "computer:resume"
    let reset = try #require(DesktopControl(row: halted, in: glance))
    #expect(reset.actionHint.contains("确认"))
    #expect(!reset.isStop)
    #expect(DesktopControl(row: visible[1], in: glance) == nil)
  }
}
