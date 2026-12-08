import CoreGraphics
import Testing

@testable import IslandCore

@Suite struct Messages {
  @Test func readsLegacyGlanceLineWithGracefulDefaults() {
    let line = #"{"glance":{"working":2,"waiting":1,"strip":{"working":"2 在干","waiting":"1 等你"},"rows":[{"issue":"i1","number":41,"title":"修登录页","doing":"阿狐 · 跑测试","tone":"working"}]}}"#
    let decoded = glance(fromLine: line)
    #expect(
      decoded
        == Glance(working: 2, waiting: 1, strip: Strip(working: "2 在干", waiting: "1 等你"), rows: [IslandRow(issue: "i1", number: 41, title: "修登录页", doing: "阿狐 · 跑测试", tone: .working)])
    )
    #expect(decoded?.compactStyle == .avatarsAndAction)
    #expect(decoded?.triggerMode == .activeOrWaiting)
    #expect(decoded?.rows.first?.activityKind == .working)
    #expect(decoded?.rows.first?.activityDetail == "阿狐 · 跑测试")
    #expect(decoded?.rows.first?.showRuntimeBadge == true)
  }

  @Test func readsEnrichedGlanceLineWithAvatarAndLiveActivity() {
    let line = #"{"glance":{"working":1,"waiting":1,"strip":{"working":"1 在干","waiting":"1 等你"},"compactStyle":"countDots","triggerMode":"always","rows":[{"issue":"i9","number":9,"title":"修复灵动岛","doing":"阿狐 · 正在编辑 island.rs","tone":"working","agentId":"fox","agentName":"阿狐","agentCode":"W-01","avatarPath":"/tmp/avatar-frontend.png","runtimeIconPath":"/tmp/claude.png","activityKind":"editing","activityDetail":"正在编辑 island.rs","sinceMs":1700000000000,"needsHuman":false,"ringTone":"leaf","showRuntimeBadge":true}]}}"#
    let decoded = glance(fromLine: line)
    #expect(decoded?.compactStyle == .countDots)
    #expect(decoded?.triggerMode == .always)
    let row = decoded?.rows.first
    #expect(row?.agentId == "fox")
    #expect(row?.agentName == "阿狐")
    #expect(row?.agentCode == "W-01")
    #expect(row?.avatarPath == "/tmp/avatar-frontend.png")
    #expect(row?.runtimeIconPath == "/tmp/claude.png")
    #expect(row?.activityKind == .editing)
    #expect(row?.activityDetail == "正在编辑 island.rs")
    #expect(row?.sinceMs == 1_700_000_000_000)
    #expect(row?.needsHuman == false)
    #expect(row?.ringTone == "leaf")
    #expect(row?.showRuntimeBadge == true)
  }

  @Test func skipsWhatItDoesNotKnow() {
    #expect(glance(fromLine: "not json") == nil)
    #expect(glance(fromLine: #"{"hello":1}"#) == nil)
    #expect(glance(fromLine: #"{"glance":{"working":1,"waiting":0,"strip":{"working":"1 在干","waiting":""},"rows":[{"issue":"i1","number":1,"title":"x","doing":"","tone":"napping"}]}}"#) == nil)
  }

  @Test func regressionAnIdleAlwaysIslandOpensOneLineOnHover() {
    let idle = #"{"glance":{"working":0,"waiting":0,"strip":{"working":"0 在干","waiting":"0 等你","idle":"现在没有在跑的工单"},"triggerMode":"always","rows":[]}}"#
    let decoded = glance(fromLine: idle)
    #expect(decoded?.strip.idle == "现在没有在跑的工单")
    #expect(decoded?.openLines == 1)
    let withoutIdle = #"{"glance":{"working":0,"waiting":0,"strip":{"working":"0 在干","waiting":"0 等你"},"rows":[]}}"#
    #expect(glance(fromLine: withoutIdle)?.openLines == 0)
  }

  @Test func asksToOpenAnIssue() {
    #expect(openLine(issue: #"i"1"#) == #"{"open":"i\"1"}"#)
    #expect(openLine(issue: "inbox") == #"{"open":"inbox"}"#)
  }

  @Test func decodesScreenPolicyAndLocalizedLabels() {
    let line = #"{"glance":{"working":1,"waiting":1,"screenPolicy":"primary","strip":{"working":"1 working","waiting":"1 waiting","ctaWaiting":"Decide","ctaStuck":"Handle","overflow":"+{n} more"},"rows":[{"issue":"i1","number":1,"title":"Fix","doing":"Needs input","tone":"waiting","ctaLabel":"Review"}]}}"#
    let decoded = glance(fromLine: line)
    #expect(decoded?.screenPolicy == .primary)
    #expect(decoded?.strip.ctaWaiting == "Decide")
    #expect(decoded?.strip.ctaStuck == "Handle")
    #expect(decoded?.strip.overflow == "+{n} more")
    #expect(decoded?.rows.first?.ctaLabel == "Review")
  }
}

@Suite struct Placement {
  // A 14-inch MacBook Pro: 1512 × 982 points, a 185-point notch 32 points tall.
  let laptop = CGRect(x: 0, y: 0, width: 1512, height: 982)

  @Test func findsTheNotchBetweenTheMenuBarsParts() {
    #expect(IslandLayout.notch(frame: laptop, topInset: 32, leftWidth: 663.5, rightWidth: 663.5) == CGRect(x: 663.5, y: 950, width: 185, height: 32))
    #expect(IslandLayout.notch(frame: laptop, topInset: 0, leftWidth: 0, rightWidth: 0) == nil)
  }

  @Test func growsOutOfTheNotch() {
    let notch = CGRect(x: 663.5, y: 950, width: 185, height: 32)
    let s = ScreenShape(frame: laptop, notch: notch, menuBarHeight: 32)
    let closed = IslandLayout.frame(on: s, open: false, rows: 3)
    #expect(closed.width == 185 + 2 * IslandLayout.wing)
    #expect(closed.maxY == 982 && closed.height == 32)
    #expect(abs(closed.midX - notch.midX) <= 0.5)
    let open = IslandLayout.frame(on: s, open: true, rows: 3)
    #expect(open.width == IslandLayout.openWidth)
    #expect(open.maxY == 982 && open.height == 32 + 10 + 3 * IslandLayout.rowHeight + 10)
  }

  @Test func hangsATabFromAMenuBarWithoutANotch() {
    let screen = CGRect(x: 1512, y: 0, width: 2560, height: 1440)
    let s = ScreenShape(frame: screen, notch: nil, menuBarHeight: 24)
    let closed = IslandLayout.frame(on: s, open: false, rows: 2)
    #expect(closed == CGRect(x: 1512 + 1280 - IslandLayout.tabWidth / 2, y: 1416, width: IslandLayout.tabWidth, height: 24))
    let minimal = IslandLayout.frame(on: s, open: false, rows: 2, compactStyle: .minimalBar)
    #expect(minimal.width == IslandLayout.minimalTabWidth)
  }

  @Test func opensOneLineTallForTheIdleLine() {
    let notch = CGRect(x: 663.5, y: 950, width: 185, height: 32)
    let s = ScreenShape(frame: laptop, notch: notch, menuBarHeight: 32)
    let open = IslandLayout.frame(on: s, open: true, rows: 1, compactStyle: .minimalBar)
    #expect(open.width == IslandLayout.openWidth)
    #expect(open.height == 32 + 10 + IslandLayout.rowHeight + 10)
  }

  @Test func showsSixRowsAtMost() {
    let s = ScreenShape(frame: laptop, notch: nil, menuBarHeight: 24)
    #expect(IslandLayout.frame(on: s, open: true, rows: 9).height == IslandLayout.frame(on: s, open: true, rows: 6).height)
    #expect(IslandLayout.frame(on: s, open: true, rows: 0).height == 24)
    #expect(
      IslandLayout.frame(on: s, open: true, rows: 6, hasOverflow: true).height
        == IslandLayout.frame(on: s, open: true, rows: 6).height + IslandLayout.overflowFooterHeight
    )
  }

  @Test func hitFrameIncludesTopBezelAndNotchEdge() {
    let notch = CGRect(x: 663.5, y: 950, width: 185, height: 32)
    let s = ScreenShape(frame: laptop, notch: notch, menuBarHeight: 32)
    let closed = IslandLayout.frame(on: s, open: false, rows: 2)
    let hit = IslandLayout.hitFrame(for: closed, on: s, open: false)
    #expect(hit.contains(CGPoint(x: notch.midX, y: laptop.maxY)))
    #expect(hit.contains(CGPoint(x: closed.minX, y: closed.minY)))
    #expect(!hit.contains(CGPoint(x: 100, y: 100)))
  }

  @Test func compactAvatarsPrioritizeWorkingAgentsOverUnassignedWaitingRows() {
    let unassignedReview = IslandRow(issue: "i1", number: 1, title: "[发版] 待验收", doing: "等你验收", tone: .waiting)
    let workingFox = IslandRow(
      issue: "i2",
      number: 2,
      title: "修灵动岛",
      doing: "阿狐 · 编辑中",
      tone: .working,
      agentId: "fox-1",
      agentName: "阿狐",
      avatarPath: "/tmp/avatar-frontend.png"
    )
    let workingFoxSecond = IslandRow(
      issue: "i3",
      number: 3,
      title: "补测试",
      doing: "阿狐 · 跑测试",
      tone: .working,
      agentId: "fox-1",
      agentName: "阿狐",
      avatarPath: "/tmp/avatar-frontend.png"
    )
    let waitingOwl = IslandRow(
      issue: "i4",
      number: 4,
      title: "等你拍板",
      doing: "猫头鹰 · 等你回答",
      tone: .waiting,
      agentId: "owl-1",
      agentName: "猫头鹰",
      avatarPath: "/tmp/avatar-reviewer.png"
    )
    let picked = IslandLayout.compactAvatars(from: [unassignedReview, waitingOwl, workingFox, workingFoxSecond], limit: 2)
    #expect(picked.map(\.issue) == ["i2", "i4"])
  }

  @Test func overflowCountUsesTotalTrackedItemsBeyondMaxRows() {
    let rows = (1...6).map { IslandRow(issue: "i\($0)", number: $0, title: "Row \($0)", doing: "Working", tone: .working) }
    let glance = Glance(working: 2, waiting: 15, strip: Strip(working: "2", waiting: "15"), rows: rows)
    #expect(IslandLayout.overflowCount(for: glance) == 11)
  }

  @Test func canvasFrameFullyContainsMaxExpandedPillAndAnchorsToTopBezel() {
    let notch = CGRect(x: 663.5, y: 950, width: 185, height: 32)
    let s = ScreenShape(frame: laptop, notch: notch, menuBarHeight: 32)
    let maxOpen = IslandLayout.frame(on: s, open: true, rows: IslandLayout.maxRows, hasOverflow: true)
    let canvas = IslandLayout.canvasFrame(on: s)
    #expect(canvas.maxY == laptop.maxY)
    #expect(abs(canvas.midX - notch.midX) <= 0.5)
    #expect(canvas.width == maxOpen.width + 2 * IslandLayout.canvasHorizontalBleed)
    #expect(canvas.height == maxOpen.height + IslandLayout.canvasBottomBleed)
    #expect(canvas.contains(maxOpen))
  }

  @Test func autoHiddenMenuBarUsesCompactStripAndNonIntrusiveLevelWhenClosed() {
    let external = CGRect(x: 0, y: 0, width: 2560, height: 1440)
    let autoHide = ScreenShape(frame: external, notch: nil, menuBarHeight: 0)
    #expect(autoHide.hasAutoHiddenMenuBar == true)
    #expect(IslandLayout.stripHeight(autoHide) == IslandLayout.autoHideStripHeight)
    #expect(IslandLayout.usesNonIntrusiveWindowLevel(for: autoHide, open: false) == true)
    #expect(IslandLayout.usesNonIntrusiveWindowLevel(for: autoHide, open: true) == false)

    let visibleMenu = ScreenShape(frame: external, notch: nil, menuBarHeight: 25)
    #expect(visibleMenu.hasAutoHiddenMenuBar == false)
    #expect(IslandLayout.stripHeight(visibleMenu) == 25)
    #expect(IslandLayout.usesNonIntrusiveWindowLevel(for: visibleMenu, open: false) == false)

    let notched = ScreenShape(frame: laptop, notch: CGRect(x: 663.5, y: 950, width: 185, height: 32), menuBarHeight: 0)
    #expect(notched.hasAutoHiddenMenuBar == false)
    #expect(IslandLayout.stripHeight(notched) == 32)
    #expect(IslandLayout.usesNonIntrusiveWindowLevel(for: notched, open: false) == false)
  }

  @Test func screenSelectorHonorsBuiltinActiveAndPrimaryPolicies() {
    let candidates = [
      ScreenCandidate(id: "ext-primary", isBuiltin: false, isMain: false, isPrimary: true),
      ScreenCandidate(id: "ext-active", isBuiltin: false, isMain: true, isPrimary: false),
      ScreenCandidate(id: "laptop-builtin", isBuiltin: true, isMain: false, isPrimary: false, hasNotch: true),
    ]
    #expect(ScreenSelector.selectIndex(from: candidates, policy: .primary) == 0)
    #expect(ScreenSelector.selectIndex(from: candidates, policy: .active) == 1)
    #expect(ScreenSelector.selectIndex(from: candidates, policy: .builtin) == 2)
    #expect(ScreenSelector.selectIndex(from: [], policy: .active) == nil)

    // Precedence: glance > CLI > env > default .active
    #expect(ScreenSelector.resolvePolicy(glancePolicy: .builtin, cliPolicy: "primary", envPolicy: "active") == .builtin)
    #expect(ScreenSelector.resolvePolicy(glancePolicy: nil, cliPolicy: "primary", envPolicy: "builtin") == .primary)
    #expect(ScreenSelector.resolvePolicy(glancePolicy: nil, cliPolicy: nil, envPolicy: "builtin") == .builtin)
    #expect(ScreenSelector.resolvePolicy(glancePolicy: nil, cliPolicy: "invalid", envPolicy: "  ") == .active)
  }
}

@Suite struct Transitions {
  private func sampleRow(
    id: String = "i1",
    tone: Tone = .working,
    kind: ActivityKind = .editing,
    detail: String = "正在编辑 island.rs",
    sinceMs: Int64? = nil,
    name: String? = "阿狐"
  ) -> IslandRow {
    IslandRow(
      issue: id,
      number: 1,
      title: "Fix",
      doing: detail,
      tone: tone,
      agentName: name,
      activityKind: kind,
      activityDetail: detail,
      sinceMs: sinceMs
    )
  }

  @Test func detectsUrgentArrivalAndStuckEscalation() {
    let working = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [sampleRow(id: "i1", tone: .working)])
    let withWaiting = Glance(
      working: 1,
      waiting: 1,
      strip: Strip(working: "1", waiting: "1"),
      rows: [sampleRow(id: "i2", tone: .waiting, kind: .asking, detail: "等你回答"), sampleRow(id: "i1", tone: .working)]
    )
    #expect(GlanceDiff.pulse(from: working, to: withWaiting) == .urgentArrived(.waiting))

    let withStuck = Glance(
      working: 1,
      waiting: 2,
      strip: Strip(working: "1", waiting: "2"),
      rows: [sampleRow(id: "i3", tone: .stuck, kind: .error, detail: "受阻"), sampleRow(id: "i2", tone: .waiting), sampleRow(id: "i1", tone: .working)]
    )
    #expect(GlanceDiff.pulse(from: withWaiting, to: withStuck) == .urgentArrived(.stuck))
  }

  @Test func detectsWorkStartActivityShiftAndAllClear() {
    let idle = Glance.empty
    let working1 = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [sampleRow(id: "i1", kind: .editing, detail: "编辑 A")])
    let working2 = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [sampleRow(id: "i1", kind: .runningCmd, detail: "运行 test")])

    #expect(GlanceDiff.pulse(from: idle, to: working1) == .workStarted)
    #expect(GlanceDiff.pulse(from: working1, to: working1) == .none)
    #expect(GlanceDiff.pulse(from: working1, to: working2) == .activityChanged(.runningCmd))
    #expect(GlanceDiff.pulse(from: working2, to: idle) == .allClear)
  }

  @Test func formatsElapsedMonogramsAndTimerCadence() {
    #expect(GlanceDiff.formatElapsed(-5) == "0s")
    #expect(GlanceDiff.formatElapsed(42) == "42s")
    #expect(GlanceDiff.formatElapsed(125) == "2m")
    #expect(GlanceDiff.formatElapsed(3600) == "1h")
    #expect(GlanceDiff.formatElapsed(3900) == "1h5m")

    #expect(GlanceDiff.agentMonogram(for: sampleRow(name: "  fox ")) == "F")
    #expect(GlanceDiff.agentMonogram(for: sampleRow(name: "阿狐")) == "阿")
    #expect(GlanceDiff.agentMonogram(for: sampleRow(name: "   ")) == nil)

    let nowMs: Int64 = 1_000_000
    let fresh = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [sampleRow(sinceMs: nowMs - 15_000)])
    let old = Glance(working: 1, waiting: 0, strip: Strip(working: "1", waiting: ""), rows: [sampleRow(sinceMs: nowMs - 180_000)])
    #expect(GlanceDiff.needsFastTimer(for: fresh, nowMs: nowMs) == true)
    #expect(GlanceDiff.needsFastTimer(for: old, nowMs: nowMs) == false)
  }
}
