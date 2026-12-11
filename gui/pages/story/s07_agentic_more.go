package story

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func stories07AgenticMore() []StorySpec {
	return []StorySpec{
		// 14. AgentTaskList
		{
			ID: "agent-task-list", Title: "Agent Task List", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AgentTaskList",
			Status: StatusReady, Summary: "Collapsible agent task checklist with vertical spine, pulsing p.Water active node, progress meter, active subagents, and edited-file chips.",
			Keywords: []string{"任务列表", "进度", "agent", "task", "list", "todo", "hud"},
			Snippet:  "chat.AgentTaskList(p, chat.AgentTaskListProps{Open: true, Working: true, Summary: sum, Todos: todos})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Expanded Card", true)
				k.Bool("working", "Working Indicator", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Expanded Card", true)
				workSig := k.Bool("working", "Working Indicator", true)
				myui.Dynamic(func() {
					chat.AgentTaskList(p, chat.AgentTaskListProps{
						SessionID: "sess_demo",
						Open:      openSig.Get(),
						Working:   workSig.Get(),
						Zh:        true,
						Summary: chat.TaskHudSummary{
							HasContent:       true,
							HasActiveWork:    true,
							TodoDone:         1,
							TodoTotal:        3,
							TodoPct:          33,
							TodoActive:       true,
							RunningSubagents: 1,
							TotalSubagents:   1,
						},
						Todos: &chat.TodoChecklist{
							DoneCount:       1,
							InProgressCount: 1,
							TotalCount:      3,
							Steps: []chat.TodoItem{
								{Title: "Merge 3 disjoint stage-1 commits", Status: "done"},
								{Title: FixtureTitle(d), Status: "in_progress"},
								{Title: "Run make check & live VDP acceptance", Status: "pending"},
							},
						},
						EditedFiles: []chat.HudEditedFileItem{
							{Path: "gui/pages/projects/chat_feed.go", Added: 9, Removed: 4},
						},
						OnExpand:   func() { openSig.Set(true) },
						OnCollapse: func() { openSig.Set(false) },
					})
				})
			},
		},
		// 15. PlanReviewCard
		{
			ID: "plan-review-card", Title: "Plan Review Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.PlanReviewCard",
			Status: StatusReady, Summary: "Pre-execution plan review card with markdown/spine steps, inline revision input, and Approve & Execute / Revise actions.",
			Keywords: []string{"计划审批", "方案", "plan", "review", "card", "approve", "revise"},
			Snippet:  "chat.PlanReviewCard(p, chat.PlanReviewCardProps{RequestID: \"plan-1\", Title: \"Implementation Plan\", Steps: steps, OnApprove: approve, OnRevise: revise})",
			Knobs: func(k *Knobs) {
				k.Bool("approved", "Approved", false)
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				appSig := k.Bool("approved", "Approved", false)
				zhSig := k.Bool("zh", "Chinese UI", false)
				revSig := myui.NewSignal("")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						chat.PlanReviewCard(p, chat.PlanReviewCardProps{
							RequestID:   "plan-story-1",
							Title:       "Agentic UI Integration Plan",
							Summary:     FixtureTitle(d),
							Approved:    appSig.Get(),
							RevisionSig: revSig,
							Zh:          zhSig.Get(),
							Steps: []chat.PlanStep{
								{Title: "Wire canonical components into Chat UI", Detail: "Preserve all existing test labels", State: chat.AgentStepDone, Files: []string{"gui/pages/projects/chat_feed.go"}},
								{Title: "Register 25 Group 07 stories", Detail: FixtureSubtitle(d), State: chat.AgentStepRunning, Files: []string{"gui/pages/story/s07_agentic.go"}},
								{Title: "Verify make check & VDP screenshots", State: chat.AgentStepPending},
							},
							OnApprove: func() bool { appSig.Set(true); last.Set("plan approved"); return true },
							OnRevise:  func(rev string) bool { last.Set("plan revise: " + rev); return true },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 16. ToolApprovalCard
		{
			ID: "tool-approval-card", Title: "Tool Approval Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ToolApprovalCard",
			Status: StatusReady, Summary: "Risk-graded tool authorization card (Low/Medium/High) with danger-tinted border on high risk, monospace command block, and Y/A/N keycaps.",
			Keywords: []string{"工具授权", "权限审批", "tool", "approval", "permission", "risk", "card"},
			Snippet:  "chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{RequestID: \"perm-1\", Tool: \"Bash\", Summary: cmd, Risk: chat.RiskHigh, OnRespond: respond})",
			Knobs: func(k *Knobs) {
				k.Enum("risk", "Risk Level", "medium", "low", "medium", "high")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				riskSig := k.Enum("risk", "Risk Level", "medium", "low", "medium", "high")
				zhSig := k.Bool("zh", "Chinese UI", false)
				denySig := myui.NewSignal("")
				expanded := myui.NewSignal(false)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						rk := chat.RiskLevel(riskSig.Get())
						cmd := "go test ./gui/components/chat/..."
						if rk == chat.RiskHigh {
							cmd = "rm -rf ./dist && git push --force origin main"
						} else if rk == chat.RiskLow {
							cmd = "git status --short"
						}
						if d == DataWorstCase {
							cmd = cmd + " # " + FixtureSubtitle(d)
						}
						chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{
							RequestID:      "perm-story-1",
							Tool:           "Bash",
							Summary:        cmd,
							Input:          `{"command":"` + cmd + `"}`,
							Risk:           rk,
							DetailExpanded: expanded.Get(),
							DenyReasonSig:  denySig,
							Zh:             zhSig.Get(),
							OnToggleExpand: func() { expanded.Set(!expanded.Peek()) },
							OnCopyDetail:   func(string) { last.Set("copied detail") },
							OnRespond:      func(dec chat.PermissionDecision, reason string) bool { last.Set(string(dec) + " " + reason); return true },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 17. AskUserCard
		{
			ID: "ask-user-card", Title: "Ask User Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AskUserCard",
			Status: StatusReady, Summary: "Interactive clarification card with 1-9 key badges, single/multi-select options, custom answer input, and Submit/Skip actions.",
			Keywords: []string{"提问", "澄清", "问卷", "ask", "user", "card", "interaction", "options"},
			Snippet:  "chat.AskUserCard(p, chat.AskUserCardProps{RequestID: \"ask-1\", Header: \"Storage\", Question: q, Options: opts, OnSubmit: submit})",
			Knobs: func(k *Knobs) {
				k.Bool("multi", "Multi Select", false)
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				multiSig := k.Bool("multi", "Multi Select", false)
				zhSig := k.Bool("zh", "Chinese UI", false)
				customSig := myui.NewSignal("")
				pickedSig := myui.NewSignal("sqlite")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						picked := map[string]bool{pickedSig.Get(): true}
						chat.AskUserCard(p, chat.AskUserCardProps{
							RequestID:      "ask-story-1",
							Header:         "Storage Backend",
							Question:       FixtureTitle(d),
							MultiSelect:    multiSig.Get(),
							AllowCustom:    true,
							Picked:         picked,
							CustomInputSig: customSig,
							Zh:             zhSig.Get(),
							Options: []chat.PromptOption{
								{ID: "sqlite", Label: "Embedded SQLite", Description: "Zero-CGo local persistence"},
								{ID: "postgres", Label: "PostgreSQL", Description: "Multi-writer server backend"},
								{ID: "memory", Label: "In-memory", Description: "Ephemeral test fixture store", Warning: "Data is cleared on exit"},
							},
							OnToggleOption: func(optID string) { pickedSig.Set(optID) },
							OnSubmit: func(_ map[string]bool, custom string) bool {
								last.Set("submitted: " + pickedSig.Peek() + " " + custom)
								return true
							},
							OnSkip: func() bool { last.Set("skipped"); return true },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 18. AgentWorkspace
		{
			ID: "agent-workspace", Title: "Agent Workspace", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AgentWorkspace",
			Status: StatusReady, Summary: "Companion agent workspace frame with segmented Files/Changes/Terminal/Preview tabs, active path breadcrumb, and body slot.",
			Keywords: []string{"工作区", "右侧面板", "agent", "workspace", "companion", "files", "changes", "terminal"},
			Snippet:  "chat.AgentWorkspace(p, chat.AgentWorkspaceProps{ActiveTab: tab.Get(), ChangesCount: 4, ActivePath: path, OnSelectTab: tab.Set, Body: body})",
			Knobs: func(k *Knobs) {
				k.Enum("tab", "Active Tab", "files", "files", "changes", "terminal", "preview")
				k.Bool("collapsed", "Collapsed", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				tabSig := k.Enum("tab", "Active Tab", "files", "files", "changes", "terminal", "preview")
				colSig := k.Bool("collapsed", "Collapsed", false)
				myui.Dynamic(func() {
					active := chat.WorkspaceTab(tabSig.Get())
					path := "gui/pages/projects/chat_feed.go"
					if d == DataWorstCase {
						path = "internal/server/gateway/very_long_directory_name/" + FixtureShortName(d) + ".go"
					}
					chat.AgentWorkspace(p, chat.AgentWorkspaceProps{
						ActiveTab:    active,
						ChangesCount: 7,
						ActivePath:   path,
						Collapsed:    colSig.Get(),
						OnSelectTab:  func(next chat.WorkspaceTab) { tabSig.Set(string(next)) },
						OnToggle:     func() { colSig.Set(!colSig.Peek()) },
						Body: func() {
							myui.Box().Style(style.Padding(12)).Children(func() {
								design.Text("Active workspace tab: "+string(active)+" — "+FixtureSubtitle(d), design.RoleMuted, p)
							})
						},
					})
				})
			},
		},
		// 19. CommandRunCard
		{
			ID: "command-run-card", Title: "Command Run Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.CommandRunCard",
			Status: StatusReady, Summary: "Unified shell command + output execution card with Shiki bash highlighting, copy actions, and file-location chips.",
			Keywords: []string{"命令执行", "终端卡片", "command", "run", "card", "bash", "shell"},
			Snippet:  "chat.CommandRunCard(chat.CommandRunCardProps{Command: \"go test ./...\", Output: out, Cwd: \"/repo\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("failed", "Failed", false)
				k.Bool("running", "Running", false)
				k.Bool("expanded", "Output Expanded", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				failSig := k.Bool("failed", "Failed", false)
				runSig := k.Bool("running", "Running", false)
				expSig := k.Bool("expanded", "Output Expanded", false)
				myui.Dynamic(func() {
					out := "ok  \tvibevalley.dev/vibevalley/gui/components/chat\t2.14s\nok  \tvibevalley.dev/vibevalley/gui/pages/story\t3.02s"
					if failSig.Get() {
						out = "--- FAIL: TestChatUI (0.12s)\n    gui/desktop/chatui_test.go:1067: element not clickable\nFAIL"
					} else if runSig.Get() {
						out = ""
					}
					cmd := "CGO_ENABLED=0 go test ./gui/components/chat/... ./gui/pages/story/..."
					if d == DataWorstCase {
						cmd = cmd + " # " + FixtureSubtitle(d)
					}
					chat.CommandRunCard(chat.CommandRunCardProps{
						Command:        cmd,
						Cwd:            "/Users/lucasay/vibevalley",
						Output:         out,
						Failed:         failSig.Get(),
						Running:        runSig.Get(),
						HasWorkspace:   true,
						OutputExpanded: expSig.Get(),
						OnCopyCommand:  func(string) {},
						OnCopyOutput:   func(string) {},
						OnToggleOutput: func() { expSig.Set(!expSig.Peek()) },
						OnOpenFile:     func(string) {},
					}, p)
				})
			},
		},
		// 20. TestResultCard
		{
			ID: "test-result-card", Title: "Test Result Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.TestResultCard",
			Status: StatusReady, Summary: "Structured test runner summary card (go test / pytest / vitest) with pass/fail/skip bar, failing test rows, and clickable stack frames.",
			Keywords: []string{"测试结果", "单测", "test", "result", "card", "pytest", "vitest", "go test"},
			Snippet:  "chat.TestResultCard(chat.TestResultCardProps{Framework: \"go test\", Passed: 42, Failed: 1, Failures: fails}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("failed", "Has Failures", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				failSig := k.Bool("failed", "Has Failures", true)
				myui.Dynamic(func() {
					props := chat.TestResultCardProps{
						Framework:  "go test",
						Passed:     48,
						Skipped:    2,
						Duration:   2450 * time.Millisecond,
						OnOpenTest:  func(chat.FailedTest) {},
						OnOpenFrame: func(chat.StackFrame) {},
					}
					if failSig.Get() {
						props.Failed = 2
						props.Failures = []chat.FailedTest{
							{Name: "TestContextQuoteDismiss", Message: "expected quote bar to unmount after click", File: "gui/components/chat/chat_test.go:412"},
							{Name: FixtureShortName(d), Message: FixtureSubtitle(d), File: "gui/desktop/chatui_test.go:1870"},
						}
					}
					chat.TestResultCard(props, p)
				})
			},
		},
		// 21. CheckpointBar
		{
			ID: "checkpoint-bar", Title: "Checkpoint Bar", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.CheckpointBar",
			Status: StatusReady, Summary: "Horizontal timeline checkpoint or context-compaction divider with saved-tokens pill, timestamp, and hover-revealed Restore button.",
			Keywords: []string{"检查点", "压缩", "checkpoint", "bar", "compacted", "restore"},
			Snippet:  "chat.CheckpointBar(chat.CheckpointBarProps{Kind: chat.CheckpointBarCompacted, Summary: \"Saved 42k tokens\", OnRestore: restore}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("kind", "Divider Kind", "checkpoint", "checkpoint", "compacted")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				kindSig := k.Enum("kind", "Divider Kind", "checkpoint", "checkpoint", "compacted")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						kd := chat.CheckpointBarKind(kindSig.Get())
						sum := "18 earlier turns · saved 42k tokens"
						if d == DataWorstCase {
							sum = FixtureSubtitle(d)
						}
						chat.CheckpointBar(chat.CheckpointBarProps{
							Kind:      kd,
							Time:      "14:28",
							Summary:   sum,
							OnRestore: func(sc chat.CheckpointScope) { last.Set("restore: " + string(sc)) },
						}, p)
					})
					lastDecision(last)
				})
			},
		},
		// 23. SubagentTraceCard
		{
			ID: "subagent-trace-card", Title: "Subagent Trace Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.SubagentTraceCard",
			Status: StatusReady, Summary: "Expandable subagent execution trace card with role/ID header, status pulse, aggregated token badge, and vertical step timeline.",
			Keywords: []string{"子智能体", "执行轨迹", "subagent", "trace", "card", "transcript"},
			Snippet:  "chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{ConversationID: \"sub-42\", Role: \"verifier\", Status: \"running\", Steps: steps})",
			Knobs: func(k *Knobs) {
				k.Enum("status", "Status", "running", "running", "done", "failed")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("status", "Status", "running", "running", "done", "failed")
				zhSig := k.Bool("zh", "Chinese UI", false)
				expSig := myui.NewSignal(true)
				myui.Dynamic(func() {
					steps := []chat.ChildStep{
						{StepIndex: 1, Kind: "tool", Content: "go test ./gui/components/chat/...", HasTokens: true, InputTokens: 1240, OutputTokens: 380},
						{StepIndex: 2, Kind: "assistant", Content: FixtureSubtitle(d), HasTokens: true, InputTokens: 980, OutputTokens: 210},
					}
					if stSig.Get() == "failed" {
						steps = append(steps, chat.ChildStep{StepIndex: 3, Kind: "error", Content: "ward guard check", Error: "file exceeds 800 lines"})
					}
					chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{
						ConversationID: "sub-42",
						Role:           "verifier",
						Status:         stSig.Get(),
						Model:          "Claude Sonnet 4.6",
						Steps:          steps,
						Expanded:       expSig,
						Zh:             zhSig.Get(),
						OnClose:        func() { expSig.Set(false) },
					})
				})
			},
		},
		// 24. ContextUsageBar
		{
			ID: "context-usage-bar", Title: "Context Usage Bar", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ContextUsageBar",
			Status: StatusReady, Summary: "Segmented context-window usage meter, amber >=80% warning banner with /compact trigger, and compact top-bar percentage pill.",
			Keywords: []string{"上下文", "用量", "配额", "context", "usage", "bar", "tokens", "compact"},
			Snippet:  "chat.ContextUsageBar(p, chat.ContextUsageBarProps{Mode: chat.ContextUsageFull, Telemetry: tel, CanCompact: true, OnCompact: compact})",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Display Mode", "full", "full", "banner", "pill")
				k.Float("pct", "Fill (%)", 84, 10, 98, 6)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Display Mode", "full", "full", "banner", "pill")
				pctSig := k.Float("pct", "Fill (%)", 84, 10, 98, 6)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						pct := int(pctSig.Get())
						used := int64(pct) * 2000
						chat.ContextUsageBar(p, chat.ContextUsageBarProps{
							Mode: chat.ContextUsageMode(modeSig.Get()),
							Telemetry: chat.TelemetrySummary{
								ContextUsed:   used,
								ContextWindow: 200_000,
								ContextPct:    pct,
								CacheHitPct:   64,
								CachedRead:    used * 6 / 10,
								UncachedInput: used * 3 / 10,
								Output:        used / 10,
							},
							Quotas: []chat.AgentQuota{
								{Label: "5h window", Ratio: 0.42, ValueLabel: "42%", ResetLabel: "Resets in 2h"},
							},
							CanCompact: true,
							Zh:         d == DataWorstCase,
							OnCompact:  func() { last.Set("triggered /compact") },
							OnToggle:   func() { last.Set("toggled telemetry") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 25. RunStatusAlert
		{
			ID: "run-status-alert", Title: "Run Status Alert", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.RunStatusAlert",
			Status: StatusReady, Summary: "Categorized runtime alert banner (rate limit with countdown, quota, network, model error) with collapsible raw detail, Settings, and Retry.",
			Keywords: []string{"运行错误", "限流", "重试", "run", "status", "alert", "error", "429", "quota"},
			Snippet:  "chat.RunStatusAlert(p, chat.RunStatusAlertProps{Seq: 1, Kind: chat.ErrorRateLimit, Summary: msg, RetryAfterSec: 12, CanRetry: true})",
			Knobs: func(k *Knobs) {
				k.Enum("kind", "Error Kind", "rate_limit", "rate_limit", "quota", "network", "model", "unknown")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				kindSig := k.Enum("kind", "Error Kind", "rate_limit", "rate_limit", "quota", "network", "model", "unknown")
				zhSig := k.Bool("zh", "Chinese UI", false)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						kd := chat.ErrorKind(kindSig.Get())
						retrySec := 0
						if kd == chat.ErrorRateLimit {
							retrySec = 15
						}
						chat.RunStatusAlert(p, chat.RunStatusAlertProps{
							Seq:            1,
							Kind:           kd,
							Summary:        FixtureSubtitle(d),
							Detail:         "POST /v1/messages returned HTTP 429: requests per minute limit exceeded (org_demo).",
							RetryAfterSec:  retrySec,
							ShowSettings:   true,
							CanRetry:       true,
							Zh:             zhSig.Get(),
							OnOpenSettings: func() { last.Set("open settings") },
							OnRetry:        func() { last.Set("retry turn") },
							OnDismiss:      func() { last.Set("dismissed") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// Non-chat Group 07 stories preserved below
		{
			ID: "agent-progress", Title: "Trajectory Saturation", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/trajectory.ContextSaturationMeter / CompactResultBanner",
			Status: StatusConverge, Summary: "Trajectory context fill meter and compaction result summary banner.",
			Keywords: []string{"轨迹", "饱和度", "trajectory", "saturation", "progress"},
			Snippet:  "trajectory.ContextSaturationMeter(p, trajectory.ContextSaturationMeterProps{Saturation: sat})",
			Knobs: func(k *Knobs) {
				k.Bool("compact", "Compact Mode", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				cmpSig := k.Bool("compact", "Compact Mode", false)
				myui.Dynamic(func() {
					cmp := cmpSig.Get()
					myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
						trajectory.ContextSaturationMeter(p, trajectory.ContextSaturationMeterProps{
							Compact: cmp,
							Saturation: trajectory.ContextSaturation{
								Used: 148000, Window: 200000, Pct: 74, HasContext: true,
							},
						})
						summaryText := "Preserved active task plan and latest diff context."
						trajectory.CompactResultBanner(p, trajectory.CompactResultBannerProps{
							Result: protocol.SessionCompactResult{Id: "sess_demo", Compacted: true, Summary: &summaryText},
						})
					})
				})
			},
		},
		{
			ID: "project-board", Title: "Acceptance Table", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/board.AcceptanceTable / AcceptanceProgressMark",
			Status: StatusReady, Summary: "Interactive issue acceptance checklist with pass/fail/NA progress bar.",
			Keywords: []string{"验收", "看板", "board", "acceptance", "checklist"},
			Snippet:  "board.AcceptanceTable(p, board.AcceptanceTableProps{Title: \"Acceptance\", Rows: rows})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rows := []board.AcceptanceRow{
					{ID: "ac1", Title: "RouteStory mounted below Teammates", Result: protocol.AcceptanceResultPass},
					{ID: "ac2", Title: FixtureTitle(d), Result: protocol.AcceptanceResultPending},
					{ID: "ac3", Title: "Zero Untracked and StaticEffects in CI", Result: protocol.AcceptanceResultPass},
				}
				prog := board.ComputeAcceptanceProgress(rows)
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					board.AcceptanceProgressMark(p, prog)
					board.AcceptanceTable(p, board.AcceptanceTableProps{
						Title: "Story Acceptance", Rows: rows, Progress: &prog,
					})
				})
			},
		},
		{
			ID: "connection-banner", Title: "Connection Banner", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/blocks.ConnectionBanner",
			Status: StatusReady, Summary: "Server bridge reconnection and offline warning banner.",
			Keywords: []string{"断线重连", "连接状态", "connection", "reconnect", "offline"},
			Snippet:  "blocks.ConnectionBanner(blocks.ConnectionReconnecting, \"Retrying in 3s\", onRetry, \"Retry\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
				myui.Dynamic(func() {
					st := blocks.ConnectionBannerConnecting
					if stSig.Get() == "failed" {
						st = blocks.ConnectionBannerFailed
					}
					blocks.ConnectionBanner(st, FixtureSubtitle(d), func() {}, "Reconnect", p)
				})
			},
		},
	}
}
